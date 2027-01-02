package share

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// kind is what a link shows.
type kind string

const (
	live          kind = "LIVE_LOCATION"
	timelineShare kind = "TIMELINE"
)

// Link is a link that shows something of a user.
type Link struct {
	ID                  uuid.UUID
	UserID              uuid.UUID
	SharedBy            string // the name of the user
	Name                *string
	ExpiresAt           *time.Time
	Password            *string // its hash
	ShowHistory         bool
	HistoryHours        int
	CreatedAt           *time.Time
	Views               int
	Type                kind
	Start, End          *time.Time // of a timeline
	ShowCurrentLocation bool
	ShowPhotos          bool
	ShowNotes           bool
	AlbumID             *string // in Immich, to show only its photos
	TileURL, StyleURL   *string
	RenderMode          renderMode
}

const selectLinks = `
	SELECT l.id, l.user_id, coalesce(u.full_name, u.email) AS shared_by, l.name, l.expires_at, l.password, coalesce(l.show_history, false) AS show_history,
		coalesce(l.history_hours, 0) AS history_hours, l.created_at, coalesce(l.view_count, 0) AS views, l.share_type AS type, l.start_date AS start, l.end_date AS "end",
		coalesce(l.show_current_location, false) AS show_current_location, coalesce(l.show_photos, false) AS show_photos, l.show_notes, l.immich_album_id AS album_id,
		l.custom_map_tile_url AS tile_url, l.custom_map_style_url AS style_url, l.map_render_mode AS render_mode
	FROM shared_link l JOIN users u ON u.id = l.user_id `

const isActive = ` (expires_at IS NULL OR expires_at > now()) `

func (s store) all(ctx context.Context, userID uuid.UUID) ([]Link, error) {
	return pg.List[Link](ctx, s.db, selectLinks+`WHERE l.user_id = @user ORDER BY l.created_at DESC, l.id`, pg.Args{"user": userID})
}

// owned returns nil when the user has no such link.
func (s store) owned(ctx context.Context, userID, id uuid.UUID) (*Link, error) {
	return pg.One[Link](ctx, s.db, selectLinks+`WHERE l.id = @id AND l.user_id = @user`, pg.Args{"id": id, "user": userID})
}

// active returns nil when the link does not exist or has expired.
func (s store) active(ctx context.Context, id uuid.UUID) (*Link, error) {
	return pg.One[Link](ctx, s.db, selectLinks+`WHERE l.id = @id AND`+isActive, pg.Args{"id": id})
}

func (s store) lockOwner(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('shared links of ' || @user::text, 0))`, pg.Args{"user": userID})
	return err
}

func (s store) countActive(ctx context.Context, userID uuid.UUID, of kind) (count int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM shared_link WHERE user_id = @user AND share_type = @type AND`+isActive, pg.Args{"user": userID, "type": of}).Scan(&count)
	return count, err
}

func (l *Link) args() pg.Args {
	return pg.Args{"id": l.ID, "user": l.UserID, "name": l.Name, "expires": l.ExpiresAt, "password": l.Password, "history": l.ShowHistory, "hours": l.HistoryHours, "type": l.Type,
		"start": l.Start, "end": l.End, "current": l.ShowCurrentLocation, "photos": l.ShowPhotos, "notes": l.ShowNotes, "album": l.AlbumID, "tiles": l.TileURL, "style": l.StyleURL, "mode": l.RenderMode}
}

func (s store) insert(ctx context.Context, userID uuid.UUID, l *Link) error {
	l.ID, l.UserID = uuid.New(), userID
	return s.db.QueryRow(ctx, `
		INSERT INTO shared_link (id, user_id, name, expires_at, password, show_history, history_hours, share_type, start_date, end_date, show_current_location, show_photos, show_notes,
			immich_album_id, custom_map_tile_url, custom_map_style_url, map_render_mode, view_count, created_at)
		VALUES (@id, @user, @name, @expires, @password, @history, @hours, @type, @start, @end, @current, @photos, @notes, @album, @tiles, @style, @mode, 0, now())
		RETURNING created_at`, l.args()).Scan(&l.CreatedAt)
}

func (s store) update(ctx context.Context, l *Link) (bool, error) {
	done, err := s.db.Exec(ctx, `
		UPDATE shared_link SET name = @name, expires_at = @expires, password = @password, show_history = @history, history_hours = @hours, share_type = @type, start_date = @start, end_date = @end,
			show_current_location = @current, show_photos = @photos, show_notes = @notes, immich_album_id = @album, custom_map_tile_url = @tiles, custom_map_style_url = @style, map_render_mode = @mode
		WHERE id = @id AND user_id = @user`, l.args())
	return done.RowsAffected() > 0, err
}

func (s store) delete(ctx context.Context, userID, id uuid.UUID) (bool, error) {
	done, err := s.db.Exec(ctx, `DELETE FROM shared_link WHERE id = @id AND user_id = @user`, pg.Args{"id": id, "user": userID})
	return done.RowsAffected() > 0, err
}

func (s store) countView(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE shared_link SET view_count = coalesce(view_count, 0) + 1 WHERE id = @id`, pg.Args{"id": id})
	return err
}

//openapi:schema HistoricalLocationData
type Position struct {
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Timestamp time.Time `json:"timestamp"`
}

//openapi:schema CurrentLocationData
type Current struct {
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Timestamp time.Time `json:"timestamp"`
	Accuracy  *float64  `json:"accuracy"`
}

//openapi:schema LocationHistoryResponse
type Locations struct {
	Current *Current   `json:"current"`
	History []Position `json:"history"`
}

// latest returns nil when the user has no points.
func (s store) latest(ctx context.Context, userID uuid.UUID) (*Current, error) {
	c, err := pg.One[Current](ctx, s.db, `SELECT st_y(coordinates) AS latitude, st_x(coordinates) AS longitude, timestamp, accuracy FROM gps_points WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1`, pg.Args{"user": userID})
	if c != nil {
		c.Timestamp = c.Timestamp.UTC()
	}
	return c, err
}

func (s store) between(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]Position, error) {
	positions, err := pg.List[Position](ctx, s.db, `SELECT st_y(coordinates) AS latitude, st_x(coordinates) AS longitude, timestamp FROM gps_points
		WHERE user_id = @user AND timestamp >= @from AND timestamp <= @to ORDER BY timestamp`, pg.Args{"user": userID, "from": from, "to": to})
	for i := range positions {
		positions[i].Timestamp = positions[i].Timestamp.UTC()
	}
	return positions, err
}
