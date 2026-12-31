package timelineconfig

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ service *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /timeline/preferences", h.options)
	r.User("PUT /preferences/timeline", h.change)
	r.User("DELETE /preferences/timeline", h.reset)
}

func (h handler) options(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	options, err := h.service.ForUser(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, options)
}

func (h handler) change(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body changesRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	changes, err := body.changes()
	if err != nil {
		return err
	}
	jobs, err := h.service.Change(r.Context(), userID, changes)
	if err != nil {
		return err
	}
	return write(w, jobs)
}

func (h handler) reset(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	job, err := h.service.Reset(r.Context(), userID)
	if err != nil {
		return err
	}
	return write(w, Jobs{Rebuild: job})
}

func write(w http.ResponseWriter, jobs Jobs) error {
	if jobs.Rebuild == nil && jobs.BoatStatus == nil {
		return web.NoContent(w)
	}
	return web.WriteJSON(w, struct {
		JobID      *uuid.UUID `json:"jobId,omitempty"`
		BoatJobID  *uuid.UUID `json:"boatSetupJobId,omitempty"`
		BoatStatus any        `json:"boatSetupStatus,omitempty"`
	}{jobs.Rebuild, jobs.Boats, jobs.BoatStatus})
}
