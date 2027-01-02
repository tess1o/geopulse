package mapmatch

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Timeline")
	api.User("POST /map-matching-jobs", "MapMatchingResource_resolve", h.resolve, web.Internal)
	api.User("POST /map-matching-jobs/searches", "MapMatchingResource_status", h.status, web.Internal, web.Scopes(web.ScopeRead))
	admin := r.API("Admin: System Settings")
	admin.AdminView("GET /admin/settings/map-matching/status", "AdminSettingsResource_mapMatchingStatus", h.state, web.Internal)
	admin.Admin("POST /admin/settings/map-matching/rebuilds", "AdminSettingsResource_rebuildMapMatching", h.rebuild)
	admin.Admin("POST /admin/settings/map-matching/valhalla/connection-tests", "AdminSettingsResource_testValhallaConnection", h.test, web.Internal)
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

//openapi:schema MapMatchingResolutionRequest
type resolveRequest struct {
	TripIDs []*int64 `json:"tripIds"`
}

// Snap trips to roads
//
// Returns road-snapped paths for up to 100 timeline trips, when map matching is enabled for the user. Trips that are not matched yet are queued; their
// entries say when to check again (`pollAfterMs`). Check them with `POST /api/v1/map-matching-jobs/searches`.
func (h handler) resolve(r *http.Request, userID uuid.UUID, q resolveRequest) (*Resolutions, error) {
	return h.Resolve(r.Context(), userID, given(q.TripIDs))
}

//openapi:schema MapMatchingStatusRequest
type statusRequest struct {
	TargetIDs []*int64 `json:"targetIds"`
}

// Check map matching results
//
// Returns the current state and, when finished, the snapped path of up to 100 queued map matching targets.
func (h handler) status(r *http.Request, userID uuid.UUID, q statusRequest) ([]Resolution, error) {
	return h.Status(r.Context(), userID, given(q.TargetIDs))
}

// Get map matching status
//
// Returns the state of the background map matching worker: whether it is enabled, the provider, and queue and result counts.
func (h handler) state(r *http.Request, _ uuid.UUID, _ web.None) (*State, error) {
	return h.State(r.Context())
}

type rebuildQuery struct{ Mode string }

func (q *rebuildQuery) Read(p *web.Parameters) {
	p.Query("mode", &q.Mode, "`UNSUCCESSFUL` (default) or `ALL`.", "UNSUCCESSFUL")
}

// Re-run map matching
//
// Re-runs map matching over the stored history of all users. By default only trips that never got a usable match are queued again; with `mode=ALL` every
// stored result is deleted and the whole history is matched again. Requires map matching, historical backfill, and Valhalla to be configured.
func (h handler) rebuild(r *http.Request, adminID uuid.UUID, q rebuildQuery) (*rebuilt, error) {
	return h.Rebuild(r.Context(), q.Mode, adminID, web.ClientIP(r))
}

// Test Valhalla
//
// Checks that the configured Valhalla server, used for map matching and route drawing, is reachable.
func (h handler) test(r *http.Request, _ uuid.UUID, _ web.None) (*tested, error) {
	return h.Test(r.Context())
}
