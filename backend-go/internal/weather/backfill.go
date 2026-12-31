package weather

import (
	"context"
	"math"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Between the samples of a stay or a trip are at least two hours.
const (
	spacing         = 2 * time.Hour
	mostOfAStay     = 4 // samples in 24 hours
	mostOfATrip     = 8
	backfillChunk   = 90 * 24 * time.Hour
	backfillTargets = "HISTORICAL_BACKFILL"
)

// sampleTimes returns the hours in which the weather of a stay or a trip is wanted, only those from one time to another.
func sampleTimes(start time.Time, duration time.Duration, trip bool, from, to time.Time) (hours []time.Time) {
	add := func(t time.Time) {
		t = t.Truncate(time.Hour)
		if !t.Before(from) && !t.After(to) && (len(hours) == 0 || !hours[len(hours)-1].Equal(t)) {
			hours = append(hours, t)
		}
	}
	if duration <= 0 {
		return nil
	}
	count := int(math.Ceil(math.Floor(duration.Hours()) / spacing.Hours()))
	if trip {
		count = min(count, mostOfATrip)
	} else {
		count = min(count, mostOfAStay*max(1, int(math.Ceil(math.Floor(duration.Hours())/24))))
	}
	if duration < spacing || count <= 1 {
		add(start.Add(duration / 2))
		return hours
	}
	step := duration.Seconds() / float64(count)
	index := func(t time.Time) int { return int(math.Floor(t.Sub(start).Seconds()/step - 0.5)) }
	for i := max(0, index(from)-1); i < min(count, index(to.Add(time.Hour))+2); i++ { // a stay may last for years
		add(start.Add(time.Duration(math.Floor((float64(i)+0.5)*step+0.5)) * time.Second))
	}
	return hours
}

// TimelineChanged notes that the weather of a period is wanted again, because there are other stays and trips now.
func (s *Service) TimelineChanged(ctx context.Context, userID uuid.UUID, from, to time.Time) error {
	queued, err := s.queueBackfill(ctx, &userID, from, to)
	if err == nil && queued > 0 {
		s.Wake("timeline changed")
	}
	return err
}

// queueBackfill returns for how many users the weather of a period is looked for. Without a user it is for all.
func (s *Service) queueBackfill(ctx context.Context, userID *uuid.UUID, from, to time.Time) (users int64, err error) {
	o, err := s.options(ctx)
	if err != nil || !o.backfill() || !to.After(from) {
		return 0, err
	}
	return store{s.db}.queue(ctx, userID, from, to)
}

// SettingChanged is called after an administrator has changed a setting of the weather.
func (s *Service) SettingChanged(ctx context.Context, key string) error {
	o, err := s.options(ctx)
	if err != nil {
		return err
	}
	switch key {
	case "weather.enabled", "weather.backfill.enabled", "weather.coordinate-precision":
		if o.backfill() {
			if err := (store{s.db}).queueAll(ctx); err != nil {
				return err
			}
		}
	}
	s.Wake("weather setting changed: " + key)
	return nil
}

// planned is a time of a stay or a trip at which the weather is wanted. A trip has a start and an end, and the place is the recorded one that is closest in time.
type planned struct {
	at, start, end time.Time
	place          position
	trip           bool
}

// backfillNext adds targets for the next part of one user's history. It returns false when nothing is waiting.
func (s *Service) backfillNext(ctx context.Context, o options) (more bool, err error) {
	const source = "historical_backfill"
	defer func(start time.Time) {
		if more || err != nil {
			result := metrics.Result(err)
			s.metrics.Since("geopulse_weather_reconciliation_chunk_duration_seconds", start, "component", "weather", "source", source, "result", result)
			s.metrics.Add("geopulse_weather_reconciliation_chunks_total", 1, "component", "weather", "trigger", source, "result", result)
		}
	}(s.metrics.Start())
	return more, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx}
		start := s.metrics.Start()
		r, err := db.claimRange(ctx)
		result := metrics.Result(err)
		if r == nil && err == nil {
			result = "empty"
		}
		s.stage(start, "claim_chunk", source, result)
		if err != nil || r == nil {
			return err
		}
		more = true
		if r.First == nil {
			return db.finishRange(ctx, r, nil)
		}
		// The timeline may be shorter than it was
		from, to := latest(r.Cursor, *r.First), earliest(r.End, *r.Last)
		if !to.After(from) {
			return db.finishRange(ctx, r, nil)
		}
		end := earliest(from.Add(backfillChunk), to)
		start = s.metrics.Start()
		events, err := db.eventsBetween(ctx, r.UserID, from, end)
		s.stage(start, "load_timeline", "HISTORICAL_BACKFILL", metrics.Result(err))
		if err != nil {
			return err
		}
		var wanted []planned
		for _, e := range events {
			duration := time.Duration(e.Seconds) * time.Second
			for _, hour := range sampleTimes(e.Start, duration, e.IsTrip, from, end) {
				wanted = append(wanted, planned{hour, e.Start, e.Start.Add(duration), e.placeAt(hour), e.IsTrip})
			}
		}
		start = s.metrics.Start()
		err = db.addTargets(ctx, r.UserID, o.primary(), o.buckets(), wanted)
		s.stage(start, "enqueue_targets", "HISTORICAL_BACKFILL", metrics.Result(err))
		if err != nil {
			return err
		}
		if !end.Before(to) {
			return db.finishRange(ctx, r, nil)
		}
		r.End = to
		return db.finishRange(ctx, r, &end)
	})
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// placeAt is on the straight line of a trip, for when no points are there any more.
func (e *event) placeAt(t time.Time) position {
	done := 0.0
	if e.IsTrip && e.Seconds > 0 {
		done = min(1, max(0, t.Sub(e.Start).Seconds()/float64(e.Seconds)))
	}
	return position{e.Lat + (e.EndLat-e.Lat)*done, e.Lon + (e.EndLon-e.Lon)*done}
}
