// Package digest looks back at a month or a year: figures, highlights, milestones, heatmaps, a replay of the journeys, and all of it as a PDF.
package digest

import (
	"context"
	"math"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/statistics"
)

// Digest is what clients see of a month or a year.
//
//openapi:schema TimeDigest
type Digest struct {
	Period     Period             `json:"period"`
	Metrics    Metrics            `json:"metrics"`
	Comparison Comparison         `json:"comparison"`
	Highlights Highlights         `json:"highlights"`
	TopPlaces  []statistics.Place `json:"topPlaces"`
	Activity   Activity           `json:"activityChart"`
	Milestones []Milestone        `json:"milestones"`
}

// Period is a year, or a month of it, in the time zone of the user.
//
//openapi:schema PeriodInfo
type Period struct {
	Year  int  `json:"year"`
	Month *int `json:"month"`
}

//
//openapi:schema ActivityChartData
type Activity struct {
	Charts map[string]statistics.Chart `json:"chartsByTripType"`
}

// Metrics are in meters and seconds.
//
//openapi:schema DigestMetrics
type Metrics struct {
	Distance        float64 `json:"totalDistance"`
	ActiveDays      int     `json:"activeDays"`
	Cities          int     `json:"citiesVisited"`
	Trips           int     `json:"tripCount"`
	Stays           int     `json:"stayCount"`
	Car             float64 `json:"carDistance"`
	Motorcycle      float64 `json:"motorcycleDistance"`
	PublicTransport float64 `json:"publicTransportDistance"`
	Walk            float64 `json:"walkDistance"`
	Bicycle         float64 `json:"bicycleDistance"`
	Running         float64 `json:"runningDistance"`
	Train           float64 `json:"trainDistance"`
	Flight          float64 `json:"flightDistance"`
	Boat            float64 `json:"boatDistance"`
	Unknown         float64 `json:"unknownDistance"` // always 0: there is no chart of it
	TimeMoving      int64   `json:"timeMoving"`
	DailyAverage    float64 `json:"dailyAverageDistance"`
}

// Comparison is with the period before.
//
//openapi:schema PeriodComparison
type Comparison struct {
	Distance         float64 `json:"totalDistance"` // of the period before
	PercentChange    float64 `json:"percentChange"`
	Direction        string  `json:"direction"`        // increase, decrease or same
	ActiveDays       int     `json:"activeDays"`       // always 0, as in the Java backend
	ActiveDaysChange int     `json:"activeDaysChange"` // the same
}

// Legs has the lines of trips.
type Legs interface {
	Legs(ctx context.Context, userID uuid.UUID, intervals []gps.Interval, most int) ([][]gps.PathPoint, error)
}

type Service struct {
	db     *pg.Pool
	legs   Legs
	photos *immich.Service
}

func NewService(db *pg.Pool, legs Legs, photos *immich.Service) *Service {
	return &Service{db, legs, photos}
}

// days returns the first day of the period and of the next one.
func (p Period) days(zone *time.Location) (first, next time.Time) {
	if p.Month == nil {
		first = time.Date(p.Year, 1, 1, 0, 0, 0, 0, zone)
		return first, first.AddDate(1, 0, 0)
	}
	first = time.Date(p.Year, time.Month(*p.Month), 1, 0, 0, 0, 0, zone)
	return first, first.AddDate(0, 1, 0)
}

func (p Period) before() Period {
	switch {
	case p.Month == nil:
		return Period{Year: p.Year - 1}
	case *p.Month == 1:
		return Period{p.Year - 1, new(12)}
	default:
		return Period{p.Year, new(*p.Month - 1)}
	}
}

// statistics are those of the period with a bar for each week.
func (p Period) statistics(ctx context.Context, tx pg.DB, userID uuid.UUID, zone *time.Location) (*statistics.Statistics, error) {
	from, next := p.days(zone)
	return statistics.Read(ctx, tx, userID, statistics.Period{From: from, To: next.Add(-time.Microsecond), Zone: zone, Weeks: true})
}

func (s *Service) Of(ctx context.Context, userID uuid.UUID, p Period) (*Digest, error) {
	d, _, err := s.read(ctx, userID, p)
	return d, err
}

func (s *Service) read(ctx context.Context, userID uuid.UUID, p Period) (d *Digest, who *reader, err error) {
	err = pg.InView(ctx, s.db, func(tx pg.DB) error {
		db := store{tx, userID}
		if who, err = db.reader(ctx); err != nil {
			return err
		}
		now, err := p.statistics(ctx, tx, userID, who.Zone)
		if err != nil {
			return err
		}
		before, err := p.before().statistics(ctx, tx, userID, who.Zone)
		if err != nil {
			return err
		}
		from, next := p.days(who.Zone)
		events, err := db.events(ctx, from, next, who.Zone)
		if err != nil {
			return err
		}
		visited, err := db.visited(ctx, from, next)
		if err != nil {
			return err
		}
		charts := now.Charts
		if p.Month == nil {
			if charts, err = statistics.Months(ctx, tx, userID, p.Year, who.Zone); err != nil {
				return err
			}
		}
		metrics := metricsOf(now, events, visited)
		d = &Digest{Period: p, Metrics: metrics, Comparison: compare(now.Distance, before.Distance), Highlights: highlightsOf(now, events),
			TopPlaces: now.Places, Activity: Activity{charts}, Milestones: milestonesOf(metrics, visited.Places, events.longest(), p.Month != nil)}
		return nil
	})
	return d, who, err
}

func metricsOf(s *statistics.Statistics, e *events, v *visited) Metrics {
	meters := func(movement string) (sum float64) {
		for _, km := range s.Charts[movement].Data {
			sum += km
		}
		return sum * 1000
	}
	return Metrics{Distance: s.Distance, ActiveDays: e.ActiveDays, Cities: v.Cities, Trips: len(e.trips), Stays: e.Stays, TimeMoving: s.TimeMoving, DailyAverage: s.PerDay,
		Car: meters("CAR"), Motorcycle: meters("MOTORCYCLE"), PublicTransport: meters("PUBLIC_TRANSPORT"), Walk: meters("WALK"), Bicycle: meters("BICYCLE"),
		Running: meters("RUNNING"), Train: meters("TRAIN"), Flight: meters("FLIGHT"), Boat: meters("BOAT")}
}

func compare(now, before float64) Comparison {
	c := Comparison{Distance: before, Direction: "same"}
	switch {
	case before > 0:
		change := (now - before) / before * 100
		if change > 0.5 {
			c.Direction = "increase"
		} else if change < -0.5 {
			c.Direction = "decrease"
		}
		c.PercentChange = math.Floor(change*10+0.5) / 10
	case now > 0:
		c.Direction, c.PercentChange = "increase", 100
	}
	return c
}
