package memories

import (
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	h, api := handler{s}, r.API("Memories")
	api.User("GET /memories", "MemoriesResource_getEdition", h.edition, web.Fails(400, "Not a Sunday, or an edition that has not started"))
	api.User("GET /memories/photos", "MemoriesResource_getPhotos", h.preview, web.Fails(400, "Not a range of at most 400 days, or a limit outside 1 to 6"))
	api.User("GET /memories/hidden", "MemoriesResource_getHidden", h.hidden)
	api.User("POST /memories/hidden", "MemoriesResource_hide", h.hide, web.Created, web.Fails(400, "Invalid rule"), web.Also(200, "The same rule already existed; it is returned unchanged"))
	api.User("DELETE /memories/hidden/{id}", "MemoriesResource_unhide", h.unhide, web.Fails(404, "No such rule for the signed-in user"))
}

type editionQuery struct{ Edition string }

func (q *editionQuery) Read(p *web.Parameters) {
	p.Query("edition", &q.Edition, "The Sunday the edition starts on; defaults to the current edition.", "2026-12-13")
}

// Get an edition of memories
//
// Returns at most five memories for the seven days from the edition's Sunday in earlier years: events of those days, first recorded visits, trip and
// label anniversaries, and a place to rediscover. Dates are local where the user was. Without `edition`, returns the edition of the current week in the
// profile timezone.
//
//openapi:answer The edition's memories
func (h handler) edition(r *http.Request, userID uuid.UUID, q editionQuery) (*editionResponse, error) {
	return h.Edition(r.Context(), userID, q.Edition)
}

type previewQuery struct {
	Start, End string
	Limit      int
}

func (q *previewQuery) Read(p *web.Parameters) {
	q.Limit = 3
	p.Query("limit", &q.Limit, "How many photos to return, 1 to 6.", 3)
	p.Query("start", &q.Start, "Start, as an ISO-8601 instant.", "2023-12-14T00:00:00Z")
	p.Query("end", &q.End, "End (exclusive), as an ISO-8601 instant.", "2023-12-18T00:00:00Z")
}

// Get photos of a memory
//
// Returns up to `limit` photos taken in `[start, end)`, spread over it, from one small Immich search of a card's `photoWindow`, with how many photos
// that search found and whether Immich has more. Never waits more than a few seconds.
//
//openapi:answer Up to `limit` photos; empty when Immich is off, slow or failing
func (h handler) preview(r *http.Request, userID uuid.UUID, q previewQuery) (photosResponse, error) {
	const longest = 400 * 24 * time.Hour
	wrong := func(detail string) (photosResponse, error) {
		return photosResponse{}, problem.BadRequest("INVALID_MEMORY_PHOTO_RANGE", detail)
	}
	from, e1 := time.Parse(time.RFC3339, q.Start)
	to, e2 := time.Parse(time.RFC3339, q.End)
	switch {
	case q.Limit < 1 || q.Limit > 6:
		return wrong("limit must be 1 to 6")
	case !r.URL.Query().Has("start") || !r.URL.Query().Has("end"):
		return wrong("start and end are required")
	case e1 != nil || e2 != nil:
		return wrong("start and end must be ISO-8601 instants")
	case !from.Before(to) || to.Sub(from) > longest:
		return wrong("start must be before end, at most 400 days apart")
	}
	sample := h.photos.Preview(r.Context(), userID, from, to, q.Limit)
	if sample.Photos == nil {
		sample.Photos = []immich.Photo{}
	}
	return photosResponse{sample.Photos, sample.Looked, sample.Complete}, nil
}

// List hidden memories
//
// Returns the rules the signed-in user saved to hide memories, newest first.
func (h handler) hidden(r *http.Request, userID uuid.UUID, _ web.None) ([]Rule, error) {
	return store{h.db, userID}.rules(r.Context())
}

//openapi:schema HiddenMemoryKind
type ruleKind string

const (
	hideMemory  ruleKind = "MEMORY"
	hideEvent   ruleKind = "EVENT"
	hidePlace   ruleKind = "PLACE"
	hideCity    ruleKind = "CITY"
	hideCountry ruleKind = "COUNTRY"
	hideDates   ruleKind = "DATES"
)

func (k *ruleKind) UnmarshalText(text []byte) error {
	return web.OneOf(k, text, hideMemory, hideEvent, hidePlace, hideCity, hideCountry, hideDates)
}

//openapi:schema HideMemoryRequest
//openapi:about Hide memories: one of the hide targets of a memory card.
type hideRequest struct {
	Kind       ruleKind `json:"kind"`
	SubjectKey string   `json:"subjectKey" example:"city:Portugal:Lisbon@2023-12-14/2023-12-17"`
	Label      string   `json:"label" example:"Lisbon, Dec 2023"`
	// Required for EVENT and DATES, absent otherwise.
	DateFrom *day `json:"dateFrom" example:"2023-12-14"`
	// Required for EVENT and DATES, absent otherwise; inclusive.
	DateTo *day `json:"dateTo" example:"2023-12-17"`
}

func (q *hideRequest) Validate(c *problem.Check) { c.Given("kind", q.Kind != "", "must not be null") }

// Hide memories
//
// Saves one of a memory card's hide targets. EVENT and DATES rules need `dateFrom` and `dateTo` (local dates, inclusive), which also end their key;
// other rules have no dates. Hiding what is already hidden returns the existing rule.
//
//openapi:answer Rule saved
func (h handler) hide(r *http.Request, userID uuid.UUID, body hideRequest) (web.With[*Rule], error) {
	rule, created, err := h.Hide(r.Context(), userID, Rule{Kind: body.Kind, SubjectKey: body.SubjectKey, Label: body.Label, DateFrom: body.DateFrom, DateTo: body.DateTo})
	reply := web.With[*Rule]{Body: rule}
	if !created {
		reply.Status = http.StatusOK
	}
	return reply, err
}

type ruleID struct{ ID int64 }

func (q *ruleID) Read(p *web.Parameters) { p.Path("id", &q.ID, "Rule id.", 12) }

// Unhide memories
//
// Removes a hide rule; its memories can appear again.
//
//openapi:answer Rule removed
func (h handler) unhide(r *http.Request, userID uuid.UUID, q ruleID) (web.None, error) {
	return web.None{}, h.Unhide(r.Context(), userID, q.ID)
}

func (day) SchemaOf() any { return web.LocalDate("") }
