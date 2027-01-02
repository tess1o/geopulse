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
	h, api := &handler{jobs, diagnostics}, r.API("Timeline")
	api.User("POST /timeline/jobs", "StreamingTimelineResource_regenerateAllTimeline", h.start)
	api.User("GET /timeline/jobs/current", "StreamingTimelineResource_getActiveJob", h.current, web.Also(204, "No timeline job is running"))
	api.User("GET /timeline/jobs/history", "StreamingTimelineResource_getJobHistory", h.history)
	api.User("GET /timeline/jobs/{jobId}", "StreamingTimelineResource_getJobProgress", h.job)
	api.User("GET /timeline/jobs/{jobId}/diagnostics", "StreamingTimelineResource_getJobDiagnostics", h.diagnose)
	corrections := r.API("Timeline Corrections")
	corrections.User("GET /trips/{tripId}/timeline/classification", "TripTimelineResource_getTripClassificationDetails", h.explainType)
}

type handler struct {
	jobs        *Runner
	diagnostics *Diagnostics
}

//openapi:schema JobResponse
type startedJob struct {
	JobID uuid.UUID `json:"jobId"`
}

type jobRequest struct{ ID string }

func (q *jobRequest) Read(p *web.Parameters) {
	p.Path("jobId", &q.ID, "Timeline job ID.")
}

type classificationRequest struct{ ID int64 }

func (q *classificationRequest) Read(p *web.Parameters) {
	p.Path("tripId", &q.ID, "ID of a trip (movement) on the timeline, as returned by `GET /api/v1/timeline`. Not a planned trip ID.")
}

// Regenerate the timeline
//
// Starts a background job that rebuilds the whole timeline of the signed-in user from GPS points, using the current timeline settings. Manual overrides
// are kept. Only one timeline job per user can run at a time. Poll `GET /api/v1/timeline/jobs/{jobId}` for progress.
func (h *handler) start(_ *http.Request, userID uuid.UUID, _ web.None) (startedJob, error) {
	id, started := h.jobs.Start(userID)
	if !started {
		return startedJob{}, &problem.Error{Status: http.StatusConflict, Code: "TIMELINE_JOB_ALREADY_ACTIVE", Detail: "A timeline job is already active"}
	}
	return startedJob{JobID: id}, nil
}

// Get the running timeline job
//
// Returns the timeline job that is currently running for the signed-in user, or `204 No Content` when none is running.
//
//openapi:answer Running timeline job
func (h *handler) current(_ *http.Request, userID uuid.UUID, _ web.None) (web.Maybe[Job], error) {
	return web.Maybe[Job]{Value: h.jobs.active(userID)}, nil
}

// List recent timeline jobs
//
// Returns recently finished timeline jobs of the signed-in user.
func (h *handler) history(_ *http.Request, userID uuid.UUID, _ web.None) ([]Job, error) {
	return slices.DeleteFunc(h.jobs.list(userID), func(j Job) bool { return j.Active }), nil
}

// Get timeline job progress
//
// Returns the progress of a timeline generation job: status, current step, and percentage.
func (h *handler) job(_ *http.Request, userID uuid.UUID, q jobRequest) (*Job, error) {
	return h.ownJob(q.ID, userID)
}

// Get timeline job diagnostics
//
// Returns what is needed to understand a slow or failed timeline job: its steps with timings, counters and memory, the backend's limits and version, the
// settings that change how much work a rebuild is, and the database settings. It contains no coordinates, place names, notes or event times; the rebuilt
// period is given as dates only.
func (h *handler) diagnose(r *http.Request, userID uuid.UUID, q jobRequest) (*report, error) {
	job, err := h.ownJob(q.ID, userID)
	if err != nil {
		return nil, err
	}
	return h.diagnostics.of(r.Context(), job)
}

func (h *handler) ownJob(text string, userID uuid.UUID) (*Job, error) {
	parameters := map[string]any{"jobId": text}
	id, err := uuid.Parse(text)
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

// Explain a movement type
//
// Explains how the movement type of a timeline trip was detected: the speed and distance figures used and the thresholds of each movement type.
func (h *handler) explainType(r *http.Request, userID uuid.UUID, q classificationRequest) (*TypeExplanation, error) {
	return h.jobs.service.ExplainType(r.Context(), userID, q.ID)
}
