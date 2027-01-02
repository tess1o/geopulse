package note

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/outbound"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Preferences are how a user has connected a Memos server.
//
//openapi:schema MemosConfigResponse
type Preferences struct {
	ServerURL              string      `json:"serverUrl,omitzero"`
	APIKey                 string      `json:"apiKey,omitzero"`
	Enabled                bool        `json:"enabled"`
	DefaultSaveDestination destination `json:"defaultSaveDestination"`
	DefaultVisibility      visibility  `json:"defaultVisibility"`
	MaxNotesPerRequest     int         `json:"maxNotesPerRequest"`
	MaxContentBytes        int         `json:"maxContentBytes"`
	SearchCacheEnabled     bool        `json:"searchCacheEnabled"`
	IncludeTags            []string    `json:"includeTags"` // only notes with one of them
	ExcludeTags            []string    `json:"excludeTags"` // no notes with any of them
}

// visibility is who can see a note on the Memos server.
//
//openapi:schema MemosVisibility
type visibility string

const (
	privateVisibility   visibility = "PRIVATE"
	protectedVisibility visibility = "PROTECTED"
	publicVisibility    visibility = "PUBLIC"
)

func defaultPreferences() Preferences {
	return Preferences{DefaultSaveDestination: destination(geopulse), DefaultVisibility: "PRIVATE", MaxNotesPerRequest: defaultLimit, MaxContentBytes: 64_000,
		SearchCacheEnabled: true, IncludeTags: []string{}, ExcludeTags: []string{}}
}

// clean repairs what was stored by older versions.
func (p *Preferences) clean() {
	d := defaultPreferences()
	if p.MaxNotesPerRequest <= 0 {
		p.MaxNotesPerRequest = d.MaxNotesPerRequest
	}
	if p.MaxContentBytes <= 0 {
		p.MaxContentBytes = d.MaxContentBytes
	}
	p.IncludeTags, p.ExcludeTags = cleanTags(p.IncludeTags), cleanTags(p.ExcludeTags)
}

func (p *Preferences) usable() bool {
	return p.Enabled && trim(p.ServerURL) != "" && trim(p.APIKey) != ""
}

// cleanTags leaves out the # that people write in front of a tag, and tags that are there twice.
func cleanTags(tags []string) []string {
	cleaned := []string{}
	for _, tag := range tags {
		tag = trim(tag)
		for strings.HasPrefix(tag, "#") {
			tag = trim(tag[1:])
		}
		if tag != "" && !slices.Contains(cleaned, tag) {
			cleaned = append(cleaned, tag)
		}
	}
	return cleaned
}

func cleanURL(address string) string { return strings.TrimSuffix(trim(address), "/") }

// PreferencesUpdate is a change of preferences. Nil stays as it is. The server and whether it is enabled are always replaced.
type PreferencesUpdate struct {
	ServerURL              string
	APIKey                 string // or mask to keep it
	Enabled                bool
	DefaultSaveDestination *source
	DefaultVisibility      *visibility
	MaxNotesPerRequest     *int
	MaxContentBytes        *int
	SearchCacheEnabled     *bool
	IncludeTags            []string
	ExcludeTags            []string
}

// mask is shown instead of an API key.
const mask = "********"

func isUnchanged(key string) bool { return trim(key) == "" || key == mask }

func errConfig(detail string) error { return problem.BadRequest("INVALID_MEMOS_CONFIG", detail) }

// Preferences returns nil when the user has not configured a server.
func (s *Service) Preferences(ctx context.Context, userID uuid.UUID) (*Preferences, error) {
	p, configured, err := store{s.db}.preferences(ctx, userID)
	if err != nil || !configured {
		return nil, err
	}
	return &p, nil
}

func (s *Service) UpdatePreferences(ctx context.Context, userID uuid.UUID, u PreferencesUpdate) error {
	p, _, err := store{s.db}.preferences(ctx, userID)
	if err != nil {
		return err
	}
	p.ServerURL, p.Enabled = cleanURL(u.ServerURL), u.Enabled
	if !isUnchanged(u.APIKey) {
		p.APIKey = u.APIKey
	}
	if p.ServerURL != "" {
		if err := outbound.Check(ctx, p.ServerURL); err != nil {
			return errConfig(err.Error())
		}
	}
	switch {
	case p.Enabled && p.ServerURL == "":
		return errConfig("Server URL is required when Memos integration is enabled")
	case p.Enabled && trim(p.APIKey) == "":
		return errConfig("API key is required when Memos integration is enabled")
	}
	replace(&p.DefaultSaveDestination, (*destination)(u.DefaultSaveDestination))
	replace(&p.DefaultVisibility, u.DefaultVisibility)
	replace(&p.SearchCacheEnabled, u.SearchCacheEnabled)
	if u.MaxNotesPerRequest != nil && *u.MaxNotesPerRequest > 0 {
		p.MaxNotesPerRequest = *u.MaxNotesPerRequest
	}
	if u.MaxContentBytes != nil && *u.MaxContentBytes > 0 {
		p.MaxContentBytes = *u.MaxContentBytes
	}
	if u.IncludeTags != nil {
		p.IncludeTags = u.IncludeTags
	}
	if u.ExcludeTags != nil {
		p.ExcludeTags = u.ExcludeTags
	}
	p.clean()
	defer s.cache.forget(userID)
	return store{s.db}.savePreferences(ctx, userID, p)
}

func replace[T any](current *T, wanted *T) {
	if wanted != nil {
		*current = *wanted
	}
}

// connection is the result of a test of a server.
//
//openapi:schema TestMemosConnectionResponse
type connection struct {
	Success   bool             `json:"success"`
	Status    connectionStatus `json:"status"`
	MemoCount *int             `json:"memoCount,omitzero"`
	Details   string           `json:"details,omitzero"`
}

// Test tries a server with the given key, or with the stored one.
func (s *Service) Test(ctx context.Context, userID uuid.UUID, address, key string) (connection, error) {
	if isUnchanged(key) {
		p, _, err := store{s.db}.preferences(ctx, userID)
		if err != nil {
			return connection{}, err
		}
		if key = p.APIKey; trim(key) == "" {
			return connection{Status: "API_KEY_REQUIRED", Details: "No API key provided and no saved API key found"}, nil
		}
	}
	page, err := s.memos.server(cleanURL(address), key).test(ctx)
	if err != nil {
		slog.Warn("test of a Memos server failed", "user", userID, "error", err)
		return connection{Status: "CONNECTION_FAILED", Details: err.Error()}, nil
	}
	return connection{Success: true, Status: "CONNECTED", MemoCount: new(len(page.Memos))}, nil
}

func (s *Service) loadMemos(ctx context.Context, userID uuid.UUID, from, to time.Time, limit int) ([]Note, error) {
	p, _, err := store{s.db}.preferences(ctx, userID)
	if err != nil || !p.usable() {
		return nil, err
	}
	key := newCacheKey(userID, from, to, min(limit, p.MaxNotesPerRequest), p.IncludeTags, p.ExcludeTags)
	if p.SearchCacheEnabled {
		if notes, ok := s.cache.get(key); ok {
			return notes, nil
		}
	}
	found, err := s.memos.server(p.ServerURL, p.APIKey).search(ctx, from, to, p.IncludeTags, key.limit)
	if err != nil {
		return nil, err
	}
	notes := []Note{}
	for i := range found {
		m := &found[i]
		excluded := slices.ContainsFunc(cleanTags(m.Tags), func(tag string) bool { return slices.Contains(p.ExcludeTags, tag) })
		if m.CreateTime != nil && !excluded {
			notes = append(notes, m.note(&p))
		}
	}
	if p.SearchCacheEnabled {
		s.cache.put(key, notes)
	}
	return notes, nil
}

func (s *Service) createMemo(ctx context.Context, userID uuid.UUID, p Preferences, n *Note, at *item, who *visibility) (*Note, error) {
	if !p.usable() {
		return nil, errRequest("Memos is not configured")
	}
	m := memo{Content: n.ContentMarkdown, Visibility: p.DefaultVisibility, CreateTime: &n.EventTime}
	replace(&m.Visibility, who)
	if n.Latitude != nil {
		m.Location = &memoLocation{Latitude: n.Latitude, Longitude: n.Longitude}
		if at != nil && n.LocationSource == fromStay {
			m.Location.Placeholder = at.Name
		}
	}
	created, err := s.memos.server(p.ServerURL, p.APIKey).create(ctx, &m)
	if err != nil {
		slog.Warn("note cannot be saved in Memos", "user", userID, "error", err)
		if refused, ok := errors.AsType[outbound.RefusedError](err); ok {
			return nil, errRequest(refused.Error())
		}
		return nil, problem.BadGateway("BAD_GATEWAY", "The Memos server did not save the note")
	}
	s.cache.forget(userID)
	if created.CreateTime == nil {
		created.CreateTime = &n.EventTime
	}
	saved := created.note(&p)
	if saved.Latitude == nil && n.Latitude != nil { // an old server does not know locations
		saved.Latitude, saved.Longitude, saved.LocationSource = n.Latitude, n.Longitude, n.LocationSource
	}
	return &saved, nil
}

func (m *memo) note(p *Preferences) Note {
	n := Note{Source: memos, ExternalID: m.Name, ContentMarkdown: m.Content, EventTime: *m.CreateTime, LocationSource: noLocation, AnchorType: atTime,
		CreatedAt: *m.CreateTime, UpdatedAt: m.UpdateTime, Truncated: len(m.Content) > p.MaxContentBytes}
	if trim(n.ExternalID) == "" {
		n.ExternalID = m.UID
	}
	n.ExternalURL = cleanURL(p.ServerURL)
	if trim(m.UID) != "" {
		n.ExternalURL += "/m/" + m.UID
	} else if n.ExternalID != "" {
		n.ExternalURL += "/" + n.ExternalID
	}
	if n.Truncated {
		n.ContentMarkdown = shorten(m.Content, max(1000, p.MaxContentBytes))
	}
	if text := trim(m.Snippet); text != "" {
		n.Snippet = new(shorten(text, maxSnippet))
	} else {
		n.Snippet = new(snippet(m.Content))
	}
	if l := m.Location; l != nil && l.Latitude != nil && l.Longitude != nil {
		n.setLocation(point{*l.Latitude, *l.Longitude}, explicit)
	}
	return n
}

//openapi:schema MemosConnectionStatus
type connectionStatus string

const (
	connected        connectionStatus = "CONNECTED"
	userNotFound     connectionStatus = "USER_NOT_FOUND"
	apiKeyRequired   connectionStatus = "API_KEY_REQUIRED"
	connectionFailed connectionStatus = "CONNECTION_FAILED"
)
