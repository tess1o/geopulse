package geofence

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// mayBeWatched is a condition: users may watch themselves, and friends who show them where they are now.
func mayBeWatched(subject, owner string) string {
	return `(` + subject + ` = ` + owner + ` OR EXISTS (SELECT 1 FROM user_friends f WHERE f.user_id = ` + owner + ` AND f.friend_id = ` + subject + `)
		AND EXISTS (SELECT 1 FROM user_friend_permissions p WHERE p.user_id = ` + subject + ` AND p.friend_id = ` + owner + ` AND p.share_live_location))`
}

const selectRules = `
	SELECT r.id, r.name, r.owner_user_id AS owner_id, r.north_east_lat AS north, r.north_east_lon AS east, r.south_west_lat AS south, r.south_west_lon AS west,
		r.monitor_enter AS enter, r.monitor_leave AS leave, r.cooldown_seconds AS cooldown, r.enter_template_id AS enter_template, r.leave_template_id AS leave_template,
		r.status, r.created_at, r.updated_at, coalesce((SELECT jsonb_agg(jsonb_build_object('userId', u.id, 'displayName', n.name) ORDER BY lower(n.name), u.id)
			FROM geofence_rule_subjects a JOIN users u ON u.id = a.subject_user_id CROSS JOIN LATERAL (SELECT coalesce(nullif(btrim(u.full_name), ''), u.email) AS name) n
			WHERE a.rule_id = r.id), '[]') AS subjects
	FROM geofence_rules r WHERE r.owner_user_id = @owner`

func (s store) rules(ctx context.Context, owner uuid.UUID) ([]Rule, error) {
	return pg.List[Rule](ctx, s.db, selectRules+` ORDER BY r.updated_at DESC, r.id DESC`, pg.Args{"owner": owner})
}

func (s store) rule(ctx context.Context, owner uuid.UUID, id int64) (*Rule, error) {
	return pg.One[Rule](ctx, s.db, selectRules+` AND r.id = @id`, pg.Args{"owner": owner, "id": id})
}

func (s store) lockRule(ctx context.Context, owner uuid.UUID, id int64) error {
	_, err := s.db.Exec(ctx, `SELECT FROM geofence_rules WHERE owner_user_id = $1 AND id = $2 FOR NO KEY UPDATE`, owner, id)
	return err
}

func (v *RuleValues) args() pg.Args {
	return pg.Args{"name": v.Name, "north": v.North, "east": v.East, "south": v.South, "west": v.West, "enter": v.Enter, "leave": v.Leave, "cooldown": v.Cooldown,
		"enterTemplate": v.EnterTemplate, "leaveTemplate": v.LeaveTemplate, "status": v.Status}
}

func (s store) insertRule(ctx context.Context, owner uuid.UUID, v *RuleValues) (id int64, err error) {
	args := v.args()
	args["owner"] = owner
	delete(args, "status")
	err = s.db.QueryRow(ctx, `INSERT INTO geofence_rules (owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds,
		enter_template_id, leave_template_id) VALUES (@owner, @name, @north, @east, @south, @west, @enter, @leave, @cooldown, @enterTemplate, @leaveTemplate) RETURNING id`, args).Scan(&id)
	return id, err
}

// updateRule leaves a rule alone when nothing is different, because the latest change comes first in the list.
func (s store) updateRule(ctx context.Context, id int64, v *RuleValues) error {
	args := v.args()
	args["id"] = id
	_, err := s.db.Exec(ctx, `UPDATE geofence_rules SET name = coalesce(@name, name), north_east_lat = coalesce(@north, north_east_lat), north_east_lon = coalesce(@east, north_east_lon),
		south_west_lat = coalesce(@south, south_west_lat), south_west_lon = coalesce(@west, south_west_lon), monitor_enter = coalesce(@enter, monitor_enter),
		monitor_leave = coalesce(@leave, monitor_leave), cooldown_seconds = coalesce(@cooldown, cooldown_seconds), status = coalesce(@status, status),
		enter_template_id = @enterTemplate, leave_template_id = @leaveTemplate, updated_at = now()
		WHERE id = @id AND (name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds, status, enter_template_id, leave_template_id)
			IS DISTINCT FROM (coalesce(@name, name), coalesce(@north, north_east_lat), coalesce(@east, north_east_lon), coalesce(@south, south_west_lat), coalesce(@west, south_west_lon),
				coalesce(@enter, monitor_enter), coalesce(@leave, monitor_leave), coalesce(@cooldown, cooldown_seconds), coalesce(@status, status), @enterTemplate, @leaveTemplate)`, args)
	return err
}

// setSubjects keeps what is known about those who stay.
func (s store) setSubjects(ctx context.Context, ruleID int64, users []uuid.UUID) error {
	for _, statement := range []string{
		`DELETE FROM geofence_rule_state WHERE rule_id = @rule AND subject_user_id <> ALL(@users)`,
		`DELETE FROM geofence_rule_subjects WHERE rule_id = @rule AND subject_user_id <> ALL(@users)`,
		`INSERT INTO geofence_rule_subjects (rule_id, subject_user_id) SELECT @rule, unnest(@users::uuid[]) ON CONFLICT DO NOTHING`,
	} {
		if _, err := s.db.Exec(ctx, statement, pg.Args{"rule": ruleID, "users": users}); err != nil {
			return err
		}
	}
	return nil
}

func (s store) deleteRule(ctx context.Context, owner uuid.UUID, id int64) (bool, error) {
	done, err := s.db.Exec(ctx, `DELETE FROM geofence_rules WHERE owner_user_id = $1 AND id = $2`, owner, id)
	return done.RowsAffected() > 0, err
}

// mayWatch tells whether the owner may watch all of these users. Those who are known are watched already.
func (s store) mayWatch(ctx context.Context, owner uuid.UUID, users, known []uuid.UUID) (ok bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM unnest(@users::uuid[]) AS wanted(id) WHERE id <> ALL(@known) AND NOT `+mayBeWatched("wanted.id", "@owner::uuid")+`)`,
		pg.Args{"users": users, "known": known, "owner": owner}).Scan(&ok)
	return ok, err
}

func (s store) ownsTemplates(ctx context.Context, owner uuid.UUID, ids ...*int64) (ok bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM unnest(@ids::bigint[]) AS wanted(id) WHERE id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM notification_templates t WHERE t.id = wanted.id AND t.user_id = @owner))`, pg.Args{"ids": ids, "owner": owner}).Scan(&ok)
	return ok, err
}

const selectEvents = `
	SELECT e.id, e.rule_id, r.name AS rule_name, e.subject_user_id AS subject_id, coalesce(nullif(btrim(e.subject_display_name), ''), nullif(btrim(u.full_name), ''), u.email) AS subject,
		e.event_type AS kind, e.occurred_at, e.title, e.message AS text, e.delivery_status AS delivery, e.delivery_attempts AS attempts, e.last_delivery_error AS failure, e.delivered_at,
		e.point_id, st_y(p.coordinates) AS lat, st_x(p.coordinates) AS lon, e.seen_at, e.seen_at IS NOT NULL AS seen
	FROM geofence_events e JOIN geofence_rules r ON r.id = e.rule_id JOIN users u ON u.id = e.subject_user_id LEFT JOIN gps_points p ON p.id = e.point_id
	WHERE e.owner_user_id = @owner`

func (s store) event(ctx context.Context, owner uuid.UUID, id int64) (*Event, error) {
	return pg.One[Event](ctx, s.db, selectEvents+` AND e.id = @id`, pg.Args{"owner": owner, "id": id})
}

// Search is what somebody wants to see of their events. After is an ID: later events, the oldest first.
type Search struct {
	Page, Size int
	SortBy     string // a column
	Ascending  bool
	Unread     bool
	From, To   *time.Time
	Subjects   []uuid.UUID
	Kinds      []Kind
	After      *int64
}

func (s store) events(ctx context.Context, owner uuid.UUID, q *Search) (events []Event, total int64, err error) {
	args := pg.Args{"owner": owner, "unread": q.Unread, "from": q.From, "to": q.To, "subjects": q.Subjects, "kinds": q.Kinds, "after": q.After}
	const matches = ` AND (NOT @unread OR e.seen_at IS NULL) AND (@from::timestamptz IS NULL OR e.occurred_at >= @from) AND (@to::timestamptz IS NULL OR e.occurred_at <= @to)
		AND (@subjects::uuid[] IS NULL OR e.subject_user_id = ANY(@subjects)) AND (@kinds::text[] IS NULL OR e.event_type = ANY(@kinds)) AND (@after::bigint IS NULL OR e.id > @after)`
	if err = s.db.QueryRow(ctx, `SELECT count(*) FROM geofence_events e WHERE e.owner_user_id = @owner`+matches, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := ` ORDER BY e.id`
	if q.After == nil {
		direction := ` DESC`
		if q.Ascending {
			direction = ` ASC`
		}
		order = ` ORDER BY e.` + q.SortBy + direction + `, e.id DESC`
	}
	args["size"], args["skip"] = q.Size, int64(q.Page)*int64(q.Size)
	events, err = pg.List[Event](ctx, s.db, selectEvents+matches+order+` LIMIT @size OFFSET @skip`, args)
	return events, total, err
}

func (s store) unread(ctx context.Context, owner uuid.UUID) (n int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM geofence_events WHERE owner_user_id = $1 AND seen_at IS NULL`, owner).Scan(&n)
	return n, err
}

func (s store) markAllSeen(ctx context.Context, owner uuid.UUID, at time.Time) (int64, error) {
	done, err := s.db.Exec(ctx, `UPDATE geofence_events SET seen_at = $2 WHERE owner_user_id = $1 AND seen_at IS NULL`, owner, at)
	return done.RowsAffected(), err
}

const selectTemplates = `
	SELECT id, name, destination, external_routing_mode AS mode, apprise_config_key AS config_key, apprise_tag AS tag, title_template AS title, body_template AS body,
		default_for_enter AS for_enter, default_for_leave AS for_leave, enabled, send_in_app AS in_app, created_at, updated_at
	FROM notification_templates WHERE user_id = @user`

func (s store) templates(ctx context.Context, userID uuid.UUID) ([]Template, error) {
	return pg.List[Template](ctx, s.db, selectTemplates+` ORDER BY updated_at DESC, id DESC`, pg.Args{"user": userID})
}

func (s store) template(ctx context.Context, userID uuid.UUID, id int64) (*Template, error) {
	return pg.One[Template](ctx, s.db, selectTemplates+` AND id = @id`, pg.Args{"user": userID, "id": id})
}

// lockTemplates lets changes of the same user wait for each other, because only one template can be the default.
func (s store) lockTemplates(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('notification_templates'), hashtext($1::text))`, userID.String())
	return err
}

func (s store) clearDefaults(ctx context.Context, userID uuid.UUID, except int64, enter, leave bool) error {
	_, err := s.db.Exec(ctx, `UPDATE notification_templates SET default_for_enter = default_for_enter AND NOT @enter, default_for_leave = default_for_leave AND NOT @leave, updated_at = now()
		WHERE user_id = @user AND id <> @except AND (default_for_enter AND @enter OR default_for_leave AND @leave)`, pg.Args{"user": userID, "except": except, "enter": enter, "leave": leave})
	return err
}

func (s store) saveTemplate(ctx context.Context, userID uuid.UUID, t *Template) (id int64, err error) {
	args := pg.Args{"user": userID, "name": t.Name, "destination": t.Destination, "mode": t.Mode, "key": t.ConfigKey, "tag": t.Tag, "title": t.Title, "body": t.Body,
		"enter": t.ForEnter, "leave": t.ForLeave, "enabled": t.Enabled, "inApp": t.InApp}
	statement := `INSERT INTO notification_templates (user_id, name, destination, external_routing_mode, apprise_config_key, apprise_tag, title_template, body_template,
			default_for_enter, default_for_leave, enabled, send_in_app, updated_at)
		VALUES (@user, @name, @destination, @mode, @key, @tag, @title, @body, @enter, @leave, @enabled, @inApp, clock_timestamp()) RETURNING id` // later than those that are no default any more
	if t.ID != 0 {
		args["id"] = t.ID
		statement = `UPDATE notification_templates SET name = @name, destination = @destination, external_routing_mode = @mode, apprise_config_key = @key, apprise_tag = @tag,
				title_template = @title, body_template = @body, default_for_enter = @enter, default_for_leave = @leave, enabled = @enabled, send_in_app = @inApp,
				updated_at = clock_timestamp()
			WHERE user_id = @user AND id = @id RETURNING id`
	}
	err = s.db.QueryRow(ctx, statement, args).Scan(&id)
	return id, err
}

func (s store) deleteTemplate(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	done, err := s.db.Exec(ctx, `DELETE FROM notification_templates WHERE user_id = $1 AND id = $2`, userID, id)
	return done.RowsAffected() > 0, err
}

// Events keeps the events in line with the notifications about them. All of it runs in the transaction that changes the
// notification.
type Events struct{}

func (Events) MarkSeen(ctx context.Context, tx pg.DB, ownerID uuid.UUID, eventID int64, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE geofence_events SET seen_at = @at WHERE owner_user_id = @owner AND id = @id AND seen_at IS NULL`,
		pg.Args{"owner": ownerID, "id": eventID, "at": at})
	return err
}

func (Events) MarkAllSeen(ctx context.Context, tx pg.DB, ownerID uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE geofence_events SET seen_at = @at WHERE owner_user_id = @owner AND seen_at IS NULL`, pg.Args{"owner": ownerID, "at": at})
	return err
}

// CreateDefaultTemplates gives a new user the notifications for entering and leaving a geofence.
func CreateDefaultTemplates(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO notification_templates (user_id, name, destination, title_template, body_template, default_for_enter, default_for_leave,
			enabled, send_in_app, created_at, updated_at)
		SELECT @user, name, '', 'Geofence Alert: {{geofenceName}}',
			'{{subjectName}} {{eventVerb}} {{geofenceName}} at {{timestamp}} ({{lat}}, {{lon}})', enter, NOT enter, true, true, now(), now()
		FROM (VALUES ('In-App Enter (Default)', true), ('In-App Leave (Default)', false)) t (name, enter)`, pg.Args{"user": userID})
	return err
}
