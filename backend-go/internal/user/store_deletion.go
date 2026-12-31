package user

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

const selectDeletions = `SELECT user_id, user_email, requested_by, requested_at, status, phase, deleted_gps_points, attempts, last_error, completed_at, revision
	FROM user_deletions `

func (s store) deletion(ctx context.Context, id uuid.UUID) (*Deletion, error) {
	return pg.One[Deletion](ctx, s.db, selectDeletions+`WHERE user_id = @id`, pg.Args{"id": id})
}

func (s store) lockDeletion(ctx context.Context, id uuid.UUID) (*Deletion, error) {
	return pg.One[Deletion](ctx, s.db, selectDeletions+`WHERE user_id = @id FOR UPDATE`, pg.Args{"id": id})
}

// claimDeletion returns the deletion that is due for longest, and holds it until the transaction ends.
func (s store) claimDeletion(ctx context.Context) (*Deletion, error) {
	return pg.One[Deletion](ctx, s.db, selectDeletions+`WHERE status IN ('QUEUED', 'RUNNING') AND next_attempt_at <= now()
		ORDER BY requested_at LIMIT 1 FOR UPDATE SKIP LOCKED`, nil)
}

// saveDeletion saves what has changed. Nobody works on it before the delay is over.
func (s store) saveDeletion(ctx context.Context, d *Deletion, delay time.Duration) error {
	_, err := s.db.Exec(ctx, `
		UPDATE user_deletions SET status = @status, phase = @phase, deleted_gps_points = @points, attempts = @attempts, last_error = @error,
			completed_at = @completed, revision = revision + 1, next_attempt_at = now() + make_interval(secs => @delay) WHERE user_id = @id`,
		pg.Args{"id": d.UserID, "status": d.Status, "phase": d.Phase, "points": d.DeletedGpsPoints, "attempts": d.Attempts, "error": d.LastError,
			"completed": d.CompletedAt, "delay": delay.Seconds()})
	return err
}

// queueDeletion lets the user be deleted in the background, and removes at once what others could still use to act for
// them or see them.
func (s store) queueDeletion(ctx context.Context, id uuid.UUID, email string, by uuid.UUID) error {
	if _, err := s.db.Exec(ctx, `
		INSERT INTO user_deletions (user_id, user_email, requested_by, status) VALUES (@id, @email, @by, 'QUEUED')
		ON CONFLICT (user_id) DO UPDATE SET user_email = excluded.user_email, requested_by = excluded.requested_by, requested_at = now(),
			status = 'QUEUED', phase = NULL, deleted_gps_points = 0, attempts = 0, next_attempt_at = now(), last_error = NULL,
			completed_at = NULL, revision = 0`, pg.Args{"id": id, "email": email, "by": by}); err != nil {
		return err
	}
	return s.each(ctx, id,
		`DELETE FROM user_api_tokens WHERE user_id = @id`,
		`DELETE FROM gps_source_config WHERE user_id = @id`,
		`DELETE FROM user_oidc_connections WHERE user_id = @id`,
		`DELETE FROM mobile_auth_codes WHERE user_id = @id`,
		`DELETE FROM shared_link WHERE user_id = @id`,
		`DELETE FROM user_friend_permissions WHERE user_id = @id OR friend_id = @id`,
		`DELETE FROM user_friends WHERE user_id = @id OR friend_id = @id`,
		`DELETE FROM friend_invitations WHERE sender_id = @id OR receiver_id = @id`)
}

// each runs statements about one user.
func (s store) each(ctx context.Context, id uuid.UUID, statements ...string) error {
	for _, sql := range statements {
		if _, err := s.db.Exec(ctx, sql, pg.Args{"id": id}); err != nil {
			return err
		}
	}
	return nil
}

// tryLockUser does not wait for whoever holds the row of the user.
func (s store) tryLockUser(ctx context.Context, id uuid.UUID) (free, exists bool, err error) {
	err = s.db.QueryRow(ctx, `WITH free AS (SELECT id FROM users WHERE id = @id FOR UPDATE SKIP LOCKED)
		SELECT EXISTS (SELECT 1 FROM free), EXISTS (SELECT 1 FROM users WHERE id = @id)`, pg.Args{"id": id}).Scan(&free, &exists)
	return free, exists, err
}

func (s store) lockUser(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `SELECT 1 FROM users WHERE id = @id FOR UPDATE`, pg.Args{"id": id})
	return err
}

// stopWorkFor makes jobs leave the user alone. One that builds the coverage map notices it with its next write.
func (s store) stopWorkFor(ctx context.Context, id uuid.UUID) error {
	return s.each(ctx, id,
		`UPDATE users SET is_active = false, timeline_status = 'DELETING', coverage_enabled = false WHERE id = @id`,
		`UPDATE coverage_state SET tracking = false, processing_token = NULL WHERE user_id = @id`)
}

// deleteRows deletes some rows of a user, or all when most is 0, and returns how many.
func (s store) deleteRows(ctx context.Context, step step, id uuid.UUID, most int) (int64, error) {
	sql := `DELETE FROM ` + step.table + ` WHERE ` + step.user + ` = @id`
	if most > 0 { // an array lets PostgreSQL find rows by ctid without a join
		sql = `DELETE FROM ` + step.table + ` WHERE ` + step.key + ` = ANY(ARRAY(SELECT ` + step.key + ` FROM ` + step.table +
			` WHERE ` + step.user + ` = @id LIMIT @most))`
	}
	tag, err := s.db.Exec(ctx, sql, pg.Args{"id": id, "most": most})
	return tag.RowsAffected(), err
}

// deleteUser deletes the user, and what does not go with them by itself. Invitations that they have accepted are kept.
func (s store) deleteUser(ctx context.Context, id uuid.UUID) error {
	return s.each(ctx, id,
		`DELETE FROM geofence_rule_state WHERE subject_user_id = @id`,
		`DELETE FROM favorite_locations WHERE user_id = @id`,
		`DELETE FROM coverage_dirty_months WHERE user_id = @id`,
		`DELETE FROM coverage_state WHERE user_id = @id`,
		`DELETE FROM user_api_tokens WHERE user_id = @id`,
		`DELETE FROM gps_source_config WHERE user_id = @id`,
		`DELETE FROM shared_link WHERE user_id = @id`,
		`DELETE FROM user_friends WHERE user_id = @id OR friend_id = @id`,
		`DELETE FROM friend_invitations WHERE sender_id = @id OR receiver_id = @id`,
		`UPDATE user_invitations SET used_by = NULL WHERE used_by = @id`,
		`DELETE FROM user_invitations WHERE created_by = @id`,
		`DELETE FROM users WHERE id = @id`)
}

// keepAdministrator fails when nobody could manage the installation without this user. It needs the lock.
func (s store) keepAdministrator(ctx context.Context, id uuid.UUID) error {
	var last bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM users WHERE id = @id AND role = 'ADMIN' AND is_active) AND NOT EXISTS (
			SELECT 1 FROM users u WHERE u.id <> @id AND u.role = 'ADMIN' AND u.is_active
			  AND NOT EXISTS (SELECT 1 FROM user_deletions d WHERE d.user_id = u.id AND d.status <> 'COMPLETED'))`, pg.Args{"id": id}).Scan(&last)
	if err == nil && last {
		err = problem.BadRequest("ADMIN_USER_UPDATE_INVALID", "At least one active administrator must remain")
	}
	return err
}
