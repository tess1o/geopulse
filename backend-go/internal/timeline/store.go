package timeline

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/overlap"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// The range conditions select what starts in the range and what is still going on when the range starts.
const (
	staysInRange = `s.user_id = @user AND s.timestamp >= ` + overlap.EarliestStay + ` AND ((s.timestamp >= @from AND s.timestamp <= @to)
		OR (s.timestamp < @from AND s.timestamp + s.stay_duration * interval '1 second' > @from))`

	tripsInRange = `t.user_id = @user AND t.timestamp >= ` + overlap.EarliestTrip + ` AND ((t.timestamp >= @from AND t.timestamp <= @to)
		OR (t.timestamp < @from AND t.timestamp + t.trip_duration * interval '1 second' > @from))`

	gapsInRange = `g.user_id = @user AND g.start_time >= ` + overlap.EarliestGap + ` AND g.start_time <= @to AND g.end_time >= @from`
)

type Store struct{ db pg.DB }

func NewStore(db pg.DB) *Store { return &Store{db} }

func (s *Store) Stays(ctx context.Context, userID uuid.UUID, from, to time.Time, owner bool) ([]Stay, error) {
	return query[Stay](ctx, s.db, `
		SELECT s.id, s.timestamp, s.favorite_id, s.geocoding_id, s.location_name, s.visit_name,
			CASE WHEN @owner THEN (SELECT count(*) FROM timeline_correction_effects e
				WHERE e.target_type = 'STAY' AND e.target_id = s.id) ELSE 0 END AS active_edit_count,
			CASE WHEN f.id IS NOT NULL THEN f.city ELSE g.city END AS city,
			CASE WHEN f.id IS NOT NULL THEN f.country ELSE g.country END AS country,
			s.explanation, s.stay_duration, st_y(s.location) AS latitude, st_x(s.location) AS longitude
		FROM timeline_stays s
		LEFT JOIN favorite_locations f ON f.id = s.favorite_id
		LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
		WHERE `+staysInRange+` ORDER BY s.timestamp`, userID, from, to, owner)
}

func (s *Store) Trips(ctx context.Context, userID uuid.UUID, from, to time.Time, owner bool) ([]Trip, error) {
	return query[Trip](ctx, s.db, `
		SELECT t.id, t.timestamp, t.trip_duration, t.distance_meters, t.manual_route, t.movement_type, t.movement_type_source,
			st_y(t.start_point) AS latitude, st_x(t.start_point) AS longitude,
			st_y(t.end_point) AS end_latitude, st_x(t.end_point) AS end_longitude,
			CASE WHEN @owner THEN (SELECT count(*) FROM timeline_correction_effects e
				WHERE e.target_type = 'TRIP' AND e.target_id = t.id) ELSE 0 END AS active_edit_count,
			t.explanation
		FROM timeline_trips t
		WHERE `+tripsInRange+` ORDER BY t.timestamp`, userID, from, to, owner)
}

// DataGaps marks the gap that is still going on: the one that starts at the latest known time, which is the last GPS
// point or the end of the last stay or trip. A phone that is not moving may send nothing for hours, so for 12 hours
// that gap also names the stay it follows, unless a trip came in between.
func (s *Store) DataGaps(ctx context.Context, userID uuid.UUID, from, to time.Time, owner bool) ([]DataGap, error) {
	gaps, err := query[DataGap](ctx, s.db, `
		WITH latest AS (SELECT greatest(
			(SELECT max(timestamp) FROM gps_points WHERE user_id = @user),
			(SELECT timestamp + stay_duration * interval '1 second' FROM timeline_stays
				WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1),
			(SELECT timestamp + trip_duration * interval '1 second' FROM timeline_trips
				WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1)) AS time),
		gaps AS (
			SELECT g.*, coalesce(g.start_time = (SELECT time FROM latest), false) AS ongoing
			FROM timeline_data_gaps g WHERE `+gapsInRange+`)
		SELECT g.id, g.start_time, g.end_time, g.ongoing, g.explanation,
			CASE WHEN @owner THEN (SELECT count(*) FROM timeline_correction_effects e
				WHERE e.target_type = 'DATA_GAP' AND e.target_id = g.id) ELSE 0 END AS active_edit_count,
			CASE WHEN @owner AND g.ongoing AND g.start_time > now() - interval '12 hours' THEN (
				SELECT s.location_name FROM timeline_stays s
				WHERE s.user_id = @user
				  AND s.timestamp = (SELECT max(timestamp) FROM timeline_stays
					WHERE user_id = @user AND timestamp <= g.start_time)
				  AND NOT EXISTS (SELECT 1 FROM timeline_trips t
					WHERE t.user_id = @user AND t.timestamp <= g.start_time AND t.timestamp > s.timestamp)
				LIMIT 1) END AS likely_place_name
		FROM gaps g ORDER BY g.start_time`, userID, from, to, owner)
	for i := range gaps {
		gap := &gaps[i]
		gap.DurationSeconds = gap.EndTime.Unix() - gap.StartTime.Unix()
		gap.DurationMinutes = gap.DurationSeconds / 60
	}
	return gaps, err
}

func (s *Store) Count(ctx context.Context, userID uuid.UUID, from, to time.Time) (c Count, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM timeline_stays s WHERE `+staysInRange+`),
			(SELECT count(*) FROM timeline_trips t WHERE `+tripsInRange+`),
			(SELECT count(*) FROM timeline_data_gaps g WHERE `+gapsInRange+`)`,
		pg.Args{"user": userID, "from": from, "to": to}).Scan(&c.Stays, &c.Trips, &c.DataGaps)
	c.TotalItems = c.Stays + c.Trips + c.DataGaps
	return c, err
}

func query[T any](ctx context.Context, db pg.DB, sql string, userID uuid.UUID, from, to time.Time, owner bool) ([]T, error) {
	return pg.List[T](ctx, db, sql, pg.Args{"user": userID, "from": from, "to": to, "owner": owner})
}

func (s *Store) sharedProfiles(ctx context.Context, viewer uuid.UUID) ([]sharedProfile, error) {
	return pg.List[sharedProfile](ctx, s.db, `
		SELECT u.id AS user_id, u.full_name, u.email, u.avatar
		FROM users u
		LEFT JOIN user_friend_permissions p ON p.user_id = u.id AND p.friend_id = @viewer AND p.share_timeline
		WHERE u.id = @viewer OR p.id IS NOT NULL AND EXISTS (
			SELECT 1 FROM user_friends f WHERE f.user_id = @viewer AND f.friend_id = u.id)
		ORDER BY u.id = @viewer, p.id`, pg.Args{"viewer": viewer})
}

func (s *Store) read(ctx context.Context, userID uuid.UUID, from, to time.Time, owner bool) (*Timeline, error) {
	stays, err := s.Stays(ctx, userID, from, to, owner)
	if err != nil {
		return nil, err
	}
	trips, err := s.Trips(ctx, userID, from, to, owner)
	if err != nil {
		return nil, err
	}
	gaps, err := s.DataGaps(ctx, userID, from, to, owner)
	if err != nil {
		return nil, err
	}
	return &Timeline{
		UserID: userID, Stays: stays, Trips: trips, DataGaps: gaps, LastUpdated: new(time.Now().UTC()),
		StaysCount: len(stays), TripsCount: len(trips), DataGapsCount: len(gaps),
	}, nil
}
