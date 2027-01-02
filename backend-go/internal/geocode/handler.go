package geocode

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Geocoder }

func Routes(r *web.Router, g *Geocoder) {
	h, api := handler{g}, r.API("Geocoding")
	admin := r.API("Admin: Geocoding Providers")
	admin.AdminView("GET /admin/geocoding/providers", "AdminCustomGeocodingProviderResource_list", h.customProviders)
	admin.Admin("POST /admin/geocoding/providers", "AdminCustomGeocodingProviderResource_create", h.addProvider, web.Created)
	admin.Admin("PUT /admin/geocoding/providers/{name}", "AdminCustomGeocodingProviderResource_update", h.changeProvider)
	admin.Admin("DELETE /admin/geocoding/providers/{name}", "AdminCustomGeocodingProviderResource_delete", h.deleteProvider)
	admin.AdminView("GET /admin/geocoding/cache/unused", "AdminGeocodingCacheResource_countUnused", h.countUnused)
	admin.Admin("DELETE /admin/geocoding/cache/unused", "AdminGeocodingCacheResource_purgeUnused", h.purgeUnused)
	api.User("GET /geocoding", "ReverseGeocodingResource_getGeocodingResults", h.page)
	api.User("POST /geocoding/reconcile/single", "ReverseGeocodingResource_reconcileSingle", h.reconcileNow)
	api.User("POST /geocoding/reconcile/bulk", "ReverseGeocodingResource_reconcileWithProviderBulk", h.startReconcile)
	api.User("GET /geocoding/reconcile/jobs/{jobId}", "ReverseGeocodingResource_getReconciliationJobProgress", h.job)
	api.User("GET /geocoding/normalization-rules", "ReverseGeocodingResource_listNormalizationRules", h.rules)
	api.User("POST /geocoding/normalization-rules/apply", "ReverseGeocodingResource_applyNormalizationRules", h.applyRules)
	api.User("POST /geocoding/normalization-rules/{id}/apply", "ReverseGeocodingResource_applyNormalizationRule", h.applyRule)
	api.User("POST /geocoding/normalization-rules", "ReverseGeocodingResource_createNormalizationRule", h.createRule, web.Created)
	api.User("PUT /geocoding/normalization-rules/{id}", "ReverseGeocodingResource_updateNormalizationRule", h.updateRule)
	api.User("DELETE /geocoding/normalization-rules/{id}", "ReverseGeocodingResource_deleteNormalizationRule", h.deleteRule)
	api.User("GET /geocoding/{id}", "ReverseGeocodingResource_getGeocodingResult", h.result)
	api.User("PUT /geocoding/{id}", "ReverseGeocodingResource_updateGeocodingResult", h.update)
	api.User("PATCH /geocoding/bulk-update", "ReverseGeocodingResource_bulkUpdateGeocoding", h.bulk)
	api.User("GET /geocoding/distinct-values", "ReverseGeocodingResource_getDistinctValues", h.distinct, web.Internal)
	api.User("GET /geocoding/providers", "ReverseGeocodingResource_getEnabledProviders", h.providerList)
	api.User("GET /geocoding/providers/available", "ReverseGeocodingResource_getProvidersWithData", h.providersWithData)
	api.User("POST /geocoding/{id}/reconciliation-candidates", "ReverseGeocodingResource_previewCandidates", h.previewCandidates)
	api.User("POST /geocoding/{id}/reconciliation-selection", "ReverseGeocodingResource_selectCandidate", h.selectCandidate)
}

type pageRequest struct {
	Provider, Search, Sort, Direction string
	Page, Limit                       int
}

func (q *pageRequest) Read(p *web.Parameters) {
	q.Page, q.Limit = 1, 50
	q.Sort, q.Direction = "lastAccessedAt", "desc"
	p.Query("page", &q.Page, "Page number, starting at 1.")
	p.Query("limit", &q.Limit, "Page size. Defaults to 50.")
	p.Query("providerName", &q.Provider, "Only results from this geocoding provider.", "Nominatim")
	p.Query("searchText", &q.Search, "Text to search for in the name, city, or country.")
	p.Query("sortField", &q.Sort, "Sort field: `displayName`, `city`, `country`, `providerName`, `createdAt`, or `lastAccessedAt` (default).")
	p.Query("sortDirection", &q.Direction, "Sort direction: `asc` or `desc`. Defaults to `desc`.")
}

type addressID struct{ ID int64 }

func (q *addressID) Read(p *web.Parameters) { p.Path("id", &q.ID, "Geocoding result ID.") }

type addressBody[T any] struct {
	addressID
	Body T
}

func (q *addressBody[T]) Read(p *web.Parameters) {
	q.addressID.Read(p)
	p.Body(&q.Body)
}

type ruleID struct{ ID int64 }

func (q *ruleID) Read(p *web.Parameters) { p.Path("id", &q.ID, "Normalization rule ID.") }

type editRuleRequest struct {
	ruleID
	Body updateRuleRequest
}

func (q *editRuleRequest) Read(p *web.Parameters) {
	q.ruleID.Read(p)
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		if q.ID == 0 {
			return missingRule()
		}
		return web.ReadJSON(w, r, &q.Body)
	})
}

type applyOneRequest struct {
	ruleID
	Body applyRequest
}

func (q *applyOneRequest) Read(p *web.Parameters) {
	p.Body(&q.Body)
	q.ruleID.Read(p)
}

type jobRequest struct{ ID string }

func (q *jobRequest) Read(p *web.Parameters) { p.Path("jobId", &q.ID, "Job ID.") }

type namedProvider struct{ Name string }

func (q *namedProvider) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "Provider name (identifier).", "my-nominatim")
}

type editProviderRequest struct {
	namedProvider
	Body providerRequest
}

func (q *editProviderRequest) Read(p *web.Parameters) {
	p.Body(&q.Body)
	q.namedProvider.Read(p)
}

// List geocoding results
//
// Returns the reverse-geocoding results used by the signed-in user's stays, one page at a time, with optional provider and text filters.
func (h handler) page(r *http.Request, userID uuid.UUID, q pageRequest) (resultPage, error) {
	f := resultFilter{q.Provider, q.Search, q.Sort, q.Direction, q.Page, q.Limit}
	if f.page < 1 || f.limit < 1 {
		return resultPage{}, invalidRequest("page and limit must be positive")
	}
	items, total, err := store{h.db}.page(r.Context(), userID, f)
	return resultPage{items, f.page, f.limit, total, (total + int64(f.limit) - 1) / int64(f.limit)}, err
}

// Get a geocoding result
//
// Returns one reverse-geocoding result: name, address, city, country, coordinates, and provider. A shared provider result is returned only while the
// signed-in user's stays or corrections use it; any other shared result, and another user's private copy, is not found.
func (h handler) result(r *http.Request, userID uuid.UUID, q addressID) (*result, error) {
	return h.get(r.Context(), userID, q.ID)
}

// Update a geocoding result
//
// Corrects the name, city, or country of a reverse-geocoding result. Shared provider results are not changed: the first edit creates a private copy for
// the signed-in user, and the user's stays are updated to use it.
func (h handler) update(r *http.Request, userID uuid.UUID, q addressBody[update]) (*result, error) {
	return h.change(r.Context(), userID, q.ID, func(_ store, _ *result) (*Address, error) {
		return &Address{Name: q.Body.DisplayName, City: q.Body.City, Country: q.Body.Country}, nil
	})
}

// Set city or country of several results
//
// Sets the city, the country, or both, on several geocoding results at once. Shared provider results are not changed: the first edit creates a private
// copy for the signed-in user, and the user's stays are updated to use it.
func (h handler) bulk(r *http.Request, userID uuid.UUID, q bulkUpdate) (*bulkUpdateResult, error) {
	return h.bulkUpdate(r.Context(), userID, q)
}

// List geocoded cities and countries
//
// Returns the distinct city and country names in the signed-in user's geocoding results, for filters and autocomplete.
func (h handler) distinct(r *http.Request, userID uuid.UUID, _ web.None) (distinctResponse, error) {
	values, err := store{h.db}.distinct(r.Context(), userID)
	return distinctResponse{values.Cities, values.Countries}, err
}

// List providers used by your data
//
// Returns the names of the providers that produced the signed-in user's geocoding results, for filtering.
func (h handler) providersWithData(r *http.Request, userID uuid.UUID, _ web.None) ([]string, error) {
	values, err := store{h.db}.distinct(r.Context(), userID)
	return values.Providers, err
}

// List geocoding providers
//
// Returns the geocoding providers enabled on this server, which can be used for re-resolving locations.
func (h handler) providerList(r *http.Request, _ uuid.UUID, _ web.None) ([]providerInfo, error) {
	return h.providers(r.Context())
}

// Preview provider candidates for a single geocoding entry
//
// Fetches candidates from the selected enabled geocoding provider without changing the entry. Returns a preview ID and candidate IDs for selection. The
// preview expires after ten minutes or when the user requests another preview.
func (h handler) previewCandidates(r *http.Request, userID uuid.UUID, q addressBody[candidateRequest]) (*candidatePreview, error) {
	return h.preview(r.Context(), userID, q.ID, q.Body.Provider)
}

// Apply a previewed candidate to the user's linked stays
//
// Applies a candidate from the user's current preview to the geocoding entry and their linked stays. Rejects expired previews or entries changed since
// preview, and preserves other users' data when the entry is shared.
func (h handler) selectCandidate(r *http.Request, userID uuid.UUID, q addressBody[selection]) (*result, error) {
	return h.selectAddress(r.Context(), userID, q.ID, q.Body)
}

// List normalization rules
//
// Returns the signed-in user's rules for renaming cities or countries, for example "Kiev" to "Kyiv".
func (h handler) rules(r *http.Request, userID uuid.UUID, _ web.None) ([]rule, error) {
	return store{h.db}.rules(r.Context(), userID)
}

// Create a normalization rule
//
// Creates a rule that renames a country (`ruleType: COUNTRY`) or a city within a country (`ruleType: CITY`). New favorites and re-resolved locations use
// the rule automatically; apply it to existing data with the apply endpoints.
//
//openapi:answer Normalization rule created
func (h handler) createRule(r *http.Request, userID uuid.UUID, q ruleRequest) (*rule, error) {
	return h.saveRule(r, userID, 0, q)
}

// Update a normalization rule
//
// Changes the source or target names of a normalization rule. Existing data is not changed until the rule is applied.
func (h handler) updateRule(r *http.Request, userID uuid.UUID, q editRuleRequest) (*rule, error) {
	return h.saveRule(r, userID, q.ID, ruleRequest(q.Body))
}

func (h handler) saveRule(r *http.Request, userID uuid.UUID, id int64, q ruleRequest) (*rule, error) {
	if q.RuleType != "CITY" && q.RuleType != "COUNTRY" {
		err := problem.BadRequest("BAD_REQUEST", "Malformed request body")
		err.Field = "ruleType"
		return nil, err
	}
	return h.writeRule(r.Context(), userID, id, q)
}

// Delete a normalization rule
//
// Deletes a normalization rule. Names it already changed stay as they are.
func (h handler) deleteRule(r *http.Request, userID uuid.UUID, q ruleID) (web.None, error) {
	return web.None{}, h.removeRule(r.Context(), userID, q.ID)
}

// Re-resolve one geocoding result
//
// Looks up the given locations again with a chosen geocoding provider and returns the result immediately, without a background job.
func (h handler) reconcileNow(r *http.Request, userID uuid.UUID, q reconcileRequest) (*reconcileResult, error) {
	return h.Geocoder.reconcileNow(r.Context(), userID, q)
}

// Re-resolve geocoding results
//
// Starts a background job that looks up locations again with a chosen geocoding provider and updates the results that changed. Pass specific
// `geocodingIds`, or set `reconcileAll` with an optional provider filter. Poll `GET /api/v1/geocoding/reconcile/jobs/{jobId}` for progress. Only one
// such job per user can run at a time.
func (h handler) startReconcile(r *http.Request, userID uuid.UUID, q reconcileRequest) (jobStarted, error) {
	id, err := h.Geocoder.startReconcile(r.Context(), userID, q)
	return jobStarted{id}, err
}

// Get geocoding job progress
//
// Returns the progress and result of a geocoding reconciliation or normalization job.
func (h handler) job(r *http.Request, userID uuid.UUID, q jobRequest) (*reconciliationProgress, error) {
	id, err := uuid.Parse(q.ID)
	params := map[string]any{"jobId": q.ID}
	if err != nil {
		return nil, problem.BadRequest("INVALID_RECONCILIATION_JOB_ID", "Invalid job ID format").With(params)
	}
	job := h.jobs.Find(id)
	if job == nil {
		return nil, problem.NotFound("RECONCILIATION_JOB_NOT_FOUND", "Reconciliation job not found").With(params)
	}
	if job.UserID != userID {
		return nil, problem.Forbidden("RECONCILIATION_JOB_ACCESS_DENIED", "Access denied")
	}
	return (*reconciliationProgress)(job), nil
}

// Apply all normalization rules
//
// Starts a background job that applies all of the user's normalization rules to existing geocoding results, favorites, or both. Poll `GET
// /api/v1/geocoding/reconcile/jobs/{jobId}` for progress. Only one such job per user can run at a time.
func (h handler) applyRules(r *http.Request, userID uuid.UUID, q applyRequest) (jobStarted, error) {
	id, err := h.Geocoder.applyRules(r.Context(), userID, nil, q)
	return jobStarted{id}, err
}

// Apply one normalization rule
//
// Starts a background job that applies a single normalization rule to existing geocoding results, favorites, or both. Poll `GET
// /api/v1/geocoding/reconcile/jobs/{jobId}` for progress. Only one such job per user can run at a time.
func (h handler) applyRule(r *http.Request, userID uuid.UUID, q applyOneRequest) (jobStarted, error) {
	rule, err := h.ownedRule(r.Context(), userID, q.ID)
	if err != nil {
		return jobStarted{}, err
	}
	id, err := h.Geocoder.applyRules(r.Context(), userID, rule, q.Body)
	return jobStarted{id}, err
}

// List custom geocoding providers
//
// Returns the additional reverse-geocoding providers configured on this server.
func (h handler) customProviders(r *http.Request, _ uuid.UUID, _ web.None) ([]*customResponse, error) {
	all, err := h.Geocoder.customProviders(r.Context())
	if err != nil {
		return nil, err
	}
	list := make([]*customResponse, len(all))
	for i, c := range all {
		if list[i], err = h.response(c); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// Add a custom geocoding provider
//
// Adds a reverse-geocoding provider instance of type `nominatim` or `photon`, such as a self-hosted server, with optional language, extra HTTP headers,
// and a delay between requests. It can then be chosen as the primary or fallback provider in the geocoding settings.
//
//openapi:answer Geocoding provider created
func (h handler) addProvider(r *http.Request, _ uuid.UUID, q providerRequest) (*customResponse, error) {
	c, err := h.Geocoder.addProvider(r.Context(), q.definition())
	if err != nil {
		return nil, err
	}
	return h.response(c)
}

// Update a custom geocoding provider
//
// Updates a custom reverse-geocoding provider.
func (h handler) changeProvider(r *http.Request, _ uuid.UUID, q editProviderRequest) (*customResponse, error) {
	c, err := h.Geocoder.changeProvider(r.Context(), q.Name, q.Body.definition())
	if err != nil {
		return nil, err
	}
	return h.response(c)
}

// Delete a custom geocoding provider
//
// Deletes a custom reverse-geocoding provider. A provider selected as primary or fallback cannot be deleted.
func (h handler) deleteProvider(r *http.Request, _ uuid.UUID, q namedProvider) (web.None, error) {
	return web.None{}, h.Geocoder.deleteProvider(r.Context(), q.Name)
}

// Count unused shared geocoding cache entries
//
// Counts provider cache entries with no remaining stay or correction reference. Private place customizations are excluded.
func (h handler) countUnused(r *http.Request, _ uuid.UUID, _ web.None) (cacheCount, error) {
	n, err := store{h.db}.countUnused(r.Context())
	return cacheCount{n}, err
}

// Purge unused shared geocoding cache entries
//
// Deletes unreferenced shared provider entries in batches and returns the deleted count. Private customizations are preserved. Future stays may query
// the provider again. Recorded in the admin audit log.
func (h handler) purgeUnused(r *http.Request, userID uuid.UUID, _ web.None) (cacheCount, error) {
	n, err := h.PurgeUnused(web.WithoutTimeout(r), userID, web.ClientIP(r))
	return cacheCount{n}, err
}
