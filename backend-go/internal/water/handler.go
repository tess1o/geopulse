package water

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, s *Service) {
	h, api := handler{s}, r.API("Timeline")
	api.User("GET /trip-planning/boat-setup", "BoatSetupResource_getStatus", h.status, web.Internal)
	api.User("POST /trip-planning/boat-setup", "BoatSetupResource_startSetup", h.start, web.Internal)
	api.User("GET /trip-planning/boat-setup/jobs/{jobId}", "BoatSetupResource_getJob", h.job, web.Internal)
}

type handler struct{ service *Service }

type jobRequest struct{ ID uuid.UUID }

func (q *jobRequest) Read(p *web.Parameters) {
	p.Path("jobId", &q.ID, "Setup job ID.")
}

//openapi:schema BoatSetupStartResponseDTO
type started struct {
	JobID  *uuid.UUID `json:"jobId"`
	Status *Status    `json:"status"`
}

// Get boat detection setup status
//
// Returns whether boat detection is ready for the signed-in user: whether the water dataset is imported on the server and how many of the user's GPS
// points have been checked against it, or the progress of a running setup job.
func (h handler) status(r *http.Request, userID uuid.UUID, _ web.None) (*Status, error) {
	return h.service.Status(r.Context(), userID)
}

// Set up boat detection
//
// Starts a background job that prepares boat detection: it downloads and imports the water dataset if the server does not have it yet, checks the user's
// GPS points against it so trips over water can be classified as `BOAT`, and reclassifies existing trips. Poll `GET
// /api/v1/trip-planning/boat-setup/jobs/{jobId}` for progress.
func (h handler) start(r *http.Request, userID uuid.UUID, _ web.None) (started, error) {
	status, err := h.service.start(r.Context(), userID)
	if err != nil {
		return started{}, err
	}
	return started{JobID: status.JobID, Status: status}, nil
}

// Get boat detection setup job
//
// Returns the progress of a boat detection setup job.
func (h handler) job(r *http.Request, userID uuid.UUID, q jobRequest) (*Status, error) {
	return h.service.Job(r.Context(), userID, q.ID)
}
