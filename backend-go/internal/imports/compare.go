package imports

import (
	"cmp"
	"slices"
	"time"
)

// event is a stay, trip or gap in the comparison of two timelines.
//
//openapi:schema Event
type event struct {
	Type        string         `json:"type"`
	Start       time.Time      `json:"start"`
	End         *time.Time     `json:"end"` // nil for a gap that goes on
	Seconds     *int64         `json:"durationSeconds"`
	Movement    *string        `json:"movementType"`
	Explanation map[string]any `json:"explanation"`
}

//openapi:schema DebugTimelineComparison
type comparison struct {
	Available bool          `json:"available"`
	Matches   bool          `json:"matches"`
	From      *time.Time    `json:"from"`
	To        *time.Time    `json:"to"`
	Matching  int           `json:"matching"`
	Different int           `json:"different"`
	Missing   int           `json:"missing"`
	Extra     int           `json:"extra"`
	Rows      []comparedRow `json:"rows"`
}

//openapi:schema Row
type comparedRow struct {
	Status   string `json:"status"`
	Expected *event `json:"expected"`
	Actual   *event `json:"actual"`
}

func (r *comparedRow) event() *event {
	if r.Expected != nil {
		return r.Expected
	}
	return r.Actual
}

type debugTimeline struct {
	Stays []struct {
		Start       time.Time      `json:"timestamp"`
		End         time.Time      `json:"endTime"`
		Seconds     int64          `json:"duration"`
		Explanation map[string]any `json:"explanation"`
	} `json:"stays"`
	Trips []struct {
		Start       time.Time      `json:"timestamp"`
		End         time.Time      `json:"endTime"`
		Seconds     int64          `json:"duration"`
		Movement    *string        `json:"transportMode"`
		Explanation map[string]any `json:"explanation"`
	} `json:"trips"`
	Gaps []struct {
		Start       time.Time      `json:"startTime"`
		End         *time.Time     `json:"endTime"`
		Seconds     int64          `json:"durationSeconds"`
		Explanation map[string]any `json:"explanation"`
	} `json:"dataGaps"`
}

func (t *debugTimeline) events(from, to time.Time) (all []event) {
	add := func(e event) {
		if !e.Start.After(to) && (e.End == nil || !e.End.Before(from)) {
			all = append(all, e)
		}
	}
	for _, s := range t.Stays {
		add(event{"STAY", s.Start, &s.End, &s.Seconds, nil, s.Explanation})
	}
	for _, s := range t.Trips {
		add(event{"TRIP", s.Start, &s.End, &s.Seconds, s.Movement, s.Explanation})
	}
	for _, g := range t.Gaps {
		add(event{"GAP", g.Start, g.End, &g.Seconds, nil, g.Explanation})
	}
	return all
}

// compare matches events by their type and start. The gap after the latest point has no end yet, so that does not count.
func compare(expected, actual []event, p period, latest time.Time) comparison {
	c := comparison{Available: true, From: &p.Start, To: &p.End, Rows: []comparedRow{}}
	type key struct {
		kind  string
		start int64
	}
	keyOf := func(e *event) key { return key{e.Type, e.Start.UnixMicro()} }
	for _, list := range [][]event{expected, actual} {
		for i := range list {
			if e := &list[i]; e.Type == "GAP" && e.Start.Equal(latest) {
				e.End, e.Seconds = nil, nil
			}
		}
	}
	rest := map[key]*event{}
	for i := range actual {
		rest[keyOf(&actual[i])] = &actual[i]
	}
	for i := range expected {
		e := &expected[i]
		other := rest[keyOf(e)]
		delete(rest, keyOf(e))
		switch {
		case other == nil:
			c.Missing++
			c.Rows = append(c.Rows, comparedRow{"MISSING", e, nil})
		case same(e.Seconds, other.Seconds) && same(e.Movement, other.Movement) && (e.End == nil) == (other.End == nil) && (e.End == nil || e.End.Equal(*other.End)):
			c.Matching++
			c.Rows = append(c.Rows, comparedRow{"MATCH", e, other})
		default:
			c.Different++
			c.Rows = append(c.Rows, comparedRow{"DIFFERENT", e, other})
		}
	}
	for _, e := range rest {
		c.Extra++
		c.Rows = append(c.Rows, comparedRow{"EXTRA", nil, e})
	}
	order := map[string]int{"STAY": 0, "TRIP": 1, "GAP": 2}
	slices.SortStableFunc(c.Rows, func(a, b comparedRow) int {
		return cmp.Or(a.event().Start.Compare(b.event().Start), order[a.event().Type]-order[b.event().Type])
	})
	c.Matches = c.Different+c.Missing+c.Extra == 0
	return c
}

func same[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }
