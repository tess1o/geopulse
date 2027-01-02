package coverage

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// store has the coverage of one user: tiles for each month (coverage_tile_months), their sums (coverage_tiles), the months to be made again
// (coverage_dirty_months, which triggers on gps_points fill), and the state (coverage_state).
type store struct {
	db     pg.DB
	userID uuid.UUID
}

// cursor is a point. The points up to it are in the tiles.
type cursor struct {
	Timestamp time.Time
	ID        *int64 // nil in old states: all points of that time
}

// phase is what a run does.
//
//openapi:schema CoverageProgressPhase
type phase string

const (
	waiting     phase = "WAITING" // for others to end
	planning    phase = "PLANNING"
	rebuilding  phase = "REBUILDING"
	appending   phase = "APPENDING"
	updatingMap phase = "UPDATING_MAP"
)

// state is nil in the database for users who never had coverage. That is the same as this one with only New.
type state struct {
	Enabled            bool // the user wants coverage
	New                bool // there is no state yet, or changes of the points are not tracked
	Processing         bool
	StartedAt          *time.Time
	FullBuildRequested bool
	SumsOutdated       bool // the tiles of all time are not complete until they are made again
	Timestamp          *time.Time
	PointID            *int64
	Phase              *phase
	Month              *time.Time
	MonthsLeft         int64
	HasTiles           bool
	Revision           int64
	FailedAt           *time.Time
	FailedPhase        *phase
	FailedMonth        *time.Time
}

// state returns nil when there is no such user.
func (s store) state(ctx context.Context) (*state, error) {
	return pg.One[state](ctx, s.db, `
		SELECT u.coverage_enabled AS enabled, NOT coalesce(c.tracking, false) AS new, coalesce(c.processing, false) AS processing, c.processing_started_at AS started_at,
			coalesce(c.full_build_requested, false) AS full_build_requested, coalesce(c.rollup_rebuild_needed, false) AS sums_outdated,
			c.last_processed AS timestamp, c.last_processed_point_id AS point_id, c.progress_phase AS phase, c.progress_month AS month,
			(SELECT count(*) FROM coverage_dirty_months d WHERE d.user_id = u.id) AS months_left,
			EXISTS (SELECT 1 FROM coverage_tiles t WHERE t.user_id = u.id) AS has_tiles, coalesce(c.revision, 0) AS revision,
			c.last_failure_at AS failed_at, c.last_failure_phase AS failed_phase, c.last_failure_month AS failed_month
		FROM users u LEFT JOIN coverage_state c ON c.user_id = u.id WHERE u.id = @user`, pg.Args{"user": s.userID})
}

func (st *state) cursor() *cursor {
	if st.Timestamp == nil {
		return nil
	}
	return &cursor{*st.Timestamp, st.PointID}
}

func (s store) enabled(ctx context.Context) (on bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce((SELECT coverage_enabled FROM users WHERE id = @user), false)`, pg.Args{"user": s.userID}).Scan(&on)
	return on, err
}

func (s store) enable(ctx context.Context, on bool) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET coverage_enabled = @on, updated_at = now() WHERE id = @user`, pg.Args{"user": s.userID, "on": on})
	return err
}

// requestFullBuild is kept until a run does it. With onlyNew it does nothing for users whose changes are tracked.
func (s store) requestFullBuild(ctx context.Context, onlyNew bool) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO coverage_state (user_id, full_build_requested, updated_at) VALUES (@user, true, now())
		ON CONFLICT (user_id) DO UPDATE SET full_build_requested = true, updated_at = now() WHERE NOT (@onlyNew AND coverage_state.tracking)`, pg.Args{"user": s.userID, "onlyNew": onlyNew})
	return err
}

// begin takes the right to change the tiles and returns the token of the run, or nil when another run has it. Each transaction of a run ends with a
// statement that needs the token, so a run that has lost it changes nothing.
func (s store) begin(ctx context.Context) (*uuid.UUID, error) {
	token := uuid.New()
	done, err := s.db.Exec(ctx, `
		INSERT INTO coverage_state (user_id, updated_at, processing, processing_started_at, processing_token) VALUES (@user, now(), true, now(), @token)
		ON CONFLICT (user_id) DO UPDATE SET processing = true, processing_started_at = now(), processing_token = excluded.processing_token,
			progress_phase = NULL, progress_month = NULL, updated_at = now()
		WHERE NOT coverage_state.processing`, pg.Args{"user": s.userID, "token": token})
	if err != nil || done.RowsAffected() == 0 {
		return nil, err
	}
	return &token, nil
}

// end keeps what a run did when it failed, and forgets the last failure otherwise.
func (s store) end(ctx context.Context, token uuid.UUID, failed bool) error {
	_, err := s.db.Exec(ctx, `
		UPDATE coverage_state SET processing = false, processing_started_at = NULL, processing_token = NULL,
			last_failure_at = CASE WHEN @failed THEN now() END, last_failure_phase = CASE WHEN @failed THEN progress_phase END,
			last_failure_month = CASE WHEN @failed THEN progress_month END, progress_phase = NULL, progress_month = NULL, updated_at = now()
		WHERE user_id = @user AND processing_token = @token`, pg.Args{"user": s.userID, "token": token, "failed": failed})
	return err
}

// endAll is for runs that ended with the server.
func endAll(ctx context.Context, db pg.DB) (runs int64, err error) {
	done, err := db.Exec(ctx, `UPDATE coverage_state SET processing = false, processing_started_at = NULL, processing_token = NULL, progress_phase = NULL, progress_month = NULL, updated_at = now() WHERE processing`)
	return done.RowsAffected(), err
}

// lease is a store for a run. Its methods fail with errLost when another run has taken over.
type lease struct {
	store
	token uuid.UUID
}

func (l lease) exec(ctx context.Context, sql string, args pg.Args) error {
	args["user"], args["token"] = l.userID, l.token
	done, err := l.db.Exec(ctx, sql, args)
	if err == nil && done.RowsAffected() == 0 {
		return errLost
	}
	return err
}

// setPhase shows what the run does next; nil is nothing yet.
func (l lease) setPhase(ctx context.Context, p *phase) error {
	return l.exec(ctx, `UPDATE coverage_state SET progress_phase = @phase, progress_month = NULL, updated_at = now() WHERE user_id = @user AND processing_token = @token`, pg.Args{"phase": p})
}

// startMonth decides as well whether there are so many months that the tiles of all time are made once at the end, not after each month: that would
// read the months of a busy tile every time.
func (l lease) startMonth(ctx context.Context, month time.Time) error {
	return l.exec(ctx, `
		UPDATE coverage_state SET progress_phase = 'REBUILDING', progress_month = @month::date,
			rollup_rebuild_needed = rollup_rebuild_needed OR (SELECT count(*) FROM coverage_dirty_months WHERE user_id = @user) > @most, updated_at = now()
		WHERE user_id = @user AND processing_token = @token`, pg.Args{"month": month, "most": maxSingleMonths})
}

// plan marks all months with points or tiles, and moves the cursor to the newest point. It is one statement, so that a point stored meanwhile cannot be
// before the cursor in a month that is not marked. From then on the triggers mark what changes before the cursor.
func (l lease) plan(ctx context.Context) error {
	return l.exec(ctx, `
		WITH newest AS (
			SELECT gp.timestamp, gp.id
			FROM gps_points gp
			WHERE gp.user_id = @user
			  AND gp.timestamp IS NOT NULL
			  AND gp.coordinates IS NOT NULL
			  AND (gp.accuracy IS NULL OR gp.accuracy <= 50)
			ORDER BY gp.timestamp DESC, gp.id DESC
			LIMIT 1
		),
		oldest AS (
			SELECT gp.timestamp
			FROM gps_points gp
			WHERE gp.user_id = @user
			  AND gp.timestamp IS NOT NULL
			  AND gp.coordinates IS NOT NULL
			  AND (gp.accuracy IS NULL OR gp.accuracy <= 50)
			ORDER BY gp.timestamp, gp.id
			LIMIT 1
		),
		months AS (
			SELECT CAST(m AS date) AS month
			FROM oldest, newest,
				 generate_series(date_trunc('month', oldest.timestamp AT TIME ZONE 'UTC'),
								 date_trunc('month', newest.timestamp AT TIME ZONE 'UTC'),
								 INTERVAL '1 month') AS m
			UNION
			SELECT DISTINCT t.month FROM coverage_tile_months t WHERE t.user_id = @user
		),
		marked AS (
			INSERT INTO coverage_dirty_months (user_id, month, version)
			SELECT @user::uuid, month, nextval('coverage_dirty_seq')
			FROM months
			ORDER BY month
			ON CONFLICT (user_id, month) DO UPDATE SET version = EXCLUDED.version
			RETURNING 1
		)
		UPDATE coverage_state SET
			last_processed = (SELECT timestamp FROM newest),
			last_processed_point_id = (SELECT id FROM newest),
			tracking = true,
			full_build_requested = false,
			rollup_rebuild_needed = true,
			updated_at = NOW()
		WHERE user_id = @user AND processing_token = @token`, pg.Args{})
}

// commit is the last statement of a transaction. It moves the cursor unless that is nil.
func (l lease) commit(ctx context.Context, to *cursor, changed, rebuilt bool) error {
	args := pg.Args{"changed": changed, "rebuilt": rebuilt, "moved": to != nil, "last": nil, "lastID": nil}
	if to != nil {
		args["last"], args["lastID"] = to.Timestamp, to.ID
	}
	return l.exec(ctx, `
		UPDATE coverage_state SET last_processed = CASE WHEN @moved THEN @last::timestamptz ELSE last_processed END,
			last_processed_point_id = CASE WHEN @moved THEN @lastID::bigint ELSE last_processed_point_id END,
			rollup_rebuild_needed = rollup_rebuild_needed AND NOT @rebuilt, revision = revision + CASE WHEN @changed THEN 1 ELSE 0 END, updated_at = now()
		WHERE user_id = @user AND processing_token = @token`, args)
}

// markedMonth is one to be made again. Its version changes when it is marked again meanwhile.
type markedMonth struct {
	Month   time.Time
	Version int64
}

// nextMonth returns nil when no month is marked.
func (s store) nextMonth(ctx context.Context) (*markedMonth, error) {
	return pg.One[markedMonth](ctx, s.db, `SELECT month, version FROM coverage_dirty_months WHERE user_id = @user ORDER BY month LIMIT 1`, pg.Args{"user": s.userID})
}

// marked returns the month as it is marked now, or nil.
func (s store) marked(ctx context.Context, month time.Time) (*markedMonth, error) {
	return pg.One[markedMonth](ctx, s.db, `SELECT month, version FROM coverage_dirty_months WHERE user_id = @user AND month = @month::date`, pg.Args{"user": s.userID, "month": month})
}

func (s store) unmark(ctx context.Context, m *markedMonth) error {
	_, err := s.db.Exec(ctx, `DELETE FROM coverage_dirty_months WHERE user_id = @user AND month = @month::date AND version = @version`, pg.Args{"user": s.userID, "month": m.Month, "version": m.Version})
	return err
}

// setWorkMem ends with the transaction.
func (s store) setWorkMem(ctx context.Context, size string) error {
	_, err := s.db.Exec(ctx, `SELECT set_config('work_mem', @size, true)`, pg.Args{"size": size})
	return err
}

// pending are the users for whom a run would do something. Looking for a new point is one step into an index for each user; LIMIT 1 keeps the planner
// from reading the points of all of them.
func pending(ctx context.Context, db pg.DB) ([]uuid.UUID, error) {
	users, err := pg.List[struct{ ID uuid.UUID }](ctx, db, `
		SELECT u.id
		FROM users u
		LEFT JOIN coverage_state cs ON cs.user_id = u.id
		LEFT JOIN LATERAL (
			SELECT 1 AS found
			FROM gps_points gp
			WHERE gp.user_id = u.id
			  AND (gp.timestamp, gp.id) > (COALESCE(cs.last_processed, CAST('-infinity' AS timestamptz)),
										   COALESCE(cs.last_processed_point_id, -1))
			  AND gp.coordinates IS NOT NULL
			  AND (gp.accuracy IS NULL OR gp.accuracy <= 50)
			ORDER BY gp.timestamp, gp.id
			LIMIT 1
		) new_point ON true
		WHERE u.is_active = true
		  AND u.coverage_enabled = true
		  AND (new_point.found IS NOT NULL
			   OR cs.user_id IS NULL
			   OR NOT cs.tracking
			   OR cs.full_build_requested
			   OR cs.rollup_rebuild_needed
			   OR EXISTS (SELECT 1 FROM coverage_dirty_months d WHERE d.user_id = u.id))
		  AND (cs.processing IS NULL OR cs.processing = false)
		ORDER BY u.id`, nil)
	ids := make([]uuid.UUID, len(users))
	for i := range users {
		ids[i] = users[i].ID
	}
	return ids, err
}
