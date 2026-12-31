package water

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, s *Service) {
	h := handler{s}
	r.User("GET /trip-planning/boat-setup", h.status)
	r.User("POST /trip-planning/boat-setup", h.start)
	r.User("GET /trip-planning/boat-setup/jobs/{id}", h.job)
}

type handler struct{ service *Service }

func (h handler) status(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	status, err := h.service.Status(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, status)
}

func (h handler) start(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	status, err := h.service.start(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]any{"jobId": status.JobID, "status": status})
}

func (h handler) job(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	status, err := h.service.Job(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, status)
}
