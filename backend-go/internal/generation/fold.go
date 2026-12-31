package generation

import (
	"cmp"
	"slices"
	"strings"
)

// Folded is a timeline with the user's edits applied.
type Folded struct {
	Events    []*Event
	Applied   []Effect // in the order of the edits
	Unapplied []*Edit  // edits that match nothing any more; they stay, and may match again after another rebuild
}

// Effect names the events an edit made or changed.
type Effect struct {
	Edit   *Edit
	Events []*Event
}

// fold applies edits one after the other, each to the result of those before it.
type fold struct {
	events []*Event // ordered by start and end

	// recalculate measures a trip again after its times changed. The recording from one moment to the other covers
	// both what the trip was and what it is now.
	recalculate func(trip *Event, from, to Micros) error

	// What the current edit did
	moved   []movedTrip
	removed []*Event
	pieces  []*Event // what is left of events that were cut
}

type movedTrip struct {
	trip     *Event
	from, to Micros
}

func byTime(a, b *Event) int { return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End)) }

// applyEdits changes the given events. Edits need their places resolved (see currentPlace).
func applyEdits(events []*Event, edits []*Edit, recalculate func(trip *Event, from, to Micros) error) (*Folded, error) {
	f := &fold{events: events, recalculate: recalculate}
	f.sort()
	result := &Folded{}
	applied := map[int64]bool{} // by Seq
	edits = slices.Clone(edits)
	slices.SortStableFunc(edits, func(a, b *Edit) int { return cmp.Compare(a.Seq, b.Seq) })
	for _, edit := range edits {
		// An edit of details does not need the edits before it: it applies to whatever is at its time now.
		if edit.Kind.Structural() && slices.ContainsFunc(edit.Prerequisites(), func(seq int64) bool { return !applied[seq] }) {
			result.Unapplied = append(result.Unapplied, edit)
			continue
		}
		f.moved, f.removed, f.pieces = nil, nil, nil
		changed, err := f.apply(edit)
		if err != nil {
			return nil, err
		}
		for _, m := range f.moved {
			if m.trip != changed || edit.Kind != ForceTrip {
				if err := f.recalculate(m.trip, m.from, m.to); err != nil {
					return nil, err
				}
			}
		}
		if edit.Kind.Structural() {
			f.sort()
		}
		if changed == nil {
			result.Unapplied = append(result.Unapplied, edit)
			continue
		}
		f.updateEffects(result.Applied, edit, changed)
		result.Applied = append(result.Applied, Effect{edit, f.effects(edit, changed, result.Applied)})
		applied[edit.Seq] = true
	}
	result.Applied = slices.DeleteFunc(result.Applied, func(e Effect) bool {
		if len(e.Events) == 0 {
			result.Unapplied = append(result.Unapplied, e.Edit)
		}
		return len(e.Events) == 0
	})
	result.Events = f.events
	return result, nil
}

func (f *fold) sort() {
	if !slices.IsSortedFunc(f.events, byTime) {
		slices.SortStableFunc(f.events, byTime)
	}
}

// updateEffects corrects what earlier edits did for events that this one removed.
func (f *fold) updateEffects(earlier []Effect, edit *Edit, changed *Event) {
	if len(f.removed) == 0 {
		return
	}
	for i := range earlier {
		var events []*Event
		for _, e := range earlier[i].Events {
			switch {
			case !slices.Contains(f.removed, e):
				events = appendNew(events, e)
			case edit.Kind == Merge:
				events = appendNew(events, changed)
			case edit.Kind.Inserts():
				for _, piece := range f.events {
					if piece.Start > e.End {
						break
					}
					if piece != changed && piece.Kind == e.Kind && piece.Start >= e.Start && piece.End <= e.End {
						events = appendNew(events, piece)
					}
				}
			}
		}
		earlier[i].Events = events
	}
}

func appendNew(events []*Event, e *Event) []*Event {
	if slices.Contains(events, e) {
		return events
	}
	return append(events, e)
}

// effects returns the events an edit is responsible for. Undoing the edit also undoes later edits of these.
func (f *fold) effects(edit *Edit, changed *Event, earlier []Effect) []*Event {
	events := []*Event{changed}
	switch edit.Kind {
	case SetTimes: // the neighbors were trimmed
		i := slices.Index(f.events, changed)
		if i > 0 {
			events = append(events, f.events[i-1])
		}
		if i+1 < len(f.events) {
			events = append(events, f.events[i+1])
		}
	case ForceStay, ForceTrip: // so were the events it cut, except what another edit had made
		for _, piece := range f.pieces {
			claimed := slices.ContainsFunc(earlier, func(e Effect) bool { return slices.Contains(e.Events, piece) })
			if piece.Kind != Gap && !claimed {
				events = append(events, piece)
			}
		}
		slices.SortStableFunc(events[1:], byTime)
	}
	return events
}

// apply returns the event the edit made or changed, or nil when there is nothing to apply it to.
func (f *fold) apply(edit *Edit) (*Event, error) {
	switch p := &edit.Payload; edit.Kind {
	case ForceStay:
		return f.insertStay(edit)
	case ForceTrip:
		return f.insertTrip(edit)
	case SetTimes:
		return f.setTimes(edit)
	case Merge:
		return f.merge(edit)
	case RemoveEvent:
		return f.remove(edit)
	case SplitStay:
		return f.split(edit)
	default:
		e := match(f.events, edit)
		if e == nil {
			return nil, nil
		}
		switch edit.Kind {
		case SetMovementType:
			e.Type = p.MovementType
			e.changeManual().Type = true
		case SetPlace:
			e.setPlace(p.PlaceRef)
		case SetVisitName:
			e.changeManual().VisitName = strings.TrimSpace(value(p.VisitName, ""))
		case SetRoute:
			e.setRoute(p.Waypoints)
		}
		return e, nil
	}
}

func (f *fold) insertStay(edit *Edit) (*Event, error) {
	p := &edit.Payload
	if err := f.cut(edit.AnchorStart, edit.AnchorEnd, p.CarveExplanation); err != nil {
		return nil, err
	}
	stay := &Event{Kind: Stay, Start: edit.AnchorStart, End: edit.AnchorEnd}
	stay.setPlace(p.PlaceRef)
	switch {
	case p.Explanation != "":
		stay.Explanation.Start = Reason{Code: p.Explanation}
	case p.Reconstruction || p.ActivityCorrection:
		stay.Explanation.Start = Reason{Code: "MANUAL_RECONSTRUCTION"}
	}
	if p.VisitName != nil {
		stay.changeManual().VisitName = *p.VisitName
	}
	if stay.Place.Name == "" && !p.ResolveLocationName {
		stay.Place.Name = "Unknown location"
	}
	f.events = append(f.events, stay)
	return stay, nil
}

func (f *fold) insertTrip(edit *Edit) (*Event, error) {
	p := &edit.Payload
	if err := f.cut(edit.AnchorStart, edit.AnchorEnd, ""); err != nil {
		return nil, err
	}
	trip := &Event{Kind: Trip, Start: edit.AnchorStart, End: edit.AnchorEnd, Type: cmp.Or(p.MovementType, Unknown)}
	trip.changeManual().Type = true
	trip.Lat, trip.Lon = value(p.StartLatitude, 0), value(p.StartLongitude, 0)
	trip.EndLat, trip.EndLon = value(p.EndLatitude, trip.Lat), value(p.EndLongitude, trip.Lon)
	trip.Distance = float64(value(p.DistanceMeters, 0))
	if p.ActivityCorrection {
		if err := Route(p.Waypoints).Validate(); err != nil {
			return nil, err
		}
		trip.setRoute(p.Waypoints)
		trip.Explanation.Start = textReason("MANUAL_RECONSTRUCTION", "startLocationName", p.StartLocationName, "endLocationName", p.EndLocationName)
	}
	f.events = append(f.events, trip)
	return trip, nil
}

func value[T any](v *T, fallback T) T {
	if v == nil {
		return fallback
	}
	return *v
}

func (f *fold) setTimes(edit *Edit) (*Event, error) {
	e := match(f.events, edit)
	if e == nil {
		return nil, nil
	}
	start, end := edit.Payload.Start, edit.Payload.End
	if end <= start {
		return nil, InvalidEdit("Edit end must be after start")
	}
	i := slices.Index(f.events, e)
	hasNext := i+1 < len(f.events)
	if i > 0 && start <= f.events[i-1].Start || hasNext && end >= f.events[i+1].End {
		return nil, nil // a neighbor would disappear
	}
	if i > 0 {
		if err := f.resize(f.events[i-1], f.events[i-1].Start, start); err != nil {
			return nil, err
		}
	}
	if hasNext {
		if err := f.resize(f.events[i+1], end, f.events[i+1].End); err != nil {
			return nil, err
		}
	}
	if e.route() != nil { // the whole route, only at another speed
		e.Start, e.End = start, end
		return e, nil
	}
	return e, f.resize(e, start, end)
}

// split gives the second half of a stay its own place.
func (f *fold) split(edit *Edit) (*Event, error) {
	stay, p := match(f.events, edit), &edit.Payload
	if stay == nil || p.SplitAt <= stay.Start || p.SplitAt >= stay.End {
		return nil, nil
	}
	right := stay.copy()
	stay.End, right.Start = p.SplitAt, p.SplitAt
	right.setPlace(PlaceRef{p.RightLocationName, p.RightLatitude, p.RightLongitude, p.RightFavoriteID, p.RightGeocodingID})
	f.events = append(f.events, right)
	return right, nil
}

func (f *fold) merge(edit *Edit) (*Event, error) {
	from, to, ok := mergeRange(f.events, edit)
	if !ok {
		return nil, nil
	}
	return f.join(from, to)
}

// mergeRange finds what a merge joins: the event and the next one of its kind in the direction, with at most one event
// of another kind in between.
func mergeRange(events []*Event, edit *Edit) (from, to int, ok bool) {
	e := match(events, edit)
	if e == nil {
		return 0, 0, false
	}
	step := 1
	if edit.Payload.Direction == "PREVIOUS" {
		step = -1
	}
	i := slices.Index(events, e)
	other := i + step
	if other >= 0 && other < len(events) && events[other].Kind != e.Kind {
		other += step
	}
	if other < 0 || other >= len(events) || !canJoin(e, events[other]) {
		return 0, 0, false
	}
	return min(i, other), max(i, other), true
}

// join replaces a range of events by one from the start of the first to the end of the last.
func (f *fold) join(from, to int) (*Event, error) {
	first, last := f.events[from], f.events[to]
	joined := first.copy()
	joined.End = last.End
	if joined.End <= joined.Start {
		return nil, errNoDuration
	}
	if first.Kind == Trip {
		if last.manualType() {
			joined.changeManual().Type = true
		}
		joined.EndLat, joined.EndLon = last.EndLat, last.EndLon
		joined.Distance += last.Distance
		sameTimes := func(e *Event) bool { return e.Start == joined.Start && e.End == joined.End }
		if !sameTimes(first) && !sameTimes(last) {
			f.moved = append(f.moved, movedTrip{joined, joined.Start, joined.End})
		}
	}
	f.removed = append(f.removed, f.events[from:to+1]...)
	f.events = slices.Replace(f.events, from, to+1, joined)
	return joined, nil
}

func canJoin(a, b *Event) bool {
	switch {
	case a.Kind != b.Kind:
		return false
	case a.Kind == Trip:
		return a.route() == nil && b.route() == nil && a.Type == b.Type
	case a.Kind == Gap:
		return true
	case a.Place.FavoriteID != 0 || b.Place.FavoriteID != 0:
		return a.Place.FavoriteID == b.Place.FavoriteID
	case a.Place.GeocodingID != 0 || b.Place.GeocodingID != 0:
		return a.Place.GeocodingID == b.Place.GeocodingID
	}
	const samePlace = 200 // meters
	return distance(a, b) <= samePlace
}

// remove deletes an event. The user chose what takes its time.
func (f *fold) remove(edit *Edit) (*Event, error) {
	e := match(f.events, edit)
	if e == nil {
		return nil, nil
	}
	i, last := slices.Index(f.events, e), len(f.events)-1
	drop := func() {
		f.removed = append(f.removed, e)
		f.events = slices.Delete(f.events, i, i+1)
	}
	switch edit.Payload.Resolution {
	case "DISMISS": // a trip without duration leaves no time to fill
		if e.Kind != Trip || e.duration() != 0 || last == 0 {
			return nil, nil
		}
		drop()
		return f.events[max(i-1, 0)], nil // so that the edit can be found, and undone
	case "GAP":
		if e.Kind == Gap {
			e.Explanation = Explanation{} // it stays, but because the user said so
			return e, nil
		}
		drop()
		gap := &Event{Kind: Gap, Start: e.Start, End: e.End}
		f.events = slices.Insert(f.events, i, gap)
		return gap, nil
	case "EXTEND_PREVIOUS":
		if i == 0 {
			return nil, nil
		}
		drop()
		previous := f.events[i-1]
		return previous, f.resize(previous, previous.Start, e.End)
	case "EXTEND_NEXT":
		if i == last {
			return nil, nil
		}
		drop()
		next := f.events[i]
		return next, f.resize(next, e.Start, next.End)
	case "MERGE":
		if i == 0 || i == last || !canJoin(f.events[i-1], f.events[i+1]) {
			return nil, nil
		}
		return f.join(i-1, i+1)
	}
	return nil, InvalidEdit("resolution is required")
}

// match finds the event the user edited. A rebuild may have moved it, so the event at the start of the anchor counts,
// or else the one that shares the most time with it. Without either the edit does not apply.
func match(events []*Event, edit *Edit) *Event {
	kind, any := edit.Kind.target()
	source, known := edit.sourceKind()
	fits := func(e *Event) bool { return (any || e.Kind == kind) && (!known || e.Kind == source) }
	start, end := edit.AnchorStart, edit.AnchorEnd
	for _, e := range events {
		if e.Start > start {
			break
		}
		if fits(e) && (e.End > start && (e.Start < end || start == end) || e.duration() == 0 && e.Start == start) {
			return e
		}
	}
	var best *Event
	var most int64
	for _, e := range events {
		if e.Start >= end {
			break
		}
		if shared := (min(e.End, end) - max(e.Start, start)).Seconds(); shared > most && fits(e) {
			best, most = e, shared
		}
	}
	return best
}

// Consumed returns the events an edit would change or use up. Inserting and removing only need a time, not an event.
func Consumed(events []*Event, edit *Edit) []*Event {
	switch {
	case edit.Kind == Merge:
		if from, to, ok := mergeRange(events, edit); ok {
			return events[from : to+1]
		}
	case !edit.Kind.Inserts() && edit.Kind != RemoveEvent:
		if e := match(events, edit); e != nil {
			return []*Event{e}
		}
	}
	return nil
}

// cut makes room: it removes what happened in a period and shortens the events that reach into it.
func (f *fold) cut(from, to Micros, why string) error {
	result := make([]*Event, 0, len(f.events)+2)
	keepPart := func(e *Event, start, end Micros) error {
		part := e.copy()
		if err := f.resize(part, start, end); err != nil {
			return err
		}
		if why != "" {
			part.Explanation = Explanation{Notes: []Reason{{Code: why}}}
		}
		f.pieces = append(f.pieces, part)
		result = append(result, part)
		return nil
	}
	for _, e := range f.events {
		if e.duration() == 0 {
			if e.Start < from || e.Start >= to {
				result = append(result, e)
			} else {
				f.removed = append(f.removed, e)
			}
			continue
		}
		if e.Start >= to || e.End <= from {
			result = append(result, e)
			continue
		}
		f.removed = append(f.removed, e)
		if e.Start < from {
			if err := keepPart(e, e.Start, from); err != nil {
				return err
			}
		}
		if e.End > to {
			if err := keepPart(e, to, e.End); err != nil {
				return err
			}
		}
	}
	f.events = result
	return nil
}

const errNoDuration = InvalidEdit("An event must have positive duration")

// resize changes the times of an event. A drawn route is cut in proportion; a recorded trip is measured again.
func (f *fold) resize(e *Event, start, end Micros) error {
	if end <= start {
		return errNoDuration
	}
	oldStart, oldEnd := e.Start, e.End
	if start == oldStart && end == oldEnd {
		return nil
	}
	e.Start, e.End = start, end
	if e.Kind != Trip {
		return nil
	}
	if route := e.route(); route == nil {
		f.moved = append(f.moved, movedTrip{e, min(start, oldStart), max(end, oldEnd)})
	} else if length := float64((oldEnd - oldStart) / 1000); length != 0 {
		e.setRoute(route.slice(float64((start-oldStart)/1000)/length, float64((end-oldStart)/1000)/length))
	}
	return nil
}
