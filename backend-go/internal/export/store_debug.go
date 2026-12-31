package export

import (
	"context"
	"encoding/json/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const gapTouches = `(start_time BETWEEN @from AND @to OR end_time BETWEEN @from AND @to OR start_time <= @from AND end_time > @from)`

var (
	debugStays = `SELECT ` + stayObject + ` FROM timeline_stays s WHERE s.user_id = @user AND ` + touching("stay_duration") + ` ORDER BY s.timestamp`
	debugTrips = `SELECT ` + tripObject + ` FROM timeline_trips t WHERE t.user_id = @user AND ` + touching("trip_duration") + ` ORDER BY t.timestamp`
	debugGaps  = `SELECT ` + gapObject + ` FROM timeline_data_gaps WHERE user_id = @user AND ` + gapTouches + ` ORDER BY start_time`
	debugEdits = `SELECT ` + editObject + ` FROM timeline_edits WHERE user_id = @user AND affected_from <= @to AND affected_to >= @from ORDER BY seq`

	debugAddresses = `SELECT ` + addressObject + ` FROM reverse_geocoding_location g WHERE g.id IN (
		SELECT geocoding_id FROM timeline_stays WHERE user_id = @user AND ` + touching("stay_duration") + `
		UNION SELECT place_geocoding_id FROM timeline_edits WHERE user_id = @user AND affected_from <= @to AND affected_to >= @from) ORDER BY g.id`
)

// list reads all rows of a statement, which are JSON objects.
func (s store) list(ctx context.Context, sql string, from, to time.Time) (all []object, err error) {
	all = []object{}
	return all, s.objects(ctx, sql, s.args(from, to), func(text []byte) error {
		var o object
		err := json.Unmarshal(text, &o)
		all = append(all, o)
		return err
	})
}

// wholeEvents makes a period longer, so that no stay, trip or gap is cut.
func (s store) wholeEvents(ctx context.Context, from, to time.Time) (time.Time, time.Time, error) {
	for _, sql := range []string{
		`SELECT min(timestamp), max(timestamp + make_interval(secs => stay_duration)) FROM timeline_stays WHERE user_id = @user AND ` + touching("stay_duration"),
		`SELECT min(timestamp), max(timestamp + make_interval(secs => trip_duration)) FROM timeline_trips WHERE user_id = @user AND ` + touching("trip_duration"),
		`SELECT min(start_time), max(end_time) FROM timeline_data_gaps WHERE user_id = @user AND ` + gapTouches,
	} {
		var first, last *time.Time
		if err := s.db.QueryRow(ctx, sql, s.args(from, to)).Scan(&first, &last); err != nil {
			return from, to, err
		}
		if first != nil && first.Before(from) {
			from = *first
		}
		if last != nil && last.After(to) {
			to = *last
		}
	}
	return from, to, nil
}

type facts struct {
	Timezone        *string
	Points          int64
	Sources, Status string // JSON
}

// facts are what helps to find out why a timeline is as it is.
func (s store) facts(ctx context.Context, from, to time.Time) (*facts, error) {
	return pg.One[facts](ctx, s.db, `
		WITH built AS (SELECT max(last_updated) AS at FROM (
			SELECT last_updated FROM timeline_stays WHERE user_id = @user AND `+touching("stay_duration")+`
			UNION ALL SELECT last_updated FROM timeline_trips WHERE user_id = @user AND `+touching("trip_duration")+`) x)
		SELECT u.timezone, (SELECT count(*) FROM gps_points WHERE user_id = @user AND timestamp BETWEEN @from AND @to) AS points,
			(SELECT coalesce(json_agg(json_build_object('source_type', source_type, 'active', active, 'connection_type', connection_type, 'filter_inaccurate_data', filter_inaccurate_data,
				'max_allowed_accuracy_meters', max_allowed_accuracy, 'max_allowed_speed_kmh', max_allowed_speed, 'duplicate_detection_enabled', enable_duplicate_detection,
				'duplicate_detection_threshold_minutes', duplicate_detection_threshold_minutes)), '[]') FROM gps_source_config WHERE user_id = @user)::text AS sources,
			json_build_object(`+pairs(utc("last_built_at", "built.at"))+`,
				'points_received_after_last_build', (SELECT count(*) FROM gps_points WHERE user_id = @user AND timestamp BETWEEN @from AND @to AND created_at > built.at),
				'pending_rebuild', (SELECT json_build_object(`+pairs(utc("rebuild_from", "rebuild_from"))+`, 'failed_attempts', failed_attempts, `+pairs(utc("last_failed_at", "last_failed_at"))+`,
					'last_error', last_error, `+pairs(utc("requested_at", "created_at"))+`) FROM timeline_rebuild_requests WHERE user_id = @user),
				'regeneration_campaigns', (SELECT coalesce(json_agg(json_build_object('campaign_key', campaign_key, 'reason', reason, 'status', status, 'attempts', attempts, 'last_error', last_error,
					`+pairs(utc("completed_at", "completed_at"))+`, `+pairs(utc("created_at", "created_at"))+`)), '[]') FROM (
					SELECT c.campaign_key, c.reason, cu.status, cu.attempts, cu.last_error, cu.completed_at, cu.created_at FROM timeline_regeneration_campaign_users cu
					JOIN timeline_regeneration_campaigns c ON c.id = cu.campaign_id WHERE cu.user_id = @user ORDER BY cu.created_at DESC LIMIT 5) latest))::text AS status
		FROM users u, built WHERE u.id = @user`, s.args(from, to))
}

// debugPoints are like points, with whether they are on the water of a dataset. It is nil when that is not known.
func (s store) debugPoints(ctx context.Context, from, to time.Time, water string, each func(p *point, onWater *bool, number, total int64) error) error {
	total, err := s.count(ctx, from, to)
	if err != nil {
		return err
	}
	args := s.args(from, to)
	args["water"] = water
	rows, err := s.db.Query(ctx, `SELECT p.timestamp, st_y(p.coordinates), st_x(p.coordinates), p.accuracy, p.velocity, p.altitude, p.battery, p.source_type, p.created_at, e.on_water
		FROM gps_points p LEFT JOIN gps_point_environment e ON e.gps_point_id = p.id AND e.environment_dataset_version = @water
		WHERE p.user_id = @user AND p.timestamp BETWEEN @from AND @to AND p.coordinates IS NOT NULL ORDER BY p.timestamp, p.id`, args)
	if err != nil {
		return err
	}
	var p point
	var onWater *bool
	var number int64
	_, err = pgx.ForEachRow(rows, []any{&p.Time, &p.Lat, &p.Lon, &p.Accuracy, &p.Velocity, &p.Altitude, &p.Battery, &p.SourceType, &p.CreatedAt, &onWater}, func() error {
		number++
		return each(&p, onWater, number, total)
	})
	return err
}
