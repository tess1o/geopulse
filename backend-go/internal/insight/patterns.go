package insight

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Patterns say when stays and trips begin. They are in the time zone of the user.
//
//openapi:schema TimePatterns
type Patterns struct {
	Month      *string         `json:"mostActiveYearMonth"` // 2026-01
	Comparison problem.Message `json:"monthlyComparison"`
	Day        *int            `json:"busiestDayOfWeek"` // 1 is Monday
	DayText    problem.Message `json:"dayInsight"`
	Hour       *int            `json:"mostActiveHour"`
	HourText   problem.Message `json:"timeInsight"`
}

func (s store) patterns(ctx context.Context) (Patterns, error) {
	b, err := s.busiestTimes(ctx)
	if err != nil {
		return Patterns{}, err
	}
	p := Patterns{Comparison: compare(b, b.Today), Day: b.Day, DayText: dayText(b.Day), Hour: b.Hour, HourText: hourText(b.Hour)}
	if b.Month != nil {
		p.Month = new(b.Month.Format("2006-01"))
	}
	return p, nil
}

func text(key, fallback string) problem.Message {
	return problem.Message{Key: "insights.patterns." + key, Parameters: map[string]any{}, Fallback: fallback}
}

// compare compares the pace of this month with the best one, from the middle of the month on.
func compare(b *busiest, now time.Time) problem.Message {
	switch {
	case now.Day() < 15:
		return text("monthlyComparison.earlyDays", "Early days - keep exploring!")
	case b.Now == 0:
		return text("monthlyComparison.noActivity", "No activity recorded this month yet")
	}
	best := float64(b.Count) / float64(b.Month.AddDate(0, 1, -1).Day())
	change := (float64(b.Now)/float64(now.Day()) - best) / best * 100
	if math.Abs(change) < 5 {
		return text("monthlyComparison.similar", "Similar pace to your best month")
	}
	percent := int(math.Floor(math.Abs(change) + 0.5))
	m := text("monthlyComparison.faster", fmt.Sprintf("%d%% faster pace than your best month!", percent))
	if change < 0 {
		m = text("monthlyComparison.slower", fmt.Sprintf("%d%% slower pace than your best month", percent))
	}
	m.Parameters["percent"] = percent
	return m
}

func dayText(day *int) problem.Message {
	switch {
	case day == nil:
		return text("dayInsight.noActivity", "Keep exploring to find your pattern!")
	case *day >= 6:
		return text("dayInsight.weekend", "Perfect for weekend adventures!")
	case *day == 5:
		return text("dayInsight.friday", "Ready for the weekend!")
	case *day == 1:
		return text("dayInsight.monday", "Starting the week strong!")
	}
	return text("dayInsight.midweek", "Making the most of midweek!")
}

func hourText(hour *int) problem.Message {
	switch {
	case hour == nil:
		return text("timeInsight.noActivity", "Keep exploring to find your pattern!")
	case *hour < 12:
		return text("timeInsight.earlyBird", "Early bird explorer")
	}
	return text("timeInsight.evening", "Evening adventurer")
}

// Distances are whole kilometers for each way to move.
//
//openapi:schema DistanceTraveled
type Distances struct {
	Car             int64 `json:"byCar" openapi:"format=int32"`
	Motorcycle      int64 `json:"byMotorcycle" openapi:"format=int32"`
	PublicTransport int64 `json:"byPublicTransport" openapi:"format=int32"`
	Walk            int64 `json:"byWalk" openapi:"format=int32"`
	Bicycle         int64 `json:"byBicycle" openapi:"format=int32"`
	Running         int64 `json:"byRunning" openapi:"format=int32"`
	Train           int64 `json:"byTrain" openapi:"format=int32"`
	Flight          int64 `json:"byFlight" openapi:"format=int32"`
	Boat            int64 `json:"byBoat" openapi:"format=int32"`
	Unknown         int64 `json:"byUnknown" openapi:"format=int32"` // also for trips without a type
	Total           int64 `json:"total" openapi:"format=int32"`
}
