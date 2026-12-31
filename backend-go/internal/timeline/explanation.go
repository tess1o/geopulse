package timeline

import (
	"context"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

const (
	contextWindow  = 2 * time.Hour
	contextPoints  = 10
	maxEventPoints = 3000
)

type coordinates struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type reason struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params"`
}

func (r reason) number(name string, fallback int) int {
	if n, ok := r.Params[name].(float64); ok {
		return int(n)
	}
	return fallback
}

type reasons struct {
	Start *reason  `json:"start,omitzero"`
	Notes []reason `json:"notes"`
	End   *reason  `json:"end,omitzero"`
}

func (r *reasons) IsZero() bool {
	return r == nil || r.Start == nil && len(r.Notes) == 0 && r.End == nil
}

type explanationPoint struct {
	Timestamp time.Time `json:"timestamp"`
	coordinates
	Accuracy *float64 `json:"accuracyMeters,omitzero"`
	Speed    *float64 `json:"speedKmh,omitzero"`
	Part     string   `json:"part" db:"-"`
	Used     bool     `json:"used" db:"-"`
	Distance *float64 `json:"distanceFromCentreMeters,omitzero" db:"-"`
	Outside  *bool    `json:"outsideRadius,omitzero" db:"-"`
	Reasons  []string `json:"reasons" db:"-"`
}

type filtered struct {
	Event   int      `json:"inEvent"`
	Context int      `json:"inContext"`
	Max     *float64 `json:"thresholdMeters"`
}

type changedSetting struct {
	Setting   string  `json:"setting"`
	BuiltWith float64 `json:"builtWith"`
	Current   int     `json:"current"`
}

type explanationDetails struct {
	Kind            string             `json:"kind"`
	ID              int64              `json:"id"`
	Start           time.Time          `json:"startTime"`
	End             time.Time          `json:"endTime"`
	Explanation     *reasons           `json:"explanation,omitzero"`
	Location        *coordinates       `json:"location,omitzero"`
	Centre          *coordinates       `json:"centre,omitzero"`
	Radius          *int               `json:"radiusMeters,omitzero"`
	StartPoint      *coordinates       `json:"startPoint,omitzero"`
	EndPoint        *coordinates       `json:"endPoint,omitzero"`
	Settings        map[string]any     `json:"settings"`
	SettingsChanged []changedSetting   `json:"settingsChanged"`
	Points          []explanationPoint `json:"points"`
	Filtered        filtered           `json:"filtered"`
	Ingestion       []ingestionFilter  `json:"ingestionFilters"`
	Truncated       bool               `json:"truncated"`
	TotalEvent      int                `json:"totalEventPoints"`
}

func (h *Handler) explain(ctx context.Context, userID uuid.UUID, id int64, kind string) (*explanationDetails, error) {
	event, err := h.store.explainedEvent(ctx, userID, id, kind)
	if err != nil {
		return nil, err
	}
	if event == nil {
		code, text, key := "STAY_NOT_FOUND", "Stay not found or access denied", "stayId"
		switch kind {
		case "TRIP":
			code, text, key = "TRIP_NOT_FOUND", "Trip not found or access denied", "tripId"
		case "DATA_GAP":
			code, text, key = "DATA_GAP_NOT_FOUND", "Data gap not found or access denied", "gapId"
		}
		return nil, problem.NotFound(code, text).With(map[string]any{key: id})
	}
	cfg, err := h.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := &explanationDetails{Kind: kind, ID: id, Start: event.Start, End: event.End, Filtered: filtered{Max: cfg.MaxAccuracy()}}
	var why reasons
	if !event.Explanation.IsZero() {
		why = *event.Explanation
		out.Explanation = &why
	}
	if event.Latitude != nil && event.Longitude != nil {
		point := &coordinates{*event.Latitude, *event.Longitude}
		if kind == "STAY" {
			out.Location, out.Radius = point, &cfg.StaypointRadiusMeters
		} else {
			out.StartPoint = point
		}
	}
	if event.EndLatitude != nil && event.EndLongitude != nil {
		out.EndPoint = &coordinates{*event.EndLatitude, *event.EndLongitude}
	}
	out.Settings = explanationSettings(&cfg)
	out.SettingsChanged = explanationSettingChanges(why, &cfg)
	if out.Ingestion, err = h.store.ingestionFilters(ctx, userID, h.duplicateMinutes); err != nil {
		return nil, err
	}
	before, err := h.store.explanationPoints(ctx, userID, event.Start.Add(-contextWindow), event.Start, false, true)
	if err != nil {
		return nil, err
	}
	at, err := h.store.explanationPoints(ctx, userID, event.Start, event.End, true, false)
	if err != nil {
		return nil, err
	}
	after, err := h.store.explanationPoints(ctx, userID, event.End, event.End.Add(contextWindow), false, false)
	if err != nil {
		return nil, err
	}
	needed := 1
	if kind == "TRIP" && why.End != nil && why.End.Code == "ARRIVAL" {
		needed = max(1, why.End.number("points", 1))
	}
	before = nearestContext(before, out.Filtered.Max, 1)
	slices.Reverse(before)
	after = nearestContext(after, out.Filtered.Max, needed)
	out.TotalEvent = len(at)
	all := slices.Concat(before, at, after)
	out.classify(all, why, &cfg)
	out.Points = thinExplanation(all)
	out.Truncated = len(out.Points) < len(all)
	return out, nil
}

func includesAccuracy(accuracy, ceiling *float64) bool {
	return accuracy == nil || ceiling == nil || *accuracy <= *ceiling
}

func nearestContext(points []explanationPoint, accuracy *float64, needed int) []explanationPoint {
	count := 0
	for i, point := range points {
		if i >= contextPoints && count >= needed {
			return points[:i]
		}
		if includesAccuracy(point.Accuracy, accuracy) {
			count++
		}
	}
	return points
}

func (out *explanationDetails) classify(points []explanationPoint, why reasons, cfg *timelineconfig.Config) {
	var used, after []*explanationPoint
	var beforeEdge, afterEdge *explanationPoint
	var mean geo.Mean
	for i := range points {
		p := &points[i]
		p.Reasons = []string{}
		p.Used = includesAccuracy(p.Accuracy, out.Filtered.Max)
		p.Part = "EVENT"
		switch {
		case p.Timestamp.Before(out.Start) || out.Kind == "DATA_GAP" && p.Timestamp.Equal(out.Start):
			p.Part = "BEFORE"
		case p.Timestamp.After(out.End) || out.Kind == "DATA_GAP" && p.Timestamp.Equal(out.End):
			p.Part = "AFTER"
		}
		if !p.Used {
			if p.Part == "EVENT" {
				out.Filtered.Event++
			} else {
				out.Filtered.Context++
			}
			continue
		}
		if !p.Timestamp.After(out.Start) {
			beforeEdge = p
		}
		if afterEdge == nil && !p.Timestamp.Before(out.End) {
			afterEdge = p
		}
		if p.Part == "EVENT" {
			used = append(used, p)
			mean.Add(p.Latitude, p.Longitude)
		} else if p.Part == "AFTER" {
			after = append(after, p)
		}
	}
	if out.Kind == "STAY" {
		out.Centre = out.Location
		if len(used) > 0 && !slices.ContainsFunc(why.Notes, func(note reason) bool { return note.Code == "MERGED" }) {
			lat, lon := mean.Center()
			out.Centre = &coordinates{lat, lon}
		}
		if out.Centre != nil {
			for i := range points {
				p := &points[i]
				distance := geo.Distance(out.Centre.Latitude, out.Centre.Longitude, p.Latitude, p.Longitude)
				p.Distance, p.Outside = new(math.Round(distance)), new(distance > float64(cfg.StaypointRadiusMeters)+0.5)
			}
		}
	}
	mark := func(p *explanationPoint, code string) {
		if p != nil && !slices.Contains(p.Reasons, code) {
			p.Reasons = append(p.Reasons, code)
		}
	}
	if out.Kind == "DATA_GAP" {
		code := "NO_POINTS"
		if why.Start != nil {
			code = why.Start.Code
		}
		mark(beforeEdge, code)
		if code != "NO_POINTS_SINCE_LAST" {
			mark(afterEdge, code)
		}
		return
	}
	if start := why.Start; start != nil {
		switch start.Code {
		case "ARRIVAL":
			for _, p := range used[:min(len(used), max(1, start.number("points", 1)))] {
				mark(p, start.Code)
			}
		case "INFERRED_DURING_GAP", "INFERRED_TRIP_DURING_GAP":
			mark(beforeEdge, start.Code)
			mark(afterEdge, start.Code)
		case "SHORT_STOP":
			stopEnd := out.Start.Add(time.Duration(start.number("stopSeconds", 0)) * time.Second)
			for _, p := range used {
				if p.Timestamp.After(stopEnd) {
					break
				}
				mark(p, start.Code)
			}
		case "CONTINUITY", "MANUAL_SPLIT", "MANUAL_GAP_STAY", "MANUAL_RECONSTRUCTION":
		default:
			if len(used) > 0 {
				mark(used[0], start.Code)
			}
		}
	}
	if out.Kind == "STAY" {
		for _, note := range why.Notes {
			switch note.Code {
			case "CONFIRMED":
				at := out.Start.Add(time.Duration(note.number("minMinutes", cfg.StaypointMinDurationMinutes)) * time.Minute)
				if i := slices.IndexFunc(used, func(p *explanationPoint) bool { return !p.Timestamp.Before(at) }); i >= 0 {
					mark(used[i], note.Code)
				}
			case "FAVORITE_AREA":
				for _, p := range used {
					if p.Outside != nil && *p.Outside {
						mark(p, note.Code)
					}
				}
			case "CONTINUED_OVER_GAP":
				var longest int64
				var index int
				for i := 1; i < len(used); i++ {
					if seconds := used[i].Timestamp.Unix() - used[i-1].Timestamp.Unix(); seconds > longest {
						longest, index = seconds, i
					}
				}
				if index > 0 {
					mark(used[index-1], note.Code)
					mark(used[index], note.Code)
				}
			}
		}
	}
	if end := why.End; end != nil {
		if len(used) > 0 && end.Code != "MOVED_AWAY" {
			mark(used[len(used)-1], end.Code)
		}
		switch {
		case (end.Code == "MOVED_AWAY" || end.Code == "DATA_GAP") && len(after) > 0:
			mark(after[0], end.Code)
		case out.Kind == "TRIP" && end.Code == "ARRIVAL":
			for _, p := range after[:min(len(after), max(0, end.number("points", 1)-1))] {
				mark(p, end.Code)
			}
		}
	}
}

func thinExplanation(points []explanationPoint) []explanationPoint {
	ordinary := []int{}
	event := 0
	for i, p := range points {
		if p.Part == "EVENT" {
			event++
			if p.Used && len(p.Reasons) == 0 {
				ordinary = append(ordinary, i)
			}
		}
	}
	if event <= maxEventPoints || len(ordinary) <= 2 {
		return points
	}
	room := max(2, maxEventPoints-(event-len(ordinary)))
	keep := make([]bool, len(points))
	for _, i := range ordinary {
		keep[i] = true
	}
	for i := 0; i < room; i++ {
		j := int(math.Round(float64(i) * float64(len(ordinary)-1) / float64(room-1)))
		keep[ordinary[j]] = false
	}
	out := points[:0]
	for i, p := range points {
		if !keep[i] {
			out = append(out, p)
		}
	}
	return out
}

func explanationSettings(c *timelineconfig.Config) map[string]any {
	return map[string]any{"staypointRadiusMeters": c.StaypointRadiusMeters, "staypointMinDurationMinutes": c.StaypointMinDurationMinutes,
		"staypointMaxAccuracyThreshold": c.MaxAccuracy(), "staypointVelocityThreshold": c.StaypointVelocityThreshold,
		"tripArrivalDetectionMinDurationSeconds": c.TripArrivalDetectionMinDurationSeconds, "tripArrivalMinPoints": c.TripArrivalMinPoints,
		"dataGapThresholdSeconds": c.DataGapThresholdSeconds, "dataGapMinDurationSeconds": c.DataGapMinDurationSeconds,
		"isMergeEnabled": c.IsMergeEnabled, "mergeMaxDistanceMeters": c.MergeMaxDistanceMeters, "mergeMaxTimeGapMinutes": c.MergeMaxTimeGapMinutes}
}

func explanationSettingChanges(why reasons, cfg *timelineconfig.Config) []changedSetting {
	all := make([]reason, 0, len(why.Notes)+2)
	if why.Start != nil {
		all = append(all, *why.Start)
	}
	all = append(all, why.Notes...)
	if why.End != nil {
		all = append(all, *why.End)
	}
	out := []changedSetting{}
	seen := map[string]bool{}
	for _, r := range all {
		compare := func(name, key string, current int) {
			if n, ok := r.Params[key].(float64); ok && !seen[name] && math.Round(n) != float64(current) {
				out = append(out, changedSetting{name, n, current})
				seen[name] = true
			}
		}
		switch r.Code {
		case "CONFIRMED", "MOVED_AWAY", "LEFT_STAY":
			compare("staypointRadiusMeters", "radiusMeters", cfg.StaypointRadiusMeters)
		}
		switch r.Code {
		case "CONFIRMED", "SHORT_STOP":
			compare("staypointMinDurationMinutes", "minMinutes", cfg.StaypointMinDurationMinutes)
		case "NO_POINTS", "NO_POINTS_SINCE_LAST":
			compare("dataGapThresholdSeconds", "thresholdSeconds", cfg.DataGapThresholdSeconds)
		}
	}
	return out
}
