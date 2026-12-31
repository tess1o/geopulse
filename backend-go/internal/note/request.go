package note

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func (s *source) UnmarshalText(text []byte) error { return web.OneOf(s, text, geopulse, memos) }

func (a *anchor) UnmarshalText(text []byte) error { return web.OneOf(a, text, atTime, atStay, atTrip) }

func (v *visibility) UnmarshalText(text []byte) error {
	return web.OneOf(v, text, "PRIVATE", "PROTECTED", "PUBLIC")
}

type createRequest struct {
	Destination     *source     `json:"destination"`
	Title           string      `json:"title"`
	ContentMarkdown string      `json:"contentMarkdown"`
	EventTime       *time.Time  `json:"eventTime"`
	AnchorType      *anchor     `json:"anchorType"`
	AnchorID        *int64      `json:"anchorId"`
	Latitude        *float64    `json:"latitude"`
	Longitude       *float64    `json:"longitude"`
	Visibility      *visibility `json:"visibility"`
}

func (q *createRequest) Validate(c *problem.Check) { checkText(c, q.Title, q.ContentMarkdown) }

func checkText(c *problem.Check, title, content string) {
	c.MaxLength("title", title, maxTitle, "Title cannot exceed 255 characters")
	c.NotBlank("contentMarkdown", content, "Note content is required")
}

// place is nil unless both are given.
func place(latitude, longitude *float64) *point {
	if latitude == nil || longitude == nil {
		return nil
	}
	return &point{*latitude, *longitude}
}

type updateRequest struct {
	Title           string     `json:"title"`
	ContentMarkdown string     `json:"contentMarkdown"`
	EventTime       *time.Time `json:"eventTime"`
	Latitude        *float64   `json:"latitude"`
	Longitude       *float64   `json:"longitude"`
}

func (q *updateRequest) Validate(c *problem.Check) { checkText(c, q.Title, q.ContentMarkdown) }

type preferencesRequest struct {
	ServerURL              string      `json:"serverUrl"`
	APIKey                 string      `json:"apiKey"`
	Enabled                *bool       `json:"enabled"`
	DefaultSaveDestination *source     `json:"defaultSaveDestination"`
	DefaultVisibility      *visibility `json:"defaultVisibility"`
	MaxNotesPerRequest     *int        `json:"maxNotesPerRequest"`
	MaxContentBytes        *int        `json:"maxContentBytes"`
	SearchCacheEnabled     *bool       `json:"searchCacheEnabled"`
	IncludeTags            []string    `json:"includeTags"`
	ExcludeTags            []string    `json:"excludeTags"`
}

func (q *preferencesRequest) Validate(c *problem.Check) {
	c.Given("enabled", q.Enabled != nil, "Enabled flag is required")
}

type testRequest struct {
	ServerURL string `json:"serverUrl"`
	APIKey    string `json:"apiKey"`
}

func (q *testRequest) Validate(c *problem.Check) {
	c.NotBlank("serverUrl", q.ServerURL, "Server URL is required")
}
