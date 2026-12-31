package generation

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const (
	pointsAtOnce = 10_000
	rowsAtOnce   = 1_000
)

// selectPoints reads points together with whether they are on water, as a version of the water map says. Without a version
// that is not looked up.
func selectPoints(water string) string {
	surface, join := "NULL::boolean", ""
	if water != "" {
		surface, join = "e.on_water", "LEFT JOIN gps_point_environment e ON e.gps_point_id = p.id AND e.environment_dataset_version = @water"
	}
	return `SELECT p.id, p.timestamp, st_y(p.coordinates), st_x(p.coordinates), coalesce(p.velocity, 0) / 3.6, coalesce(p.accuracy, 0),
		p.altitude, coalesce(p.source_type = 'IMMICH', false), ` + surface + ` FROM gps_points p ` + join
}

// eachPoint calls visit for all points from one moment until before another, in order of time. It reads them in portions, because PostgreSQL would
// otherwise sort all of them first.
func eachPoint(ctx context.Context, tx pg.DB, userID uuid.UUID, water string, from, until Micros, size int, visit func(Point)) (count int, err error) {
	last := Point{ID: -1, Time: from}
	for {
		n, err := scanPoints(ctx, tx, selectPoints(water)+`
			WHERE p.user_id = @user AND p.timestamp >= @from AND p.timestamp < @until AND (p.timestamp, p.id) > (@from, @id)
			ORDER BY p.timestamp, p.id LIMIT @limit`,
			pg.Args{"water": water, "user": userID, "from": last.Time.Time(), "until": until.Time(), "id": last.ID, "limit": size}, func(p Point) {
				last = p
				visit(p)
			})
		count += n
		if err != nil || n < size {
			return count, err
		}
	}
}

func countPoints(ctx context.Context, tx pg.DB, userID uuid.UUID, from, until Micros) (count int, err error) {
	err = tx.QueryRow(ctx, `SELECT count(*) FROM gps_points WHERE user_id = @user AND timestamp >= @from AND timestamp < @until`,
		pg.Args{"user": userID, "from": from.Time(), "until": until.Time()}).Scan(&count)
	return count, err
}

func pointsBetween(ctx context.Context, tx pg.DB, userID uuid.UUID, water string, from, to Micros) (points []Point, err error) {
	if _, err := tx.Exec(ctx, sortingOff); err != nil {
		return nil, err
	}
	if _, err = scanPoints(ctx, tx, selectPoints(water)+betweenSQL,
		pg.Args{"water": water, "user": userID, "from": from.Time(), "to": to.Time()}, func(p Point) { points = append(points, p) }); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, sortingAsUsual)
	return points, err
}

// PostgreSQL has no statistics about a user whose points were just imported. Then it costs the same to read all of them with another index and
// to sort those of the period. Without sorting only the index that has them in this order is left.
const (
	betweenSQL = `
	WHERE p.user_id = @user AND p.timestamp BETWEEN @from AND @to ORDER BY p.timestamp, p.id`
	sortingOff     = `SET LOCAL enable_sort = off`
	sortingAsUsual = `SET LOCAL enable_sort TO DEFAULT`
)

func scanPoints(ctx context.Context, tx pg.DB, sql string, args pg.Args, visit func(Point)) (count int, err error) {
	rows, err := tx.Query(ctx, sql, args)
	if err != nil {
		return 0, err
	}
	var p Point
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{&p.ID, &at, &p.Lat, &p.Lon, &p.Speed, &p.Accuracy, &p.Altitude, &p.Photo, &p.Surface}, func() error {
		p.Time = Micros(at.UnixMicro())
		count++
		visit(p)
		return nil
	})
	return count, err
}

// usersToUpdate leaves out users whose timeline is being rebuilt, or will be by a regeneration campaign.
func usersToUpdate(ctx context.Context, db pg.DB) ([]uuid.UUID, error) {
	rows, err := db.Query(ctx, `
		SELECT id FROM users u WHERE timeline_status = 'IDLE' AND NOT EXISTS (
			SELECT 1 FROM timeline_regeneration_campaign_users c JOIN timeline_regeneration_campaigns k ON k.id = c.campaign_id
			WHERE c.user_id = u.id AND k.status = 'ACTIVE' AND c.status IN ('PENDING', 'RUNNING'))`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func readDatabaseSettings(ctx context.Context, db pg.DB) (*databaseSettings, error) {
	return pg.One[databaseSettings](ctx, db, `
		SELECT current_setting('server_version') AS postgres, postgis_lib_version() AS post_gis, current_setting('shared_buffers') AS shared_buffers,
			current_setting('work_mem') AS work_mem, current_setting('max_connections') AS max_connections`, nil)
}

// usersWithPointsSince are those whose timeline the safety net checks.
func usersWithPointsSince(ctx context.Context, db pg.DB, since time.Time) ([]uuid.UUID, error) {
	rows, err := db.Query(ctx, `SELECT id FROM users u WHERE timeline_status <> 'DELETING'
		AND EXISTS (SELECT 1 FROM gps_points WHERE user_id = u.id AND timestamp >= $1)`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// resetStatus is for users whose rebuild ended with the server. The Java backend marks them; this one only locks their row.
func resetStatus(ctx context.Context, db pg.DB) (int64, error) {
	tag, err := db.Exec(ctx, `UPDATE users SET timeline_status = 'IDLE' WHERE timeline_status IN ('PROCESSING', 'REGENERATING')`)
	return tag.RowsAffected(), err
}

// lockTimeline waits until no rebuild is running, and keeps others from starting until the transaction ends.
func lockTimeline(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID)
	return err
}

// tryLockTimeline is like lockTimeline, but returns false when a rebuild is running, also one of the Java backend.
func tryLockTimeline(ctx context.Context, tx pg.DB, userID uuid.UUID) (locked bool, err error) {
	err = tx.QueryRow(ctx, `SELECT timeline_status = 'IDLE' FROM users WHERE id = $1 FOR NO KEY UPDATE SKIP LOCKED`, userID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return locked, err
}

// latestInput returns the time of the last point, and the end of what the user has inserted.
func latestInput(ctx context.Context, tx pg.DB, userID uuid.UUID) (point, inserted *time.Time, err error) {
	err = tx.QueryRow(ctx, `SELECT (SELECT max(timestamp) FROM gps_points WHERE user_id = $1),
		(SELECT max(affected_to) FROM timeline_edits WHERE user_id = $1 AND status = 'ACTIVE' AND kind IN ('FORCE_STAY', 'FORCE_TRIP'))`,
		userID).Scan(&point, &inserted)
	return point, inserted, err
}

// latestEnd returns when the last point was, or the last stay or trip ended if that is later, and the start of the last data gap.
func latestEnd(ctx context.Context, tx pg.DB, userID uuid.UUID) (end, gapStart *time.Time, err error) {
	err = tx.QueryRow(ctx, `
		SELECT CASE WHEN p.time IS NOT NULL THEN greatest(p.time,
				(SELECT timestamp + stay_duration * interval '1 second' FROM timeline_stays WHERE user_id = $1 ORDER BY timestamp DESC LIMIT 1),
				(SELECT timestamp + trip_duration * interval '1 second' FROM timeline_trips WHERE user_id = $1 ORDER BY timestamp DESC LIMIT 1)) END,
			(SELECT start_time FROM timeline_data_gaps WHERE user_id = $1 ORDER BY start_time DESC LIMIT 1)
		FROM (SELECT max(timestamp) AS time FROM gps_points WHERE user_id = $1) p`, userID).Scan(&end, &gapStart)
	return end, gapStart, err
}

func moveGapEnd(ctx context.Context, tx pg.DB, userID uuid.UUID, start, end time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE timeline_data_gaps SET end_time = @end,
		duration_seconds = floor(extract(epoch FROM @end::timestamptz - start_time)) WHERE user_id = @user AND start_time = @start`,
		pg.Args{"user": userID, "end": end, "start": start})
	return err
}

func lastPoint(ctx context.Context, tx pg.DB, userID uuid.UUID) (last *time.Time, err error) {
	err = tx.QueryRow(ctx, `SELECT max(timestamp) FROM gps_points WHERE user_id = $1`, userID).Scan(&last)
	return last, err
}

// storedTrip has what the type of a trip follows from.
type storedTrip struct {
	ID            int64
	Timestamp     time.Time
	Seconds       int64
	Distance      int64
	Type          string
	AvgSpeed      pgtype.Float8
	MaxSpeed      pgtype.Float8
	Variance      pgtype.Float8
	Height        pg.Float
	VerticalSpeed pg.Float
	Altitudes     *int

	WaterDistance, WaterRatio, WaterLongest pgtype.Float8
	WaterSamples                            pgtype.Int4
	WaterKnown                              bool
}

func number(f pgtype.Float8) *float64 {
	if !f.Valid {
		return nil
	}
	return &f.Float64
}

// explainedTrip is a trip with what is only shown.
type explainedTrip struct {
	storedTrip
	Source      string
	LowAccuracy *int
}

const selectStoredTrip = `
	SELECT id, timestamp, trip_duration AS seconds, distance_meters AS distance, coalesce(movement_type, '') AS type, avg_gps_speed AS avg_speed,
		max_gps_speed AS max_speed, speed_variance AS variance, altitude_sustained_height_meters AS height,
		altitude_vertical_speed_p90 AS vertical_speed, altitude_sample_count AS altitudes,
		water_distance_meters AS water_distance, water_distance_ratio AS water_ratio, longest_water_segment_meters AS water_longest,
		water_sample_count AS water_samples, coalesce(water_evidence_available, false) AS water_known`

// tripsToClassify leaves out trips whose type the user has chosen.
func tripsToClassify(ctx context.Context, tx pg.DB, userID uuid.UUID) ([]storedTrip, error) {
	return pg.List[storedTrip](ctx, tx, selectStoredTrip+`
		FROM timeline_trips WHERE user_id = @user AND movement_type_source IS DISTINCT FROM 'MANUAL'`, pg.Args{"user": userID})
}

func tripToExplain(ctx context.Context, db pg.DB, userID uuid.UUID, id int64) (*explainedTrip, error) {
	return pg.One[explainedTrip](ctx, db, selectStoredTrip+`, coalesce(movement_type_source, 'AUTO') AS source, low_accuracy_points_count AS low_accuracy
		FROM timeline_trips WHERE user_id = @user AND id = @id`, pg.Args{"user": userID, "id": id})
}

func saveAltitude(ctx context.Context, tx pg.DB, tripID int64, a AltitudeStats) error {
	_, err := tx.Exec(ctx, `UPDATE timeline_trips SET altitude_sustained_height_meters = @height, altitude_vertical_speed_p90 = @speed,
		altitude_sample_count = @samples WHERE id = @id`, pg.Args{"id": tripID, "height": float8(a.Height), "speed": float8(a.VerticalSpeed), "samples": a.Samples})
	return err
}

func saveWater(ctx context.Context, tx pg.DB, tripID int64, w *WaterStats) error {
	if w == nil {
		_, err := tx.Exec(ctx, `UPDATE timeline_trips SET water_evidence_available = false WHERE id = $1`, tripID)
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE timeline_trips SET water_distance_meters = @distance, water_distance_ratio = @ratio, longest_water_segment_meters = @longest,
		water_sample_count = @samples, water_evidence_available = true WHERE id = @id`,
		pg.Args{"id": tripID, "distance": w.Distance, "ratio": w.Ratio, "longest": w.Longest, "samples": w.Samples})
	return err
}

func setTypes(ctx context.Context, tx pg.DB, tripIDs []int64, types []string) error {
	_, err := tx.Exec(ctx, `UPDATE timeline_trips t SET movement_type = n.type, movement_type_source = 'AUTO', last_updated = now()
		FROM unnest(@ids::int8[], @types::text[]) AS n(id, type) WHERE t.id = n.id`, pg.Args{"ids": tripIDs, "types": types})
	return err
}

// deleteBetween removes the events that start in a period.
func deleteBetween(ctx context.Context, tx pg.DB, userID uuid.UUID, from, to Micros) error {
	for _, sql := range []string{
		`DELETE FROM timeline_stays WHERE user_id = @user AND timestamp >= @from AND timestamp < @to`,
		`DELETE FROM timeline_trips WHERE user_id = @user AND timestamp >= @from AND timestamp < @to`,
		`DELETE FROM timeline_data_gaps WHERE user_id = @user AND start_time >= @from AND start_time < @to`,
	} {
		if _, err := tx.Exec(ctx, sql, pg.Args{"user": userID, "from": from.Time(), "to": to.Time()}); err != nil {
			return err
		}
	}
	return nil
}

// save inserts the events. The columns travel as arrays, which needs one statement for many rows.
func save(ctx context.Context, tx pg.DB, userID uuid.UUID, events []*Event) error {
	for _, kind := range []struct {
		kind Kind
		sql  string
		args func([]*Event) pg.Args
	}{{Trip, insertTrips, tripColumns}, {Stay, insertStays, stayColumns}, {Gap, insertGaps, gapColumns}} {
		batch := make([]*Event, 0, rowsAtOnce)
		for i, e := range events {
			if e.Kind == kind.kind {
				batch = append(batch, e)
			}
			if len(batch) == rowsAtOnce || i == len(events)-1 && len(batch) > 0 {
				args := kind.args(batch)
				args["user"] = userID
				if _, err := tx.Exec(ctx, kind.sql, args); err != nil {
					return err
				}
				batch = batch[:0]
			}
		}
	}
	return nil
}

const insertStays = `
	INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, visit_name, favorite_id, geocoding_id,
		location_source, explanation, created_at, last_updated)
	SELECT @user, 'epoch'::timestamptz + start * interval '1 microsecond', duration, st_setsrid(st_makepoint(lon, lat), 4326), s.name,
		nullif(s.visit_name, ''), f.id, g.id, CASE WHEN f.id IS NOT NULL THEN 'FAVORITE' WHEN g.id IS NOT NULL THEN 'GEOCODING' ELSE 'HISTORICAL' END,
		explanation::jsonb, clock_timestamp(), clock_timestamp()
	FROM unnest(@starts::int8[], @durations::int8[], @lats::float8[], @lons::float8[], @names::text[], @visitNames::text[],
		@favorites::int8[], @addresses::int8[], @explanations::text[]) AS s(start, duration, lat, lon, name, visit_name, favorite, address, explanation)
	LEFT JOIN favorite_locations f ON f.id = s.favorite
	LEFT JOIN reverse_geocoding_location g ON g.id = s.address`

func stayColumns(stays []*Event) pg.Args {
	return pg.Args{
		"starts":    column(stays, func(e *Event) int64 { return int64(e.Start) }),
		"durations": column(stays, func(e *Event) int64 { return e.duration().Seconds() }),
		"lats":      column(stays, func(e *Event) float64 { return geo.Round(e.Lat) }),
		"lons":      column(stays, func(e *Event) float64 { return geo.Round(e.Lon) }),
		"names":     column(stays, func(e *Event) string { return e.Place.Name }), "visitNames": column(stays, (*Event).VisitName),
		"favorites": column(stays, func(e *Event) int64 { return e.Place.FavoriteID }),
		"addresses": column(stays, func(e *Event) int64 { return e.Place.GeocodingID }), "explanations": column(stays, explanationText),
	}
}

const insertTrips = `
	INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type,
		movement_type_source, avg_gps_speed, max_gps_speed, speed_variance, low_accuracy_points_count, water_evidence_available,
		water_distance_meters, water_distance_ratio, longest_water_segment_meters, water_sample_count,
		altitude_sustained_height_meters, altitude_vertical_speed_p90, altitude_sample_count, explanation, manual_route, created_at, last_updated)
	SELECT @user, 'epoch'::timestamptz + start * interval '1 microsecond', duration, st_setsrid(st_makepoint(lon, lat), 4326),
		st_setsrid(st_makepoint(end_lon, end_lat), 4326), distance, type, CASE WHEN manual THEN 'MANUAL' ELSE 'AUTO' END, avg_speed, max_speed, variance, low_accuracy, water_samples IS NOT NULL, water_distance, water_ratio, water_longest, water_samples,
		height, vertical_speed, altitudes, explanation::jsonb, route::jsonb, clock_timestamp(), clock_timestamp()
	FROM unnest(@starts::int8[], @durations::int8[], @lats::float8[], @lons::float8[], @endLats::float8[], @endLons::float8[],
		@distances::int8[], @types::text[], @avgSpeeds::float8[], @maxSpeeds::float8[], @variances::float8[], @lowAccuracies::int4[],
		@heights::float8[], @verticalSpeeds::float8[], @altitudes::int4[], @explanations::text[], @manual::bool[],
		@routes::text[], @waterDistances::float8[], @waterRatios::float8[], @waterLongest::float8[], @waterSamples::int4[])
		AS t(start, duration, lat, lon, end_lat, end_lon, distance, type, avg_speed, max_speed, variance, low_accuracy, height,
			vertical_speed, altitudes, explanation, manual, route, water_distance, water_ratio, water_longest, water_samples)`

func tripColumns(trips []*Event) pg.Args {
	speed := func(value func(*SpeedStats) float64) []pgtype.Float8 {
		return column(trips, func(e *Event) pgtype.Float8 { return pgtype.Float8{Float64: value(&e.Speed), Valid: e.Speed.Known} })
	}
	water := func(value func(*WaterStats) float64) []pgtype.Float8 {
		return column(trips, func(e *Event) (v pgtype.Float8) {
			if e.Water != nil {
				v = pgtype.Float8{Float64: value(e.Water), Valid: true}
			}
			return v
		})
	}
	return pg.Args{
		"waterDistances": water(func(w *WaterStats) float64 { return w.Distance }),
		"waterRatios":    water(func(w *WaterStats) float64 { return w.Ratio }),
		"waterLongest":   water(func(w *WaterStats) float64 { return w.Longest }),
		"waterSamples": column(trips, func(e *Event) (v pgtype.Int4) {
			if e.Water != nil {
				v = pgtype.Int4{Int32: int32(e.Water.Samples), Valid: true}
			}
			return v
		}),
		"starts":    column(trips, func(e *Event) int64 { return int64(e.Start) }),
		"durations": column(trips, func(e *Event) int64 { return e.duration().Seconds() }),
		"lats":      column(trips, func(e *Event) float64 { return geo.Round(e.Lat) }),
		"lons":      column(trips, func(e *Event) float64 { return geo.Round(e.Lon) }),
		"endLats":   column(trips, func(e *Event) float64 { return geo.Round(e.EndLat) }),
		"endLons":   column(trips, func(e *Event) float64 { return geo.Round(e.EndLon) }),
		"distances": column(trips, func(e *Event) int64 { return int64(e.Distance) }),
		"types":     column(trips, func(e *Event) string { return string(e.Type) }),
		"avgSpeeds": speed(func(s *SpeedStats) float64 { return s.Avg }),
		"maxSpeeds": speed(func(s *SpeedStats) float64 { return s.Max }),
		"variances": speed(func(s *SpeedStats) float64 { return s.Variance }),
		"lowAccuracies": column(trips, func(e *Event) pgtype.Int4 {
			return pgtype.Int4{Int32: int32(e.Speed.LowAccuracy), Valid: e.Speed.Known}
		}),
		"heights":        column(trips, func(e *Event) pgtype.Float8 { return float8(e.Altitude.Height) }),
		"verticalSpeeds": column(trips, func(e *Event) pgtype.Float8 { return float8(e.Altitude.VerticalSpeed) }),
		"altitudes":      column(trips, func(e *Event) *int { return e.Altitude.Samples }),
		"explanations":   column(trips, explanationText),
		"manual":         column(trips, (*Event).manualType),
		"routes":         column(trips, routeText),
	}
}

const insertGaps = `
	INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, explanation, created_at)
	SELECT @user, 'epoch'::timestamptz + start * interval '1 microsecond', 'epoch'::timestamptz + stop * interval '1 microsecond',
		duration, explanation::jsonb, clock_timestamp()
	FROM unnest(@starts::int8[], @ends::int8[], @durations::int8[], @explanations::text[]) AS g(start, stop, duration, explanation)`

func gapColumns(gaps []*Event) pg.Args {
	return pg.Args{
		"starts":       column(gaps, func(e *Event) int64 { return int64(e.Start) }),
		"ends":         column(gaps, func(e *Event) int64 { return int64(e.End) }),
		"durations":    column(gaps, func(e *Event) int64 { return e.End.Seconds() - e.Start.Seconds() }),
		"explanations": column(gaps, explanationText),
	}
}

func explanationText(e *Event) pgtype.Text {
	stored := e.Explanation.stored()
	return pgtype.Text{String: string(stored), Valid: stored != nil}
}

func routeText(e *Event) pgtype.Text {
	if e.route() == nil {
		return pgtype.Text{}
	}
	text, _ := json.Marshal(e.route())
	return pgtype.Text{String: string(text), Valid: true}
}

func column[T any](events []*Event, value func(*Event) T) []T {
	values := make([]T, len(events))
	for i, e := range events {
		values[i] = value(e)
	}
	return values
}

// request is what has to be rebuilt for a user. Everything that changes points or places adds to it.
type request struct {
	RebuildFrom    Micros
	OpenFrom       *time.Time // points changed from here on
	WindowTo       *time.Time // edits changed something up to here
	Revision       int64
	FailedAttempts int
	LastFailedAt   *time.Time
}

const (
	maxAttempts = 3
	retryAfter  = time.Hour
)

// parked tells whether the rebuild failed so often that it waits before the next attempt.
func (r *request) parked() bool {
	return r.FailedAttempts >= maxAttempts && r.LastFailedAt != nil && time.Since(*r.LastFailedAt) < retryAfter
}

func pendingRequest(ctx context.Context, db pg.DB, userID uuid.UUID) (*request, error) {
	return pg.One[request](ctx, db, `SELECT rebuild_from, open_from, window_to, revision, failed_attempts, last_failed_at
		FROM timeline_rebuild_requests WHERE user_id = @user`, pg.Args{"user": userID})
}

// Request asks for a rebuild from a moment on. The next run of the job does it.
func Request(ctx context.Context, db pg.DB, userID uuid.UUID, from time.Time) error {
	_, err := db.Exec(ctx, `
		WITH requested AS (
			INSERT INTO timeline_rebuild_requests AS r (user_id, rebuild_from, open_from, revision, created_at, updated_at)
			VALUES (@user, @from, @from, 1, now(), now())
			ON CONFLICT (user_id) DO UPDATE SET rebuild_from = least(r.rebuild_from, excluded.rebuild_from),
				open_from = least(r.open_from, excluded.open_from), revision = r.revision + 1, updated_at = now()
			RETURNING user_id, revision)
		INSERT INTO timeline_rebuild_changes (user_id, revision, open_from) SELECT user_id, revision, @from FROM requested`,
		pg.Args{"user": userID, "from": from})
	return err
}

// Clear removes the timeline of a user, when there are no points any more. It waits for the end of a rebuild that is running.
func Clear(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	if err := lockTimeline(ctx, tx, userID); err != nil {
		return err
	}
	for _, table := range []string{"timeline_stays", "timeline_trips", "timeline_data_gaps", "timeline_rebuild_requests"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE user_id = $1`, userID); err != nil {
			return err
		}
	}
	return nil
}

// RequestWindow asks for a rebuild of a period that edits changed.
func RequestWindow(ctx context.Context, db pg.DB, userID uuid.UUID, from, to Micros) error {
	_, err := db.Exec(ctx, `
		WITH requested AS (
			INSERT INTO timeline_rebuild_requests AS r (user_id, rebuild_from, window_to, revision, created_at, updated_at)
			VALUES (@user, @from, @to, 1, now(), now())
			ON CONFLICT (user_id) DO UPDATE SET rebuild_from = least(r.rebuild_from, excluded.rebuild_from),
				window_to = greatest(r.window_to, excluded.window_to), revision = r.revision + 1, updated_at = now()
			RETURNING user_id, revision)
		INSERT INTO timeline_rebuild_changes (user_id, revision, window_from, window_to) SELECT user_id, revision, @from, @to FROM requested`,
		pg.Args{"user": userID, "from": from.Time(), "to": to.Time()})
	return err
}

// finishRequest removes what the rebuild covered: with windowOnly just the edits. Changes made since it began stay
// requested.
func finishRequest(ctx context.Context, tx pg.DB, userID uuid.UUID, r *request, windowOnly bool) error {
	for _, sql := range []string{
		`SELECT 1 FROM timeline_rebuild_requests WHERE user_id = @user FOR UPDATE`,
		`UPDATE timeline_rebuild_changes SET window_from = NULL, window_to = NULL
			WHERE user_id = @user AND revision <= @revision AND @windowOnly`,
		`DELETE FROM timeline_rebuild_changes WHERE user_id = @user AND revision <= @revision AND (open_from IS NULL OR NOT @windowOnly)`,
		`UPDATE timeline_rebuild_requests r
			SET rebuild_from = least(p.open_from, p.window_from), open_from = p.open_from, window_to = p.window_to,
				revision = r.revision + 1, failed_attempts = 0, last_failed_at = NULL, last_error = NULL, updated_at = now()
			FROM (SELECT min(open_from) AS open_from, min(window_from) AS window_from, max(window_to) AS window_to
				FROM timeline_rebuild_changes WHERE user_id = @user) p
			WHERE r.user_id = @user AND (p.open_from IS NOT NULL OR p.window_from IS NOT NULL)`,
		`DELETE FROM timeline_rebuild_requests WHERE user_id = @user
			AND NOT EXISTS (SELECT 1 FROM timeline_rebuild_changes WHERE user_id = @user)`,
	} {
		if _, err := tx.Exec(ctx, sql, pg.Args{"user": userID, "revision": r.Revision, "windowOnly": windowOnly}); err != nil {
			return err
		}
	}
	return nil
}

func recordFailure(ctx context.Context, db pg.DB, userID uuid.UUID, failure error) error {
	_, err := db.Exec(ctx, `
		UPDATE timeline_rebuild_requests SET failed_attempts = failed_attempts + 1, last_failed_at = now(),
			last_error = left(@error, 2000), updated_at = now() WHERE user_id = @user`, pg.Args{"user": userID, "error": failure.Error()})
	return err
}

// renamePlaces gives stays the new name of favorites that were renamed, unless the user named that one visit.
func renamePlaces(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		WITH renamed AS (
			UPDATE favorite_locations SET name_refresh_pending = false
			WHERE id IN (SELECT id FROM favorite_locations WHERE user_id = @user AND name_refresh_pending FOR UPDATE SKIP LOCKED)
			RETURNING id, name)
		UPDATE timeline_stays s SET location_name = renamed.name FROM renamed
		WHERE s.user_id = @user AND s.favorite_id = renamed.id AND s.location_name IS DISTINCT FROM renamed.name
		  AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.user_id = @user AND e.status = 'ACTIVE'
			AND e.payload->>'locationNameCustom' = 'true' AND e.payload->>'locationName' = s.location_name
			AND e.anchor_start <= s.timestamp AND e.anchor_end >= s.timestamp + s.stay_duration * interval '1 second')`, pg.Args{"user": userID})
	return err
}

// reattachNotes connects notes to the new row of the stay or trip they were written for. Saving a timeline replaces the
// rows, so the note remembers where and when its item was.
func reattachNotes(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `
		UPDATE timeline_notes n SET anchor_type = 'TIMESTAMP' FROM timeline_data_gaps g
		WHERE n.user_id = @user AND n.deleted_at IS NULL AND g.user_id = @user
		  AND (n.anchor_type = 'STAY' AND n.stay_id IS NULL OR n.anchor_type = 'TRIP' AND n.trip_id IS NULL)
		  AND n.source_item_start_time >= g.start_time AND n.source_item_start_time < g.end_time`, pg.Args{"user": userID}); err != nil {
		return err
	}
	for _, sql := range []string{reattachToStay, reattachToTrip} {
		if _, err := tx.Exec(ctx, sql, pg.Args{"user": userID}); err != nil {
			return err
		}
	}
	return nil
}

// The closest item in time and place wins, within 6 hours and 350 meters. An item takes only the best of several notes
// that lost theirs; the others stay without one.
const (
	reattachToStay = `
		UPDATE timeline_notes n SET stay_id = m.id, source_item_start_time = m.timestamp, source_item_duration_seconds = m.stay_duration,
			source_start_latitude = st_y(m.location), source_start_longitude = st_x(m.location)
		FROM (
			SELECT DISTINCT ON (s.id) n.id AS note_id, s.* FROM timeline_notes n
			CROSS JOIN LATERAL (
				SELECT s.*, d.meters + abs(extract(epoch FROM s.timestamp - n.source_item_start_time))
					+ abs(coalesce(n.source_item_duration_seconds, 0) - s.stay_duration) * 0.2 AS score
				FROM timeline_stays s, LATERAL (SELECT st_distancesphere(s.location,
					st_setsrid(st_makepoint(n.source_start_longitude, n.source_start_latitude), 4326)) AS meters) d
				WHERE s.user_id = @user AND s.timestamp >= n.source_item_start_time - interval '6 hours' AND s.timestamp < n.source_item_start_time + interval '6 hours 1 second'
				  AND d.meters <= 350
				ORDER BY score LIMIT 1) s
			WHERE n.user_id = @user AND n.deleted_at IS NULL AND n.anchor_type = 'STAY' AND n.stay_id IS NULL
			ORDER BY s.id, s.score) m
		WHERE n.id = m.note_id`
	reattachToTrip = `
		UPDATE timeline_notes n SET trip_id = m.id, source_item_start_time = m.timestamp, source_item_duration_seconds = m.trip_duration,
			source_distance_meters = m.distance_meters, source_start_latitude = st_y(m.start_point), source_start_longitude = st_x(m.start_point),
			source_end_latitude = st_y(m.end_point), source_end_longitude = st_x(m.end_point)
		FROM (
			SELECT DISTINCT ON (t.id) n.id AS note_id, t.* FROM timeline_notes n
			CROSS JOIN LATERAL (
				SELECT t.*, d.start_meters + d.end_meters + abs(extract(epoch FROM t.timestamp - n.source_item_start_time))
					+ abs(coalesce(n.source_item_duration_seconds, 0) - t.trip_duration) * 0.2
					+ abs(coalesce(n.source_distance_meters, 0) - t.distance_meters) * 0.02 AS score
				FROM timeline_trips t, LATERAL (SELECT
					st_distancesphere(t.start_point, st_setsrid(st_makepoint(n.source_start_longitude, n.source_start_latitude), 4326)) AS start_meters,
					st_distancesphere(t.end_point, st_setsrid(st_makepoint(n.source_end_longitude, n.source_end_latitude), 4326)) AS end_meters) d
				WHERE t.user_id = @user AND t.timestamp >= n.source_item_start_time - interval '6 hours' AND t.timestamp < n.source_item_start_time + interval '6 hours 1 second'
				  AND d.start_meters <= 350 AND d.end_meters <= 350
				ORDER BY score LIMIT 1) t
			WHERE n.user_id = @user AND n.deleted_at IS NULL AND n.anchor_type = 'TRIP' AND n.trip_id IS NULL
			ORDER BY t.id, t.score) m
		WHERE n.id = m.note_id`
)

func changeGeocodingReference(ctx context.Context, tx pg.DB, userID uuid.UUID, oldID, newID int64, name string) error {
	_, err := tx.Exec(ctx, `
		WITH stays AS (
			UPDATE timeline_stays SET geocoding_id = @newID, location_name = @name
			WHERE user_id = @user AND geocoding_id = @oldID
		)
		UPDATE timeline_edits SET
			place_geocoding_id = CASE WHEN place_geocoding_id = @oldID THEN @newID ELSE place_geocoding_id END,
			place_name = CASE WHEN place_geocoding_id = @oldID AND payload->>'locationNameCustom' IS DISTINCT FROM 'true' THEN @name ELSE place_name END,
			payload = CASE WHEN kind = 'SPLIT_STAY' AND payload->>'rightGeocodingId' = (@oldID::bigint)::text
				THEN jsonb_set(jsonb_set(payload, '{rightGeocodingId}', to_jsonb(@newID::bigint)), '{rightLocationName}', to_jsonb(@name::text))
				ELSE payload END
		WHERE user_id = @user AND (place_geocoding_id = @oldID OR kind = 'SPLIT_STAY' AND payload->>'rightGeocodingId' = (@oldID::bigint)::text)`,
		pg.Args{"user": userID, "oldID": oldID, "newID": newID, "name": name})
	return err
}

func (m *Micros) ScanTimestamptz(v pgtype.Timestamptz) error {
	if !v.Valid {
		return errors.New("cannot scan NULL into Micros")
	}
	*m = Micros(v.Time.UnixMicro())
	return nil
}

func (s *surface) ScanBool(v pgtype.Bool) error {
	switch {
	case !v.Valid:
		*s = unknownSurface
	case v.Bool:
		*s = onWater
	default:
		*s = onLand
	}
	return nil
}

func float8(f pg.Float) pgtype.Float8 { return pgtype.Float8{Float64: f.V, Valid: f.Valid} }

// keepAddresses takes a lock whose number is that of the Java backend.
func keepAddresses(ctx context.Context, tx pg.DB) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(@key)`, pg.Args{"key": int64(0x47504C47454F4341)})
	return err
}
