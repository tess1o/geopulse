package search

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ search *Service }

func Routes(r *web.Router, search *Service) {
	h := handler{search}
	r.User("GET /timeline/search/capabilities", h.capabilities)
	r.User("POST /timeline/search", h.find, "read")
	r.User("GET /timeline/search/text-match", h.textMatch)
}

func (h handler) capabilities(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	c, err := h.search.Capabilities(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, c)
}

func (h handler) find(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q, err := read(w, r)
	if err != nil {
		return err
	}
	found, err := h.search.find(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, found)
}

func (h handler) textMatch(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	matches, err := h.search.Matches(r.Context(), userID, r.URL.Query().Get("text"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Matches bool `json:"matches"`
	}{matches})
}
