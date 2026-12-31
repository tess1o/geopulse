package assistant

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"time"
	"uuid"
)

// timeline is what somebody did in a period, without the paths of the trips.
type timeline struct {
	UserID     uuid.UUID `json:"userId"`
	Stays      []stay    `json:"stays"`
	Trips      []trip    `json:"trips"`
	Updated    time.Time `json:"lastUpdated"`
	StaysCount int       `json:"staysCount"`
	TripsCount int       `json:"tripsCount"`
}

func (s store) timeline(ctx context.Context, userID uuid.UUID, p period) (*timeline, error) {
	stays, err := s.stays(ctx, userID, p)
	if err != nil {
		return nil, err
	}
	trips, err := s.trips(ctx, userID, p)
	if err != nil {
		return nil, err
	}
	connect(trips, stays)
	return &timeline{userID, stays, trips, time.Now().UTC(), len(stays), len(trips)}, nil
}

// connect names the stays before and after each trip. Both lists are in the order of time.
func connect(trips []trip, stays []stay) {
	for i := range trips {
		t := &trips[i]
		if before := sort.Search(len(stays), func(i int) bool { return stays[i].end().After(t.Start) }); before > 0 {
			t.Origin = &stays[before-1].Place
		}
		if after := sort.Search(len(stays), func(i int) bool { return !stays[i].Start.Before(t.end()) }); after < len(stays) {
			t.Destination = &stays[after].Place
		}
	}
}

// groupTrips is for groups the database does not know: where trips begin or end.
func groupTrips(trips []trip, key func(*trip) string) []tripStats {
	groups := map[string]*tripStats{}
	for i := range trips {
		t := &trips[i]
		g := groups[key(t)]
		if g == nil {
			g = &tripStats{Key: key(t), MinDistance: t.Distance, MinDuration: t.Duration}
			groups[g.Key] = g
		}
		g.Count++
		g.Distance, g.MinDistance, g.MaxDistance = g.Distance+t.Distance, min(g.MinDistance, t.Distance), max(g.MaxDistance, t.Distance)
		g.Duration, g.MinDuration, g.MaxDuration = g.Duration+t.Duration, min(g.MinDuration, t.Duration), max(g.MaxDuration, t.Duration)
	}
	all := make([]tripStats, 0, len(groups))
	for _, g := range groups {
		g.AverageDistance, g.AverageDuration = float64(g.Distance)/float64(g.Count), float64(g.Duration)/float64(g.Count)
		all = append(all, *g)
	}
	slices.SortFunc(all, func(a, b tripStats) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(b.Distance, a.Distance), cmp.Compare(a.Key, b.Key))
	})
	return all
}

type routes struct {
	Unique          int     `json:"uniqueRoutesCount"`
	LongestDuration float64 `json:"longestTripDurationSeconds"`
	AverageDuration float64 `json:"avgTripDurationSeconds"`
	LongestDistance float64 `json:"longestTripDistanceMeters"`
	MostCommon      route   `json:"mostCommonRoute"`
}

type route struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// routes counts the ways from one stay to the next one.
func (t *timeline) routes() routes {
	var r routes
	counts := map[string]int{}
	for i := 1; i < len(t.Stays); i++ {
		name := t.Stays[i-1].Place + " -> " + t.Stays[i].Place
		counts[name]++
		if n := counts[name]; n > r.MostCommon.Count || n == r.MostCommon.Count && name < r.MostCommon.Name {
			r.MostCommon = route{name, n}
		}
	}
	r.Unique = len(counts)
	for _, trip := range t.Trips {
		r.LongestDuration, r.LongestDistance = max(r.LongestDuration, float64(trip.Duration)), max(r.LongestDistance, float64(trip.Distance))
		r.AverageDuration += float64(trip.Duration) / float64(len(t.Trips))
	}
	return r
}
