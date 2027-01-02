package digest

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/statistics"
)

// Highlights are nil when there is nothing to tell.
//
//openapi:schema DigestHighlight
type Highlights struct {
	LongestTrip *LongestTrip `json:"longestTrip"`
	MostVisited *MostVisited `json:"mostVisited"`
	BusiestDay  *BusiestDay  `json:"busiestDay"`
	PeakHours   []string     `json:"peakHours"`
}

//
//openapi:schema TripHighlight
type LongestTrip struct {
	Distance    float64   `json:"distance"`
	Destination string    `json:"destination"` // always "Trip", as in the Java backend
	Date        time.Time `json:"date"`
}

//
//openapi:schema PlaceHighlight
type MostVisited struct {
	Name   string `json:"name"`
	Visits int64  `json:"visits" openapi:"format=int32"`
}

//
//openapi:schema BusiestDay
type BusiestDay struct {
	Date     time.Time `json:"date"`
	Trips    int       `json:"trips"`
	Distance float64   `json:"distance"`
}

// trip is one that has a part in the period, so the first one may have begun before.
type trip struct {
	Start    time.Time // in the time zone of the user
	Meters   int64
	InPeriod bool // it began in the period
}

// events are the timeline of a period.
type events struct {
	trips      []trip
	Stays      int
	ActiveDays int
}

func (e *events) longest() (meters int64) {
	for _, t := range e.trips {
		meters = max(meters, t.Meters)
	}
	return meters
}

func highlightsOf(s *statistics.Statistics, e *events) Highlights {
	h := Highlights{PeakHours: peakHours(e.trips)}
	if len(s.Places) > 0 {
		h.MostVisited = &MostVisited{s.Places[0].Name, s.Places[0].Visits}
	}
	var today *BusiestDay
	for _, t := range e.trips {
		if !t.InPeriod {
			continue
		}
		if meters := float64(t.Meters); h.LongestTrip == nil || meters > h.LongestTrip.Distance {
			h.LongestTrip = &LongestTrip{meters, "Trip", t.Start.UTC()}
		}
		year, month, day := t.Start.Date()
		if midnight := time.Date(year, month, day, 0, 0, 0, 0, t.Start.Location()).UTC(); today == nil || !today.Date.Equal(midnight) {
			today = &BusiestDay{Date: midnight}
		}
		today.Trips++
		today.Distance += float64(t.Meters)
		if h.BusiestDay == nil || today.Trips > h.BusiestDay.Trips {
			h.BusiestDay = today
		}
	}
	return h
}

// peakHours takes the five hours with the most trips, joins those that follow each other, and returns the two busiest of these ranges.
func peakHours(trips []trip) []string {
	var count [24]int
	for _, t := range trips {
		count[t.Start.Hour()]++
	}
	var hours []int
	for hour, n := range count {
		if n > 0 {
			hours = append(hours, hour)
		}
	}
	slices.SortStableFunc(hours, func(a, b int) int { return count[b] - count[a] })
	hours = hours[:min(len(hours), 5)]
	slices.Sort(hours)
	type span struct{ start, end, trips int }
	var spans []span
	for _, hour := range hours {
		if last := len(spans) - 1; last >= 0 && spans[last].end == hour {
			spans[last].end++
			spans[last].trips += count[hour]
		} else {
			spans = append(spans, span{hour, hour + 1, count[hour]})
		}
	}
	slices.SortStableFunc(spans, func(a, b span) int { return cmp.Compare(b.trips, a.trips) })
	names := []string{}
	for _, s := range spans[:min(len(spans), 2)] {
		names = append(names, hourRange(s.start, s.end))
	}
	return names
}

// hourRange writes "9-11 AM" or "11 AM-1 PM". Midnight at the end is 12 PM, as in the Java backend.
func hourRange(start, end int) string {
	half := func(hour int) string {
		if hour < 12 {
			return "AM"
		}
		return "PM"
	}
	clock := func(hour int) int { return (hour+11)%12 + 1 }
	if half(start) == half(end) {
		return fmt.Sprintf("%d-%d %s", clock(start), clock(end), half(end))
	}
	return fmt.Sprintf("%d %s-%d %s", clock(start), half(start), clock(end), half(end))
}
