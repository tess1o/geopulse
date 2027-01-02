package favorite

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ service *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Favorites")
	api.User("GET /favorites", "FavoritesResource_getFavorites", h.list)
	api.User("GET /favorites/histories/{historyId}", "FavoritesResource_getHistory", h.history, web.Fails(404, "History not found"))
	api.User("GET /favorites/distinct-values", "FavoritesResource_getDistinctValues", h.cities, web.Internal)

	api.User("POST /favorites/points", "FavoritesResource_addPointToFavorites", h.addPoint, web.Created)
	api.User("POST /favorites/areas", "FavoritesResource_addAreaToFavorites", h.addArea, web.Created)
	api.User("PUT /favorites/{favoriteId}", "FavoritesResource_updateFavorite", h.update, web.Fails(403, "The authenticated user does not have permission to access this resource."), web.Fails(409, "The history changed since `expectedRevision`"))
	api.User("DELETE /favorites/{favoriteId}", "FavoritesResource_deleteFavorite", h.delete, web.Fails(404, "Favorite not found"), web.Fails(409, "The history changed since `expectedRevision`"))
	api.User("PUT /favorites/{favoriteId}/period", "FavoritesResource_setPeriod", h.setPeriod, web.Fails(409, "The history changed, or the period overlaps another version"))
	api.User("POST /favorites/{favoriteId}/split", "FavoritesResource_split", h.split, web.Fails(409, "The history changed since `expectedRevision`"))
	api.User("POST /favorites/{favoriteId}/resume", "FavoritesResource_resume", h.resume, web.Fails(409, "The history changed, or another version applies then"))
	api.User("POST /favorites/{favoriteId}/undo-change", "FavoritesResource_undoChange", h.undoChange, web.Fails(409, "The history changed since `expectedRevision`"))

	api.User("POST /favorites/bulk-apply", "FavoritesResource_applyBulkChanges", h.apply, web.Fails(409, "A history changed since its revision, or periods would overlap"))
	api.User("POST /favorites/bulk", "FavoritesResource_bulkAddFavorites", h.addAll, web.Created)
	api.User("PATCH /favorites/bulk-update", "FavoritesResource_bulkUpdateFavorites", h.setCities)
	api.User("POST /favorites/reconcile/bulk", "FavoritesResource_reconcileFavoritesBulk", h.reconcile)
	api.User("GET /favorites/reconcile/jobs/{jobId}", "FavoritesResource_getReconciliationJobProgress", h.reconcileJob)
}

type historyRequest struct{ ID uuid.UUID }

func (q *historyRequest) Read(p *web.Parameters) {
	p.Path("historyId", &q.ID, "History ID, as `historyId` in the favorites list.")
}

type favoriteID struct{ ID int64 }

func (q *favoriteID) Read(p *web.Parameters) {
	p.Path("favoriteId", &q.ID, "Favorite ID.")
}

type changeRequest[T any] struct {
	favoriteID
	Body T
}

func (q *changeRequest[T]) Read(p *web.Parameters) {
	q.favoriteID.Read(p)
	p.Body(&q.Body)
}

type undoChangeRequest changeRequest[undoRequest]

func (q *undoChangeRequest) Read(p *web.Parameters) {
	p.Path("favoriteId", &q.ID, "ID of the version to remove.")
	p.Body(&q.Body)
}

type deleteFavoriteRequest struct {
	favoriteID
	Revision *int64
}

func (q *deleteFavoriteRequest) Read(p *web.Parameters) {
	p.Path("favoriteId", &q.ID, "Favorite ID.")
	p.Query("expectedRevision", &q.Revision, "Revision of the favorite's history the deletion is based on; not checked when absent.")
}

type reconcileJobRequest struct{ ID string }

func (q *reconcileJobRequest) Read(p *web.Parameters) {
	p.Path("jobId", &q.ID, "Reconciliation job ID.")
}

// List favorites
//
// Returns all favorite points and areas of the signed-in user with their names, cities, and countries: every version of every place, each with the
// period it applies to, its history, the history's revision and its status now (ACTIVE, PAST or SCHEDULED).
func (h handler) list(r *http.Request, userID uuid.UUID, _ web.None) (favoritesResponse, error) {
	versions, err := h.service.List(r.Context(), userID)
	return listResponse(versions), err
}

// Get a favorite's history
//
// Returns the versions of one place over time, oldest first, with the gaps between them and the revision to send with changes. Every favorite belongs to
// a history; a favorite that never changed is the only version of its own.
//
//openapi:answer The place's history
func (h handler) history(r *http.Request, userID uuid.UUID, q historyRequest) (favoriteHistory, error) {
	history, err := h.service.History(r.Context(), userID, q.ID)
	return historyResponse(history), err
}

// List favorite cities and countries
//
// Returns the distinct city and country names used by the signed-in user's favorites, for filters and autocomplete.
func (h handler) cities(r *http.Request, userID uuid.UUID, _ web.None) (distinctValues, error) {
	cities, countries, err := h.service.Cities(r.Context(), userID)
	return distinctValues{cities, countries}, err
}

// Add a favorite point
//
// Creates a favorite at a single location, optionally applying only from `validFrom` and/or until `validUntil`. Stays near the point that start in its
// period use the favorite's name. Starts a background timeline regeneration so existing stays pick up the change; the response contains the job ID to
// poll with `GET /api/v1/timeline/jobs/{jobId}`. If a timeline job is already running, its job ID is returned instead and the regeneration runs after it
// finishes.
//
//openapi:answer Point favorite created
func (h handler) addPoint(r *http.Request, userID uuid.UUID, body pointRequest) (changeResponse, error) {
	return respond(h.service.Add(r.Context(), userID, body.favorite()))
}

// Add a favorite area
//
// Creates a favorite covering a polygon or rectangle, such as a campus or a park, optionally applying only from `validFrom` and/or until `validUntil`.
// Stays inside the area that start in its period use the favorite's name. Starts a background timeline regeneration so existing stays pick up the
// change; the response contains the job ID to poll with `GET /api/v1/timeline/jobs/{jobId}`. If a timeline job is already running, its job ID is
// returned instead and the regeneration runs after it finishes.
//
//openapi:answer Area favorite created
func (h handler) addArea(r *http.Request, userID uuid.UUID, body areaRequest) (changeResponse, error) {
	return respond(h.service.Add(r.Context(), userID, body.favorite()))
}

func respond(result *Result, err error) (changeResponse, error) {
	if err != nil {
		return changeResponse{}, err
	}
	return resultResponse(result), nil
}

// Update a favorite
//
// Changes the name, city, country, a point's position or an area's shape of one version of a favorite. The new name applies to every visit named after
// this version. The period the version applies to is never changed here; see `PUT /favorites/{favoriteId}/period`. When the location changes, a
// background timeline regeneration starts from when the version applies and its job ID is returned; otherwise the job ID is empty. If a timeline job is
// already running, its job ID is returned instead and the regeneration runs after it finishes.
//
//openapi:answer Favorite updated
func (h handler) update(r *http.Request, userID uuid.UUID, q changeRequest[updateRequest]) (changeResponse, error) {
	changes, err := (*details)(&q.Body.editDetails).changes()
	if err != nil {
		return changeResponse{}, err
	}
	return respond(h.service.Update(r.Context(), userID, q.ID, changes, q.Body.ExpectedRevision))
}

// Change when a favorite applies
//
// Sets the period one version applies to. Both `validFrom` and `validUntil` must be sent; null means unbounded. The other versions keep their periods
// and must not overlap it; to move shared dates, send final-state PERIOD operations for all changed rows in one `POST /favorites/bulk-apply`.
// Regenerates the timeline from the earliest changed date. If a timeline job is already running, its job ID is returned instead and the regeneration
// runs after it finishes.
//
//openapi:answer Period changed
func (h handler) setPeriod(r *http.Request, userID uuid.UUID, q changeRequest[periodRequest]) (changeResponse, error) {
	body := q.Body
	return respond(h.service.SetPeriod(r.Context(), userID, q.ID, body.ValidFrom.Value, body.ValidUntil.Value, *body.ExpectedRevision))
}

// Change a favorite from a date
//
// For a place that changed, such as a shop replaced by another at the same address. The version keeps applying before `effectiveFrom` and keeps naming
// earlier visits; a new version with the given name, and optionally city, country and location, applies from then until the end of the version's period.
// Regenerates the timeline from that date. If a timeline job is already running, its job ID is returned instead and the regeneration runs after it
// finishes.
//
//openapi:answer Favorite changed from the date
func (h handler) split(r *http.Request, userID uuid.UUID, q changeRequest[splitRequest]) (changeResponse, error) {
	body := q.Body
	details := body.details()
	changes, err := details.changes()
	if err != nil {
		return changeResponse{}, err
	}
	return respond(h.service.Split(r.Context(), userID, q.ID, *body.EffectiveFrom, changes, *body.ExpectedRevision))
}

// Apply an ended favorite again
//
// Creates a copy of the ended version in unoccupied time, from `at` until the next version. Regenerates the timeline from that date. If a timeline job
// is already running, its job ID is returned instead and the regeneration runs after it finishes.
//
//openapi:answer Favorite applies again
func (h handler) resume(r *http.Request, userID uuid.UUID, q changeRequest[resumeRequest]) (changeResponse, error) {
	return respond(h.service.Resume(r.Context(), userID, q.ID, *q.Body.At, *q.Body.ExpectedRevision))
}

// Undo a change of a favorite
//
// Removes this version; the version it took over from applies over its period instead. Later versions are kept. If a timeline job is already running,
// its job ID is returned instead and the regeneration runs after it finishes.
//
//openapi:answer Change undone
func (h handler) undoChange(r *http.Request, userID uuid.UUID, q undoChangeRequest) (changeResponse, error) {
	return respond(h.service.UndoChange(r.Context(), userID, q.ID, *q.Body.ExpectedRevision))
}

// Delete a favorite
//
// Deletes one version of a favorite. Other versions keep their periods; visits in its period fall back to their reverse-geocoded names. Starts a
// background timeline regeneration so existing stays pick up the change; the response contains the job ID to poll with `GET
// /api/v1/timeline/jobs/{jobId}`. If a timeline job is already running, its job ID is returned instead and the regeneration runs after it finishes.
//
//openapi:answer Favorite deleted
func (h handler) delete(r *http.Request, userID uuid.UUID, q deleteFavoriteRequest) (changeResponse, error) {
	return respond(h.service.Delete(r.Context(), userID, q.ID, q.Revision))
}

// Apply queued favorite changes
//
// Atomically creates, edits, changes histories of and deletes favorites, in that order; history changes apply in the given order. Any failure rolls
// back all changes; a failing history change is reported with its `operationIndex`. One timeline regeneration starts after committing, from the
// earliest date the batch affects, and its job ID is returned; the job ID is empty when the batch needs none. If a timeline job is already running,
// its job ID is returned instead and the regeneration runs after it finishes.
//
//openapi:answer Changes applied
func (h handler) apply(r *http.Request, userID uuid.UUID, body batchRequest) (changeResponse, error) {
	batch, err := body.batch()
	if err != nil {
		return changeResponse{}, err
	}
	return respond(h.service.Apply(r.Context(), userID, batch))
}

// Add several favorites
//
// Creates several favorite points and areas in one request, each optionally with a period. The response reports which ones succeeded. A single timeline
// regeneration job is started for all of them. If a timeline job is already running, its job ID is returned instead and the regeneration runs after it
// finishes.
//
//openapi:answer Favorites created
func (h handler) addAll(r *http.Request, userID uuid.UUID, body addAllRequest) (addAllResponse, error) {
	favorites := body.favorites()
	if len(favorites) == 0 {
		return addAllResponse{}, problem.BadRequest("NO_FAVORITES_PROVIDED", "No favorites provided for bulk add")
	}
	result, ids, failures, err := h.service.AddAll(r.Context(), userID, favorites)
	if err != nil {
		return addAllResponse{}, err
	}
	return addAllResponse{bulkResponse: counts(len(favorites), len(failures)), CreatedFavoriteIDs: ids,
		Failures: failures, JobID: result.JobID, RebuildFrom: result.RebuildFrom, Queued: result.Queued}, nil
}

// Set city or country of several favorites
//
// Sets the city, the country, or both, on several favorites at once, for example to fix inconsistent names.
func (h handler) setCities(r *http.Request, userID uuid.UUID, body citiesRequest) (setCitiesResponse, error) {
	city, country := body.values()
	failures, err := h.service.SetCities(r.Context(), userID, body.FavoriteIDs, city, country)
	if err != nil {
		return setCitiesResponse{}, err
	}
	return setCitiesResponse{counts(len(body.FavoriteIDs), len(failures)), failures}, nil
}

// Re-resolve favorite addresses
//
// Starts a background job that looks up the city and country of favorites again with a chosen geocoding provider. Pass specific `favoriteIds`, or set
// `reconcileAll` with optional filters. Only one reconciliation job per user can run at a time. Poll `GET /api/v1/favorites/reconcile/jobs/{jobId}` for
// progress.
func (h handler) reconcile(r *http.Request, userID uuid.UUID, body reconcileRequest) (reconcileStarted, error) {
	job, started, err := h.service.Reconcile(r.Context(), userID, body.ProviderName, body.selection())
	if err != nil {
		return reconcileStarted{}, err
	}
	if !started {
		return reconcileStarted{}, problem.Conflict("RECONCILIATION_ALREADY_ACTIVE", "You already have an active reconciliation job").
			With(map[string]any{"jobId": job})
	}
	return reconcileStarted{job}, nil
}

// Get favorite reconciliation progress
//
// Returns the progress and result of a favorite reconciliation job.
func (h handler) reconcileJob(r *http.Request, userID uuid.UUID, q reconcileJobRequest) (*reconciliationProgress, error) {
	id, err := uuid.Parse(q.ID)
	if err != nil {
		return nil, problem.BadRequest("INVALID_RECONCILIATION_JOB_ID", "Invalid job ID format")
	}
	job := h.service.reconciles.Find(id)
	if job == nil {
		return nil, problem.NotFound("RECONCILIATION_JOB_NOT_FOUND", "Job not found")
	}
	if job.UserID != userID {
		return nil, problem.Forbidden("RECONCILIATION_JOB_ACCESS_DENIED", "Access denied")
	}
	return (*reconciliationProgress)(job), nil
}
