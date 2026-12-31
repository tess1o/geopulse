package mapmatch

import (
	"context"
	"math"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// span is a period in which the trips of a user are looked through, up to a cursor so far.
type span struct {
	ID         int64
	UserID     uuid.UUID
	Source     source
	End        time.Time
	Cursor     time.Time
	CursorTrip int64
	EligibleAt time.Time
	Generation int64 // changes when the period was changed meanwhile
}

// addRange looks through a period, together with what is waiting already.
func (s store) addRange(ctx context.Context, userID uuid.UUID, from, to time.Time, why source) error {
	return s.exec(ctx, `
		INSERT INTO map_matching_reconciliations AS r (user_id, source, range_start, range_end, cursor_at, cursor_trip_id, eligible_at, total_trips, scanned_trips, created_at, updated_at)
		VALUES (@user, @source, @from, @to, @from, 0, now(), (SELECT count(*) FROM timeline_trips WHERE user_id = @user AND timestamp BETWEEN @from AND @to), 0, now(), now())
		ON CONFLICT (user_id, source) DO UPDATE SET
			range_start = least(r.range_start, excluded.range_start), range_end = greatest(r.range_end, excluded.range_end),
			cursor_at = least(r.cursor_at, excluded.range_start), cursor_trip_id = CASE WHEN excluded.range_start <= r.cursor_at THEN 0 ELSE r.cursor_trip_id END,
			total_trips = (SELECT count(*) FROM timeline_trips WHERE user_id = excluded.user_id
				AND timestamp BETWEEN least(r.range_start, excluded.range_start) AND greatest(r.range_end, excluded.range_end)),
			scanned_trips = CASE WHEN excluded.range_start <= r.cursor_at THEN 0 ELSE r.scanned_trips END,
			completed_at = NULL, eligible_at = least(r.eligible_at, excluded.eligible_at), generation = r.generation + 1, updated_at = now()`,
		pg.Args{"user": userID, "source": why, "from": from, "to": to})
}

const everybody = `INSERT INTO map_matching_reconciliations AS r (user_id, source, range_start, range_end, cursor_at, cursor_trip_id, eligible_at, total_trips, scanned_trips, created_at, updated_at)
	SELECT user_id, 'HISTORICAL', min(timestamp), max(timestamp + trip_duration * interval '1 second'), min(timestamp), 0, now(), count(*), 0, now(), now()
	FROM timeline_trips GROUP BY user_id ON CONFLICT (user_id, source) DO UPDATE SET `

// addAll looks through what has not been looked through yet of all timelines.
func (s store) addAll(ctx context.Context) error {
	return s.exec(ctx, everybody+`
		range_start = least(r.range_start, excluded.range_start), range_end = greatest(r.range_end, excluded.range_end),
		cursor_at = CASE WHEN excluded.range_start < r.range_start THEN excluded.range_start ELSE r.cursor_at END,
		cursor_trip_id = CASE WHEN excluded.range_start < r.range_start THEN 0 ELSE r.cursor_trip_id END,
		total_trips = excluded.total_trips,
		scanned_trips = CASE WHEN excluded.range_start < r.range_start THEN 0 ELSE least(r.scanned_trips, excluded.total_trips) END,
		completed_at = CASE WHEN excluded.range_start < r.range_start OR excluded.range_end > r.range_end THEN NULL ELSE r.completed_at END,
		eligible_at = least(r.eligible_at, excluded.eligible_at), generation = r.generation + 1, updated_at = now()`, pg.Args{})
}

// restartAll looks through all timelines again. It returns the number of users.
func (s store) restartAll(ctx context.Context) (int64, error) {
	return s.count(ctx, everybody+`
		range_start = excluded.range_start, range_end = excluded.range_end, cursor_at = excluded.cursor_at, cursor_trip_id = 0, eligible_at = excluded.eligible_at,
		total_trips = excluded.total_trips, scanned_trips = 0, completed_at = NULL, locked_at = NULL, generation = r.generation + 1, updated_at = now()`, pg.Args{})
}

// recount brings the number of trips up to date, and ends periods without any.
func (s store) recount(ctx context.Context) error {
	return s.exec(ctx, `
		UPDATE map_matching_reconciliations r SET total_trips = n.trips, scanned_trips = least(r.scanned_trips, n.trips),
			completed_at = CASE WHEN n.trips = 0 THEN now() END, locked_at = CASE WHEN n.trips > 0 THEN r.locked_at END, updated_at = now()
		FROM (SELECT r.id, count(t.id) AS trips FROM map_matching_reconciliations r
			LEFT JOIN timeline_trips t ON t.user_id = r.user_id AND t.timestamp BETWEEN r.range_start AND r.range_end
			WHERE r.completed_at IS NULL AND r.eligible_at <= now() GROUP BY r.id) n
		WHERE r.id = n.id`, pg.Args{})
}

// claimRange returns nil when nothing is waiting.
func (s store) claimRange(ctx context.Context, automatic, backfill bool) (*span, error) {
	return pg.One[span](ctx, s.db, `
		UPDATE map_matching_reconciliations SET locked_at = now(), updated_at = now() WHERE id = (
			SELECT id FROM map_matching_reconciliations
			WHERE (source = 'AUTOMATIC' AND @automatic OR source = 'HISTORICAL' AND @backfill) AND completed_at IS NULL AND eligible_at <= now()
				AND (locked_at IS NULL OR locked_at < now() - interval '15 minutes')
			ORDER BY source, cursor_at FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id, user_id, source, range_end AS end, cursor_at AS cursor, cursor_trip_id AS cursor_trip, eligible_at, generation`,
		pg.Args{"automatic": automatic, "backfill": backfill})
}

// advance saves how far a period was looked through. If it has been changed meanwhile, that is where the work goes on instead.
func (s store) advance(ctx context.Context, r *span, trips int, done bool) error {
	n, err := s.count(ctx, `UPDATE map_matching_reconciliations SET cursor_at = @cursor, cursor_trip_id = @trip, eligible_at = @eligible, locked_at = NULL, updated_at = now(),
			scanned_trips = CASE WHEN @done THEN total_trips ELSE least(total_trips, scanned_trips + @trips) END, completed_at = CASE WHEN @done THEN now() END
		WHERE id = @id AND generation = @generation`,
		pg.Args{"id": r.ID, "generation": r.Generation, "cursor": r.Cursor, "trip": r.CursorTrip, "eligible": r.EligibleAt, "trips": trips, "done": done})
	if err != nil || n > 0 {
		return err
	}
	return s.release(ctx, r)
}

func (s store) release(ctx context.Context, r *span) error {
	return s.exec(ctx, `UPDATE map_matching_reconciliations SET locked_at = NULL, updated_at = now() WHERE id = @id`, pg.Args{"id": r.ID})
}

const lastTrip = math.MaxInt64 // no trip comes after it at the same time

// state reads all numbers administrators see.
func (s store) state(ctx context.Context, state *State) error {
	d, q, b := &state.Diagnostics, &state.Queue, &state.Backfill
	return s.db.QueryRow(ctx, `SELECT
		(SELECT coalesce(jsonb_object_agg(status, n), '{}') FROM (SELECT status, count(*) AS n FROM timeline_trip_path_matches GROUP BY 1) x),
		(SELECT coalesce(jsonb_object_agg(source, n), '{}') FROM (SELECT source, count(*) AS n FROM timeline_trip_path_matches GROUP BY 1) x),
		(SELECT coalesce(jsonb_object_agg(source, n), '{}') FROM (SELECT source, count(*) AS n FROM map_matching_reconciliations WHERE completed_at IS NULL GROUP BY 1) x),
		(SELECT min(created_at) FROM timeline_trip_path_matches WHERE status IN ('PENDING', 'PROCESSING')),
		greatest((SELECT max(updated_at) FROM timeline_trip_path_matches), max(updated_at)),
		count(*) FILTER (WHERE completed_at IS NULL), min(cursor_at) FILTER (WHERE completed_at IS NULL), min(eligible_at) FILTER (WHERE completed_at IS NULL),
		coalesce(sum(total_trips) FILTER (WHERE source = 'HISTORICAL'), 0)::bigint, coalesce(sum(least(scanned_trips, total_trips)) FILTER (WHERE source = 'HISTORICAL'), 0)::bigint,
		count(*) FILTER (WHERE source = 'HISTORICAL'), count(*) FILTER (WHERE source = 'HISTORICAL' AND completed_at IS NOT NULL)
		FROM map_matching_reconciliations`, pg.Args{}).
		Scan(&d.ByStatus, &d.BySource, &d.RangesBySource, &q.Oldest, &state.Worker.LastActivity, &d.Ranges, &d.OldestCursor, &d.NextEligible,
			&b.TotalTrips, &b.ScannedTrips, &b.TotalUsers, &b.CompletedUsers)
}
