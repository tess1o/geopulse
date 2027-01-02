package mapmatch

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

type trip struct {
	TripID   int64
	Start    time.Time
	Seconds  int64
	Movement string
	Drawn    bool // the user has drawn the way
}

func (t *trip) end() time.Time { return t.Start.Add(time.Duration(max(0, t.Seconds)) * time.Second) }

const tripColumns = `t.id AS trip_id, t.timestamp AS start, t.trip_duration AS seconds, coalesce(t.movement_type, '') AS movement, t.manual_route IS NOT NULL AS drawn`

// wantsRoads tells whether the user wants to see trips on roads.
func (s store) wantsRoads(ctx context.Context, userID uuid.UUID) (wants bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timeline_display_preferences->>'mapMatchingEnabled' = 'true', false) FROM users WHERE id = @user`,
		pg.Args{"user": userID}).Scan(&wants)
	return wants, err
}

// trips returns those of the user in the order of the IDs.
func (s store) trips(ctx context.Context, userID uuid.UUID, ids []int64) ([]trip, error) {
	return pg.List[trip](ctx, s.db, `SELECT `+tripColumns+` FROM timeline_trips t WHERE t.user_id = @user AND t.id = ANY(@ids) ORDER BY array_position(@ids, t.id)`,
		pg.Args{"user": userID, "ids": ids})
}

// tripsAfter returns the next trips up to end.
func (s store) tripsAfter(ctx context.Context, userID uuid.UUID, at time.Time, id int64, end time.Time, limit int) ([]trip, error) {
	return pg.List[trip](ctx, s.db, `SELECT `+tripColumns+` FROM timeline_trips t
		WHERE t.user_id = @user AND (t.timestamp, t.id) > (@at, @id) AND t.timestamp <= @end ORDER BY t.timestamp, t.id LIMIT @limit`,
		pg.Args{"user": userID, "at": at, "id": id, "end": end, "limit": limit})
}

type point struct {
	Time     time.Time
	Lat, Lon float64
	Accuracy *float64
}

func (s store) points(ctx context.Context, userID uuid.UUID, t *trip, maxAccuracy *float64) ([]point, error) {
	return pg.List[point](ctx, s.db, `SELECT timestamp AS time, st_y(coordinates) AS lat, st_x(coordinates) AS lon, accuracy FROM gps_points
		WHERE user_id = @user AND timestamp BETWEEN @start AND @end AND coordinates IS NOT NULL
			AND (@most::float8 IS NULL OR accuracy IS NULL OR accuracy <= @most) ORDER BY timestamp`,
		pg.Args{"user": userID, "start": t.Start, "end": t.end(), "most": maxAccuracy})
}

//openapi:schema MapMatchedPointDTO
type position struct {
	Lon float64 `json:"longitude"`
	Lat float64 `json:"latitude"`
}

// cacheKey is what a result belongs to: not to a trip, because trips are made again when the timeline is rebuilt.
type cacheKey struct {
	userID                                uuid.UUID
	provider, profile, options, inputHash string
}

func (k cacheKey) args() pg.Args {
	return pg.Args{"user": k.userID, "provider": k.provider, "profile": k.profile, "options": k.options, "input": k.inputHash}
}

// result is a trip in the queue, or its way.
type result struct {
	ID            int64
	TripID        *int64
	Status        string
	Source        source
	NextAttemptAt time.Time
	CompletedAt   *time.Time
	LastError     *string
	Ways          *string // JSON
}

const resultColumns = `id, trip_id, status, source, next_attempt_at, completed_at, last_error, matched_segments_json AS ways`

func (s store) find(ctx context.Context, key cacheKey) (*result, error) {
	return pg.One[result](ctx, s.db, `SELECT `+resultColumns+` FROM timeline_trip_path_matches
		WHERE user_id = @user AND provider = @provider AND profile = @profile AND config_hash = @options AND input_hash = @input`, key.args())
}

func (s store) results(ctx context.Context, userID uuid.UUID, ids []int64) ([]result, error) {
	return pg.List[result](ctx, s.db, `SELECT `+resultColumns+` FROM timeline_trip_path_matches WHERE user_id = @user AND id = ANY(@ids) ORDER BY id`, pg.Args{"user": userID, "ids": ids})
}

// queue adds a trip. If there is a result for its points already, that belongs to this trip now.
func (s store) queue(ctx context.Context, key cacheKey, tripID int64, why source) (id int64, err error) {
	args := key.args()
	args["trip"], args["source"], args["priority"] = tripID, why, why.priority()
	err = s.db.QueryRow(ctx, `
		INSERT INTO timeline_trip_path_matches AS m (trip_id, user_id, provider, profile, config_hash, input_hash, status, attempts, next_attempt_at, source, priority, created_at, updated_at)
		VALUES (@trip, @user, @provider, @profile, @options, @input, 'PENDING', 0, now(), @source, @priority, now(), now())
		ON CONFLICT (user_id, provider, profile, config_hash, input_hash) DO UPDATE SET trip_id = excluded.trip_id, priority = greatest(m.priority, excluded.priority),
			source = CASE WHEN excluded.priority > m.priority THEN excluded.source ELSE m.source END, updated_at = now()
		RETURNING id`, args).Scan(&id)
	return id, err
}

// target is a trip that is being matched.
type target struct {
	trip
	ID      int64
	UserID  uuid.UUID
	Profile string
}

// claim takes the next trips from the queue: first those somebody is looking at.
func (s store) claim(ctx context.Context, limit int, automatic, backfill bool) ([]target, error) {
	return pg.List[target](ctx, s.db, `
		WITH next AS (
			SELECT id FROM timeline_trip_path_matches
			WHERE status = 'PENDING' AND next_attempt_at <= now() AND trip_id IS NOT NULL
				AND (source = 'ON_DEMAND' OR source = 'AUTOMATIC' AND @automatic OR source = 'HISTORICAL' AND @backfill)
			ORDER BY priority DESC, created_at FOR UPDATE SKIP LOCKED LIMIT @limit),
		claimed AS (
			UPDATE timeline_trip_path_matches m SET status = 'PROCESSING', locked_at = now(), last_error = NULL, updated_at = now() FROM next WHERE m.id = next.id
			RETURNING m.id, m.user_id, m.profile, m.trip_id AS trip, m.priority, m.created_at)
		SELECT c.id, c.user_id, c.profile, `+tripColumns+` FROM claimed c JOIN timeline_trips t ON t.id = c.trip ORDER BY c.priority DESC, c.created_at`,
		pg.Args{"limit": limit, "automatic": automatic, "backfill": backfill})
}

func (s store) attempt(ctx context.Context, id int64) error {
	return s.exec(ctx, `UPDATE timeline_trip_path_matches SET attempts = attempts + 1, last_attempt_at = now(), updated_at = now() WHERE id = @id`, pg.Args{"id": id})
}

func (s store) matched(ctx context.Context, id int64, ways [][]position) error {
	text, err := json.Marshal(ways)
	if err != nil {
		return err
	}
	return s.exec(ctx, `UPDATE timeline_trip_path_matches SET status = 'MATCHED', matched_segments_json = @ways, completed_at = now(), locked_at = NULL, last_error = NULL,
		updated_at = now() WHERE id = @id`, pg.Args{"id": id, "ways": string(text)})
}

func (s store) skip(ctx context.Context, id int64, reason string) error {
	return s.exec(ctx, `UPDATE timeline_trip_path_matches SET status = 'SKIPPED', last_error = @reason, completed_at = now(), locked_at = NULL, updated_at = now() WHERE id = @id`,
		pg.Args{"id": id, "reason": reason})
}

// fail lets a trip wait longer after each attempt, or gives it up.
func (s store) fail(ctx context.Context, id int64, reason string, again bool, attempts int) error {
	return s.exec(ctx, `UPDATE timeline_trip_path_matches SET last_error = left(@reason, 1000), locked_at = NULL, updated_at = now(),
			status = CASE WHEN @again AND attempts < @most THEN 'PENDING' ELSE 'FAILED' END,
			completed_at = CASE WHEN @again AND attempts < @most THEN completed_at ELSE now() END,
			next_attempt_at = CASE WHEN @again AND attempts < @most THEN now() + make_interval(mins => least(120, greatest(1, attempts * attempts * 5))) ELSE next_attempt_at END
		WHERE id = @id`, pg.Args{"id": id, "reason": reason, "again": again, "most": attempts})
}

func (s store) exec(ctx context.Context, sql string, args pg.Args) error {
	_, err := s.db.Exec(ctx, sql, args)
	return err
}

func (s store) count(ctx context.Context, sql string, args pg.Args) (int64, error) {
	tag, err := s.db.Exec(ctx, sql, args)
	return tag.RowsAffected(), err
}

// recover queues trips again whose work has ended without a result, because the server was stopped.
func (s store) recover(ctx context.Context) (int64, error) {
	return s.count(ctx, `UPDATE timeline_trip_path_matches SET status = 'PENDING', locked_at = NULL, next_attempt_at = now(), last_error = 'Recovered stale processing map-match target', updated_at = now()
		WHERE status = 'PROCESSING' AND locked_at < now() - interval '15 minutes'`, pg.Args{})
}

// retryAll queues all trips again that have no way. What belongs to no trip is deleted, or a later trip with the same points would get it.
func (s store) retryAll(ctx context.Context) (queued, deleted int64, err error) {
	queued, err = s.count(ctx, `UPDATE timeline_trip_path_matches SET status = 'PENDING', attempts = 0, next_attempt_at = now(), locked_at = NULL, completed_at = NULL, last_error = NULL,
		matched_segments_json = NULL, updated_at = now() WHERE status IN ('FAILED', 'SKIPPED') AND trip_id IS NOT NULL`, pg.Args{})
	if err != nil {
		return 0, 0, err
	}
	deleted, err = s.count(ctx, `DELETE FROM timeline_trip_path_matches WHERE status IN ('FAILED', 'SKIPPED') AND trip_id IS NULL`, pg.Args{})
	return queued, deleted, err
}

func (s store) deleteAll(ctx context.Context) (int64, error) {
	return s.count(ctx, `DELETE FROM timeline_trip_path_matches`, pg.Args{})
}

// deleteOld removes results of trips that are gone. While trips of the user are still looked through, one of them may get its result back.
func (s store) deleteOld(ctx context.Context) (int64, error) {
	return s.count(ctx, `DELETE FROM timeline_trip_path_matches m WHERE trip_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM map_matching_reconciliations r WHERE r.user_id = m.user_id AND r.completed_at IS NULL)
		AND (status IN ('MATCHED', 'SKIPPED', 'FAILED') AND coalesce(completed_at, updated_at, created_at) < now() - interval '30 days'
			OR status IN ('PENDING', 'PROCESSING') AND coalesce(updated_at, created_at) < now() - interval '1 hour')`, pg.Args{})
}
