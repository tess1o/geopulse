package correction

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
)

const (
	active     = "ACTIVE"
	reverted   = "REVERTED"
	superseded = "SUPERSEDED"
)

// editor changes the edits of one user.
type editor struct {
	*generation.Session
	store    store
	history  []*generation.Edit // all edits in order, kept up to date with what is saved
	replaces *uuid.UUID         // the group a new correction takes the place of
}

func newEditor(ctx context.Context, t *generation.Session) (*editor, error) {
	history, err := t.Edits(ctx)
	return &editor{Session: t, store: store{t.Tx}, history: history}, err
}

func (e *editor) find(wanted func(*generation.Edit) bool) []*generation.Edit {
	var found []*generation.Edit
	for _, edit := range e.history {
		if wanted(edit) {
			found = append(found, edit)
		}
	}
	return found
}

func (e *editor) group(id uuid.UUID) []*generation.Edit {
	return e.find(func(edit *generation.Edit) bool { return edit.GroupID == id })
}

// Preview is what the timeline would look like with a correction.
//
//openapi:schema Preview
type Preview struct {
	Events    []Event   `json:"events"`
	StartTime Micros    `json:"startTime"`
	EndTime   Micros    `json:"endTime"`
	Warnings  []Warning `json:"warnings"`
	Token     string    `json:"token"` // saving with it fails if the timeline has changed since
}

//openapi:schema Event1
type Event struct {
	Type         string  `json:"type"`
	Start        Micros  `json:"start"`
	End          Micros  `json:"end"`
	Label        string  `json:"label"`
	LocationName *string `json:"locationName"`
}

// Warning tells what else a correction changes. INFO is only to know, CONFIRM needs the group to be replaced to be
// named in the request, and INVALID prevents saving.
//
//openapi:schema Warning1
type Warning struct {
	Code         string     `json:"code"`
	Severity     string     `json:"severity"`
	Message      string     `json:"message"`
	TargetType   *string    `json:"targetType"`
	TargetStart  *Micros    `json:"targetStart"`
	TargetEnd    *Micros    `json:"targetEnd"`
	GroupID      *uuid.UUID `json:"groupId"`
	CorrectionID *int64     `json:"correctionId"`
	Actions      []string   `json:"actions"`
}

func (w *Warning) parameters() map[string]any {
	p := map[string]any{}
	if w.GroupID != nil {
		p["conflictingGroupId"], p["conflictingEditId"] = *w.GroupID, *w.CorrectionID
	}
	if len(w.Actions) > 0 {
		p["actions"] = w.Actions
	}
	return p
}

func (e *editor) preview(ctx context.Context, q *request) (*Preview, error) {
	edits, err := e.edits(ctx, q)
	if err != nil {
		return nil, err
	}
	if e.replaces != nil {
		if _, err := e.replaceable(*e.replaces); err != nil {
			return nil, err
		}
	}
	from, to := q.period(edits)
	p := &Preview{Events: []Event{}, StartTime: from, EndTime: to}
	if p.Token, err = e.token(ctx, edits, from, to); err != nil {
		return nil, err
	}
	folded, err := e.fold(ctx, edits, from, to)
	if err != nil {
		return nil, err
	}
	cursor := from
	gap := func(until Micros) {
		if q.Activities != nil && until > cursor {
			p.Events = append(p.Events, Event{Type: generation.Gap.String(), Start: cursor, End: until, Label: "Unknown"})
		}
	}
	for _, event := range folded.Events {
		if overlaps(event, from, to) {
			gap(event.Start)
			p.Events = append(p.Events, describe(event))
			cursor = max(cursor, event.End)
		}
	}
	gap(to)
	p.Warnings, err = e.warnings(ctx, edits)
	return p, err
}

// period is what the preview shows.
func (q *request) period(edits []*generation.Edit) (from, to Micros) {
	if q.Activities == nil {
		return edits[0].AffectedFrom, edits[0].AffectedTo
	}
	return cmp.Or(q.ContextStart, edits[0].AnchorStart), cmp.Or(q.ContextEnd, edits[len(edits)-1].AnchorEnd)
}

func describe(event *generation.Event) Event {
	d := Event{Type: event.Kind.String(), Start: event.Start, End: event.End, Label: "Data gap"}
	switch event.Kind {
	case generation.Stay:
		d.LocationName, d.Label = &event.Place.Name, cmp.Or(event.VisitName(), event.Place.Name)
	case generation.Trip:
		d.Label = string(event.Type)
	}
	return d
}

func overlaps(e *generation.Event, from, to Micros) bool {
	if e.Start == e.End {
		return e.Start >= from && e.Start < to
	}
	return e.Start < to && e.End > from
}

// fold applies new edits to the timeline as it is or, if a rebuild will still change this period, as it will be.
func (e *editor) fold(ctx context.Context, edits []*generation.Edit, from, to Micros) (*generation.Folded, error) {
	_, _, rebuild, err := e.Pending(ctx, to)
	if err != nil {
		return nil, err
	}
	if rebuild {
		// An imported timeline without points stays as it is until its first rebuild.
		last, err := e.LastPoint(ctx)
		if err != nil {
			return nil, err
		}
		rebuild = last != nil || len(e.find(func(old *generation.Edit) bool { return old.Status == active && old.Kind.Inserts() })) > 0
	}
	var events []*generation.Event
	var all []*generation.Edit
	if rebuild || e.replaces != nil {
		if e.replaces != nil && len(e.group(*e.replaces)) == 0 {
			return nil, notFound()
		}
		until, err := e.ReviewEnd(ctx, from, to)
		if err != nil {
			return nil, err
		}
		var restart Micros
		if events, restart, err = e.Detect(ctx, from, until); err != nil {
			return nil, err
		}
		for _, old := range e.history {
			if old.Status == active && (e.replaces == nil || old.GroupID != *e.replaces) && old.AffectedTo > restart && old.AffectedFrom < until &&
				(!old.Kind.Inserts() || old.AnchorStart >= restart) {
				all = append(all, new(*old))
			}
		}
	} else if events, err = e.Events(ctx, from, to); err != nil {
		return nil, err
	}
	for i, edit := range edits {
		edit.Seq = e.nextSeq() + int64(i)
		all = append(all, edit)
	}
	folded, err := e.Fold(ctx, events, all)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(folded.Unapplied, func(edit *generation.Edit) bool { return edit.ID == 0 }) {
		return nil, invalid("The activities do not match the current timeline")
	}
	return folded, nil
}

func (e *editor) nextSeq() int64 {
	if len(e.history) == 0 {
		return 1
	}
	return e.history[len(e.history)-1].Seq + 1
}

// warnings lists what inserted events take the place of.
func (e *editor) warnings(ctx context.Context, edits []*generation.Edit) ([]Warning, error) {
	warnings := []Warning{}
	last, err := e.LastPoint(ctx)
	if err != nil {
		return nil, err
	}
	period := func(w Warning, start, end Micros) Warning {
		w.TargetStart, w.TargetEnd = &start, &end
		return w
	}
	for _, edit := range edits {
		if !edit.Kind.Inserts() {
			continue
		}
		start, end := edit.AnchorStart, edit.AnchorEnd
		events, err := e.Events(ctx, start, end)
		if err != nil {
			return nil, err
		}
		ongoing := false
		for _, event := range events {
			ongoing = ongoing || event.Kind == generation.Gap && last != nil && event.Start.Time().Equal(*last) && start <= event.Start && end >= event.End
			if overlaps(event, start, end) {
				kind := event.Kind.String()
				warnings = append(warnings, period(Warning{Code: "CARVES_EVENT", Severity: "INFO", TargetType: &kind, Actions: []string{},
					Message: "This replaces the " + strings.ToLower(kind) + " in this period."}, event.Start, event.End))
			}
		}
		if edit.Payload.TripID == nil && end.Time().After(time.Now()) {
			warnings = append(warnings, Warning{Code: "FUTURE_ACTIVITY", Severity: "INVALID", Message: "An activity must end in the past.", Actions: []string{"ADJUST_RANGE"}})
		}
		if ongoing {
			gap := generation.Gap.String()
			warnings = append(warnings, period(Warning{Code: "ONGOING_GAP", Severity: "INVALID", TargetType: &gap, Actions: []string{"ADJUST_RANGE"},
				Message: "Cannot convert an ongoing data gap"}, start, end))
		}
		for _, old := range e.history {
			if old.Status != active || !old.Kind.Inserts() || e.replaces != nil && old.GroupID == *e.replaces || old.AnchorStart >= end || old.AnchorEnd <= start {
				continue
			}
			w := period(Warning{GroupID: &old.GroupID, CorrectionID: &old.ID}, old.AnchorStart, old.AnchorEnd)
			switch {
			case old.AnchorStart >= start && old.AnchorEnd <= end:
				w.Code, w.Severity, w.Message = "REPLACES_CORRECTION", "CONFIRM", "This activity replaces an earlier correction."
				w.Actions = []string{"REPLACE_CORRECTION", "ADJUST_RANGE"}
			case start >= old.AnchorStart && end <= old.AnchorEnd:
				w.Code, w.Severity, w.Actions = "CARVES_CORRECTION", "INFO", []string{}
				w.Message = "This activity is carved out of an earlier correction; the rest of that correction remains."
			default:
				w.Code, w.Severity = "PARTIAL_OVERLAP", "INVALID"
				w.Message = "This activity cuts an earlier correction in half. Adjust the range or replace that correction."
				w.Actions = []string{"ADJUST_RANGE", "REPLACE_CORRECTION"}
			}
			warnings = append(warnings, w)
		}
	}
	return warnings, nil
}

// token identifies the edits and everything their result depends on. New points after the period do not change it.
func (e *editor) token(ctx context.Context, edits []*generation.Edit, from, to Micros) (string, error) {
	from = min(from, minimum(edits, func(e *generation.Edit) Micros { return e.AnchorStart }))
	to = max(to, maximum(edits, func(e *generation.Edit) Micros { return e.AnchorEnd }))
	state := struct {
		User     uuid.UUID
		Edits    []*generation.Edit
		History  []*generation.Edit
		Replaces *uuid.UUID
		Config   any
		Rebuild  Micros
		Revision int64
		Points   [2]int64
		Events   []*generation.Event
	}{User: e.UserID, Edits: edits, History: e.history, Replaces: e.replaces, Config: e.Config()}
	rebuild, revision, reaches, err := e.Pending(ctx, to)
	if err != nil {
		return "", err
	}
	if reaches {
		state.Rebuild, state.Revision = rebuild, revision
	}
	if state.Points, err = e.store.countPoints(ctx, e.UserID, from, to); err != nil {
		return "", err
	}
	if state.Events, err = e.Events(ctx, from, to); err != nil {
		return "", err
	}
	for _, event := range state.Events {
		event.ID = 0 // a rebuild gives the same events new IDs
	}
	text, err := json.Marshal(state)
	hash := sha256.Sum256(text)
	return hex.EncodeToString(hash[:]), err
}

func (e *editor) save(ctx context.Context, q *request) ([]*generation.Edit, error) {
	edits, err := e.edits(ctx, q)
	if err != nil {
		return nil, err
	}
	from, to := q.period(edits)
	if q.PreviewToken != nil {
		if token, err := e.token(ctx, edits, from, to); err != nil {
			return nil, err
		} else if token != *q.PreviewToken {
			return nil, stale()
		}
	}
	if err := e.checkWarnings(ctx, edits); err != nil {
		return nil, err
	}
	var replaced []*generation.Edit
	if e.replaces != nil {
		if replaced, err = e.replaceable(*e.replaces); err != nil {
			return nil, err
		}
	}
	if _, err := e.fold(ctx, edits, from, to); err != nil {
		return nil, err
	}
	for _, old := range replaced {
		if err := e.setStatus(ctx, old, superseded, nil); err != nil {
			return nil, err
		}
		if err := e.requestRebuild(ctx, old.AffectedFrom, old.AffectedTo); err != nil {
			return nil, err
		}
	}
	group := uuid.New()
	for _, edit := range edits {
		edit.GroupID, edit.Seq, edit.Status = group, e.nextSeq(), active
		if err := e.create(ctx, edit); err != nil {
			return nil, err
		}
	}
	for _, old := range replaced {
		if err := e.setStatus(ctx, old, superseded, &edits[0].ID); err != nil {
			return nil, err
		}
	}
	return edits, nil
}

func (e *editor) checkWarnings(ctx context.Context, edits []*generation.Edit) error {
	warnings, err := e.warnings(ctx, edits)
	if err != nil {
		return err
	}
	groups := map[uuid.UUID]bool{}
	for _, w := range warnings {
		switch w.Severity {
		case "INVALID":
			return conflict(w.Message, w.parameters())
		case "CONFIRM":
			groups[*w.GroupID] = true
		}
	}
	switch ids := slices.Collect(maps.Keys(groups)); len(ids) {
	case 0:
		return nil
	case 1:
		return conflict("This activity replaces an earlier correction. Confirm the replacement first.",
			map[string]any{"replacesGroupId": ids[0], "conflictingGroupId": ids[0], "actions": []string{"REPLACE_CORRECTION", "ADJUST_RANGE"}})
	default:
		return conflict("This change replaces more than one correction. Split it into separate changes.", map[string]any{"conflictingGroupIds": ids})
	}
}

// create stores an edit. It remembers which edits made the events it changes, because undoing those takes away what it
// was made on.
func (e *editor) create(ctx context.Context, edit *generation.Edit) error {
	var similar []*generation.Edit // edits this one is combined with or takes the place of
	overlapping, err := e.ActiveEdits(ctx, edit.AffectedFrom, edit.AffectedTo)
	if err != nil {
		return err
	}
	for _, old := range overlapping {
		same, err := e.conflicts(ctx, old, edit)
		if err != nil {
			return err
		}
		if same {
			similar = append(similar, old)
		}
	}
	producers, err := e.producers(ctx, edit)
	if err != nil {
		return err
	}
	if edit.BeforeValues, err = e.beforeValues(ctx, edit); err != nil {
		return err
	}
	reach := producers
	if edit.Kind.Structural() {
		reach = slices.Concat(producers, similar)
	}
	for _, old := range reach {
		edit.AffectedFrom, edit.AffectedTo = min(edit.AffectedFrom, old.AffectedFrom), max(edit.AffectedTo, old.AffectedTo)
	}
	if len(producers) > 0 {
		if edit.BeforeValues == nil {
			if edit.Kind.Structural() {
				return invalid("Select a current event to chain edits")
			}
			edit.BeforeValues = &generation.BeforeValues{}
		}
		for _, old := range producers {
			edit.BeforeValues.PrerequisiteSequences = append(edit.BeforeValues.PrerequisiteSequences, old.Seq)
		}
	}
	if err := e.store.insert(ctx, e.UserID, edit); err != nil {
		return err
	}
	if !edit.Kind.Structural() {
		for _, old := range similar {
			old = e.byID(old.ID)
			if later := e.dependents(old); len(later) > 0 {
				return dependentConflict(later[0])
			}
			if err := e.setStatus(ctx, old, superseded, &edit.ID); err != nil {
				return err
			}
		}
	}
	e.history = append(e.history, edit)
	return e.requestRebuild(ctx, edit.AffectedFrom, edit.AffectedTo)
}

func (e *editor) byID(id int64) *generation.Edit {
	return e.history[slices.IndexFunc(e.history, func(edit *generation.Edit) bool { return edit.ID == id })]
}

// conflicts tells whether two edits are about the same thing. Edits that change which events there are build on each
// other; of two edits of the same detail of an event, the newer one replaces the older one.
func (e *editor) conflicts(ctx context.Context, old, edit *generation.Edit) (bool, error) {
	if old.Kind.Structural() || edit.Kind.Structural() {
		return old.Kind.Structural() && edit.Kind.Structural(), nil
	}
	if old.Kind != edit.Kind {
		return false, nil
	}
	from, to := min(old.AnchorStart, edit.AnchorStart), max(old.AnchorEnd, edit.AnchorEnd)
	if to == from {
		to += 1_000_000
	}
	events, err := e.Events(ctx, from, to)
	if err != nil {
		return false, err
	}
	target := func(x *generation.Edit) []*generation.Event {
		return generation.Consumed(events, &generation.Edit{Kind: x.Kind, AnchorStart: x.AnchorStart, AnchorEnd: x.AnchorEnd})
	}
	a, b := target(old), target(edit)
	return len(a) == 1 && len(b) == 1 && a[0] == b[0], nil
}

// producers are the active edits that made the events an edit changes.
func (e *editor) producers(ctx context.Context, edit *generation.Edit) ([]*generation.Edit, error) {
	if edit.Kind.Inserts() || edit.Kind == generation.RemoveEvent {
		return nil, nil
	}
	events, err := e.Events(ctx, edit.AffectedFrom, edit.AffectedTo)
	if err != nil {
		return nil, err
	}
	var kinds []string
	var ids []int64
	for _, event := range generation.Consumed(events, edit) {
		kinds, ids = append(kinds, event.Kind.String()), append(ids, event.ID)
	}
	makers, err := e.store.makersOf(ctx, kinds, ids)
	return e.find(func(old *generation.Edit) bool {
		return old.Status == active && old.Kind.Structural() && slices.Contains(makers, old.ID)
	}), err
}

func (e *editor) beforeValues(ctx context.Context, edit *generation.Edit) (*generation.BeforeValues, error) {
	events, err := e.Events(ctx, edit.AnchorStart, edit.AnchorEnd)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(events, func(event *generation.Event) bool {
		return event.Start == edit.AnchorStart && event.End == edit.AnchorEnd
	})
	if i < 0 {
		return nil, nil
	}
	event := events[i]
	b := &generation.BeforeValues{Type: generation.EventType(event.Kind.String()), Start: event.Start, End: event.End}
	switch event.Kind {
	case generation.Stay:
		b.LocationName, b.Latitude, b.Longitude = &event.Place.Name, &event.Lat, &event.Lon
		if name := event.VisitName(); name != "" {
			b.VisitName = &name
		}
		if event.Place.FavoriteID != 0 {
			b.FavoriteID = &event.Place.FavoriteID
		}
		if event.Place.GeocodingID != 0 {
			b.GeocodingID = &event.Place.GeocodingID
		}
	case generation.Trip:
		b.MovementType = event.Type
		b.StartLatitude, b.StartLongitude, b.EndLatitude, b.EndLongitude = &event.Lat, &event.Lon, &event.EndLat, &event.EndLon
	}
	return b, nil
}
