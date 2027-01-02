package note

import (
	"net/http"
	"strconv"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Notes")
	api.User("GET /notes/search", "TimelineNoteResource_searchNotes", h.search)
	api.User("GET /notes/map-markers", "TimelineNoteResource_getNoteMapMarkers", h.markers, web.Internal)
	api.User("POST /notes", "TimelineNoteResource_createNote", h.create, web.Created)
	api.User("PATCH /notes/{noteId}", "TimelineNoteResource_updateNote", h.update)
	api.User("DELETE /notes/{noteId}", "TimelineNoteResource_deleteNote", h.delete)
	memos := r.API("Memos")
	memos.User("GET /integrations/memos", "MemosResource_getCurrentUserMemosConfig", h.preferences, web.Also(204, "Memos is not configured"))
	memos.User("PUT /integrations/memos", "MemosResource_updateCurrentUserMemosConfig", h.updatePreferences)
	memos.User("POST /integrations/memos/connection-tests", "MemosResource_testCurrentUserMemosConnection", h.test, web.Internal)
}

type noteRange struct {
	From, To        string
	IncludeExternal bool
	numberErr       error
}

func (q *noteRange) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-30T23:59:59Z")
	q.IncludeExternal = true
	p.Query("includeExternal", &q.IncludeExternal, "Also include notes from the connected Memos server. Defaults to `true`.")
}

type searchRequest struct {
	noteRange
	Latitude, Longitude, Radius *float64
	Limit                       *int64
}

func (q *searchRequest) Read(p *web.Parameters) {
	q.noteRange.Read(p)
	// The range is checked before coordinates and the limit.
	p.QueryWith("latitude", &q.Latitude, q.decimal("latitude", &q.Latitude), "Latitude of the search center. Use together with `longitude` and `radiusMeters`.")
	p.QueryWith("longitude", &q.Longitude, q.decimal("longitude", &q.Longitude), "Longitude of the search center.")
	p.QueryWith("radiusMeters", &q.Radius, q.decimal("radiusMeters", &q.Radius), "Search radius around the center, in meters.")
	p.QueryWith("limit", new(*int), q.integer("limit", &q.Limit), "Maximum number of notes, up to 5000. Defaults to 1000.")
}

type markersRequest struct {
	noteRange
	Precision *int64
}

func (q *markersRequest) Read(p *web.Parameters) {
	q.noteRange.Read(p)
	p.QueryWith("coordinatePrecision", new(*int), q.integer("coordinatePrecision", &q.Precision), "Decimal places used to group nearby notes, from 3 to 6. Defaults to 4 (about 10 m).")
}

func (q *noteRange) decimal(name string, dst **float64) func(string) error {
	return func(text string) error {
		n, err := strconv.ParseFloat(text, 64)
		q.recordNumberError(name, err)
		if err == nil {
			*dst = &n
		}
		return nil
	}
}

func (q *noteRange) integer(name string, dst **int64) func(string) error {
	return func(text string) error {
		n, err := strconv.ParseInt(text, 10, 64)
		q.recordNumberError(name, err)
		if err == nil {
			*dst = &n
		}
		return nil
	}
}

// A bad range takes precedence over malformed numeric filters.
func (q *noteRange) recordNumberError(name string, err error) {
	if err != nil && q.numberErr == nil {
		q.numberErr = problem.NotFound("NOT_FOUND", "Invalid value for "+name)
	}
}

type noteID struct{ ID int64 }

func (q *noteID) Read(p *web.Parameters) {
	p.Path("noteId", &q.ID, "Note ID.")
}

type patchRequest struct {
	noteID
	Body updateRequest
}

func (q *patchRequest) Read(p *web.Parameters) {
	q.noteID.Read(p)
	p.Body(&q.Body)
}

//openapi:schema NoteMapMarkersResponse
type groupedNotes struct {
	Markers []Marker `json:"markers"`
	Total   int      `json:"totalNotes"`
	Located int      `json:"locatedNotes"`
}

func query(r *http.Request, includeExternal bool) (q Query, err error) {
	if q.From, q.To, err = web.TimeRange(r, "INVALID_NOTE_RANGE"); err != nil {
		return q, err
	}
	q.OnlyLocal = !includeExternal
	return q, nil
}

// Search notes
//
// Returns notes in a time range, ordered by event time: notes stored in GeoPulse and, unless disabled, notes from the connected Memos server. Optionally
// only notes near a location.
func (h handler) search(r *http.Request, userID uuid.UUID, in searchRequest) (Found, error) {
	q, err := query(r, in.IncludeExternal)
	if err != nil {
		return Found{}, err
	}
	if in.numberErr != nil {
		return Found{}, in.numberErr
	}
	if in.Radius != nil && *in.Radius > 0 {
		q.Near, q.Radius = place(in.Latitude, in.Longitude), *in.Radius
	}
	if in.Limit != nil {
		q.Limit = int(min(*in.Limit, maxLimit))
	}
	notes, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return Found{}, err
	}
	return Counted(notes), nil
}

// Get note map markers
//
// Returns notes in a time range grouped into map markers. Notes whose coordinates match after rounding to `coordinatePrecision` decimal places share one
// marker.
func (h handler) markers(r *http.Request, userID uuid.UUID, in markersRequest) (groupedNotes, error) {
	q, err := query(r, in.IncludeExternal)
	if err != nil {
		return groupedNotes{}, err
	}
	if in.numberErr != nil {
		return groupedNotes{}, in.numberErr
	}
	precision := defaultPrecision
	if in.Precision != nil {
		precision = int(max(minPrecision, min(*in.Precision, maxPrecision)))
	}
	q.Limit = maxLimit
	notes, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return groupedNotes{}, err
	}
	grouped, located := markers(notes, precision)
	return groupedNotes{Markers: grouped, Total: len(notes), Located: located}, nil
}

// Create a note
//
// Creates a note attached to a moment, a stay, or a trip (`anchorType`: `TIMESTAMP`, `STAY`, or `TRIP`), with optional coordinates. Set `destination` to
// `GEOPULSE` to store it in GeoPulse or `MEMOS` to create it on the connected Memos server.
//
//openapi:answer Note created
func (h handler) create(r *http.Request, userID uuid.UUID, body createRequest) (*Note, error) {
	n := New{Destination: (*source)(body.Destination), Title: body.Title, Content: body.ContentMarkdown, EventTime: body.EventTime, Anchor: atTime, AnchorID: body.AnchorID,
		Location: place(body.Latitude, body.Longitude), Visibility: body.Visibility}
	replace(&n.Anchor, body.AnchorType)
	return h.Create(r.Context(), userID, n)
}

// Update a note
//
// Updates a note stored in GeoPulse. Notes stored in Memos are edited in Memos.
func (h handler) update(r *http.Request, userID uuid.UUID, q patchRequest) (*Note, error) {
	body := q.Body
	return h.Update(r.Context(), userID, q.ID, Change{body.Title, body.ContentMarkdown, body.EventTime, place(body.Latitude, body.Longitude)})
}

// Delete a note
//
// Deletes a note stored in GeoPulse.
//
//openapi:answer Note deleted
func (h handler) delete(r *http.Request, userID uuid.UUID, q noteID) (web.None, error) {
	return web.None{}, h.Delete(r.Context(), userID, q.ID)
}

// Get Memos settings
//
// Returns the signed-in user's Memos settings: server URL, API key, whether the integration is enabled, the default destination and visibility for new
// notes, request limits, and tag filters. Returns `204 No Content` when Memos is not configured.
//
//openapi:answer Memos configuration
func (h handler) preferences(r *http.Request, userID uuid.UUID, _ web.None) (web.Maybe[Preferences], error) {
	p, err := h.Preferences(r.Context(), userID)
	if p != nil && p.APIKey != "" {
		p.APIKey = mask
	}
	return web.Maybe[Preferences]{Value: p}, err
}

// Save Memos settings
//
// Saves the signed-in user's Memos settings. With `includeTags` and `excludeTags` you choose which memos appear on the timeline.
//
//openapi:answer Memos configuration updated
func (h handler) updatePreferences(r *http.Request, userID uuid.UUID, body preferencesRequest) (web.None, error) {
	return web.None{}, h.UpdatePreferences(r.Context(), userID, PreferencesUpdate{body.ServerURL, body.APIKey, *body.Enabled, (*source)(body.DefaultSaveDestination), body.DefaultVisibility,
		body.MaxNotesPerRequest, body.MaxContentBytes, body.SearchCacheEnabled, body.IncludeTags, body.ExcludeTags})
}

// Test a Memos connection
//
// Checks that GeoPulse can reach a Memos server with the given URL and API key, without saving them.
func (h handler) test(r *http.Request, userID uuid.UUID, body testRequest) (connection, error) {
	return h.Test(r.Context(), userID, body.ServerURL, body.APIKey)
}
