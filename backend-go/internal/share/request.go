package share

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type renderMode string

func (m *renderMode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, "RASTER", "VECTOR")
}

// linkRequest creates or changes a link.
type linkRequest struct {
	Name                *string     `json:"name"`
	ExpiresAt           *time.Time  `json:"expires_at"`
	Password            *string     `json:"password"`
	ShowHistory         bool        `json:"show_history"`
	HistoryHours        int         `json:"history_hours"`
	Type                *string     `json:"share_type"`
	Start               *time.Time  `json:"start_date"`
	End                 *time.Time  `json:"end_date"`
	ShowCurrentLocation *bool       `json:"show_current_location"`
	ShowPhotos          *bool       `json:"show_photos"`
	AlbumID             *string     `json:"immich_album_id"`
	ShowNotes           *bool       `json:"show_notes"`
	TileURL             *string     `json:"custom_map_tile_url"`
	StyleURL            *string     `json:"custom_map_style_url"`
	RenderMode          *renderMode `json:"map_render_mode"`
}

func (q *linkRequest) validate(c *problem.Check) {
	c.Length("name", q.Name, 0, 255, "Name cannot exceed 255 characters")
	if q.ExpiresAt != nil && !q.ExpiresAt.After(time.Now()) {
		c.Invalid("expiresAt", "FUTURE", "Expiration date must be in the future")
	}
	c.Length("immichAlbumId", q.AlbumID, 0, 255, "Immich album id cannot exceed 255 characters")
	c.Length("customMapTileUrl", q.TileURL, 0, 1000, "Custom map tile URL cannot exceed 1000 characters")
	c.Length("customMapStyleUrl", q.StyleURL, 0, 1000, "Custom map style URL cannot exceed 1000 characters")
}

type createRequest struct{ linkRequest }

func (q *createRequest) Validate(c *problem.Check) {
	name := ""
	if q.Name != nil {
		name = *q.Name
	}
	c.NotBlank("name", name, "Name cannot be empty")
	q.validate(c)
	c.Length("password", q.Password, 6, 100, "Password must be between 6 and 100 characters")
}

type updateRequest struct{ linkRequest }

func (q *updateRequest) Validate(c *problem.Check) {
	q.validate(c)
	c.Length("password", q.Password, 2, 100, "Password must be between 2 and 100 characters")
}

// apply changes what is given. The history, the album and the addresses of maps are always given.
func (q *linkRequest) apply(l *Link) {
	set(&l.ExpiresAt, q.ExpiresAt)
	set(&l.Name, q.Name)
	set(&l.Start, q.Start)
	set(&l.End, q.End)
	setValue(&l.ShowCurrentLocation, q.ShowCurrentLocation)
	setValue(&l.ShowPhotos, q.ShowPhotos)
	setValue(&l.ShowNotes, q.ShowNotes)
	setValue(&l.RenderMode, q.RenderMode)
	if q.Type != nil {
		l.Type = kind(*q.Type)
	}
	l.ShowHistory, l.HistoryHours, l.AlbumID, l.TileURL, l.StyleURL = q.ShowHistory, q.HistoryHours, q.AlbumID, q.TileURL, q.StyleURL
}

func (q *linkRequest) typeExists() bool {
	return q.Type == nil || kind(*q.Type) == live || kind(*q.Type) == timelineShare
}

func set[T any](value **T, given *T) {
	if given != nil {
		*value = given
	}
}

func setValue[T any](value *T, given *T) {
	if given != nil {
		*value = *given
	}
}
