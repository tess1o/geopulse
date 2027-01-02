package timelineconfig

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ service *Service }

func Routes(r *web.Router, service *Service) {
	h, timeline := handler{service}, r.API("Timeline")
	timeline.User("GET /timeline/preferences", "StreamingTimelineResource_getUserPreferences", h.options)
	api := r.API("Profile & Preferences")
	api.User("PUT /preferences/timeline", "UserResource_updateTimelinePreferences", h.change, web.Also(204, "Preferences updated without starting a job"))
	api.User("DELETE /preferences/timeline", "UserResource_resetPreferencesToDefaults", h.reset, web.Also(204, "Preferences reset without starting a job"))
}

// Get effective timeline settings
//
// Returns the timeline detection settings in effect for the signed-in user: the user's own preferences merged with the server defaults. Change them with
// `PUT /api/v1/preferences/timeline`.
func (h handler) options(r *http.Request, userID uuid.UUID, _ web.None) (Config, error) {
	return h.service.ForUser(r.Context(), userID)
}

type changeRequest struct{ Body changesRequest }

func (q *changeRequest) Read(p *web.Parameters) {
	p.BodyWith(&preferencesPatch{}, func(w http.ResponseWriter, r *http.Request) error {
		return web.ReadJSON(w, r, &q.Body)
	})
}

// Update timeline settings
//
// Changes the settings that control how stays, trips, and data gaps are detected. Changes that affect detection start a timeline regeneration and return
// its job ID; enabling boat detection starts the boat setup job instead. Changes that only affect movement-type classification reclassify existing trips
// in the background and return `204 No Content`. If a timeline job is already running, its job ID is returned instead and the regeneration runs after it
// finishes.
//
//openapi:answer Timeline regeneration or boat setup started
func (h handler) change(r *http.Request, userID uuid.UUID, q changeRequest) (web.Maybe[updated], error) {
	changes, err := q.Body.changes()
	if err != nil {
		return web.Maybe[updated]{}, err
	}
	jobs, err := h.service.Change(r.Context(), userID, changes)
	return jobResponse(jobs), err
}

// Reset timeline settings
//
// Removes the user's own timeline settings so the server defaults apply again, and starts a timeline regeneration when that changes anything. If a
// timeline job is already running, its job ID is returned instead and the regeneration runs after it finishes.
//
//openapi:answer Timeline regeneration started
func (h handler) reset(r *http.Request, userID uuid.UUID, _ web.None) (web.Maybe[updated], error) {
	job, err := h.service.Reset(r.Context(), userID)
	return jobResponse(Jobs{Rebuild: job}), err
}

//openapi:schema TimelinePreferencesUpdateResponse
type updated struct {
	JobID      *uuid.UUID       `json:"jobId,omitempty"`
	BoatJobID  *uuid.UUID       `json:"boatSetupJobId,omitempty"`
	BoatStatus *BoatSetupStatus `json:"boatSetupStatus,omitempty"`
}

func jobResponse(jobs Jobs) web.Maybe[updated] {
	if jobs.Rebuild == nil && jobs.BoatStatus == nil {
		return web.Maybe[updated]{}
	}
	return web.Maybe[updated]{Value: &updated{jobs.Rebuild, jobs.Boats, jobs.BoatStatus}}
}
