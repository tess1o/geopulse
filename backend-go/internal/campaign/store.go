package campaign

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// affected are the users with points after the campaign begins.
const affected = ` FROM users u WHERE EXISTS (SELECT 1 FROM gps_points p WHERE p.user_id = u.id AND p.timestamp >= @from)`

func (s store) countAffected(ctx context.Context, from time.Time) (count int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*)`+affected, pg.Args{"from": from}).Scan(&count)
	return count, err
}

// create returns nil when there is a campaign with this key.
func (s store) create(ctx context.Context, key string, from time.Time, reason string, by uuid.UUID) (*uuid.UUID, error) {
	created, err := pg.One[struct{ ID uuid.UUID }](ctx, s.db, `
		INSERT INTO timeline_regeneration_campaigns (campaign_key, affected_from, reason, source, created_by)
		VALUES (@key, @from, @reason, 'ADMIN', @by) ON CONFLICT (campaign_key) DO NOTHING RETURNING id`,
		pg.Args{"key": key, "from": from, "reason": reason, "by": by})
	if created == nil {
		return nil, err
	}
	return &created.ID, err
}

const campaigns = `
	SELECT c.id, c.campaign_key, c.affected_from, c.reason, c.source, c.status, c.created_at, c.updated_at, c.completed_at, n.*
	FROM timeline_regeneration_campaigns c, LATERAL (
		SELECT count(*) AS total_users, count(*) FILTER (WHERE status = 'PENDING') AS pending_users,
			count(*) FILTER (WHERE status = 'RUNNING') AS running_users, count(*) FILTER (WHERE status = 'COMPLETED') AS completed_users,
			count(*) FILTER (WHERE status = 'FAILED') AS failed_users, count(*) FILTER (WHERE status = 'SKIPPED') AS skipped_users
		FROM timeline_regeneration_campaign_users WHERE campaign_id = c.id) n`

func (s store) list(ctx context.Context) ([]Campaign, error) {
	return pg.List[Campaign](ctx, s.db, campaigns+` ORDER BY c.created_at DESC, c.id`, nil)
}

func (s store) active(ctx context.Context) ([]Campaign, error) {
	return pg.List[Campaign](ctx, s.db, campaigns+` WHERE c.status = 'ACTIVE' ORDER BY c.created_at, c.id`, nil)
}

func (s store) get(ctx context.Context, id uuid.UUID) (*Campaign, error) {
	return pg.One[Campaign](ctx, s.db, campaigns+` WHERE c.id = @id`, pg.Args{"id": id})
}

// users returns those for whom the campaign failed, or those who are being rebuilt or wait for another attempt.
func (s store) users(ctx context.Context, id uuid.UUID, failed bool) ([]User, error) {
	return pg.List[User](ctx, s.db, `
		SELECT c.id, c.user_id, u.email, coalesce(u.full_name, '') AS full_name, c.status, c.job_id, c.attempts, c.last_error, c.next_attempt_at, c.claimed_at,
			c.started_at, c.completed_at, c.updated_at
		FROM timeline_regeneration_campaign_users c JOIN users u ON u.id = c.user_id
		WHERE c.campaign_id = @id AND CASE WHEN @failed THEN c.status = 'FAILED'
			ELSE c.status = 'RUNNING' OR c.status = 'PENDING' AND (c.attempts > 0 OR c.last_error IS NOT NULL) END
		ORDER BY c.updated_at DESC, c.id`, pg.Args{"id": id, "failed": failed})
}

// enqueue adds users who have points of the affected time by now.
func (s store) enqueue(ctx context.Context, c *Campaign) (int64, error) {
	tag, err := s.db.Exec(ctx, `INSERT INTO timeline_regeneration_campaign_users (campaign_id, user_id, status) SELECT @id, u.id, 'PENDING'`+affected+`
		ON CONFLICT (campaign_id, user_id) DO NOTHING`, pg.Args{"id": c.ID, "from": c.AffectedFrom})
	return tag.RowsAffected(), err
}

// announce tells all users of a campaign about it, each only once.
func (s store) announce(ctx context.Context, id uuid.UUID) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, object_ref, metadata, dedupe_key, created_at)
		SELECT u.user_id, 'TIMELINE', 'TIMELINE_REGENERATION_REQUIRED', 'Timeline refresh scheduled', c.reason, now(), c.id::text,
			jsonb_build_object('campaignId', c.id::text, 'campaignKey', c.campaign_key, 'affectedFrom', c.affected_from, 'targetRoute', '/app/timeline/jobs'),
			concat('timeline-regeneration-campaign:', c.id, ':user:', u.user_id), now()
		FROM timeline_regeneration_campaign_users u JOIN timeline_regeneration_campaigns c ON c.id = u.campaign_id
		WHERE c.id = @id ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`, pg.Args{"id": id})
	return tag.RowsAffected(), err
}

// refresh updates the numbers of a campaign, and completes it when nobody is left.
func (s store) refresh(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `
		UPDATE timeline_regeneration_campaigns c SET total_users = n.total, completed_users = n.completed, failed_users = n.failed, skipped_users = n.skipped,
			status = CASE WHEN n.finished THEN 'COMPLETED' ELSE c.status END, completed_at = CASE WHEN n.finished THEN now() ELSE c.completed_at END,
			updated_at = now()
		FROM (SELECT k.status = 'ACTIVE' AND count(*) FILTER (WHERE u.status NOT IN ('COMPLETED', 'SKIPPED')) = 0 AS finished,
				count(u.id) AS total, count(*) FILTER (WHERE u.status = 'COMPLETED') AS completed,
				count(*) FILTER (WHERE u.status = 'FAILED') AS failed, count(*) FILTER (WHERE u.status = 'SKIPPED') AS skipped
			FROM timeline_regeneration_campaigns k LEFT JOIN timeline_regeneration_campaign_users u ON u.campaign_id = k.id
			WHERE k.id = @id GROUP BY k.id) n
		WHERE c.id = @id`, pg.Args{"id": id})
	return err
}

// retryFailed also makes a completed campaign active again.
func (s store) retryFailed(ctx context.Context, id uuid.UUID) (int64, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE timeline_regeneration_campaign_users SET status = 'PENDING', attempts = 0, job_id = NULL, last_error = NULL, next_attempt_at = NULL,
			completed_at = NULL, updated_at = now() WHERE campaign_id = $1 AND status = 'FAILED'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return 0, err
	}
	_, err = s.db.Exec(ctx, `UPDATE timeline_regeneration_campaigns SET status = 'ACTIVE', completed_at = NULL, updated_at = now() WHERE id = $1`, id)
	return tag.RowsAffected(), err
}

// claim is the rebuild for one user.
type claim struct {
	ID           int64
	CampaignID   uuid.UUID
	CampaignKey  string
	UserID       uuid.UUID
	AffectedFrom time.Time
	Attempts     int
}

// next marks a user who is due as running, or returns nil. Somebody whose timeline is being rebuilt by the Java backend is not due.
func (s store) next(ctx context.Context, maxAttempts int) (*claim, error) {
	return pg.One[claim](ctx, s.db, `
		WITH candidate AS (
			SELECT u.id FROM timeline_regeneration_campaign_users u JOIN timeline_regeneration_campaigns c ON c.id = u.campaign_id
			JOIN users p ON p.id = u.user_id
			WHERE c.status = 'ACTIVE' AND u.status IN ('PENDING', 'FAILED') AND u.attempts < @most
				AND (u.next_attempt_at IS NULL OR u.next_attempt_at <= now()) AND p.timeline_status = 'IDLE'
			ORDER BY c.created_at, u.created_at, u.id LIMIT 1 FOR UPDATE OF u SKIP LOCKED)
		UPDATE timeline_regeneration_campaign_users u SET status = 'RUNNING', attempts = u.attempts + 1, claimed_at = now(),
			started_at = coalesce(u.started_at, now()), completed_at = NULL, last_error = NULL, next_attempt_at = NULL, updated_at = now()
		FROM candidate, timeline_regeneration_campaigns c WHERE u.id = candidate.id AND c.id = u.campaign_id
		RETURNING u.id, u.campaign_id, c.campaign_key, u.user_id, c.affected_from, u.attempts`, pg.Args{"most": maxAttempts})
}

func (s store) setJob(ctx context.Context, id int64, job uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_regeneration_campaign_users SET job_id = $2, updated_at = now() WHERE id = $1`, id, job)
	return err
}

func (s store) complete(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_regeneration_campaign_users SET status = 'COMPLETED', completed_at = now(), updated_at = now(),
		last_error = NULL, next_attempt_at = NULL WHERE id = $1`, id)
	return err
}

// fail records an error. Without a next attempt the user has failed.
func (s store) fail(ctx context.Context, id int64, message string, next *time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_regeneration_campaign_users SET status = CASE WHEN @next::timestamptz IS NULL THEN 'FAILED' ELSE 'PENDING' END,
		last_error = left(@message, 2000), next_attempt_at = @next, completed_at = CASE WHEN @next::timestamptz IS NULL THEN now() ELSE completed_at END, updated_at = now()
		WHERE id = @id`, pg.Args{"id": id, "message": message, "next": next})
	return err
}

// wait is for a user whose timeline is busy. That is no failure, so the attempt does not count.
func (s store) wait(ctx context.Context, id int64, reason string, next time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_regeneration_campaign_users SET status = 'PENDING', attempts = greatest(attempts - 1, 0), last_error = @reason,
		next_attempt_at = @next, updated_at = now() WHERE id = @id`, pg.Args{"id": id, "reason": reason, "next": next})
	return err
}

type running struct {
	ID    int64
	JobID *uuid.UUID
}

func (s store) runningSince(ctx context.Context, before time.Time) ([]running, error) {
	return pg.List[running](ctx, s.db, `SELECT id, job_id FROM timeline_regeneration_campaign_users WHERE status = 'RUNNING' AND claimed_at < @before`,
		pg.Args{"before": before})
}

// interrupted puts users whose rebuild has ended with the server back into the queue, or gives up after the last attempt.
func (s store) interrupted(ctx context.Context, ids []int64, maxAttempts int) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_regeneration_campaign_users SET status = CASE WHEN attempts >= @most THEN 'FAILED' ELSE 'PENDING' END,
		last_error = 'Timeline regeneration was interrupted, for example by a backend restart', next_attempt_at = NULL,
		completed_at = CASE WHEN attempts >= @most THEN now() END, updated_at = now()
		WHERE id = ANY(@ids) AND status = 'RUNNING'`, pg.Args{"ids": ids, "most": maxAttempts})
	return err
}

// giveUp fails users who wait but have no attempts left. They would keep the campaign, and their timeline on hold, for ever.
func (s store) giveUp(ctx context.Context, maxAttempts int) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_regeneration_campaign_users u SET status = 'FAILED', last_error = coalesce(u.last_error, 'No attempts left'),
		next_attempt_at = NULL, completed_at = now(), updated_at = now()
		FROM timeline_regeneration_campaigns c WHERE c.id = u.campaign_id AND c.status = 'ACTIVE' AND u.status = 'PENDING' AND u.attempts >= $1`, maxAttempts)
	return err
}
