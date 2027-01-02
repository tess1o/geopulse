package place

import (
	"math"
	"time"
)

// visitsForPatterns is how many visits it takes to speak of a habit.
const visitsForPatterns = 10

// Patterns are the habits of the user at a place.
//
//openapi:schema PlaceVisitPatternsDTO
type Patterns struct {
	MostCommonDayOfWeek               string   `json:"mostCommonDayOfWeek"`
	MostCommonDayVisitCount           int      `json:"mostCommonDayVisitCount" openapi:"format=int64"`
	MostCommonArrivalPeriod           string   `json:"mostCommonArrivalPeriod"`
	MostCommonArrivalPeriodVisitCount int      `json:"mostCommonArrivalPeriodVisitCount" openapi:"format=int64"`
	AverageDaysBetweenVisits          *float64 `json:"averageDaysBetweenVisits"`
	MinimumVisitsRequired             int      `json:"minimumVisitsRequired"`
}

// The first of several equally common ones wins.
var (
	weekdays = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}
	periods  = []string{"Morning", "Afternoon", "Evening", "Night"}
)

func period(hour int) string {
	switch {
	case hour >= 5 && hour < 12:
		return "Morning"
	case hour >= 12 && hour < 17:
		return "Afternoon"
	case hour >= 17 && hour < 22:
		return "Evening"
	}
	return "Night"
}

// patternsOf needs at least two arrivals, the oldest first.
func patternsOf(arrivals []time.Time, local *time.Location) *Patterns {
	days, hours := map[time.Weekday]int{}, map[string]int{}
	for _, arrival := range arrivals {
		t := arrival.In(local)
		days[t.Weekday()]++
		hours[period(t.Hour())]++
	}
	day, dayVisits := mostCommon(weekdays, days)
	part, partVisits := mostCommon(periods, hours)
	between := arrivals[len(arrivals)-1].Sub(arrivals[0]).Hours() / 24 / float64(len(arrivals)-1)
	return &Patterns{day.String(), dayVisits, part, partVisits, new(between), visitsForPatterns}
}

func mostCommon[T comparable](values []T, counts map[T]int) (value T, count int) {
	for _, v := range values {
		if counts[v] > count {
			value, count = v, counts[v]
		}
	}
	return value, count
}

// normalLongitude brings a longitude into the range from -180 to 180.
func normalLongitude(lon float64) float64 {
	return math.Mod(math.Mod(lon+180, 360)+360, 360) - 180
}
