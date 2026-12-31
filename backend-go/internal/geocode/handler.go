package geocode

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Geocoder }

func Routes(r *web.Router, g *Geocoder) {
	h := handler{g}
	r.AdminView("GET /admin/geocoding/providers", h.customProviders)
	r.Admin("POST /admin/geocoding/providers", h.addProvider)
	r.Admin("PUT /admin/geocoding/providers/{name}", h.changeProvider)
	r.Admin("DELETE /admin/geocoding/providers/{name}", h.deleteProvider)
	r.AdminView("GET /admin/geocoding/cache/unused", h.countUnused)
	r.Admin("DELETE /admin/geocoding/cache/unused", h.purgeUnused)
	r.User("GET /geocoding", h.page)
	r.User("POST /geocoding/reconcile/single", h.reconcileNow)
	r.User("POST /geocoding/reconcile/bulk", h.startReconcile)
	r.User("GET /geocoding/reconcile/jobs/{jobId}", h.job)
	r.User("GET /geocoding/normalization-rules", h.rules)
	r.User("POST /geocoding/normalization-rules/apply", h.applyRules)
	r.User("POST /geocoding/normalization-rules/{id}/apply", h.applyRules)
	r.User("POST /geocoding/normalization-rules", h.saveRule)
	r.User("PUT /geocoding/normalization-rules/{id}", h.saveRule)
	r.User("DELETE /geocoding/normalization-rules/{id}", h.deleteRule)
	r.User("GET /geocoding/{id}", h.result)
	r.User("PUT /geocoding/{id}", h.update)
	r.User("PATCH /geocoding/bulk-update", h.bulk)
	r.User("GET /geocoding/distinct-values", h.distinct)
	r.User("GET /geocoding/providers", h.providerList)
	r.User("GET /geocoding/providers/available", h.providersWithData)
	r.User("POST /geocoding/{id}/reconciliation-candidates", h.previewCandidates)
	r.User("POST /geocoding/{id}/reconciliation-selection", h.selectCandidate)
}

func (h handler) page(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q := r.URL.Query()
	f := resultFilter{q.Get("providerName"), q.Get("searchText"), q.Get("sortField"), q.Get("sortDirection"), 1, 50}
	if err := web.Int(r, "page", &f.page); err != nil {
		return err
	}
	if err := web.Int(r, "limit", &f.limit); err != nil {
		return err
	}
	if f.page < 1 || f.limit < 1 {
		return invalidRequest("page and limit must be positive")
	}
	items, total, err := store{h.db}.page(r.Context(), userID, f)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Items         []result `json:"items"`
		Page          int      `json:"page"`
		Size          int      `json:"size"`
		TotalElements int64    `json:"totalElements"`
		TotalPages    int64    `json:"totalPages"`
	}{items, f.page, f.limit, total, (total + int64(f.limit) - 1) / int64(f.limit)})
}

func (h handler) result(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	out, err := h.get(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var q update
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	out, err := h.change(r.Context(), userID, id, func(_ store, _ *result) (*Address, error) {
		return &Address{Name: q.DisplayName, City: q.City, Country: q.Country}, nil
	})
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) bulk(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q bulkUpdate
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	out, err := h.bulkUpdate(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) distinct(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	values, err := store{h.db}.distinct(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string][]string{"cities": values.Cities, "countries": values.Countries})
}

func (h handler) providersWithData(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	values, err := store{h.db}.distinct(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, values.Providers)
}

func (h handler) providerList(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	values, err := h.providers(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, values)
}

func (h handler) previewCandidates(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var q candidateRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	out, err := h.preview(r.Context(), userID, id, q.Provider)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) selectCandidate(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var q selection
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	out, err := h.selectAddress(r.Context(), userID, id, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) rules(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	out, err := store{h.db}.rules(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) saveRule(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var id int64
	if r.Method == http.MethodPut {
		var err error
		if id, err = web.PathID(r, "id"); err != nil {
			return err
		}
		if id == 0 {
			return missingRule()
		}
	}
	var q ruleRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	if q.RuleType != "CITY" && q.RuleType != "COUNTRY" {
		err := problem.BadRequest("BAD_REQUEST", "Malformed request body")
		err.Field = "ruleType"
		return err
	}
	out, err := h.writeRule(r.Context(), userID, id, q)
	if err != nil {
		return err
	}
	if r.Method == http.MethodPost {
		return web.WriteCreated(w, out)
	}
	return web.WriteJSON(w, out)
}

func (h handler) deleteRule(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	if err := h.removeRule(r.Context(), userID, id); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) reconcileNow(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q reconcileRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	out, err := h.Geocoder.reconcileNow(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) startReconcile(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q reconcileRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	id, err := h.Geocoder.startReconcile(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]uuid.UUID{"jobId": id})
}

func (h handler) job(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	raw := r.PathValue("jobId")
	id, err := uuid.Parse(raw)
	params := map[string]any{"jobId": raw}
	if err != nil {
		return problem.BadRequest("INVALID_RECONCILIATION_JOB_ID", "Invalid job ID format").With(params)
	}
	job := h.jobs.Find(id)
	if job == nil {
		return problem.NotFound("RECONCILIATION_JOB_NOT_FOUND", "Reconciliation job not found").With(params)
	}
	if job.UserID != userID {
		return problem.Forbidden("RECONCILIATION_JOB_ACCESS_DENIED", "Access denied")
	}
	return web.WriteJSON(w, job)
}

func (h handler) applyRules(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q applyRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	var single *rule
	if r.PathValue("id") != "" {
		id, err := web.PathID(r, "id")
		if err != nil {
			return err
		}
		if single, err = h.ownedRule(r.Context(), userID, id); err != nil {
			return err
		}
	}
	jobID, err := h.Geocoder.applyRules(r.Context(), userID, single, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]uuid.UUID{"jobId": jobID})
}

func (h handler) customProviders(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	all, err := h.Geocoder.customProviders(r.Context())
	if err != nil {
		return err
	}
	list := make([]*customResponse, len(all))
	for i, c := range all {
		if list[i], err = h.response(c); err != nil {
			return err
		}
	}
	return web.WriteJSON(w, list)
}

func (h handler) addProvider(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	var body providerRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	c, err := h.Geocoder.addProvider(r.Context(), body.definition())
	if err != nil {
		return err
	}
	answer, err := h.response(c)
	if err != nil {
		return err
	}
	return web.WriteCreated(w, answer)
}

func (h handler) changeProvider(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	var body providerRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	c, err := h.Geocoder.changeProvider(r.Context(), r.PathValue("name"), body.definition())
	if err != nil {
		return err
	}
	answer, err := h.response(c)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, answer)
}

func (h handler) deleteProvider(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	if err := h.Geocoder.deleteProvider(r.Context(), r.PathValue("name")); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) countUnused(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	n, err := store{h.db}.countUnused(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]int64{"count": n})
}

func (h handler) purgeUnused(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	n, err := h.PurgeUnused(web.WithoutTimeout(r), userID, web.ClientIP(r))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]int64{"count": n})
}
