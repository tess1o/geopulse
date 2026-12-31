package generation

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// rebuildWindow rebuilds only the period that edits changed. It returns nil, having changed nothing, when that might
// differ from a rebuild up to now: at the end of the timeline, when points in the period changed too, or when the stay
// after the period does not come out as it is stored.
//
// Detection only looks back, so reading up to the second stay after the period gives exactly the events up to the first
// one. That first stay is the check that the stored rest continues what was rebuilt.
func (t *Session) rebuildWindow(ctx context.Context, pending *request) (*Result, error) {
	start, err := t.findRestart(ctx, pending.RebuildFrom, true)
	if err != nil || start.from == 0 {
		return nil, err
	}
	end := Micros(pending.WindowTo.UnixMicro())
	for {
		edits, err := t.ActiveEdits(ctx, start.from, end)
		if err != nil {
			return nil, err
		}
		reach := end
		for _, e := range edits {
			reach = max(reach, e.AffectedTo)
		}
		if reach == end {
			break
		}
		end = reach
	}
	after, err := t.untouchedStaysFrom(ctx, end)
	if err != nil || len(after) < 2 {
		return nil, err
	}
	edge, until := after[0].Start, after[1].End
	if pending.OpenFrom != nil {
		open, err := t.findRestart(ctx, Micros(pending.OpenFrom.UnixMicro()), true)
		if err != nil || open.from < until {
			return nil, err
		}
	}

	t.job.report("correctionWindow", "Rebuilding the corrected period", 4, 50, nil)
	d, err := t.detect(ctx, start, until)
	if err != nil {
		return nil, err
	}
	result, folded, err := t.finish(ctx, d.events, start.from, until)
	if err != nil {
		return nil, err
	}
	stored, err := t.eventsStarting(ctx, edge, after[1].Start)
	if err != nil {
		return nil, err
	}
	rebuilt := keep(folded.Events, func(e *Event) bool { return e.Start >= edge && e.Start < after[1].Start })
	if d.lost || !slices.Equal(describe(rebuilt), describe(stored)) {
		slog.Info("edits need a longer rebuild", "user", t.UserID, "from", start.from.Time(), "to", edge.Time())
		return nil, nil
	}

	folded.Events = keep(folded.Events, func(e *Event) bool { return e.Start < edge })
	result.count(folded.Events)
	if err := deleteBetween(ctx, t.Tx, t.UserID, start.from, edge); err != nil {
		return nil, err
	}
	if err := t.save(ctx, folded, start.from); err != nil {
		return nil, err
	}
	t.job.summarize(map[string]any{"stays": result.Stays, "trips": result.Trips, "dataGaps": result.Gaps})
	if err := finishRequest(ctx, t.Tx, t.UserID, pending, true); err != nil {
		return nil, err
	}
	result.Points = d.points
	result.To = edge.Time()
	slog.Info("edited period rebuilt", "user", t.UserID, "from", start.from.Time().Format(time.DateOnly), "to", edge.Time().Format(time.DateOnly),
		"points", d.points, "edits", len(folded.Applied))
	return result, nil
}

// describe tells whether events are the same for the user: their times, and their place or transport.
func describe(events []*Event) []string {
	lines := make([]string, len(events))
	for i, e := range events {
		lines[i] = fmt.Sprint(e.Kind, e.Start, e.duration().Seconds())
		switch e.Kind {
		case Stay:
			lines[i] += fmt.Sprintf(" %.5f %.5f %+v", e.Lat, e.Lon, e.Place)
		case Trip:
			lines[i] += " " + string(e.Type)
		}
	}
	slices.Sort(lines)
	return lines
}
