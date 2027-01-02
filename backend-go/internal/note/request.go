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

//
//openapi:schema CreateNoteRequest
type createRequest struct {
	Destination     *destination `json:"destination" example:"GEOPULSE"`
	Title           string       `json:"title" example:"Lunch at the market"`
	ContentMarkdown string       `json:"contentMarkdown" example:"Great **borscht** here."`
	EventTime       *time.Time   `json:"eventTime" example:"2025-06-07T12:30:00Z"`
	AnchorType      *anchor      `json:"anchorType" example:"STAY"`
	AnchorID        *int64       `json:"anchorId" example:"512"`
	Latitude        *float64     `json:"latitude" example:"49.8397"`
	Longitude       *float64     `json:"longitude" example:"24.0297"`
	Visibility      *visibility  `json:"visibility" example:"PRIVATE"`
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

//
//openapi:schema UpdateNoteRequest
type updateRequest struct {
	Title           string     `json:"title" example:"Lunch at the market"`
	ContentMarkdown string     `json:"contentMarkdown" example:"Great **borscht** here."`
	EventTime       *time.Time `json:"eventTime" example:"2025-06-07T12:30:00Z"`
	Latitude        *float64   `json:"latitude" example:"49.8397"`
	Longitude       *float64   `json:"longitude" example:"24.0297"`
}

func (q *updateRequest) Validate(c *problem.Check) { checkText(c, q.Title, q.ContentMarkdown) }

//
//openapi:schema UpdateMemosConfigRequest
type preferencesRequest struct {
	ServerURL              string       `json:"serverUrl" example:"https://memos.example.com"`
	APIKey                 string       `json:"apiKey" example:"memos-access-token"`
	Enabled                *bool        `json:"enabled" example:"true"`
	DefaultSaveDestination *destination `json:"defaultSaveDestination" example:"MEMOS"`
	DefaultVisibility      *visibility  `json:"defaultVisibility" example:"PRIVATE"`
	MaxNotesPerRequest     *int         `json:"maxNotesPerRequest" example:"500"`
	MaxContentBytes        *int         `json:"maxContentBytes" example:"64000"`
	SearchCacheEnabled     *bool        `json:"searchCacheEnabled" example:"true"`
	IncludeTags            []string     `json:"includeTags" example:"[\"travel\"]"`
	ExcludeTags            []string     `json:"excludeTags" example:"[\"private\"]"`
}

func (q *preferencesRequest) Validate(c *problem.Check) {
	c.Given("enabled", q.Enabled != nil, "Enabled flag is required")
}

//
//openapi:schema TestMemosConnectionRequest
type testRequest struct {
	ServerURL string `json:"serverUrl"`
	APIKey    string `json:"apiKey"`
}

func (q *testRequest) Validate(c *problem.Check) {
	c.NotBlank("serverUrl", q.ServerURL, "Server URL is required")
}

//openapi:schema NoteDestination
type destination source

func (d *destination) UnmarshalText(text []byte) error {
	return (*source)(d).UnmarshalText(text)
}
