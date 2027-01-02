// Package note keeps notes on the timeline. They are stored here or on the user's Memos server.
package note

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Note is one of ours or of the user's Memos server.
//
//openapi:schema NoteDto
type Note struct {
	ID              *int64         `json:"id,omitzero"` // nil for one from Memos
	Source          source         `json:"source"`
	ExternalID      string         `json:"externalId,omitzero"`
	ExternalURL     string         `json:"externalUrl,omitzero"`
	Title           *string        `json:"title,omitzero"`
	ContentMarkdown string         `json:"contentMarkdown"`
	Snippet         *string        `json:"snippet,omitzero"`
	EventTime       time.Time      `json:"eventTime"`
	Latitude        *float64       `json:"latitude,omitzero"`
	Longitude       *float64       `json:"longitude,omitzero"`
	LocationSource  locationSource `json:"locationSource"`
	AnchorType      anchor         `json:"anchorType"`
	AnchorID        *int64         `json:"anchorId,omitzero"` // of the stay or trip
	Editable        bool           `json:"editable"`
	Truncated       bool           `json:"truncated"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       *time.Time     `json:"updatedAt,omitzero"`
}

// source is where a note is stored.
//
//openapi:schema NoteSource
type source string

const (
	geopulse source = "GEOPULSE"
	memos    source = "MEMOS"
)

// anchor is what a note is about.
//
//openapi:schema NoteAnchorType
type anchor string

const (
	atTime anchor = "TIMESTAMP"
	atStay anchor = "STAY"
	atTrip anchor = "TRIP"
)

// How the location of a note is known.
//
//openapi:schema NoteLocationSource
type locationSource string

const (
	explicit         locationSource = "EXPLICIT"
	fromStay         locationSource = "DERIVED_STAY"
	fromPoint        locationSource = "DERIVED_TRIP_GPS"
	fromInterpolated locationSource = "DERIVED_TRIP_INTERPOLATED"
	fromNeighbor     locationSource = "DERIVED_GAP_NEIGHBOR"
	noLocation       locationSource = "NONE"
)

type Service struct {
	db    *pg.Pool
	memos *memosClient
	cache *cache
}

func NewService(db *pg.Pool, cfg *config.Config) *Service {
	return &Service{db, newMemosClient(), newCache(cfg.Memos.CacheTTL, cfg.Memos.CacheEntries)}
}

// Query says which notes are wanted.
type Query struct {
	From, To  time.Time
	OnlyLocal bool    // not those on the Memos server
	Limit     int     // or 0
	Near      *point  // or nil for everywhere, else within
	Radius    float64 // meters
}

const (
	defaultLimit = 1000
	maxLimit     = 5000
)

// Found are notes with how many there are of each source.
//
//openapi:schema NoteSearchResponse
type Found struct {
	Notes []Note `json:"notes"`
	Total int    `json:"totalCount"`
	Own   int    `json:"geopulseCount"`
	Memos int    `json:"memosCount"`
}

func Counted(notes []Note) Found {
	f := Found{Notes: notes, Total: len(notes)}
	for _, n := range notes {
		if n.Source == memos {
			f.Memos++
		} else {
			f.Own++
		}
	}
	return f
}

// Search returns notes, the oldest first. A note without a location gets the one where the user was at that time.
func (s *Service) Search(ctx context.Context, userID uuid.UUID, q Query) ([]Note, error) {
	limit := min(cmp.Or(max(q.Limit, 0), defaultLimit), maxLimit)
	notes, err := store{s.db}.notes(ctx, userID, q.From, q.To)
	if err != nil {
		return nil, err
	}
	if !q.OnlyLocal {
		external, err := s.loadMemos(ctx, userID, q.From, q.To, limit)
		if err != nil {
			slog.Warn("notes cannot be loaded from Memos", "user", userID, "error", err)
			return nil, problem.BadGateway("BAD_GATEWAY", "The Memos server does not answer as it should")
		}
		notes = append(notes, external...)
	}
	slices.SortFunc(notes, compareNotes)
	found := notes[:0]
	for _, n := range notes {
		if n.Latitude == nil || n.Longitude == nil {
			if err := s.locate(ctx, userID, &n, q.From, q.To); err != nil {
				return nil, err
			}
		}
		if q.Near != nil && (n.Latitude == nil || geo.Distance(q.Near.Lat, q.Near.Lon, *n.Latitude, *n.Longitude) > q.Radius) {
			continue
		}
		if found = append(found, n); len(found) == limit {
			break
		}
	}
	return found, nil
}

func compareNotes(a, b Note) int {
	id := func(n Note) string {
		if n.ID == nil {
			return n.ExternalID
		}
		return strconv.FormatInt(*n.ID, 10)
	}
	return cmp.Or(a.EventTime.Compare(b.EventTime), cmp.Compare(a.Source, b.Source), cmp.Compare(id(a), id(b)))
}

// New is a note to be created.
type New struct {
	Destination *source // or nil for the one the user prefers
	Title       string
	Content     string
	EventTime   *time.Time // or nil for that of the stay or trip, or now
	Anchor      anchor
	AnchorID    *int64
	Location    *point
	Visibility  *visibility // on the Memos server
}

func errRequest(detail string) error { return problem.BadRequest("INVALID_NOTE_REQUEST", detail) }

func (s *Service) Create(ctx context.Context, userID uuid.UUID, n New) (*Note, error) {
	preferences, _, err := store{s.db}.preferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	target := geopulse
	if n.Destination != nil {
		target = *n.Destination
	} else if preferences.Enabled {
		target = source(preferences.DefaultSaveDestination)
	}
	var at *item
	if n.AnchorID != nil && n.Anchor != atTime {
		if at, err = (store{s.db}).item(ctx, userID, n.Anchor, *n.AnchorID); err != nil {
			return nil, err
		}
		if at == nil {
			return nil, errRequest("There is no such stay or trip")
		}
	}
	note := Note{Source: geopulse, Title: title(n.Title), ContentMarkdown: trim(n.Content), Snippet: new(snippet(n.Content)), LocationSource: noLocation,
		AnchorType: n.Anchor, Editable: true, EventTime: time.Now().UTC()}
	switch {
	case n.EventTime != nil:
		note.EventTime = *n.EventTime
	case at != nil:
		note.EventTime = at.Start
	}
	switch {
	case n.Location != nil:
		note.setLocation(*n.Location, explicit)
	case at != nil:
		if err := s.locateAt(ctx, userID, &note, at); err != nil {
			return nil, err
		}
	}
	if at != nil {
		note.AnchorType, note.AnchorID = n.Anchor, &at.ID
	}
	if target == memos {
		return s.createMemo(ctx, userID, preferences, &note, at, n.Visibility)
	}
	return &note, store{s.db}.insert(ctx, userID, &note, at)
}

func (n *Note) setLocation(p point, source locationSource) {
	n.Latitude, n.Longitude, n.LocationSource = &p.Lat, &p.Lon, source
}

// Change is what users can change about a note. The title is always replaced.
type Change struct {
	Title     string
	Content   string
	EventTime *time.Time
	Location  *point
}

var errNotFound = problem.NotFound("NOTE_NOT_FOUND", "Note not found")

func (s *Service) Update(ctx context.Context, userID uuid.UUID, id int64, c Change) (*Note, error) {
	c.Content = trim(c.Content)
	n, err := store{s.db}.update(ctx, userID, id, title(c.Title), c.Content, snippet(c.Content), c.EventTime, c.Location)
	if err == nil && n == nil {
		err = errNotFound
	}
	return n, err
}

func (s *Service) Delete(ctx context.Context, userID uuid.UUID, id int64) error {
	found, err := store{s.db}.delete(ctx, userID, id)
	if err == nil && !found {
		err = errNotFound
	}
	return err
}
