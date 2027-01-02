package friend

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// friends leaves out the live location of those who do not share it.
func (s store) friends(ctx context.Context, userID uuid.UUID) ([]Friend, error) {
	return pg.List[Friend](ctx, s.db, `
		SELECT f.user_id, f.friend_id, u.email, coalesce(u.full_name, '') AS full_name, coalesce(u.avatar, '') AS avatar,
			st_x(gps.coordinates) AS last_longitude, st_y(gps.coordinates) AS last_latitude, gps.timestamp AS last_seen, gps.battery AS last_battery,
			gps.accuracy AS last_accuracy, activity.type AS latest_activity_type, coalesce(activity.seconds, 0) AS latest_activity_duration_seconds,
			coalesce(p.share_live_location, false) AS friend_shares_live_location, coalesce(p.share_timeline, false) AS friend_shares_timeline
		FROM user_friends f
		JOIN users u ON u.id = f.friend_id
		LEFT JOIN user_friend_permissions p ON p.user_id = f.friend_id AND p.friend_id = f.user_id
		LEFT JOIN LATERAL (SELECT timestamp, coordinates, battery, accuracy FROM gps_points
			WHERE user_id = f.friend_id AND p.share_live_location ORDER BY timestamp DESC LIMIT 1) gps ON true
		LEFT JOIN LATERAL (SELECT * FROM (
			(SELECT 'STAY' AS type, timestamp, stay_duration AS seconds FROM timeline_stays WHERE user_id = f.friend_id ORDER BY timestamp DESC LIMIT 1)
			UNION ALL
			(SELECT 'TRIP', timestamp, trip_duration FROM timeline_trips WHERE user_id = f.friend_id ORDER BY timestamp DESC LIMIT 1)) latest
			WHERE p.share_live_location ORDER BY timestamp DESC, type DESC LIMIT 1) activity ON true
		WHERE f.user_id = @user ORDER BY f.id`, pg.Args{"user": userID})
}

// connect makes two users friends of each other.
func (s store) connect(ctx context.Context, a, b uuid.UUID) error {
	_, err := s.db.Exec(ctx, `INSERT INTO user_friends (user_id, friend_id, created_at) VALUES (@a, @b, now()), (@b, @a, now()) ON CONFLICT DO NOTHING`,
		pg.Args{"a": a, "b": b})
	return err
}

// disconnect returns false when they are not friends.
func (s store) disconnect(ctx context.Context, a, b uuid.UUID) (bool, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM user_friends WHERE user_id = @a AND friend_id = @b OR user_id = @b AND friend_id = @a`, pg.Args{"a": a, "b": b})
	return tag.RowsAffected() > 0, err
}

// permissions returns nil when they are not friends.
func (s store) permissions(ctx context.Context, userID, friendID uuid.UUID) (*Permissions, error) {
	return pg.One[Permissions](ctx, s.db, selectPermissions+` AND f.friend_id = @friend`, pg.Args{"user": userID, "friend": friendID})
}

const selectPermissions = `
	SELECT f.user_id, f.friend_id, coalesce(p.share_timeline, false) AS share_timeline, coalesce(p.share_live_location, false) AS share_live_location
	FROM user_friends f LEFT JOIN user_friend_permissions p ON p.user_id = f.user_id AND p.friend_id = f.friend_id
	WHERE f.user_id = @user`

// changedPermissions returns those of friends for whom something was chosen. The others share nothing.
func (s store) changedPermissions(ctx context.Context, userID uuid.UUID) ([]Permissions, error) {
	return pg.List[Permissions](ctx, s.db, selectPermissions+` AND p.id IS NOT NULL ORDER BY p.id`, pg.Args{"user": userID})
}

func (s store) share(ctx context.Context, userID, friendID uuid.UUID, timeline, location *bool) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_friend_permissions AS p (user_id, friend_id, share_timeline, share_live_location, created_at, updated_at)
		VALUES (@user, @friend, coalesce(@timeline::bool, false), coalesce(@location::bool, false), now(), now())
		ON CONFLICT (user_id, friend_id) DO UPDATE SET share_timeline = coalesce(@timeline::bool, p.share_timeline),
			share_live_location = coalesce(@location::bool, p.share_live_location), updated_at = now()`,
		pg.Args{"user": userID, "friend": friendID, "timeline": timeline, "location": location})
	return err
}

func (s store) deletePermissions(ctx context.Context, a, b uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM user_friend_permissions WHERE user_id = @a AND friend_id = @b OR user_id = @b AND friend_id = @a`,
		pg.Args{"a": a, "b": b})
	return err
}

// sharesLocation tells whether an owner is a friend of a viewer and lets them see where they are.
func (s store) sharesLocation(ctx context.Context, owner, viewer uuid.UUID) (shares bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_friends f
		JOIN user_friend_permissions p ON p.user_id = f.friend_id AND p.friend_id = f.user_id AND p.share_live_location
		WHERE f.user_id = @viewer AND f.friend_id = @owner)`, pg.Args{"owner": owner, "viewer": viewer}).Scan(&shares)
	return shares, err
}

//openapi:schema GpsTelemetryDisplayDTO
type telemetryValue struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Value string  `json:"value"`
	Unit  *string `json:"unit"`
	Type  string  `json:"type"`
}

//openapi:schema GpsPointPathPointDTO
type Point struct {
	ID                    int64            `json:"id"`
	Longitude             float64          `json:"longitude"`
	Latitude              float64          `json:"latitude"`
	Timestamp             time.Time        `json:"timestamp"`
	Accuracy              *float64         `json:"accuracy"`
	Altitude              *float64         `json:"altitude"`
	Velocity              *float64         `json:"velocity"`
	UserID                uuid.UUID        `json:"userId"`
	SourceType            *string          `json:"sourceType"`
	TelemetryGpsData      []telemetryValue `json:"telemetryGpsData" db:"-"` // always null: friends do not see it
	TelemetryCurrentPopup []telemetryValue `json:"telemetryCurrentPopup" db:"-"`
}

const pointColumns = `g.id, st_x(g.coordinates) AS longitude, st_y(g.coordinates) AS latitude, g.timestamp, g.accuracy, g.altitude, g.velocity, g.user_id, g.source_type`

func (s store) latestPoint(ctx context.Context, userID uuid.UUID) (*Point, error) {
	return pg.One[Point](ctx, s.db, `SELECT `+pointColumns+` FROM gps_points g WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1`, pg.Args{"user": userID})
}

// trails returns the points of friends who share their location, from some minutes before the latest of each until that
// one. They are ordered by friend and time.
func (s store) trails(ctx context.Context, userID uuid.UUID, minutes int) ([]Point, error) {
	return pg.List[Point](ctx, s.db, `
		SELECT `+pointColumns+` FROM user_friends f
		JOIN user_friend_permissions p ON p.user_id = f.friend_id AND p.friend_id = f.user_id AND p.share_live_location
		CROSS JOIN LATERAL (SELECT max(timestamp) AS time FROM gps_points WHERE user_id = f.friend_id AND timestamp <= now()) latest
		JOIN gps_points g ON g.user_id = f.friend_id AND g.timestamp BETWEEN latest.time - make_interval(mins => @minutes) AND latest.time
		WHERE f.user_id = @user ORDER BY g.user_id, g.timestamp, g.id`, pg.Args{"user": userID, "minutes": minutes})
}

//openapi:schema UserSearchDTO
type Candidate struct {
	UserID   uuid.UUID `json:"userId"`
	Email    string    `json:"email"`
	FullName string    `json:"fullName"`
	Avatar   string    `json:"avatar"`
}

func (s store) candidates(ctx context.Context, userID uuid.UUID, text string) ([]Candidate, error) {
	return pg.List[Candidate](ctx, s.db, `
		SELECT u.id AS user_id, u.email, coalesce(u.full_name, '') AS full_name, coalesce(u.avatar, '') AS avatar FROM users u
		WHERE (strpos(lower(u.email), lower(@text)) > 0 OR strpos(lower(u.full_name), lower(@text)) > 0) AND u.id <> @user
		  AND NOT EXISTS (SELECT 1 FROM user_friends f WHERE f.user_id = @user AND f.friend_id = u.id)
		  AND NOT EXISTS (SELECT 1 FROM friend_invitations i WHERE i.status = 'PENDING' AND (i.sender_id, i.receiver_id) IN ((@user, u.id), (u.id, @user)))
		ORDER BY u.email LIMIT 20`, pg.Args{"user": userID, "text": text})
}

const selectInvitations = `
	SELECT i.id, i.sender_id, s.email AS sender_name, i.receiver_id, r.email AS receiver_name, i.status AS invitation_status
	FROM friend_invitations i JOIN users s ON s.id = i.sender_id JOIN users r ON r.id = i.receiver_id `

func (s store) received(ctx context.Context, userID uuid.UUID) ([]Invitation, error) {
	return pg.List[Invitation](ctx, s.db, selectInvitations+`WHERE i.receiver_id = @user AND i.status = 'PENDING' ORDER BY i.id`, pg.Args{"user": userID})
}

func (s store) sent(ctx context.Context, userID uuid.UUID) ([]Invitation, error) {
	return pg.List[Invitation](ctx, s.db, selectInvitations+`WHERE i.sender_id = @user AND i.status = 'PENDING' ORDER BY i.id`, pg.Args{"user": userID})
}

func (s store) invitation(ctx context.Context, id int64) (*Invitation, error) {
	return pg.One[Invitation](ctx, s.db, selectInvitations+`WHERE i.id = @id`, pg.Args{"id": id})
}

func (s store) lockInvitation(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `SELECT 1 FROM friend_invitations WHERE id = @id FOR UPDATE`, pg.Args{"id": id})
	return err
}

// lockPair lets nobody else invite one of them to the other until the transaction ends.
func (s store) lockPair(ctx context.Context, a, b uuid.UUID) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(least(@a::uuid, @b::uuid)::text || greatest(@a::uuid, @b::uuid)::text, 0))`,
		pg.Args{"a": a, "b": b})
	return err
}

func (s store) hasPending(ctx context.Context, a, b uuid.UUID) (found bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM friend_invitations WHERE status = 'PENDING'
		AND (sender_id, receiver_id) IN ((@a, @b), (@b, @a)))`, pg.Args{"a": a, "b": b}).Scan(&found)
	return found, err
}

func (s store) insertInvitation(ctx context.Context, from, to uuid.UUID) (id int64, err error) {
	err = s.db.QueryRow(ctx, `INSERT INTO friend_invitations (sender_id, receiver_id, status, sent_at) VALUES (@from, @to, 'PENDING', now()) RETURNING id`,
		pg.Args{"from": from, "to": to}).Scan(&id)
	return id, err
}

func (s store) setStatus(ctx context.Context, id int64, status string) error {
	_, err := s.db.Exec(ctx, `UPDATE friend_invitations SET status = @status WHERE id = @id`, pg.Args{"id": id, "status": status})
	return err
}
