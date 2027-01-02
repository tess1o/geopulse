package notification

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

const columns = `id, source, type, title, message, occurred_at, seen_at, seen_at IS NOT NULL AS seen, delivery_status, object_ref, metadata`

// filter selects notifications; nil is for all.
type filter struct {
	seen   *bool
	source *source
	kind   *notificationType
}

// page returns some notifications, the newest first, and how many there are on all pages.
func (s store) page(ctx context.Context, userID uuid.UUID, f filter, page, size int) (items []Notification, total int64, err error) {
	const where = ` FROM user_notifications WHERE owner_user_id = @user AND in_app_enabled AND (@seen::bool IS NULL OR (seen_at IS NOT NULL) = @seen)
		AND (@source::text IS NULL OR source = @source) AND (@type::text IS NULL OR type = @type)`
	args := pg.Args{"user": userID, "seen": f.seen, "source": f.source, "type": f.kind, "size": size, "offset": int64(page) * int64(size)}
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+where, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	items, err = pg.List[Notification](ctx, s.db, `SELECT `+columns+where+` ORDER BY occurred_at DESC, id DESC LIMIT @size OFFSET @offset`, args)
	return items, total, err
}

func (s store) unread(ctx context.Context, userID uuid.UUID) (count int64, latest *int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*), max(id) FROM user_notifications WHERE owner_user_id = @user AND in_app_enabled AND seen_at IS NULL`,
		pg.Args{"user": userID}).Scan(&count, &latest)
	return count, latest, err
}

func (s store) byKey(ctx context.Context, key string) (*Notification, error) {
	return pg.One[Notification](ctx, s.db, `SELECT `+columns+` FROM user_notifications WHERE dedupe_key = @key`, pg.Args{"key": key})
}

// add does nothing when there is a notification with the same key.
func (s store) add(ctx context.Context, m *Message) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, metadata, dedupe_key, in_app_enabled, delivery_status)
		VALUES (@user, @source, @type, @title, @text, now(), @metadata, @key, @inbox, @status)
		ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`, pg.Args{"user": m.UserID, "source": m.Source, "type": m.Type, "title": m.Title,
		"text": m.Text, "metadata": m.Metadata, "key": m.DedupeKey, "inbox": m.Channel == nil || m.Channel.InAppEnabled, "status": m.status})
	return err
}

func (s store) addForAdmins(ctx context.Context, about string, m *Message) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, object_ref, metadata, dedupe_key)
		SELECT id, @source, @type, @title, @text, now(), @about, @metadata, @key::text || ':admin:' || id FROM users WHERE role = 'ADMIN' AND is_active
		ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
		pg.Args{"source": m.Source, "type": m.Type, "title": m.Title, "text": m.Text, "about": about, "metadata": m.Metadata, "key": m.DedupeKey})
	return err
}

func (s store) addEvent(ctx context.Context, about string, at time.Time, m *Message) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, object_ref, metadata, dedupe_key, delivery_status)
		VALUES (@user, @source, @type, @title, @text, @at, @about, @metadata, @key, @status) ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
		pg.Args{"user": m.UserID, "source": m.Source, "type": m.Type, "title": m.Title, "text": m.Text, "at": at, "about": about, "metadata": m.Metadata, "key": m.DedupeKey, "status": m.status})
	return err
}

func (s store) setDelivery(ctx context.Context, owner uuid.UUID, source, about, status string) error {
	_, err := s.db.Exec(ctx, `UPDATE user_notifications SET delivery_status = @status WHERE owner_user_id = @owner AND source = @source AND object_ref = @about`,
		pg.Args{"owner": owner, "source": source, "about": about, "status": status})
	return err
}

// markSeenAbout is for everything of a source when about is nil.
func (s store) markSeenAbout(ctx context.Context, owner uuid.UUID, source string, about *string, at time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE user_notifications SET seen_at = @at WHERE owner_user_id = @owner AND source = @source AND (@about::text IS NULL OR object_ref = @about) AND seen_at IS NULL`,
		pg.Args{"owner": owner, "source": source, "about": about, "at": at})
	return err
}

// markSeen keeps the time when it was seen before. It returns nil when the user has no such notification.
func (s store) markSeen(ctx context.Context, userID uuid.UUID, id int64, at time.Time) (*Notification, error) {
	return pg.One[Notification](ctx, s.db, `UPDATE user_notifications SET seen_at = coalesce(seen_at, @at) WHERE id = @id AND owner_user_id = @user RETURNING `+columns,
		pg.Args{"id": id, "user": userID, "at": at})
}

func (s store) markAllSeen(ctx context.Context, userID uuid.UUID, at time.Time) (int64, error) {
	result, err := s.db.Exec(ctx, `UPDATE user_notifications SET seen_at = @at WHERE owner_user_id = @user AND seen_at IS NULL`, pg.Args{"user": userID, "at": at})
	return result.RowsAffected(), err
}

func (s store) deleteBefore(ctx context.Context, moment time.Time) (int64, error) {
	result, err := s.db.Exec(ctx, `DELETE FROM user_notifications WHERE occurred_at < @moment`, pg.Args{"moment": moment})
	return result.RowsAffected(), err
}

func (s store) preferences(ctx context.Context, userID uuid.UUID) (*stored, error) {
	row, err := pg.One[struct{ Preferences []byte }](ctx, s.db, `SELECT coalesce(jsonb_strip_nulls(notification_preferences), '{}')::text AS preferences
		FROM users WHERE id = @user`, pg.Args{"user": userID})
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errUserGone
	}
	return parseStored(row.Preferences)
}

func (s store) savePreferences(ctx context.Context, userID uuid.UUID, p *stored) error {
	text, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE users SET notification_preferences = @preferences WHERE id = @user`, pg.Args{"user": userID, "preferences": string(text)})
	return err
}

func (s store) monitored(ctx context.Context) ([]monitored, error) {
	return pg.List[monitored](ctx, s.db, `
		SELECT u.id AS user_id, jsonb_strip_nulls(u.notification_preferences)::text AS preferences, i.opened_at AS since,
			(SELECT max(created_at) FROM gps_points WHERE user_id = u.id) AS last_received
		FROM users u LEFT JOIN incidents i ON i.id = 'gps-health:' || u.id
		WHERE u.is_active AND u.notification_preferences->>'gpsHealthEnabled' = 'true'`, nil)
}

type rewindUser struct {
	ID          uuid.UUID
	Timezone    string
	Preferences []byte
}

// usersWho returns those who have switched a message on.
func (s store) usersWho(ctx context.Context, setting string) ([]rewindUser, error) {
	return pg.List[rewindUser](ctx, s.db, `SELECT id, coalesce(timezone, '') AS timezone, jsonb_strip_nulls(notification_preferences)::text AS preferences
		FROM users WHERE is_active AND notification_preferences->>@setting = 'true'`, pg.Args{"setting": setting})
}

func (s store) hasPoints(ctx context.Context, userID uuid.UUID, from, to time.Time) (found bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gps_points WHERE user_id = @user AND timestamp >= @from AND timestamp < @to)`,
		pg.Args{"user": userID, "from": from, "to": to}).Scan(&found)
	return found, err
}

func (s store) administrators(ctx context.Context) (ids []uuid.UUID, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(array_agg(id), '{}') FROM users WHERE is_active AND role = 'ADMIN'`).Scan(&ids)
	return ids, err
}

func (s store) incidentSince(ctx context.Context, id string) (since *time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT max(opened_at) FROM incidents WHERE id = @id`, pg.Args{"id": id}).Scan(&since)
	return since, err
}

func (s store) openIncident(ctx context.Context, i incident, now time.Time) error {
	_, err := s.db.Exec(ctx, `INSERT INTO incidents (id, type, user_id, opened_at) VALUES (@id, @kind, @user, @now)
		ON CONFLICT (id) DO UPDATE SET opened_at = @now`, pg.Args{"id": i.id, "kind": i.kind, "user": i.userID, "now": now})
	return err
}

func (s store) closeIncident(ctx context.Context, i incident, now time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE incidents SET opened_at = NULL, last_recovered_at = @now WHERE id = @id`, pg.Args{"id": i.id, "now": now})
	return err
}

func (s store) published(ctx context.Context, key string) (known bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_notifications WHERE dedupe_key = @key)`, pg.Args{"key": key}).Scan(&known)
	return known, err
}
