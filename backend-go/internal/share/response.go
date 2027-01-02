package share

import (
	"time"
	"uuid"
)

type linkDetails struct {
	ID           uuid.UUID  `json:"id"`
	Name         *string    `json:"name"`
	ExpiresAt    *time.Time `json:"expires_at"`
	HasPassword  bool       `json:"has_password"`
	ShowHistory  bool       `json:"show_history"`
	HistoryHours int        `json:"history_hours"`
	IsActive     bool       `json:"is_active"`
	CreatedAt    *time.Time `json:"created_at"`
	Views        int        `json:"view_count"`
}

type sharedContent struct {
	Type                kind       `json:"share_type" openapi:"as=string"`
	Start               *time.Time `json:"start_date"`
	End                 *time.Time `json:"end_date"`
	ShowCurrentLocation bool       `json:"show_current_location"`
	ShowPhotos          bool       `json:"show_photos"`
}

type sharedDisplay struct {
	ShowNotes  bool       `json:"show_notes"`
	Status     *string    `json:"timeline_status"`
	TileURL    *string    `json:"custom_map_tile_url"`
	StyleURL   *string    `json:"custom_map_style_url"`
	RenderMode renderMode `json:"map_render_mode"`
}

func (l *Link) details(now time.Time) linkDetails {
	active := l.ExpiresAt == nil || now.Before(*l.ExpiresAt)
	return linkDetails{l.ID, l.Name, utc(l.ExpiresAt), l.Password != nil, l.ShowHistory, l.HistoryHours, active, utc(l.CreatedAt), l.Views}
}

func (l *Link) content() sharedContent {
	return sharedContent{l.Type, utc(l.Start), utc(l.End), l.ShowCurrentLocation, l.ShowPhotos}
}

func (l *Link) display(now time.Time) sharedDisplay {
	return sharedDisplay{l.ShowNotes, l.status(now), l.TileURL, l.StyleURL, l.RenderMode}
}

// status is nil for links to a live location.
func (l *Link) status(now time.Time) *string {
	if l.Type != timelineShare || l.Start == nil || l.End == nil {
		return nil
	}
	start, end, _ := wholeDay(*l.Start, *l.End)
	switch {
	case now.Before(start):
		return new("upcoming")
	case now.After(end):
		return new("completed")
	}
	return new("active")
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return new(t.UTC())
}

//openapi:schema SharedLinkDto
type ownLink struct {
	linkDetails
	ID uuid.UUID `json:"id" openapi:"as=string"`
	sharedContent
	AlbumID *string `json:"immich_album_id"`
	sharedDisplay
	Active bool `json:"active"`
}

func (l *Link) owned(now time.Time) ownLink {
	details := l.details(now)
	return ownLink{details, l.ID, l.content(), l.AlbumID, l.display(now), details.IsActive}
}

//openapi:schema SharedLocationInfo
type visitedLink struct {
	linkDetails
	SharedBy string `json:"shared_by"`
	sharedContent
	sharedDisplay
	Appearance appearance `json:"map_appearance"`
	Active     bool       `json:"active"`
}

type appearance map[string]any

func (appearance) SchemaOf() any { return sharedMapAppearance{} }

//openapi:schema SharedMapAppearance
type sharedMapAppearance struct {
	ColorScheme        *mapColorScheme `json:"colorScheme,omitzero"`
	DefaultPathColor   *string         `json:"defaultPathColor,omitzero"`
	ActivePathColor    *string         `json:"activePathColor,omitzero"`
	SpeedBandPalette   *string         `json:"speedBandPalette,omitzero"`
	HeatmapGradient    *string         `json:"heatmapGradient,omitzero"`
	PathColorMode      *pathColorMode  `json:"pathColorMode,omitzero"`
	DayPalette         *string         `json:"dayPalette,omitzero"`
	PathOutlineEnabled *bool           `json:"pathOutlineEnabled,omitzero"`
	PathWidth          *int            `json:"pathWidth,omitzero"`
}

//openapi:schema SharedLinksDto
type ownLinks struct {
	Links    []ownLink `json:"links"`
	Active   int       `json:"active_count"`
	MaxLinks int       `json:"max_links"`
	BaseURL  *string   `json:"base_url"`
}

//openapi:schema CreateShareLinkResponse
type createdLink struct {
	ID           uuid.UUID  `json:"id"`
	Name         *string    `json:"name"`
	ExpiresAt    *time.Time `json:"expires_at"`
	HasPassword  bool       `json:"has_password"`
	ShowHistory  bool       `json:"show_history"`
	HistoryHours int        `json:"history_hours"`
	CreatedAt    *time.Time `json:"created_at"`
	IsActive     bool       `json:"is_active"`
}

//openapi:schema AccessTokenResponse
type accessToken struct {
	Token   string `json:"access_token"`
	Seconds int64  `json:"expires_in"`
}

//openapi:schema MapColorScheme
type mapColorScheme string

const (
	defaultColors  mapColorScheme = "DEFAULT"
	redGreenSafe   mapColorScheme = "RED_GREEN_SAFE"
	blueYellowSafe mapColorScheme = "BLUE_YELLOW_SAFE"
	highContrast   mapColorScheme = "HIGH_CONTRAST"
)

//openapi:schema PathColorMode
type pathColorMode string

const (
	singleColor pathColorMode = "SINGLE"
	dayColor    pathColorMode = "DAY"
)
