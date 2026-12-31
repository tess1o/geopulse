package generation

import (
	"cmp"
	"math"
	"slices"
	"sort"
)

// mergeStays joins stays at the same place when the user only left for a moment, together with the trips in between.
func (o *options) mergeStays(events []*Event) []*Event {
	result := events[:0] // never longer than what was read
	var parts []*Event   // the stays that became one
	first := 0           // where the first of them is in result
	finish := func() {
		if len(parts) > 1 {
			stay := *parts[0]
			stay.End = stay.Start + length(parts)
			stays := keep(parts, func(e *Event) bool { return e.Kind == Stay })
			stay.Explanation = joined(stays) // the trips in between do not explain the stay
			stay.Explanation.Notes = append(stay.Explanation.Notes, reason("MERGED", param{"stays", float64(len(stays))}))
			result[first] = &stay
		}
	}
	latest := -1 // where the latest stay is in result, before the events since
	for _, e := range events {
		if e.Kind == Stay {
			if latest >= 0 && o.canMerge(parts[0], result[latest+1:], e) {
				parts = append(append(parts, result[latest+1:]...), e)
				result = result[:latest+1]
				continue
			}
			finish()
			parts, first, latest = append(parts[:0], e), len(result), len(result)
		}
		result = append(result, e)
	}
	finish()
	return result
}

func length(events []*Event) (total Micros) {
	for _, e := range events {
		total += e.duration()
	}
	return total
}

func (o *options) canMerge(stay *Event, between []*Event, next *Event) bool {
	if !stay.Place.same(next.Place) {
		return false
	}
	distance := 0.0
	for _, e := range between {
		if e.Kind != Trip {
			return false
		}
		distance += e.Distance
	}
	return len(between) == 0 ||
		distance < float64(o.MergeMaxDistanceMeters) && length(between) < Micros(o.MergeMaxTimeGapMinutes)*minute
}

// snapTrips moves the ends of trips to the favorites they connect, so that the line on the map meets the pin.
func snapTrips(events []*Event) {
	var stays, trips []*Event
	for _, e := range events {
		switch e.Kind {
		case Stay:
			stays = append(stays, e)
		case Trip:
			trips = append(trips, e) // all of them: see otherTrip
		}
	}
	byEnd, byStart := slices.Clone(stays), slices.Clone(stays)
	slices.SortStableFunc(byEnd, func(a, b *Event) int { return cmp.Compare(a.End, b.End) })
	slices.SortStableFunc(byStart, func(a, b *Event) int { return cmp.Compare(a.Start, b.Start) })
	slices.SortStableFunc(trips, func(a, b *Event) int { return cmp.Compare(a.Start, b.Start) })
	busy := newCoverage(trips)
	for _, t := range trips {
		if t.route() != nil {
			continue
		}
		if i := sort.Search(len(byEnd), func(i int) bool { return byEnd[i].End > t.Start }) - 1; i >= 0 {
			if s := closest(byEnd, i, -1, func(s *Event) int64 { return (t.Start - s.End).Seconds() }); s.Place.FavoriteID != 0 && !busy.otherTrip(s.End, t.Start, t) {
				t.Lat, t.Lon = s.Lat, s.Lon
			}
		}
		if i := sort.Search(len(byStart), func(i int) bool { return byStart[i].Start >= t.End }); i < len(byStart) {
			if s := closest(byStart, i, 1, func(s *Event) int64 { return (s.Start - t.End + second - 1).Seconds() }); s.Place.FavoriteID != 0 && !busy.otherTrip(t.End, s.Start, t) {
				t.EndLat, t.EndLon = s.Lat, s.Lon
			}
		}
	}
}

// closest returns the first in time of the stays that are as far away as the one at i, in whole seconds. After an edit
// several can be.
func closest(stays []*Event, i, step int, seconds func(*Event) int64) *Event {
	best, nearest := stays[i], seconds(stays[i])
	for i += step; i >= 0 && i < len(stays) && seconds(stays[i]) == nearest; i += step {
		if stays[i].Start < best.Start {
			best = stays[i]
		}
	}
	return best
}

// coverage answers whether there was a trip in a period without looking at all of them.
type coverage struct {
	trips  []*Event // by start
	latest []*Event // which of the trips up to here ends last
	second []Micros // the end of the one that ends last but one
}

func newCoverage(trips []*Event) coverage {
	c := coverage{trips, make([]*Event, len(trips)), make([]Micros, len(trips))}
	var latest *Event
	second := Micros(math.MinInt64)
	for i, t := range trips {
		if latest == nil || t.End > latest.End {
			if latest != nil {
				second = latest.End
			}
			latest = t
		} else {
			second = max(second, t.End)
		}
		c.latest[i], c.second[i] = latest, second
	}
	return c
}

func (c *coverage) otherTrip(from, to Micros, except *Event) bool {
	if to <= from {
		return false
	}
	i := sort.Search(len(c.trips), func(i int) bool { return c.trips[i].Start >= to }) - 1
	if i < 0 {
		return false
	}
	if c.latest[i] == except {
		return c.second[i] > from
	}
	return c.latest[i].End > from
}
