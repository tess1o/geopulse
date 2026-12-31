package generation

import (
	"context"
	"log/slog"
	"math"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Classify gives all trips the type that fits to the options of the user as they are in this transaction, without
// looking for trips again. Types the user has chosen stay. It waits for the end of a rebuild that is running.
func (s *Service) Classify(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	if err := lockTimeline(ctx, tx, userID); err != nil {
		return err
	}
	cfg, err := s.configs.In(tx).ForUser(ctx, userID)
	if err != nil {
		return err
	}
	o := newOptions(&cfg)
	var water string
	if o.BoatEnabled {
		if water, err = s.water.Version(ctx, tx); err != nil {
			return err
		}
	}
	trips, err := tripsToClassify(ctx, tx, userID)
	if err != nil {
		return err
	}
	var ids []int64
	var types []string
	for i := range trips {
		trip := &trips[i]
		if o.FlightEnabled && o.FlightAltitudeDetectionEnabled && trip.Altitudes == nil { // from before altitudes counted
			points, err := pointsBetween(ctx, tx, userID, "", trip.start(), trip.start()+Micros(trip.Seconds)*second)
			if err != nil {
				return err
			}
			altitude := o.altitudeStats(points)
			trip.Height, trip.VerticalSpeed, trip.Altitudes = altitude.Height, altitude.VerticalSpeed, altitude.Samples
			if err := saveAltitude(ctx, tx, trip.ID, altitude); err != nil {
				return err
			}
		}
		event := trip.event()
		if o.BoatEnabled && !trip.WaterKnown {
			points, err := pointsBetween(ctx, tx, userID, water, event.Start, event.End)
			if err != nil {
				return err
			}
			event.Water = o.waterStats(points)
			if err := saveWater(ctx, tx, trip.ID, event.Water); err != nil {
				return err
			}
		}
		if t := string(o.classify(event)); t != trip.Type {
			ids, types = append(ids, trip.ID), append(types, t)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	slog.Info("trips have another type", "user", userID, "trips", len(ids), "of", len(trips))
	return setTypes(ctx, tx, ids, types)
}

func (t *storedTrip) start() Micros { return Micros(t.Timestamp.UnixMicro()) }

func (t *storedTrip) event() *Event {
	e := &Event{Kind: Trip, Start: t.start(), End: t.start() + Micros(t.Seconds)*second, Distance: float64(t.Distance),
		Altitude: AltitudeStats{t.Height, t.VerticalSpeed, t.Altitudes}}
	if t.WaterKnown {
		e.Water = &WaterStats{t.WaterDistance.Float64, t.WaterRatio.Float64, t.WaterLongest.Float64, int(t.WaterSamples.Int32)}
	}
	if t.AvgSpeed.Valid && t.MaxSpeed.Valid {
		e.Speed = SpeedStats{Known: true, Avg: t.AvgSpeed.Float64, Max: t.MaxSpeed.Float64, Variance: math.Inf(1)}
		if t.Variance.Valid {
			e.Speed.Variance = t.Variance.Float64
		}
	}
	return e
}
