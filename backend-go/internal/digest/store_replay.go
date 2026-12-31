package digest

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/journey"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// stays returns those that begin in the period, and the one before if it goes on in it.
func (s store) stays(ctx context.Context, from, next time.Time) ([]journey.Stay, error) {
	return pg.List[journey.Stay](ctx, s.db, `
		SELECT s.timestamp AS start, s.timestamp + s.stay_duration * interval '1 second' AS "end", st_y(s.location) AS latitude, st_x(s.location) AS longitude,
			s.location_name AS name, f.id AS favorite_id, g.id AS geocoding_id, coalesce(f.city, g.city) AS city
		FROM timeline_stays s
		LEFT JOIN favorite_locations f ON f.id = s.favorite_id
		LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
		WHERE s.user_id = @user AND s.timestamp < @next
		  AND s.timestamp >= coalesce((SELECT max(timestamp) FROM timeline_stays WHERE user_id = @user AND timestamp < @from), @from)
		  AND (s.timestamp >= @from OR s.timestamp + s.stay_duration * interval '1 second' > @from)
		  AND st_y(s.location) BETWEEN -90 AND 90 AND st_x(s.location) BETWEEN -180 AND 180
		ORDER BY s.timestamp`, pg.Args{"user": s.userID, "from": from, "next": next})
}

func (s store) trips(ctx context.Context, from, next time.Time) ([]single, error) {
	return pg.List[single](ctx, s.db, `SELECT id, timestamp AS start, distance_meters AS meters FROM timeline_trips WHERE user_id = @user AND timestamp >= @from AND timestamp < @next`,
		pg.Args{"user": s.userID, "from": from, "next": next})
}

// named goes by the dates. The stored status says UPCOMING until somebody edits the trip.
func (s store) named(ctx context.Context, from, next time.Time) ([]named, error) {
	return pg.List[named](ctx, s.db, `SELECT id, name, start_time AS start, end_time AS "end" FROM trips
		WHERE user_id = @user AND start_time >= @from AND start_time < @next AND end_time > start_time AND start_time <= now() AND status <> 'CANCELLED'`,
		pg.Args{"user": s.userID, "from": from, "next": next})
}

const selectLegs = `
	SELECT id, timestamp AS start, trip_duration AS seconds, distance_meters AS meters, movement_type, st_y(start_point) AS start_latitude, st_x(start_point) AS start_longitude,
		st_y(end_point) AS end_latitude, st_x(end_point) AS end_longitude, manual_route AS drawn
	FROM timeline_trips
	WHERE user_id = @user AND trip_duration >= 0 AND st_y(start_point) BETWEEN -90 AND 90 AND st_x(start_point) BETWEEN -180 AND 180
	  AND st_y(end_point) BETWEEN -90 AND 90 AND st_x(end_point) BETWEEN -180 AND 180 `

// leg returns at most one.
func (s store) leg(ctx context.Context, id int64) ([]leg, error) {
	return pg.List[leg](ctx, s.db, selectLegs+`AND id = @id`, pg.Args{"user": s.userID, "id": id})
}

func (s store) legsBetween(ctx context.Context, from, next time.Time) ([]leg, error) {
	return pg.List[leg](ctx, s.db, selectLegs+`AND timestamp >= @from AND timestamp < @next ORDER BY timestamp`, pg.Args{"user": s.userID, "from": from, "next": next})
}
