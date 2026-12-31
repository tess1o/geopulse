package correction

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, db pg.DB, timelines *generation.Service, jobs *generation.Runner) {
	h := &handler{store{db}, timelines, jobs}
	r.User("GET /timeline/corrections", h.list)
	r.User("POST /timeline/corrections/preview", h.preview, web.ScopeRead)
	r.User("POST /timeline/corrections", h.save)
	r.User("POST /timeline/corrections/{group}/undo", h.undo)
	r.User("POST /timeline/corrections/{group}/restore", h.restore)
	r.User("POST /trip-planning/reconstructions/preview", h.previewReconstruction, web.ScopeRead)
	r.User("POST /trip-planning/reconstructions/commit", h.saveReconstruction)
}

type handler struct {
	store     store
	timelines *generation.Service
	jobs      *generation.Runner
}

func (h *handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to := time.Time{}, time.Time{}
	for name, t := range map[string]*time.Time{"from": &from, "to": &to} {
		if strings.TrimSpace(r.URL.Query().Get(name)) == "" {
			continue
		}
		if err := web.Instant(r, name, t); err != nil {
			return invalid("Invalid timestamp: " + r.URL.Query().Get(name))
		}
	}
	all, err := h.store.list(r.Context(), userID, nil)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, slices.DeleteFunc(all, func(c Correction) bool {
		return !to.IsZero() && !c.AffectedFrom.Time().Before(to) || !from.IsZero() && !c.AffectedTo.Time().After(from)
	}))
}

func read(w http.ResponseWriter, r *http.Request, q *request) error {
	err := web.ReadJSON(w, r, q)
	if p, ok := errors.AsType[*problem.Error](err); ok && strings.HasPrefix(p.Field, "payload") {
		return invalid("Invalid correction payload")
	}
	return err
}

func (h *handler) preview(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q request
	if err := read(w, r, &q); err != nil {
		return err
	}
	preview, err := h.previewOf(r.Context(), userID, func(e *editor) (*request, error) { return &q, nil })
	if err != nil {
		return err
	}
	return web.WriteJSON(w, preview)
}

func (h *handler) previewOf(ctx context.Context, userID uuid.UUID, ask func(*editor) (*request, error)) (preview *Preview, err error) {
	err = h.timelines.Read(ctx, userID, func(t *generation.Session) (err error) {
		e, err := newEditor(ctx, t)
		if err != nil {
			return err
		}
		q, err := ask(e)
		if err == nil {
			preview, err = e.preview(ctx, q)
		}
		return err
	})
	return preview, explain(err)
}

func (h *handler) save(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q request
	if err := read(w, r, &q); err != nil {
		return err
	}
	return h.change(w, r, userID, func(e *editor) ([]*generation.Edit, error) { return e.save(r.Context(), &q) })
}

func (h *handler) undo(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return h.changeGroup(w, r, userID, func(e *editor, group uuid.UUID) ([]*generation.Edit, error) {
		return e.undo(r.Context(), group, r.URL.Query().Get("cascade") == "true")
	})
}

func (h *handler) restore(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return h.changeGroup(w, r, userID, func(e *editor, group uuid.UUID) ([]*generation.Edit, error) { return e.restore(r.Context(), group) })
}

func (h *handler) changeGroup(w http.ResponseWriter, r *http.Request, userID uuid.UUID, change func(*editor, uuid.UUID) ([]*generation.Edit, error)) error {
	group, err := uuid.Parse(r.PathValue("group"))
	if err != nil {
		return problem.NotFound("NOT_FOUND", "Resource not found")
	}
	return h.change(w, r, userID, func(e *editor) ([]*generation.Edit, error) { return change(e, group) })
}

// change saves a change and starts the rebuild that makes it visible.
func (h *handler) change(w http.ResponseWriter, r *http.Request, userID uuid.UUID, change func(*editor) ([]*generation.Edit, error)) error {
	response, err := h.apply(r.Context(), userID, change)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, response)
}

type changed struct {
	GroupID           uuid.UUID    `json:"groupId"`
	Edits             []Correction `json:"edits"`
	TimelineJobID     *uuid.UUID   `json:"timelineJobId"`
	TimelineJobQueued bool         `json:"timelineJobQueued"` // the regular job will do it
}

func (h *handler) apply(ctx context.Context, userID uuid.UUID, change func(*editor) ([]*generation.Edit, error)) (*changed, error) {
	response := &changed{}
	err := h.timelines.Change(ctx, userID, func(t *generation.Session) error {
		if err := t.KeepAddresses(ctx); err != nil {
			return err
		}
		e, err := newEditor(ctx, t)
		if err != nil {
			return err
		}
		edits, err := change(e)
		if err != nil {
			return err
		}
		ids := make([]int64, len(edits))
		for i, edit := range edits {
			ids[i] = edit.ID
		}
		response.GroupID = edits[0].GroupID
		response.Edits, err = e.store.list(ctx, userID, ids)
		return err
	})
	if err != nil {
		return nil, explain(err)
	}
	if id, started := h.jobs.StartUpdate(userID); started {
		response.TimelineJobID = &id
	} else {
		response.TimelineJobQueued = true
	}
	return response, nil
}

// readReconstruction returns the request for the editor, which completes it with what is to be replaced.
func readReconstruction(w http.ResponseWriter, r *http.Request) (func(*editor) (*request, error), error) {
	var body reconstructionRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return nil, err
	}
	q, err := body.request()
	return func(e *editor) (*request, error) {
		if q.TripID != nil {
			trip, err := e.store.plannedTrip(r.Context(), e.UserID, *q.TripID)
			switch {
			case err != nil:
				return nil, err
			case trip == nil:
				return nil, problem.NotFound("TRIP_NOT_FOUND", "Trip not found")
			case trip.StartTime == nil || trip.EndTime == nil || q.ContextStart.Time().Before(*trip.StartTime) || q.ContextEnd.Time().After(*trip.EndTime):
				return nil, errReconstruction()
			}
		}
		if q.ReplacesGroupID == nil {
			q.ReplacesGroupID = e.earlierReconstruction(q)
		}
		return q, nil
	}, err
}

func (h *handler) previewReconstruction(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	ask, err := readReconstruction(w, r)
	if err != nil {
		return err
	}
	preview, err := h.previewOf(r.Context(), userID, ask)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, preview)
}

func (h *handler) saveReconstruction(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	ask, err := readReconstruction(w, r)
	if err != nil {
		return err
	}
	done, err := h.apply(r.Context(), userID, func(e *editor) ([]*generation.Edit, error) {
		q, err := ask(e)
		if err != nil {
			return nil, err
		}
		return e.save(r.Context(), q)
	})
	if err != nil {
		return err
	}
	response := struct {
		GroupID     uuid.UUID  `json:"groupId"`
		Corrections int        `json:"corrections"`
		From        Micros     `json:"regenerationStartTime"`
		JobID       *uuid.UUID `json:"jobId"`
		Warning     *string    `json:"regenerationWarning"`
	}{done.GroupID, len(done.Edits), minimum(done.Edits, func(c Correction) Micros { return c.AffectedFrom }), done.TimelineJobID, nil}
	if done.TimelineJobQueued {
		response.Warning = new("A timeline regeneration is already running; this change is applied when it finishes.")
	}
	return web.WriteJSON(w, response)
}
