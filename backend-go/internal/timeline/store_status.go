package timeline

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

func (s *Store) profileTimezone(ctx context.Context, userID uuid.UUID) (name string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = $1`, userID).Scan(&name)
	return name, err
}

func (s *Store) lastPoint(ctx context.Context, userID uuid.UUID) (*lastPoint, error) {
	return pg.One[lastPoint](ctx, s.db, `
		SELECT timestamp, created_at AS received_at, st_y(coordinates) AS latitude, st_x(coordinates) AS longitude, accuracy, battery, source_type
		FROM gps_points WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1`, pg.Args{"user": userID})
}

func (s *Store) currentStay(ctx context.Context, userID uuid.UUID, now time.Time) (*currentStay, error) {
	return pg.One[currentStay](ctx, s.db, `
		SELECT s.timestamp AS since, s.location_name AS name, s.favorite_id, s.geocoding_id, s.location_source AS source,
			st_y(s.location) AS latitude, st_x(s.location) AS longitude,
			CASE WHEN f.id IS NOT NULL THEN f.city ELSE g.city END AS city,
			CASE WHEN f.id IS NOT NULL THEN f.country ELSE g.country END AS country
		FROM timeline_stays s LEFT JOIN favorite_locations f ON f.id = s.favorite_id
		LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
		WHERE s.user_id = @user AND s.timestamp <= @now ORDER BY s.timestamp DESC LIMIT 1`,
		pg.Args{"user": userID, "now": now})
}

func (s *Store) currentTrip(ctx context.Context, userID uuid.UUID, now time.Time) (*currentTrip, error) {
	return pg.One[currentTrip](ctx, s.db, `
		SELECT timestamp AS since, distance_meters AS distance, movement_type AS movement,
			st_y(start_point) AS latitude, st_x(start_point) AS longitude
		FROM timeline_trips WHERE user_id = @user AND timestamp <= @now ORDER BY timestamp DESC LIMIT 1`,
		pg.Args{"user": userID, "now": now})
}

func (s *Store) lastGapStart(ctx context.Context, userID uuid.UUID) (start *time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT (SELECT start_time FROM timeline_data_gaps WHERE user_id = $1 ORDER BY start_time DESC LIMIT 1)`, userID).Scan(&start)
	return start, err
}

func (s *Store) activityTotals(ctx context.Context, userID uuid.UUID, from, to time.Time) (totals todaySummary, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT trips.count, trips.distance, trips.moving, stays.count, stays.places
		FROM (SELECT count(*), coalesce(sum(distance_meters), 0) AS distance, coalesce(sum(trip_duration), 0) AS moving
			FROM timeline_trips WHERE user_id = @user AND timestamp >= @from AND timestamp < @to) trips
		CROSS JOIN (SELECT count(*), count(DISTINCT location_name) AS places
			FROM timeline_stays WHERE user_id = @user AND timestamp >= @from AND timestamp < @to) stays`,
		pg.Args{"user": userID, "from": from, "to": to}).Scan(&totals.TripCount, &totals.Distance, &totals.Moving, &totals.StayCount, &totals.UniquePlaces)
	return totals, err
}
