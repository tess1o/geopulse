package digest

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/journey"
	"github.com/tess1o/geopulse/backend-go/internal/statistics"
)

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return t
}

func TestCandidates(t *testing.T) {
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	inMonths := func(zone *time.Location) func(time.Time) int {
		return func(t time.Time) int { return int(t.In(zone).Month()) }
	}
	one := func(id int64, start string, meters int64) single { return single{id, at(start), meters} }
	plan := func(id int64, name, start, end string) named { return named{id, name, at(start), at(end)} }
	away := func(name, start, end string, nights int, farthest float64) journey.Journey {
		return journey.Journey{Start: at(start), End: at(end), Nights: nights, Farthest: farthest, Destination: journey.Destination{Name: name}}
	}
	var eight []single
	for id := range int64(8) {
		eight = append(eight, one(id+1, fmt.Sprintf("2026-03-0%dT10:00:00Z", id+1), (id+1)*100))
	}
	for _, c := range []struct {
		name     string
		trips    []single
		planned  []named
		journeys []journey.Journey
		part     func(time.Time) int
		want     string
	}{
		{"the longest of a local month, the earlier of two", []single{one(1, "2026-01-10T12:00:00Z", 100), one(3, "2026-01-20T12:00:00Z", 500), one(4, "2026-01-31T22:30:00Z", 300), one(2, "2026-01-11T12:00:00Z", 500)}, nil, nil, inMonths(kyiv), "1: 2 3 1, 2: 4"},
		{"at the same time the first ID", []single{one(8, "2026-06-10T12:00:00Z", 500), one(7, "2026-06-10T12:00:00Z", 500)}, nil, nil, inMonths(time.UTC), "6: 7 8"},
		{"legs of a planned trip", []single{one(1, "2026-03-28T08:00:00Z", 3_000_000), one(2, "2026-03-05T08:00:00Z", 900), one(3, "2026-04-03T18:00:00Z", 3_000_000), one(4, "2026-04-10T08:00:00Z", 12_000)},
			[]named{plan(40, "Lisbon", "2026-03-28T00:00:00Z", "2026-04-04T00:00:00Z")}, nil, inMonths(time.UTC), "3: Lisbon 2, 4: 4"},
		{"a planned trip without data", []single{one(1, "2026-05-10T09:00:00Z", 200_000), one(2, "2026-05-20T09:00:00Z", 450_000)},
			[]named{plan(3, "Odesa", "2026-05-20T00:00:00Z", "2026-05-22T00:00:00Z"), plan(1, "Never", "2026-05-01T00:00:00Z", "2026-05-03T00:00:00Z"), plan(2, "Carpathians", "2026-05-10T00:00:00Z", "2026-05-12T00:00:00Z")}, nil, inMonths(time.UTC), "5: Carpathians Odesa"},
		{"weeks", []single{one(1, "2026-03-02T10:00:00Z", 100), one(2, "2026-03-07T10:00:00Z", 300), one(3, "2026-03-08T10:00:00Z", 50), one(4, "2026-03-31T10:00:00Z", 10)}, nil, nil,
			func(t time.Time) int { return (t.Day() - 1) / 7 }, "0: 2 1, 1: 3, 4: 4"},
		{"journeys by nights", []single{one(1, "2026-08-20T08:00:00Z", 60_000), one(2, "2026-09-02T09:00:00Z", 540_000), one(3, "2026-09-10T08:00:00Z", 2_000)}, nil,
			[]journey.Journey{away("short", "2026-08-10T08:00:00Z", "2026-08-11T10:00:00Z", 1, 900_000), away("long", "2026-08-30T08:00:00Z", "2026-09-02T10:00:00Z", 3, 470_000)}, inMonths(time.UTC), "8: long short 1, 9: 3"},
		{"a planned trip hides a journey", []single{one(1, "2026-08-01T08:00:00Z", 540_000)}, []named{plan(5, "Lviv", "2026-08-01T00:00:00Z", "2026-08-05T00:00:00Z")},
			[]journey.Journey{away("away", "2026-08-01T08:00:00Z", "2026-08-04T09:00:00Z", 3, 470_000)}, inMonths(time.UTC), "8: Lviv"},
		{"a journey of last year", nil, nil, []journey.Journey{away("away", "2025-12-30T08:00:00Z", "2026-01-04T09:00:00Z", 3, 470_000)}, inMonths(time.UTC), ""},
		{"all, the longest first", eight, nil, nil, inMonths(time.UTC), "3: 8 7 6 5 4 3 2 1"},
	} {
		var lines []string
		parts := candidates(c.trips, c.planned, c.journeys, at("2026-01-01T00:00:00Z"), at("2027-01-01T00:00:00Z"), c.part)
		for i := range 13 {
			if len(parts[i]) == 0 {
				continue
			}
			line := fmt.Sprint(i, ":")
			for _, p := range parts[i] {
				switch {
				case p.named != nil:
					line += " " + p.named.Name
				case p.journey != nil:
					line += " " + p.journey.Destination.Name
				default:
					line += fmt.Sprint(" ", p.single.ID)
				}
			}
			lines = append(lines, line)
		}
		if got := strings.Join(lines, ", "); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestShare(t *testing.T) {
	legsOf := func(counts ...int) (legs []leg) {
		for i, n := range counts {
			l := leg{ID: int64(i)}
			for j := range n {
				l.path = append(l.path, PathPoint{Latitude: float64(i), Longitude: float64(j)})
			}
			legs = append(legs, l)
		}
		return legs
	}
	small := []int{10_000, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2}
	many := make([]int, 600)
	for i := range many {
		many[i] = 2
	}
	for _, c := range []struct {
		counts []int
		total  int
	}{{[]int{1500, 500}, 1000}, {small, 1000}, {[]int{400, 600}, 1000}, {[]int{3, 5}, 8}, {[]int{777, 333, 111}, 1000}, {many, 1200}, {nil, 0}} {
		legs := legsOf(c.counts...)
		share(legs, 1000)
		total := 0
		for i, l := range legs {
			total += len(l.path)
			if first, last := l.path[0].Longitude, l.path[len(l.path)-1].Longitude; first != 0 || last != float64(c.counts[i]-1) {
				t.Errorf("leg %d goes from %v to %v", i, first, last)
			}
		}
		if total != c.total {
			t.Errorf("%d legs: got %d points, want %d", len(c.counts), total, c.total)
		}
	}
	legs := legsOf(1500, 500)
	share(legs, 1000)
	if n := len(legs[0].path); n < 740 || n > 760 {
		t.Errorf("legs share by their size, got %d of 1000", n)
	}
}

func TestPeakHours(t *testing.T) {
	for _, c := range []struct {
		hours []int
		want  string
	}{
		{nil, "[]"}, {[]int{0}, "[12-1 AM]"}, {[]int{11}, "[11 AM-12 PM]"}, {[]int{12}, "[12-1 PM]"}, {[]int{23}, "[11-12 PM]"},
		{[]int{8, 8, 9, 17, 17, 17, 18, 20}, "[5-7 PM 8-10 AM]"},
		{[]int{1, 3, 5, 7, 9, 9, 11, 11}, "[9-10 AM 11 AM-12 PM]"}, // the five hours with the most trips
	} {
		var trips []trip
		for _, hour := range c.hours {
			trips = append(trips, trip{Start: time.Date(2026, 1, 1, hour, 30, 0, 0, time.UTC)})
		}
		if got := fmt.Sprint(peakHours(trips)); got != c.want {
			t.Errorf("%v: got %s, want %s", c.hours, got, c.want)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		now, before float64
		want        string
	}{{0, 0, "0 same"}, {5, 0, "100 increase"}, {0, 5, "-100 decrease"}, {1004, 1000, "0.4 same"}, {1006, 1000, "0.6 increase"}, {2, 3, "-33.3 decrease"}} {
		got := compare(c.now, c.before)
		if text := fmt.Sprint(got.PercentChange, " ", got.Direction); text != c.want || got.Distance != c.before {
			t.Errorf("%v after %v: got %s, want %s", c.now, c.before, text, c.want)
		}
	}
}

func TestMilestones(t *testing.T) {
	draw := func(milestones []Milestone) string {
		var lines []string
		for _, m := range milestones {
			lines = append(lines, fmt.Sprint(m.Tier, " ", m.Category, ": ", m.Title.Fallback, ", ", m.Description.Fallback))
		}
		return strings.Join(lines, "; ")
	}
	m := Metrics{Distance: 1_000_500, Trips: 100, ActiveDays: 7}
	if got, want := draw(milestonesOf(m, 4, 200_000, true)), "diamond trips: Road Regular, Completed 100 trips; gold distance: Road Warrior, Traveled 1001 km this month; gold epicJourney: Road Trip, Longest trip: 200 km; bronze activeDays: Active Week, Active 7 days"; got != want {
		t.Errorf("month:\n got %s\nwant %s", got, want)
	}
	m.ActiveDays = 330
	if got, want := draw(milestonesOf(m, 25, 99_999, false)), "diamond activeDays: Year Round, Active 330 days (90%); bronze distance: Casual Traveler, Traveled 1001 km this year; bronze places: Local Explorer, Visited 25 unique places; bronze trips: Regular Traveler, Completed 100 trips"; got != want {
		t.Errorf("year:\n got %s\nwant %s", got, want)
	}
	if got := milestonesOf(Metrics{}, 0, 0, true); len(got) != 0 {
		t.Errorf("nothing recorded: %v", got)
	}
}

// The day with the most trips is found although it is not the one with the longest.
func TestHighlights(t *testing.T) {
	e := &events{trips: []trip{{at("2026-01-31T23:00:00Z"), 99_000, false}, {at("2026-02-01T10:00:00Z"), 5_000, true}, {at("2026-02-02T10:00:00Z"), 10, true}, {at("2026-02-02T12:00:00Z"), 20, true}}}
	h := highlightsOf(&statistics.Statistics{}, e)
	if h.LongestTrip.Distance != 5000 || h.BusiestDay.Trips != 2 || h.BusiestDay.Distance != 30 || !h.BusiestDay.Date.Equal(at("2026-02-02T00:00:00Z")) || h.MostVisited != nil {
		t.Errorf("got %+v %+v", h.LongestTrip, h.BusiestDay)
	}
}
