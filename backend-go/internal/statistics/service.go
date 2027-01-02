// Package statistics sums up the timeline of a period: distances, places, routes and charts.
package statistics

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// movementTypes have a chart each. Trips of an unknown type have none.
var movementTypes = []string{"WALK", "BICYCLE", "RUNNING", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT"}

// longPeriod is from when on charts have a bar for each week instead of each day.
const longPeriod = 10 * 24 * time.Hour

// Period includes both ends.
type Period struct {
	From, To time.Time
	Zone     *time.Location
	Weeks    bool // a bar for each week, also in a short period
}

// Statistics are what clients see.
//
//openapi:schema UserStatistics
type Statistics struct {
	Distance     float64          `json:"totalDistanceMeters"`
	TimeMoving   int64            `json:"timeMoving"` // seconds
	PerDay       float64          `json:"dailyAverageDistanceMeters"`
	UniquePlaces int64            `json:"uniqueLocationsCount"`
	AverageSpeed float64          `json:"averageSpeed"` // km/h
	MostActive   *ActiveDay       `json:"mostActiveDay"`
	Places       []Place          `json:"places"`
	Routes       RouteSummary     `json:"routes"`
	Charts       map[string]Chart `json:"distanceChartsByTripType"`
}

//openapi:schema MostActiveDayDto
type ActiveDay struct {
	Date             string  `json:"date"`
	Day              string  `json:"day"`
	DistanceTraveled float64 `json:"distanceTraveled"` // km
	TravelTime       float64 `json:"travelTime"`       // seconds
	LocationsVisited int64   `json:"locationsVisited"`
}

//openapi:schema TopPlace
type Place struct {
	Name        string    `json:"name"`
	Visits      int64     `json:"visits"`
	Duration    int64     `json:"duration"`
	Coordinates []float64 `json:"coordinates"` // latitude, longitude
}

//openapi:schema RoutesStatistics
type RouteSummary struct {
	Unique          int64       `json:"uniqueRoutesCount" openapi:"format=int32"`
	LongestDuration float64     `json:"longestTripDurationSeconds"`
	AverageDuration float64     `json:"avgTripDurationSeconds"`
	LongestDistance float64     `json:"longestTripDistanceMeters"`
	MostCommon      CommonRoute `json:"mostCommonRoute"`
}

//openapi:schema MostCommonRoute
type CommonRoute struct {
	Name  string `json:"name"`
	Count int64  `json:"count" openapi:"format=int32"`
}

//openapi:schema BarChartData
type Chart struct {
	Labels   []string  `json:"labels"`
	Data     []float64 `json:"data"`     // km
	SortKeys []string  `json:"sortKeys"` // one bar per day or week with a trip
}

type Service struct{ db *pg.Pool }

func NewService(db *pg.Pool) *Service { return &Service{db} }

// Of sums up what the timeline of a user has in the period.
func (s *Service) Of(ctx context.Context, userID uuid.UUID, p Period) (out *Statistics, err error) {
	err = pg.InView(ctx, s.db, func(tx pg.DB) error {
		out, err = Read(ctx, tx, userID, p)
		return err
	})
	return out, err
}

// Read is Of for those who read more in the same transaction.
func Read(ctx context.Context, tx pg.DB, userID uuid.UUID, p Period) (*Statistics, error) {
	db := newStore(tx, userID, p)
	sums, err := db.totals(ctx)
	if err != nil {
		return nil, err
	}
	routes, err := db.routes(ctx)
	if err != nil {
		return nil, err
	}
	out := &Statistics{
		Distance: sums.Distance, TimeMoving: sums.Duration, PerDay: sums.PerDay, UniquePlaces: sums.UniquePlaces,
		Routes: RouteSummary{routes.Unique, sums.Longest, sums.Average, sums.Farthest, CommonRoute{routes.Common, routes.Times}},
		Charts: map[string]Chart{},
	}
	if sums.Duration > 0 {
		out.AverageSpeed = sums.Distance / float64(sums.Duration) * 3.6
	}
	if out.MostActive, err = db.mostActiveDay(ctx); err != nil {
		return nil, err
	}
	if out.Places, err = db.topPlaces(ctx); err != nil {
		return nil, err
	}
	unit := "day"
	if p.Weeks || p.To.Sub(p.From) >= longPeriod {
		unit = "week"
	}
	bars, err := db.bars(ctx, unit)
	if err != nil {
		return nil, err
	}
	for _, name := range movementTypes {
		out.Charts[name] = Chart{}
	}
	for _, b := range bars {
		c := out.Charts[b.Type]
		out.Charts[b.Type] = Chart{append(c.Labels, b.Label), append(c.Data, b.Km), append(c.SortKeys, b.Day)}
	}
	return out, nil
}

// Months returns the charts of a year, which have a bar for every month, also for those without a trip.
func Months(ctx context.Context, tx pg.DB, userID uuid.UUID, year int, zone *time.Location) (map[string]Chart, error) {
	first := time.Date(year, 1, 1, 0, 0, 0, 0, zone)
	bars, err := newStore(tx, userID, Period{From: first, To: first.AddDate(1, 0, 0).Add(-time.Microsecond), Zone: zone}).bars(ctx, "month")
	if err != nil {
		return nil, err
	}
	charts := map[string]Chart{}
	for _, name := range movementTypes {
		c := Chart{Data: make([]float64, 12)}
		for month := range 12 {
			day := time.Date(year, time.Month(month+1), 1, 0, 0, 0, 0, time.UTC)
			c.Labels, c.SortKeys = append(c.Labels, day.Format("Jan")), append(c.SortKeys, day.Format(time.DateOnly))
		}
		charts[name] = c
	}
	for _, b := range bars {
		day, err := time.Parse(time.DateOnly, b.Day)
		if err != nil {
			return nil, err
		}
		charts[b.Type].Data[day.Month()-1] = b.Km
	}
	return charts, nil
}
