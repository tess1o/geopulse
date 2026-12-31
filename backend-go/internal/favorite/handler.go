package favorite

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ service *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /favorites", h.list)
	r.User("GET /favorites/histories/{history}", h.history)
	r.User("GET /favorites/distinct-values", h.cities)

	r.User("POST /favorites/points", h.addPoint)
	r.User("POST /favorites/areas", h.addArea)
	r.User("PUT /favorites/{id}", h.update)
	r.User("DELETE /favorites/{id}", h.delete)
	r.User("PUT /favorites/{id}/period", h.setPeriod)
	r.User("POST /favorites/{id}/split", h.split)
	r.User("POST /favorites/{id}/resume", h.resume)
	r.User("POST /favorites/{id}/undo-change", h.undoChange)

	r.User("POST /favorites/bulk-apply", h.apply)
	r.User("POST /favorites/bulk", h.addAll)
	r.User("PATCH /favorites/bulk-update", h.setCities)
	r.User("POST /favorites/reconcile/bulk", h.reconcile)
	r.User("GET /favorites/reconcile/jobs/{job}", h.reconcileJob)
}

func (h handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	versions, err := h.service.List(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, listResponse(versions))
}

func (h handler) history(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := uuid.Parse(r.PathValue("history"))
	if err != nil {
		return problem.NotFound("NOT_FOUND", "Resource not found")
	}
	history, err := h.service.History(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, historyResponse(history))
}

func (h handler) cities(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	cities, countries, err := h.service.Cities(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string][]string{"cities": cities, "countries": countries})
}

func (h handler) addPoint(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body pointRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return h.add(w, r, userID, body.favorite())
}

func (h handler) addArea(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body areaRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return h.add(w, r, userID, body.favorite())
}

func (h handler) add(w http.ResponseWriter, r *http.Request, userID uuid.UUID, favorite New) error {
	result, err := h.service.Add(r.Context(), userID, favorite)
	if err != nil {
		return err
	}
	return web.WriteCreated(w, resultResponse(result))
}

// changeOne reads a request about one version and answers with what the change has led to.
func changeOne[Request any](w http.ResponseWriter, r *http.Request, change func(id int64, body *Request) (*Result, error)) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	body := new(Request)
	if err := web.ReadJSON(w, r, body); err != nil {
		return err
	}
	return respond(w)(change(id, body))
}

func respond(w http.ResponseWriter) func(*Result, error) error {
	return func(result *Result, err error) error {
		if err != nil {
			return err
		}
		return web.WriteJSON(w, resultResponse(result))
	}
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return changeOne(w, r, func(id int64, body *updateRequest) (*Result, error) {
		changes, err := body.changes()
		if err != nil {
			return nil, err
		}
		return h.service.Update(r.Context(), userID, id, changes, body.ExpectedRevision)
	})
}

func (h handler) setPeriod(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return changeOne(w, r, func(id int64, body *periodRequest) (*Result, error) {
		return h.service.SetPeriod(r.Context(), userID, id, body.ValidFrom.Value, body.ValidUntil.Value, *body.ExpectedRevision)
	})
}

func (h handler) split(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return changeOne(w, r, func(id int64, body *splitRequest) (*Result, error) {
		changes, err := body.changes()
		if err != nil {
			return nil, err
		}
		return h.service.Split(r.Context(), userID, id, *body.EffectiveFrom, changes, *body.ExpectedRevision)
	})
}

func (h handler) resume(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return changeOne(w, r, func(id int64, body *resumeRequest) (*Result, error) {
		return h.service.Resume(r.Context(), userID, id, *body.At, *body.ExpectedRevision)
	})
}

func (h handler) undoChange(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return changeOne(w, r, func(id int64, body *undoRequest) (*Result, error) {
		return h.service.UndoChange(r.Context(), userID, id, *body.ExpectedRevision)
	})
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	revision, err := web.Integer(r, "expectedRevision")
	if err != nil {
		return err
	}
	return respond(w)(h.service.Delete(r.Context(), userID, id, revision))
}

func (h handler) apply(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body batchRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	batch, err := body.batch()
	if err != nil {
		return err
	}
	return respond(w)(h.service.Apply(r.Context(), userID, batch))
}

func (h handler) addAll(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body addAllRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	favorites := body.favorites()
	if len(favorites) == 0 {
		return problem.BadRequest("NO_FAVORITES_PROVIDED", "No favorites provided for bulk add")
	}
	result, ids, failures, err := h.service.AddAll(r.Context(), userID, favorites)
	if err != nil {
		return err
	}
	return web.WriteCreated(w, addAllResponse{bulkResponse: counts(len(favorites), len(failures)), CreatedFavoriteIDs: ids,
		Failures: failures, JobID: result.JobID, RebuildFrom: result.RebuildFrom, Queued: result.Queued})
}

func (h handler) setCities(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body citiesRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	city, country := body.values()
	failures, err := h.service.SetCities(r.Context(), userID, body.FavoriteIDs, city, country)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, setCitiesResponse{counts(len(body.FavoriteIDs), len(failures)), failures})
}

func (h handler) reconcile(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body reconcileRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	job, started, err := h.service.Reconcile(r.Context(), userID, body.ProviderName, body.selection())
	if err != nil {
		return err
	}
	if !started {
		return problem.Conflict("RECONCILIATION_ALREADY_ACTIVE", "You already have an active reconciliation job").
			With(map[string]any{"jobId": job})
	}
	return web.WriteJSON(w, map[string]uuid.UUID{"jobId": job})
}

func (h handler) reconcileJob(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := uuid.Parse(r.PathValue("job"))
	if err != nil {
		return problem.BadRequest("INVALID_RECONCILIATION_JOB_ID", "Invalid job ID format")
	}
	job := h.service.reconciles.Find(id)
	if job == nil {
		return problem.NotFound("RECONCILIATION_JOB_NOT_FOUND", "Job not found")
	}
	if job.UserID != userID {
		return problem.Forbidden("RECONCILIATION_JOB_ACCESS_DENIED", "Access denied")
	}
	return web.WriteJSON(w, job)
}
