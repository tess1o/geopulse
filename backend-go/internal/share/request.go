package share

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema MapRenderMode
type renderMode string

const (
	raster renderMode = "RASTER"
	vector renderMode = "VECTOR"
)

func (m *renderMode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, raster, vector)
}

// linkRequest creates or changes a link.
type linkRequest struct {
	Name                *string     `json:"name" example:"Weekend in Lviv"`
	ExpiresAt           *time.Time  `json:"expires_at" example:"2025-06-30T23:59:59Z"`
	Password            *string     `json:"password" example:"share-password"`
	ShowHistory         bool        `json:"show_history" example:"true"`
	HistoryHours        int         `json:"history_hours" example:"24"`
	Type                *string     `json:"share_type" example:"TIMELINE"`
	Start               *time.Time  `json:"start_date" example:"2025-06-06T00:00:00Z"`
	End                 *time.Time  `json:"end_date" example:"2025-06-08T23:59:59Z"`
	ShowCurrentLocation *bool       `json:"show_current_location" example:"false"`
	ShowPhotos          *bool       `json:"show_photos" example:"true"`
	AlbumID             *string     `json:"immich_album_id" example:"7b9e8c1a-2f4d-4b6e-9a3c-5d1e0f2a8b7c" openapi:"maxLength=255"`
	ShowNotes           *bool       `json:"show_notes" example:"true"`
	TileURL             *string     `json:"custom_map_tile_url" example:"https://tile.openstreetmap.org/{z}/{x}/{y}.png" openapi:"maxLength=1000"`
	StyleURL            *string     `json:"custom_map_style_url" example:"https://tiles.openfreemap.org/styles/liberty" openapi:"maxLength=1000"`
	RenderMode          *renderMode `json:"map_render_mode" example:"RASTER"`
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

//openapi:schema CreateShareLinkRequest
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

//openapi:schema UpdateShareLinkDto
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
