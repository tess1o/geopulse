package statistics

import (
	"context"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// store reads the timeline of one user during a period, which includes both ends. Days and weeks are those of the user's time zone.
type store struct {
	db   pg.DB
	args pg.Args
}

func newStore(db pg.DB, userID uuid.UUID, p Period) store {
	return store{db, pg.Args{"user": userID, "from": p.From, "to": p.To, "zone": zone.ForPostgres(p.Zone), "types": movementTypes}}
}

const inPeriod = ` user_id = @user AND timestamp >= @from AND timestamp <= @to `

type totals struct {
	Distance     float64
	Duration     int64
	PerDay       float64 // average distance of the days with a trip
	Average      float64 // duration of a trip
	Longest      float64
	Farthest     float64
	UniquePlaces int64
}

func (s store) totals(ctx context.Context) (*totals, error) {
	return pg.One[totals](ctx, s.db, `
		SELECT coalesce(sum(distance_meters), 0)::float8 AS distance, coalesce(sum(trip_duration), 0)::bigint AS duration,
			coalesce(sum(distance_meters) / nullif(count(DISTINCT (timestamp AT TIME ZONE @zone::text)::date), 0), 0)::float8 AS per_day,
			coalesce(avg(trip_duration), 0)::float8 AS average, coalesce(max(trip_duration), 0)::float8 AS longest,
			coalesce(max(distance_meters), 0)::float8 AS farthest,
			(SELECT count(DISTINCT location_name) FROM timeline_stays WHERE`+inPeriod+`) AS unique_places
		FROM timeline_trips WHERE`+inPeriod, s.args)
}

// mostActiveDay counts the places of the whole day, also when the period ends before.
func (s store) mostActiveDay(ctx context.Context) (*ActiveDay, error) {
	return pg.One[ActiveDay](ctx, s.db, `
		WITH busiest AS (
			SELECT (timestamp AT TIME ZONE @zone::text)::date AS day, sum(distance_meters) AS meters, sum(trip_duration) AS seconds
			FROM timeline_trips WHERE`+inPeriod+`GROUP BY 1 ORDER BY meters DESC, day LIMIT 1
		)
		SELECT to_char(day, 'MM/DD') AS date, trim(to_char(day, 'Day')) AS day, (meters / 1000.0)::float8 AS distance_traveled, seconds::float8 AS travel_time,
			(SELECT count(DISTINCT location_name) FROM timeline_stays WHERE user_id = @user
				AND timestamp >= day::timestamp AT TIME ZONE @zone::text AND timestamp < (day + 1)::timestamp AT TIME ZONE @zone::text) AS locations_visited
		FROM busiest`, s.args)
}

func (s store) topPlaces(ctx context.Context) ([]Place, error) {
	return pg.List[Place](ctx, s.db, `
		SELECT location_name AS name, count(*) AS visits, sum(stay_duration)::bigint AS duration, ARRAY[avg(st_y(location)), avg(st_x(location))] AS coordinates
		FROM timeline_stays WHERE`+inPeriod+`
		GROUP BY location_name ORDER BY visits DESC, duration DESC, name LIMIT 5`, s.args)
}

type routes struct {
	Unique int64
	Common string
	Times  int64
}

// routes are pairs of stays that follow each other.
func (s store) routes(ctx context.Context) (*routes, error) {
	return pg.One[routes](ctx, s.db, `
		WITH pairs AS (
			SELECT location_name || ' -> ' || lead(location_name) OVER (ORDER BY timestamp, id) AS name FROM timeline_stays WHERE`+inPeriod+`
		), counted AS (SELECT name, count(*) AS times FROM pairs WHERE name IS NOT NULL GROUP BY name)
		SELECT count(*) AS "unique", coalesce((array_agg(name ORDER BY times DESC, name))[1], '') AS common, coalesce(max(times), 0) AS times FROM counted`, s.args)
}

type bar struct {
	Type       string
	Label, Day string
	Km         float64
}

// bars are the distances of each day, week or month. Trips without a type count for every type.
func (s store) bars(ctx context.Context, unit string) ([]bar, error) {
	s.args["unit"] = unit
	return pg.List[bar](ctx, s.db, `
		WITH sums AS (
			SELECT date_trunc(@unit::text, timestamp AT TIME ZONE @zone::text)::date AS day, movement_type, sum(distance_meters) AS meters
			FROM timeline_trips WHERE`+inPeriod+`GROUP BY 1, 2
		)
		SELECT type, CASE @unit::text WHEN 'day' THEN upper(to_char(day, 'Dy')) WHEN 'week' THEN to_char(day, 'MM/DD') ELSE to_char(day, 'Mon') END AS label,
			day::text AS day, (sum(meters) / 1000.0)::float8 AS km
		FROM sums JOIN unnest(@types::text[]) AS type ON movement_type = type OR coalesce(movement_type, '') = ''
		GROUP BY type, sums.day ORDER BY sums.day`, s.args)
}
