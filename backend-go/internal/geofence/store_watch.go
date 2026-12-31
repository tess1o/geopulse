package geofence

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const mostAttempts = 5

// lockWatched returns whether anybody watches a user. Until the transaction ends, others wait who want to look at points of the same user.
func (s store) lockWatched(ctx context.Context, userID uuid.UUID) (bool, error) {
	done, err := s.db.Exec(ctx, `SELECT FROM geofence_rule_subjects a WHERE subject_user_id = $1 AND EXISTS (SELECT 1 FROM geofence_rules WHERE id = a.rule_id AND status = 'ACTIVE')
		ORDER BY rule_id FOR UPDATE`, userID)
	return done.RowsAffected() > 0, err
}

// watchedRule is a rule with what is known about one of its subjects. Everything is nil before the first point.
type watchedRule struct {
	ID                               int64
	Name                             string
	OwnerID, SubjectID               uuid.UUID
	Subject                          string
	North, East, South, West         float64
	Enter, Leave                     bool
	Cooldown                         int
	EnterTemplate, LeaveTemplate     *int64
	Timezone, DateFormat, TimeFormat string // of the owner
	Inside, ToldInside               *bool
	ChangedAt, ToldAt, PointTime     *time.Time
	PointID                          *int64
}

// watching returns the active rules about a user. Friends are watched as long as they share where they are.
func (s store) watching(ctx context.Context, userID uuid.UUID) ([]watchedRule, error) {
	return pg.List[watchedRule](ctx, s.db, `
		SELECT r.id, r.name, r.owner_user_id AS owner_id, u.id AS subject_id, coalesce(nullif(btrim(u.full_name), ''), u.email) AS subject,
			greatest(r.north_east_lat, r.south_west_lat) AS north, greatest(r.north_east_lon, r.south_west_lon) AS east,
			least(r.north_east_lat, r.south_west_lat) AS south, least(r.north_east_lon, r.south_west_lon) AS west,
			r.monitor_enter AS enter, r.monitor_leave AS leave, r.cooldown_seconds AS cooldown, r.enter_template_id AS enter_template, r.leave_template_id AS leave_template,
			coalesce(o.timezone, '') AS timezone, coalesce(o.ui_preferences->>'dateFormat', '') AS date_format, coalesce(o.ui_preferences->>'timeFormat', '') AS time_format,
			s.current_inside AS inside, s.last_notified_inside AS told_inside, s.last_transition_at AS changed_at, s.last_notified_at AS told_at,
			p.timestamp AS point_time, s.last_point_id AS point_id
		FROM geofence_rule_subjects a JOIN geofence_rules r ON r.id = a.rule_id AND r.status = 'ACTIVE' JOIN users u ON u.id = a.subject_user_id JOIN users o ON o.id = r.owner_user_id
		LEFT JOIN geofence_rule_state s ON s.rule_id = r.id AND s.subject_user_id = u.id
		LEFT JOIN gps_points p ON p.id = s.last_point_id
		WHERE a.subject_user_id = @user AND `+mayBeWatched("u.id", "r.owner_user_id")+` ORDER BY r.id`, pg.Args{"user": userID})
}

func (s store) saveState(ctx context.Context, r *watchedRule, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO geofence_rule_state (rule_id, subject_user_id, current_inside, last_point_id, last_transition_at, last_notified_at, last_notified_inside, updated_at)
		VALUES (@rule, @user, @inside, @point, @changed, @told, @toldInside, now())
		ON CONFLICT (rule_id, subject_user_id) DO UPDATE SET current_inside = excluded.current_inside, last_point_id = excluded.last_point_id,
			last_transition_at = excluded.last_transition_at, last_notified_at = excluded.last_notified_at, last_notified_inside = excluded.last_notified_inside, updated_at = now()`,
		pg.Args{"rule": r.ID, "user": userID, "inside": r.Inside, "point": r.PointID, "changed": r.ChangedAt, "told": r.ToldAt, "toldInside": r.ToldInside})
	return err
}

// templateFor returns the template a rule has selected, or the default one of its owner. Templates that are switched off do not count.
func (s store) templateFor(ctx context.Context, owner uuid.UUID, selected *int64, kind Kind) (*Template, error) {
	return pg.One[Template](ctx, s.db, selectTemplates+` AND enabled AND (id = @selected OR CASE @kind::text WHEN 'ENTER' THEN default_for_enter ELSE default_for_leave END)
		ORDER BY id = @selected DESC NULLS LAST, updated_at DESC LIMIT 1`, pg.Args{"user": owner, "selected": selected, "kind": kind})
}

type newEvent struct {
	rule        *watchedRule
	point       Point
	template    *int64
	kind        Kind
	title, text string
	delivery    Delivery
}

func (s store) insertEvent(ctx context.Context, e *newEvent) (id int64, err error) {
	err = s.db.QueryRow(ctx, `
		INSERT INTO geofence_events (owner_user_id, subject_user_id, rule_id, template_id, point_id, event_type, occurred_at, title, message, delivery_status, delivered_at, last_delivery_error,
			subject_display_name)
		VALUES (@owner, @subject, @rule, @template, @point, @kind, @at, @title, @text, @delivery::text, CASE WHEN @delivery::text = 'SKIPPED' THEN now() END,
			CASE WHEN @delivery::text = 'SKIPPED' THEN 'No enabled template configured for external delivery' END, @name) RETURNING id`,
		pg.Args{"owner": e.rule.OwnerID, "subject": e.rule.SubjectID, "rule": e.rule.ID, "template": e.template, "point": e.point.ID, "kind": e.kind, "at": e.point.Time,
			"title": e.title, "text": e.text, "delivery": e.delivery, "name": e.rule.Subject}).Scan(&id)
	return id, err
}

// delivery is an event that has to be sent, with where it goes.
type delivery struct {
	ID       int64
	OwnerID  uuid.UUID
	Title    string
	Text     string
	Attempts int
	Enabled  bool

	Mode                        string
	Destination, ConfigKey, Tag string
}

func (d *delivery) route() apprise.Route {
	return apprise.Route{Mode: apprise.Mode(d.Mode), URLs: d.Destination, ConfigKey: d.ConfigKey, Tag: d.Tag}
}

func (d *delivery) hasRoute() bool {
	return (&Template{Enabled: d.Enabled, Mode: apprise.Mode(d.Mode), Destination: &d.Destination, ConfigKey: trimmed(d.ConfigKey)}).hasRoute()
}

func (s store) pending(ctx context.Context) ([]delivery, error) {
	return pg.List[delivery](ctx, s.db, `
		SELECT e.id, e.owner_user_id AS owner_id, coalesce(e.title, '') AS title, e.message AS text, e.delivery_attempts AS attempts, coalesce(t.enabled, false) AS enabled,
			coalesce(t.external_routing_mode, 'URLS') AS mode, coalesce(t.destination, '') AS destination, coalesce(t.apprise_config_key, '') AS config_key, coalesce(t.apprise_tag, '') AS tag
		FROM geofence_events e LEFT JOIN notification_templates t ON t.id = e.template_id AND t.user_id = e.owner_user_id
		WHERE e.delivery_status = 'PENDING' AND e.delivery_attempts < @most ORDER BY e.created_at, e.id LIMIT 100`, pg.Args{"most": mostAttempts})
}

func (s store) delivered(ctx context.Context, id int64, status Delivery, failure string, attempts int) error {
	_, err := s.db.Exec(ctx, `UPDATE geofence_events SET delivery_status = @status::text, delivery_attempts = delivery_attempts + @attempts, last_delivery_error = nullif(@failure, ''),
		delivered_at = CASE WHEN @status::text IN ('SENT', 'SKIPPED') THEN now() ELSE delivered_at END WHERE id = @id`,
		pg.Args{"id": id, "status": status, "failure": failure, "attempts": attempts})
	return err
}

func (s store) deleteOld(ctx context.Context, days int) (int64, error) {
	done, err := s.db.Exec(ctx, `DELETE FROM geofence_events WHERE occurred_at < now() - $1 * interval '1 day'`, days)
	return done.RowsAffected(), err
}
