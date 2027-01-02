package digest

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/overlap"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// store reads what one user has recorded.
type store struct {
	db     pg.DB
	userID uuid.UUID
}

// reader is for whom a digest is written.
type reader struct {
	Zone       *time.Location
	Miles      bool
	DateFormat string
}

func (s store) reader(ctx context.Context) (*reader, error) {
	var r reader
	var timezone string
	err := s.db.QueryRow(ctx, `SELECT coalesce(timezone, ''), coalesce(ui_preferences->>'distanceUnit' = 'MILES', false), coalesce(ui_preferences->>'dateFormat', '')
		FROM users WHERE id = @user`, pg.Args{"user": s.userID}).Scan(&timezone, &r.Miles, &r.DateFormat)
	r.Zone = zone.OrUTC(timezone)
	return &r, err
}

// events are what the timeline page shows for the period: also what began before and goes on in it.
func (s store) events(ctx context.Context, from, next time.Time, local *time.Location) (*events, error) {
	args := pg.Args{"user": s.userID, "from": from, "next": next, "zone": zone.ForPostgres(local)}
	var e events
	err := s.db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM timeline_stays WHERE user_id = @user AND timestamp >= `+overlap.EarliestStay+` AND timestamp < @next AND (timestamp >= @from OR timestamp + stay_duration * interval '1 second' > @from)),
			(SELECT count(DISTINCT (timestamp AT TIME ZONE @zone::text)::date) FROM (
				SELECT timestamp FROM timeline_stays WHERE user_id = @user AND timestamp >= @from AND timestamp < @next
				UNION ALL SELECT timestamp FROM timeline_trips WHERE user_id = @user AND timestamp >= @from AND timestamp < @next) began)`, args).Scan(&e.Stays, &e.ActiveDays)
	if err != nil {
		return nil, err
	}
	e.trips, err = pg.List[trip](ctx, s.db, `
		SELECT timestamp AS start, distance_meters AS meters, timestamp >= @from AS in_period FROM timeline_trips
		WHERE user_id = @user AND timestamp >= `+overlap.EarliestTrip+` AND timestamp < @next AND (timestamp >= @from OR timestamp + trip_duration * interval '1 second' > @from) ORDER BY timestamp`, args)
	for i := range e.trips {
		e.trips[i].Start = e.trips[i].Start.In(local)
	}
	return &e, err
}

type visited struct{ Cities, Places int }

// visited counts places by the names they have now.
func (s store) visited(ctx context.Context, from, next time.Time) (*visited, error) {
	return pg.One[visited](ctx, s.db, `
		SELECT count(DISTINCT coalesce(f.city, g.city)) AS cities, count(DISTINCT coalesce(f.name, g.display_name)) AS places
		FROM timeline_stays s
		LEFT JOIN favorite_locations f ON f.id = s.favorite_id
		LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
		WHERE s.user_id = @user AND s.timestamp >= @from AND s.timestamp < @next`, pg.Args{"user": s.userID, "from": from, "next": next})
}

// Heat is a spot of a heatmap. Those of trips have no name.
//
//openapi:schema HeatmapDataPoint
type Heat struct {
	Latitude  float64 `json:"lat"`
	Longitude float64 `json:"lng"`
	Seconds   int64   `json:"durationSeconds"`
	Visits    int64   `json:"visits"`
	Name      *string `json:"name"`
}

func (s store) stayHeat(ctx context.Context, from, to time.Time) ([]Heat, error) {
	return pg.List[Heat](ctx, s.db, `
		SELECT avg(st_y(location)) AS latitude, avg(st_x(location)) AS longitude, sum(stay_duration)::bigint AS seconds, count(*) AS visits, location_name AS name
		FROM timeline_stays WHERE user_id = @user AND timestamp >= @from AND timestamp <= @to
		GROUP BY location_name ORDER BY seconds DESC, name`, pg.Args{"user": s.userID, "from": from, "to": to})
}

const (
	heatGrid = 75  // meters
	heatGap  = 300 // seconds a point counts at most
)

// tripHeat adds up the time between the points of trips on a grid. Each trip reads only its own points: joining both by time made the planner compare
// every point with every earlier trip when it expected fewer points. OFFSET 0 stops it from doing that again.
func (s store) tripHeat(ctx context.Context, from, to time.Time) ([]Heat, error) {
	return pg.List[Heat](ctx, s.db, `
		WITH points AS (
			SELECT g.coordinates, lead(g.timestamp) OVER (PARTITION BY t.id ORDER BY g.timestamp) - g.timestamp AS time
			FROM timeline_trips t
			JOIN LATERAL (
				SELECT coordinates, timestamp FROM gps_points
				WHERE user_id = t.user_id AND timestamp >= greatest(t.timestamp, @from) AND timestamp <= least(t.timestamp + t.trip_duration * interval '1 second', @to)
				  AND coordinates IS NOT NULL
				OFFSET 0
			) g ON true
			WHERE t.user_id = @user AND t.timestamp <= @to AND t.timestamp + t.trip_duration * interval '1 second' >= @from
		), cells AS (
			SELECT st_transform(st_centroid(cell), 4326) AS center, sum(seconds) AS seconds, count(*) AS visits
			FROM (SELECT st_snaptogrid(st_transform(coordinates, 3857), @grid::int) AS cell, least(extract(epoch FROM time), @gap::int) AS seconds FROM points WHERE time IS NOT NULL) moves
			GROUP BY cell
		)
		SELECT st_y(center) AS latitude, st_x(center) AS longitude, trunc(seconds)::bigint AS seconds, visits, NULL::text AS name FROM cells ORDER BY cells.seconds DESC`,
		pg.Args{"user": s.userID, "from": from, "to": to, "grid": heatGrid, "gap": heatGap})
}
