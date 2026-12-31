package share

import (
	"time"
	"uuid"
)

// common is what both the user and the visitors of a link see.
type common struct {
	ID                  uuid.UUID  `json:"id"`
	Name                *string    `json:"name"`
	ExpiresAt           *time.Time `json:"expires_at"`
	HasPassword         bool       `json:"has_password"`
	ShowHistory         bool       `json:"show_history"`
	HistoryHours        int        `json:"history_hours"`
	IsActive            bool       `json:"is_active"`
	Active              bool       `json:"active"` // the same: the Java backend sends both
	CreatedAt           *time.Time `json:"created_at"`
	Views               int        `json:"view_count"`
	Type                kind       `json:"share_type"`
	Start               *time.Time `json:"start_date"`
	End                 *time.Time `json:"end_date"`
	ShowCurrentLocation bool       `json:"show_current_location"`
	ShowPhotos          bool       `json:"show_photos"`
	ShowNotes           bool       `json:"show_notes"`
	Status              *string    `json:"timeline_status"`
	TileURL             *string    `json:"custom_map_tile_url"`
	StyleURL            *string    `json:"custom_map_style_url"`
	RenderMode          renderMode `json:"map_render_mode"`
}

func (l *Link) common(now time.Time) common {
	active := l.ExpiresAt == nil || now.Before(*l.ExpiresAt)
	return common{ID: l.ID, Name: l.Name, ExpiresAt: utc(l.ExpiresAt), HasPassword: l.Password != nil, ShowHistory: l.ShowHistory, HistoryHours: l.HistoryHours,
		IsActive: active, Active: active, CreatedAt: utc(l.CreatedAt), Views: l.Views, Type: l.Type, Start: utc(l.Start), End: utc(l.End),
		ShowCurrentLocation: l.ShowCurrentLocation, ShowPhotos: l.ShowPhotos, ShowNotes: l.ShowNotes, Status: l.status(now), TileURL: l.TileURL, StyleURL: l.StyleURL, RenderMode: l.RenderMode}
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

// ownLink is for the user who shares.
type ownLink struct {
	common  `json:",inline"`
	AlbumID *string `json:"immich_album_id"`
}

// visitedLink is for everybody. It must not have more about the user than their name and how their map looks.
type visitedLink struct {
	common     `json:",inline"`
	SharedBy   string         `json:"shared_by"`
	Appearance map[string]any `json:"map_appearance"`
}

type ownLinks struct {
	Links    []ownLink `json:"links"`
	Active   int       `json:"active_count"`
	MaxLinks int       `json:"max_links"`
	BaseURL  *string   `json:"base_url"`
}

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

type accessToken struct {
	Token   string `json:"access_token"`
	Seconds int64  `json:"expires_in"`
}
