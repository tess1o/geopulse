package weather

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

func (s store) samples(ctx context.Context, userID uuid.UUID, from, to time.Time, south, north, west, east float64) ([]Sample, error) {
	return pg.List[Sample](ctx, s.db, `
		SELECT id, provider, source, requested_latitude AS latitude, requested_longitude AS longitude, observed_at,
			fetched_at, weather_code, temperature, apparent_temperature, humidity, precipitation, rain, snowfall,
			cloud_cover, wind_speed, wind_gust, wind_direction, pressure
		FROM weather_samples
		WHERE user_id = @user AND observed_at BETWEEN @from AND @to
		  AND requested_latitude BETWEEN @south AND @north AND requested_longitude BETWEEN @west AND @east
		ORDER BY observed_at, id`, pg.Args{"user": userID, "from": from, "to": to, "south": south, "north": north, "west": west, "east": east})
}

// addCurrentPlaces queues the place of every user whose timeline is up to date: the latest stay, or where they are on the latest trip.
func (s store) addCurrentPlaces(ctx context.Context, provider string, buckets float64, hour time.Time, window time.Duration) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO weather_sample_targets AS t (user_id, provider, latitude, longitude, latitude_bucket, longitude_bucket, target_at, source,
			priority, status, attempts, next_attempt_at, created_at, updated_at)
		SELECT c.user_id, @provider::text, c.lat, c.lon, c.lat_bucket, c.lon_bucket, @hour, 'ONGOING', 100, 'PENDING', 0, now(), now(), now()
		FROM (
			SELECT u.id AS user_id, q.lat, q.lon, floor(q.lat * @buckets + 0.5) / @buckets AS lat_bucket, floor(q.lon * @buckets + 0.5) / @buckets AS lon_bucket
			FROM users u
			CROSS JOIN LATERAL (
				SELECT * FROM (
					(SELECT location AS place, NULL::timestamptz AS trip_start, timestamp + stay_duration * interval '1 second' AS ends, 1 AS preference
						FROM timeline_stays WHERE user_id = u.id ORDER BY timestamp DESC LIMIT 1)
					UNION ALL
					(SELECT end_point, timestamp, timestamp + trip_duration * interval '1 second', 0
						FROM timeline_trips WHERE user_id = u.id ORDER BY timestamp DESC LIMIT 1)) latest
				ORDER BY ends DESC, preference LIMIT 1) e
			LEFT JOIN LATERAL (SELECT coordinates FROM gps_points WHERE user_id = u.id AND timestamp BETWEEN e.trip_start AND now() ORDER BY timestamp DESC LIMIT 1) p ON true
			CROSS JOIN LATERAL (SELECT st_y(coalesce(p.coordinates, e.place)) AS lat, st_x(coalesce(p.coordinates, e.place)) AS lon) q
			WHERE u.is_active AND e.ends >= now() - @window::interval) c
		WHERE NOT EXISTS (SELECT 1 FROM weather_samples s WHERE s.user_id = c.user_id AND s.provider = @provider::text
			AND s.latitude_bucket = c.lat_bucket AND s.longitude_bucket = c.lon_bucket AND s.observed_at = @hour)
		ORDER BY c.user_id
		ON CONFLICT ON CONSTRAINT uq_weather_targets_user_provider_bucket_time DO UPDATE SET priority = greatest(t.priority, excluded.priority) WHERE t.status = 'PENDING'`,
		pg.Args{"provider": provider, "hour": hour, "buckets": buckets, "window": window})
	return err
}

// recoverTargets returns targets to the queue that were never finished, and failed ones after a while.
func (s store) recoverTargets(ctx context.Context, unfinished time.Duration, retry bool, cooldown time.Duration) error {
	_, err := s.db.Exec(ctx, `
		UPDATE weather_sample_targets SET status = 'PENDING', locked_at = NULL, completed_at = NULL, next_attempt_at = now(), updated_at = now(),
			last_error = CASE status WHEN 'FAILED' THEN 'Retrying stale failed weather target after cooldown' ELSE 'Recovered stale in-progress weather target' END
		WHERE status = 'IN_PROGRESS' AND locked_at < now() - @unfinished::interval
		   OR @retry AND status = 'FAILED' AND coalesce(last_attempt_at, updated_at) < now() - @cooldown::interval`,
		pg.Args{"unfinished": unfinished, "retry": retry, "cooldown": cooldown})
	return err
}

type target struct {
	ID              int64
	UserID          uuid.UUID
	Provider        string
	Latitude        float64
	Longitude       float64
	LatitudeBucket  float64
	LongitudeBucket float64
	TargetAt        time.Time
	Source          string
}

// claim takes the most important target and the others of the same user, place and day, which cost no further request. They are sorted by time.
func (s store) claim(ctx context.Context, onlyCurrent bool) ([]target, error) {
	return pg.List[target](ctx, s.db, `
		WITH first AS (
			SELECT * FROM weather_sample_targets WHERE status = 'PENDING' AND next_attempt_at <= now() AND (NOT @onlyCurrent OR source = 'ONGOING')
			ORDER BY priority DESC, target_at DESC, created_at FOR UPDATE SKIP LOCKED LIMIT 1),
		same AS (
			SELECT t.id FROM weather_sample_targets t JOIN first f ON t.user_id = f.user_id AND t.provider = f.provider
				AND t.latitude_bucket = f.latitude_bucket AND t.longitude_bucket = f.longitude_bucket
				AND (t.target_at AT TIME ZONE 'UTC')::date = (f.target_at AT TIME ZONE 'UTC')::date
			WHERE t.status = 'PENDING' AND t.next_attempt_at <= now() ORDER BY t.priority DESC, t.target_at, t.created_at FOR UPDATE OF t SKIP LOCKED LIMIT 24),
		claimed AS (
			UPDATE weather_sample_targets t SET status = 'IN_PROGRESS', locked_at = now(), last_attempt_at = now(), attempts = attempts + 1,
				last_error = NULL, updated_at = now()
			FROM same WHERE t.id = same.id
			RETURNING t.id, t.user_id, t.provider, t.latitude, t.longitude, t.latitude_bucket, t.longitude_bucket, t.target_at, t.source)
		SELECT * FROM claimed ORDER BY target_at, id`, pg.Args{"onlyCurrent": onlyCurrent})
}

func ids(targets []target) []int64 {
	ids := make([]int64, len(targets))
	for i, t := range targets {
		ids[i] = t.ID
	}
	return ids
}

// release puts targets back into the queue.
func (s store) release(ctx context.Context, targets []target, next time.Time, reason string) error {
	_, err := s.db.Exec(ctx, `UPDATE weather_sample_targets SET status = 'PENDING', locked_at = NULL, next_attempt_at = @next, last_error = left(@reason, 1000), updated_at = now()
		WHERE id = ANY(@ids)`, pg.Args{"ids": ids(targets), "next": next, "reason": reason})
	return err
}

// retryLater waits longer after each attempt, and gives up after five.
func (s store) retryLater(ctx context.Context, targets []target, reason string) error {
	_, err := s.db.Exec(ctx, `UPDATE weather_sample_targets SET status = CASE WHEN attempts >= 5 THEN 'FAILED' ELSE 'PENDING' END, locked_at = NULL,
		next_attempt_at = CASE WHEN attempts >= 5 THEN next_attempt_at ELSE now() + least(180, attempts * attempts * 10) * interval '1 minute' END,
		last_error = left(@reason, 1000), updated_at = now() WHERE id = ANY(@ids)`, pg.Args{"ids": ids(targets), "reason": reason})
	return err
}

func (s store) skip(ctx context.Context, targets []target, reason string) error {
	_, err := s.db.Exec(ctx, `UPDATE weather_sample_targets SET status = 'SKIPPED', locked_at = NULL, completed_at = now(), last_error = left(@reason, 1000), updated_at = now()
		WHERE id = ANY(@ids)`, pg.Args{"ids": ids(targets), "reason": reason})
	return err
}

// save stores the weather at the place that was asked for, and finishes the target.
func (s store) save(ctx context.Context, t *target, provider string, at position, hour time.Time, v *sample) error {
	done, err := s.db.Exec(ctx, `
		INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, provider_latitude, provider_longitude,
			latitude_bucket, longitude_bucket, observed_at, fetched_at, timezone, created_at, updated_at, weather_code, temperature, apparent_temperature, humidity,
			precipitation, rain, snowfall, cloud_cover, wind_speed, wind_gust, wind_direction, pressure)
		SELECT @user, @provider, @source, @lat, @lon, @providerLat, @providerLon, @latBucket, @lonBucket, @hour, now(), @timezone, now(), now(), @code, @temperature, @apparent,
			@humidity, @precipitation, @rain, @snowfall, @clouds, @wind, @gust, @direction, @pressure
		WHERE EXISTS (SELECT 1 FROM weather_sample_targets WHERE id = @id)
		ON CONFLICT DO NOTHING`, pg.Args{"id": t.ID, "user": t.UserID, "provider": provider, "source": t.Source, "lat": at.lat, "lon": at.lon,
		"providerLat": v.providerLat, "providerLon": v.providerLon, "latBucket": t.LatitudeBucket, "lonBucket": t.LongitudeBucket, "hour": hour, "timezone": v.timezone,
		"code": v.code, "temperature": v.temperature, "apparent": v.apparentTemperature, "humidity": v.humidity, "precipitation": v.precipitation, "rain": v.rain,
		"snowfall": v.snowfall, "clouds": v.cloudCover, "wind": v.windSpeed, "gust": v.windGust, "direction": v.windDirection, "pressure": v.pressure})
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return s.skip(ctx, []target{*t}, "Weather sample already exists")
	}
	_, err = s.db.Exec(ctx, `UPDATE weather_sample_targets SET status = 'COMPLETED', locked_at = NULL, completed_at = now(), last_error = NULL, updated_at = now() WHERE id = $1`, t.ID)
	return err
}

// reserveRequest counts a request, unless there were as many as allowed today.
func (s store) reserveRequest(ctx context.Context, limit int, ongoing bool) (bool, error) {
	if limit <= 0 {
		return false, nil
	}
	result, err := s.db.Exec(ctx, `
		INSERT INTO weather_daily_request_usage AS u (usage_date, request_count, ongoing_request_count, backfill_request_count, updated_at)
		VALUES ((now() AT TIME ZONE 'UTC')::date, 1, @ongoing::bool::int, 1 - @ongoing::bool::int, now())
		ON CONFLICT (usage_date) DO UPDATE SET request_count = u.request_count + 1, updated_at = now(),
			ongoing_request_count = u.ongoing_request_count + excluded.ongoing_request_count,
			backfill_request_count = u.backfill_request_count + excluded.backfill_request_count
		WHERE u.request_count < @limit`, pg.Args{"ongoing": ongoing, "limit": limit})
	return result.RowsAffected() == 1, err
}

func (s store) requestsToday(ctx context.Context) (n int, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce((SELECT request_count FROM weather_daily_request_usage WHERE usage_date = (now() AT TIME ZONE 'UTC')::date), 0)`).Scan(&n)
	return n, err
}

// deleteOld removes what is only kept to look at. Samples stay.
func (s store) deleteOld(ctx context.Context, finished, failed time.Duration) error {
	for _, statement := range []string{
		`DELETE FROM weather_sample_targets WHERE status IN ('COMPLETED', 'SKIPPED') AND completed_at < now() - @finished::interval`,
		`DELETE FROM weather_sample_targets WHERE status = 'FAILED' AND updated_at < now() - @failed::interval`,
		`DELETE FROM weather_daily_request_usage WHERE usage_date < (now() AT TIME ZONE 'UTC')::date - 14`,
	} {
		if _, err := s.db.Exec(ctx, statement, pg.Args{"finished": finished, "failed": failed}); err != nil {
			return err
		}
	}
	return nil
}

// queueState is how much is waiting.
type queueState struct {
	Targets        map[string]int64
	Claimable      int64
	Current        int64 // of the claimable ones, for the weather of today
	Unfinished     int64 // claimed by somebody who has died
	Oldest, Newest *time.Time
	Ranges         int64
	OldestRange    *time.Time
	OldestCursor   *time.Time
	NewestRangeEnd *time.Time
}

func (s store) state(ctx context.Context, unfinished time.Duration) (*queueState, error) {
	return pg.One[queueState](ctx, s.db, `
		SELECT (SELECT jsonb_object_agg(name, (SELECT count(*) FROM weather_sample_targets WHERE status = name))
				FROM unnest(ARRAY['PENDING', 'IN_PROGRESS', 'COMPLETED', 'FAILED', 'SKIPPED']) name) AS targets,
			(SELECT count(*) FROM weather_sample_targets WHERE status = 'PENDING' AND next_attempt_at <= now()) AS claimable,
			(SELECT count(*) FROM weather_sample_targets WHERE status = 'PENDING' AND next_attempt_at <= now() AND source = 'ONGOING') AS current,
			(SELECT count(*) FROM weather_sample_targets WHERE status = 'IN_PROGRESS' AND locked_at < now() - @unfinished::interval) AS unfinished,
			p.oldest, p.newest, r.ranges, r.oldest_range, r.oldest_cursor, r.newest_range_end
		FROM (SELECT min(target_at) AS oldest, max(target_at) AS newest FROM weather_sample_targets WHERE status = 'PENDING') p
		CROSS JOIN (SELECT count(*) AS ranges, min(range_start) AS oldest_range, min(cursor_at) AS oldest_cursor, max(range_end) AS newest_range_end
			FROM weather_backfill_reconciliations) r`, pg.Args{"unfinished": unfinished})
}
