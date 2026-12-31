package weather

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Each user has at most one range that is still to be looked at. It grows when more is added, and starts again earlier if necessary.
const growRange = `
	ON CONFLICT (user_id) DO UPDATE SET range_start = least(r.range_start, excluded.range_start), range_end = greatest(r.range_end, excluded.range_end),
		cursor_at = least(r.cursor_at, excluded.range_start), updated_at = now()`

func (s store) queue(ctx context.Context, userID *uuid.UUID, from, to time.Time) (users int64, err error) {
	done, err := s.db.Exec(ctx, `
		INSERT INTO weather_backfill_reconciliations AS r (user_id, range_start, range_end, cursor_at, created_at, updated_at)
		SELECT id, @from, @to, @from, now(), now() FROM users WHERE @user::uuid IS NULL AND is_active OR id = @user ORDER BY id`+growRange,
		pg.Args{"user": userID, "from": from, "to": to})
	return done.RowsAffected(), err
}

// queueAll is for the whole timeline of all users.
func (s store) queueAll(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO weather_backfill_reconciliations AS r (user_id, range_start, range_end, cursor_at, created_at, updated_at)
		SELECT t.user_id, min(t.timestamp), now(), min(t.timestamp), now(), now()
		FROM (SELECT user_id, timestamp FROM timeline_stays UNION ALL SELECT user_id, timestamp FROM timeline_trips) t JOIN users u ON u.id = t.user_id AND u.is_active
		GROUP BY t.user_id HAVING min(t.timestamp) < now() ORDER BY t.user_id`+growRange)
	return err
}

func (s store) userExists(ctx context.Context, userID uuid.UUID) (exists bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists)
	return exists, err
}

// waiting is the range of a user. First and Last are the ends of their timeline, nil when it is empty.
type waiting struct {
	UserID      uuid.UUID
	Cursor, End time.Time
	First, Last *time.Time
}

// claimRange locks the range that has waited longest, so that only one worker looks at it. A timeline can go on in the future, where users have entered what they plan;
// for that there are forecasts.
func (s store) claimRange(ctx context.Context) (*waiting, error) {
	return pg.One[waiting](ctx, s.db, `
		SELECT r.user_id, r.cursor, r."end", t.first, t.last
		FROM (SELECT user_id, cursor_at AS cursor, range_end AS "end" FROM weather_backfill_reconciliations
			WHERE cursor_at < least(range_end, now()) ORDER BY updated_at, user_id LIMIT 1 FOR UPDATE SKIP LOCKED) r
		CROSS JOIN LATERAL (SELECT min(start) AS first, max(stop) AS last FROM (
			SELECT timestamp AS start, timestamp + stay_duration * interval '1 second' AS stop FROM timeline_stays WHERE user_id = r.user_id
			UNION ALL SELECT timestamp, timestamp + trip_duration * interval '1 second' FROM timeline_trips WHERE user_id = r.user_id) e) t`, nil)
}

// finishRange moves the beginning of what is left, or removes the range when that is nothing.
func (s store) finishRange(ctx context.Context, r *waiting, until *time.Time) error {
	if until == nil {
		_, err := s.db.Exec(ctx, `DELETE FROM weather_backfill_reconciliations WHERE user_id = $1`, r.UserID)
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE weather_backfill_reconciliations SET cursor_at = @until, range_end = @end, updated_at = now() WHERE user_id = @user`,
		pg.Args{"user": r.UserID, "until": *until, "end": r.End})
	return err
}

type event struct {
	Start          time.Time
	Seconds        int64
	IsTrip         bool
	Lat, Lon       float64
	EndLat, EndLon float64
}

func (s store) eventsBetween(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]event, error) {
	return pg.List[event](ctx, s.db, `
		SELECT timestamp AS start, stay_duration AS seconds, false AS is_trip, st_y(location) AS lat, st_x(location) AS lon, st_y(location) AS end_lat, st_x(location) AS end_lon
		FROM timeline_stays WHERE user_id = @user AND timestamp <= @to AND timestamp + stay_duration * interval '1 second' >= @from
		UNION ALL
		SELECT timestamp, trip_duration, true, st_y(start_point), st_x(start_point), st_y(end_point), st_x(end_point)
		FROM timeline_trips WHERE user_id = @user AND timestamp <= @to AND timestamp + trip_duration * interval '1 second' >= @from
		ORDER BY is_trip, start`, pg.Args{"user": userID, "from": from, "to": to})
}

// nearestPoint finds where a user was at a time of a trip.
const nearestPoint = `
	LEFT JOIN LATERAL (SELECT lat, lon FROM (
		(SELECT st_y(coordinates) AS lat, st_x(coordinates) AS lon, timestamp FROM gps_points
			WHERE user_id = @user AND timestamp BETWEEN w.start AND w.at ORDER BY timestamp DESC LIMIT 1)
		UNION ALL
		(SELECT st_y(coordinates), st_x(coordinates), timestamp FROM gps_points WHERE user_id = @user AND timestamp BETWEEN w.at AND w.stop ORDER BY timestamp LIMIT 1)) near
		ORDER BY abs(extract(epoch FROM timestamp - w.at)) LIMIT 1) p ON w.trip`

// addTargets leaves out what is known or in the queue already. Of several in the same square and hour the first one counts.
func (s store) addTargets(ctx context.Context, userID uuid.UUID, provider string, buckets float64, wanted []planned) error {
	const most = 5000 // rows in one statement
	for len(wanted) > 0 {
		n := min(len(wanted), most)
		at, start, end, lat, lon, trip := make([]time.Time, n), make([]time.Time, n), make([]time.Time, n), make([]float64, n), make([]float64, n), make([]bool, n)
		for i, w := range wanted[:n] {
			at[i], start[i], end[i], lat[i], lon[i], trip[i] = w.at, w.start, w.end, w.place.lat, w.place.lon, w.trip
		}
		if _, err := s.db.Exec(ctx, `
			INSERT INTO weather_sample_targets (user_id, provider, latitude, longitude, latitude_bucket, longitude_bucket, target_at, source, priority, status, attempts,
				next_attempt_at, created_at, updated_at)
			SELECT @user, @provider::text, lat, lon, lat_bucket, lon_bucket, at, '`+backfillTargets+`', 70, 'PENDING', 0, now(), now(), now()
			FROM (
				SELECT w.n, w.at, q.lat, q.lon, floor(q.lat * @buckets + 0.5) / @buckets AS lat_bucket, floor(q.lon * @buckets + 0.5) / @buckets AS lon_bucket
				FROM unnest(@at::timestamptz[], @start::timestamptz[], @end::timestamptz[], @lat::float8[], @lon::float8[], @trip::bool[]) WITH ORDINALITY AS w(at, start, stop, lat, lon, trip, n)
				`+nearestPoint+`
				CROSS JOIN LATERAL (SELECT coalesce(p.lat, w.lat) AS lat, coalesce(p.lon, w.lon) AS lon) q
				WHERE q.lat BETWEEN -90 AND 90 AND q.lon BETWEEN -180 AND 180) t
			WHERE NOT EXISTS (SELECT 1 FROM weather_samples s WHERE s.user_id = @user AND s.provider = @provider::text AND s.latitude_bucket = t.lat_bucket
				AND s.longitude_bucket = t.lon_bucket AND s.observed_at = t.at)
			ORDER BY t.n ON CONFLICT ON CONSTRAINT uq_weather_targets_user_provider_bucket_time DO NOTHING`,
			pg.Args{"user": userID, "provider": provider, "buckets": buckets, "at": at, "start": start, "end": end, "lat": lat, "lon": lon, "trip": trip}); err != nil {
			return err
		}
		wanted = wanted[n:]
	}
	return nil
}
