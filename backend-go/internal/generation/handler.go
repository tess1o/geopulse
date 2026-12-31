package generation

import (
	"net/http"
	"slices"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Routes adds the endpoints of the jobs, and the one that explains the type of a trip.
func Routes(r *web.Router, jobs *Runner, diagnostics *Diagnostics) {
	h := &handler{jobs, diagnostics}
	r.User("POST /timeline/jobs", h.start)
	r.User("GET /timeline/jobs/current", h.current)
	r.User("GET /timeline/jobs/history", h.history)
	r.User("GET /timeline/jobs/{id}", h.job)
	r.User("GET /timeline/jobs/{id}/diagnostics", h.diagnose)
	r.User("GET /trips/{id}/timeline/classification", h.explainType) // a movement on the timeline, not a planned trip
}

type handler struct {
	jobs        *Runner
	diagnostics *Diagnostics
}

func (h *handler) start(w http.ResponseWriter, _ *http.Request, userID uuid.UUID) error {
	id, started := h.jobs.Start(userID)
	if !started {
		return &problem.Error{Status: http.StatusConflict, Code: "TIMELINE_JOB_ALREADY_ACTIVE", Detail: "A timeline job is already active"}
	}
	return web.WriteJSON(w, map[string]uuid.UUID{"jobId": id})
}

func (h *handler) current(w http.ResponseWriter, _ *http.Request, userID uuid.UUID) error {
	return web.WriteOptional(w, h.jobs.active(userID))
}

func (h *handler) history(w http.ResponseWriter, _ *http.Request, userID uuid.UUID) error {
	return web.WriteJSON(w, slices.DeleteFunc(h.jobs.list(userID), func(j Job) bool { return j.Active }))
}

func (h *handler) job(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	job, err := h.ownJob(r, userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, job)
}

func (h *handler) diagnose(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	job, err := h.ownJob(r, userID)
	if err != nil {
		return err
	}
	report, err := h.diagnostics.of(r.Context(), job)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, report)
}

func (h *handler) ownJob(r *http.Request, userID uuid.UUID) (*Job, error) {
	parameters := map[string]any{"jobId": r.PathValue("id")}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return nil, problem.BadRequest("INVALID_TIMELINE_JOB_ID", "Invalid job ID format").With(parameters)
	}
	job := h.jobs.find(id)
	switch {
	case job == nil:
		return nil, problem.NotFound("TIMELINE_JOB_NOT_FOUND", "Timeline job not found").With(parameters)
	case job.UserID != userID:
		return nil, problem.Forbidden("TIMELINE_JOB_ACCESS_DENIED", "Access denied")
	}
	return job, nil
}

func (h *handler) explainType(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	explanation, err := h.jobs.service.ExplainType(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, explanation)
}
