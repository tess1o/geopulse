package insight

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// weather returns nil without samples.
func (s store) weather(ctx context.Context) (*Weather, error) {
	var w Weather
	var start, end *time.Time
	err := s.db.QueryRow(ctx, `SELECT count(*), avg(temperature), count(*) FILTER (WHERE precipitation > 0), min(observed_at), max(observed_at) FROM weather_samples WHERE user_id = @user`,
		s.args()).Scan(&w.Samples, &w.Average, &w.Rainy, &start, &end)
	if err != nil || w.Samples == 0 {
		return nil, err
	}
	w.Start, w.End = start.UTC(), end.UTC()
	for _, extreme := range []struct {
		sample        **Sample
		column, order string
	}{{&w.Coldest, "temperature", "ASC"}, {&w.Hottest, "temperature", "DESC"}, {&w.Windiest, "wind_speed", "DESC"}} {
		if *extreme.sample, err = s.sample(ctx, extreme.column, extreme.order); err != nil {
			return nil, err
		}
	}
	w.WettestDay, err = pg.One[RainyDay](ctx, s.db, `SELECT (observed_at AT TIME ZONE @zone::text)::date::text AS date, sum(coalesce(precipitation, 0)) AS precipitation
		FROM weather_samples WHERE user_id = @user GROUP BY 1 ORDER BY precipitation DESC, date DESC LIMIT 1`, s.args())
	if err != nil {
		return nil, err
	}
	return &w, s.conditions(ctx, &w)
}

// sample returns the one with the lowest (ASC) or highest (DESC) value of a column, or nil when no sample has a value.
func (s store) sample(ctx context.Context, column, order string) (*Sample, error) {
	found, err := pg.One[Sample](ctx, s.db, `SELECT observed_at, requested_latitude AS latitude, requested_longitude AS longitude, weather_code, temperature, precipitation, snowfall, wind_speed
		FROM weather_samples WHERE user_id = @user AND `+column+` IS NOT NULL ORDER BY `+column+` `+order+`, observed_at LIMIT 1`, s.args())
	if found != nil {
		found.ObservedAt, found.Condition = found.ObservedAt.UTC(), condition(found.WeatherCode).Label
	}
	return found, err
}

// conditions finds the most frequent one, and counts the samples with snow.
func (s store) conditions(ctx context.Context, w *Weather) error {
	codes, err := pg.List[struct {
		Code           *int
		Samples, Snowy int64
	}](ctx, s.db, `SELECT weather_code AS code, count(*) AS samples, count(*) FILTER (WHERE snowfall > 0) AS snowy FROM weather_samples WHERE user_id = @user GROUP BY 1 ORDER BY 1`, s.args())
	byLabel := map[string]*Condition{}
	for _, c := range codes {
		kind := condition(c.Code)
		if kind.Severity == "snow" {
			w.Snowy += c.Samples
		} else {
			w.Snowy += c.Snowy
		}
		if c.Code == nil {
			continue
		}
		known := byLabel[kind.Label]
		if known == nil {
			kind.WeatherCode = *c.Code
			known = &kind
			byLabel[kind.Label] = known
		}
		known.Samples += c.Samples
	}
	for _, c := range byLabel {
		if d := w.Dominant; d == nil || c.Samples > d.Samples || c.Samples == d.Samples && c.Label > d.Label {
			w.Dominant = c
		}
	}
	return err
}
