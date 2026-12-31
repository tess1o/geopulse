package assistant

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func at(minutes int) time.Time {
	return time.Unix(0, 0).UTC().Add(time.Duration(minutes) * time.Minute)
}

func day() *timeline {
	t := &timeline{
		Stays: []stay{{Place: "Home", Start: at(0), Duration: 600}, {Place: "Work", Start: at(20), Duration: 1200}, {Place: "Home", Start: at(60), Duration: 60}, {Place: "Work", Start: at(70), Duration: 60}},
		Trips: []trip{{Start: at(-5), Duration: 60, Distance: 10}, {Start: at(10), Duration: 600, Distance: 1000}, {Start: at(41), Duration: 1000, Distance: 3000}, {Start: at(80), Duration: 60, Distance: 5}},
	}
	connect(t.Trips, t.Stays)
	return t
}

func TestTripsLeadFromStayToStay(t *testing.T) {
	var ways []string
	for _, trip := range day().Trips {
		ways = append(ways, orElse(trip.Origin, "?")+" > "+orElse(trip.Destination, "?"))
	}
	if got := strings.Join(ways, ", "); got != "? > Home, Home > Work, Work > Home, Work > ?" {
		t.Error(got)
	}
}

func TestGroupTripsByWhereTheyBegin(t *testing.T) {
	groups := groupTrips(day().Trips, func(t *trip) string { return orElse(t.Origin, "Unknown Origin") })
	want := []string{
		"Work 2: 3005 m 5-3000 (1502.5), 1060 s 60-1000 (530)",
		"Home 1: 1000 m 1000-1000 (1000), 600 s 600-600 (600)",
		"Unknown Origin 1: 10 m 10-10 (10), 60 s 60-60 (60)",
	}
	var got []string
	for _, g := range groups {
		got = append(got, fmt.Sprintf("%s %d: %d m %d-%d (%v), %d s %d-%d (%v)", g.Key, g.Count, g.Distance, g.MinDistance, g.MaxDistance, g.AverageDistance, g.Duration, g.MinDuration, g.MaxDuration, g.AverageDuration))
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestRoutes(t *testing.T) {
	if got := day().routes(); got != (routes{Unique: 2, LongestDuration: 1000, AverageDuration: 430, LongestDistance: 3000, MostCommon: route{"Home -> Work", 2}}) {
		t.Errorf("got %+v", got)
	}
	if got := (&timeline{}).routes(); got != (routes{}) {
		t.Errorf("got %+v", got)
	}
}

func TestSpreadKeepsTheFirstAndTheLast(t *testing.T) {
	items := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	for most, want := range map[int][]int{1: {0}, 2: {0, 9}, 4: {0, 3, 6, 9}, 10: items, 99: items} {
		if got := spread(items, most); !slices.Equal(got, want) {
			t.Errorf("%d: got %v", most, got)
		}
	}
	if got := spread([]int(nil), 5); got == nil {
		t.Error("an empty list must not become null")
	}
}

func TestCutCountsCharacters(t *testing.T) {
	for _, c := range []struct {
		text, want string
		left       int
	}{{"abc", "abc", 0}, {"éééé", "ééé", 1}, {"🚲🚲🚲", "🚲🚲🚲", 0}, {"abcdef", "abc", 3}} {
		if got, left := cut(c.text, 3); got != c.want || left != c.left {
			t.Errorf("%s: got %s and %d", c.text, got, left)
		}
	}
}

func TestEveryToolIsDescribed(t *testing.T) {
	for name := range tools {
		for list, text := range map[string][]byte{"chat": chatTools, "MCP": mcpTools} {
			if !strings.Contains(string(text), `"name": "`+name+`"`) {
				t.Errorf("%s is missing for %s", name, list)
			}
		}
	}
	if n := strings.Count(string(mcpTools), `"inputSchema"`); n != len(tools) {
		t.Errorf("%d tools are described, there are %d", n, len(tools))
	}
}
