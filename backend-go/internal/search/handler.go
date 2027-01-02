package search

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ search *Service }

func Routes(r *web.Router, search *Service) {
	h, api := handler{search}, r.API("Timeline")
	api.User("GET /timeline/search/capabilities", "TimelineSearchResource_capabilities", h.capabilities)
	api.User("POST /timeline/search", "TimelineSearchResource_search", h.find, web.Scopes(web.ScopeRead))
	api.User("GET /timeline/search/text-match", "TimelineSearchResource_textMatch", h.textMatch)
}

// List the available timeline search filters
//
// Returns whether weather and photo filters are available for the signed-in user.
func (h handler) capabilities(r *http.Request, userID uuid.UUID, _ web.None) (Capabilities, error) {
	return h.search.Capabilities(r.Context(), userID)
}

// Find matching days in the authenticated user's timeline
//
// Searches recorded days using the requested filters and returns matching days with evidence and a pagination cursor.
func (h handler) find(r *http.Request, userID uuid.UUID, q searchInput) (*Result, error) {
	return h.search.find(r.Context(), userID, &q.Body)
}

type textQuery struct{ Text string }

func (q *textQuery) Read(p *web.Parameters) { p.Query("text", &q.Text, "Text to match.") }

//openapi:schema TimelineSearchTextMatch
type textMatch struct {
	Matches bool `json:"matches"`
}

// Check whether a text-only search finds any day, without loading results or photos
//
// Returns whether the text matches at least one recorded day in the signed-in user’s timeline.
func (h handler) textMatch(r *http.Request, userID uuid.UUID, q textQuery) (textMatch, error) {
	matches, err := h.search.Matches(r.Context(), userID, q.Text)
	return textMatch{matches}, err
}

func (date) SchemaOf() any { return web.LocalDate("") }
