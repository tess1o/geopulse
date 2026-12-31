package mapmatch

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("POST /map-matching-jobs", h.resolve)
	r.User("POST /map-matching-jobs/searches", h.status, "read")
	r.AdminView("GET /admin/settings/map-matching/status", h.state)
	r.Admin("POST /admin/settings/map-matching/rebuilds", h.rebuild)
	r.Admin("POST /admin/settings/map-matching/valhalla/connection-tests", h.test)
}

// given returns every number once. Nulls do not count.
func given(ids []*int64) (all []int64) {
	seen := map[int64]bool{}
	for _, id := range ids {
		if id != nil && !seen[*id] {
			seen[*id] = true
			all = append(all, *id)
		}
	}
	return all
}

func (h handler) resolve(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q struct {
		TripIDs []*int64 `json:"tripIds"`
	}
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	answer, err := h.Resolve(r.Context(), userID, given(q.TripIDs))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, answer)
}

func (h handler) status(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q struct {
		TargetIDs []*int64 `json:"targetIds"`
	}
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	answer, err := h.Status(r.Context(), userID, given(q.TargetIDs))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, answer)
}

func (h handler) state(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	state, err := h.State(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, state)
}

func (h handler) rebuild(w http.ResponseWriter, r *http.Request, adminID uuid.UUID) error {
	done, err := h.Rebuild(r.Context(), r.URL.Query().Get("mode"), adminID, web.ClientIP(r))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, done)
}

func (h handler) test(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	result, err := h.Test(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, result)
}
