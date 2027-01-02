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
	h, api := &handler{store{db}, timelines, jobs}, r.API("Timeline Corrections")
	api.User("GET /timeline/corrections", "TimelineCorrectionResource_list", h.list)
	api.User("POST /timeline/corrections/preview", "TimelineCorrectionResource_preview", h.preview, web.Scopes(web.ScopeRead))
	api.User("POST /timeline/corrections", "TimelineCorrectionResource_save", h.save)
	api.User("POST /timeline/corrections/{groupId}/undo", "TimelineCorrectionResource_undo", h.undo)
	api.User("POST /timeline/corrections/{groupId}/restore", "TimelineCorrectionResource_restore", h.restore)
	plans := r.API("Trip Planning")
	plans.User("POST /trip-planning/reconstructions/preview", "ReconstructionResource_preview", h.previewReconstruction, web.Scopes(web.ScopeRead))
	plans.User("POST /trip-planning/reconstructions/commit", "ReconstructionResource_commit", h.saveReconstruction)
}

type listRequest struct{ From, To string }

func (q *listRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant.")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant.")
}

type correctionRequest struct{ Body request }

func (q *correctionRequest) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		return read(w, r, &q.Body)
	})
}

type groupRequest struct{ ID uuid.UUID }

func (q *groupRequest) Read(p *web.Parameters) {
	p.Path("groupId", &q.ID, "ID of the correction group.")
}

type undoRequest struct {
	groupRequest
	Cascade bool
}

func (q *undoRequest) Read(p *web.Parameters) {
	q.groupRequest.Read(p)
	p.QueryWith("cascade", &q.Cascade, func(text string) error {
		q.Cascade = text == "true"
		return nil
	}, "Also undo later corrections that depend on this group.")
}

type handler struct {
	store     store
	timelines *generation.Service
	jobs      *generation.Runner
}

// List timeline corrections
//
// Every correction of the signed-in user, oldest first. Optionally restricted to corrections whose affected range intersects [from, to).
func (h *handler) list(r *http.Request, userID uuid.UUID, q listRequest) ([]Correction, error) {
	var from, to time.Time
	for t, text := range map[*time.Time]string{&from: q.From, &to: q.To} {
		if strings.TrimSpace(text) == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return nil, invalid("Invalid timestamp: " + text)
		}
		*t = parsed
	}
	all, err := h.store.list(r.Context(), userID, nil)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(c Correction) bool {
		return !to.IsZero() && !c.AffectedFrom.Time().Before(to) || !from.IsZero() && !c.AffectedTo.Time().After(from)
	}), nil
}

func read(w http.ResponseWriter, r *http.Request, q *request) error {
	// The editor validates activities in context and keeps the existing error order.
	type decodedRequest request
	err := web.ReadJSON(w, r, (*decodedRequest)(q))
	if p, ok := errors.AsType[*problem.Error](err); ok && strings.HasPrefix(p.Field, "payload") {
		return invalid("Invalid correction payload")
	}
	return err
}

// Review a correction batch
//
// Runs the exact fold used by save and returns the resulting events, warnings and a preview token. Warnings describe carved events and corrections;
// INVALID warnings block save.
func (h *handler) preview(r *http.Request, userID uuid.UUID, q correctionRequest) (*Preview, error) {
	return h.previewOf(r.Context(), userID, func(e *editor) (*request, error) { return &q.Body, nil })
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

// Save a correction batch
//
// Saves one or more corrections as an atomic correction group, optionally replacing an earlier group, and schedules timeline regeneration. UI saves
// supply the preview token; API clients may omit it.
func (h *handler) save(r *http.Request, userID uuid.UUID, q correctionRequest) (*changed, error) {
	return h.apply(r.Context(), userID, func(e *editor) ([]*generation.Edit, error) { return e.save(r.Context(), &q.Body) })
}

// Undo a correction group
//
// Removes the group from the fold and schedules regeneration. With cascade=true, also undoes the later corrections that depend on it.
func (h *handler) undo(r *http.Request, userID uuid.UUID, q undoRequest) (*changed, error) {
	return h.apply(r.Context(), userID, func(e *editor) ([]*generation.Edit, error) {
		return e.undo(r.Context(), q.ID, q.Cascade)
	})
}

// Restore a correction group
//
// Puts an undone group back into the fold and schedules regeneration.
func (h *handler) restore(r *http.Request, userID uuid.UUID, q groupRequest) (*changed, error) {
	return h.apply(r.Context(), userID, func(e *editor) ([]*generation.Edit, error) { return e.restore(r.Context(), q.ID) })
}

//openapi:schema Response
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
func readReconstruction(r *http.Request, body reconstructionRequest) (func(*editor) (*request, error), error) {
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

// Preview a trip reconstruction
//
// Runs the correction fold for the stays and movements a reconstruction describes and returns the resulting events, warnings and a preview token.
// Nothing is saved and no GPS points are created.
func (h *handler) previewReconstruction(r *http.Request, userID uuid.UUID, q reconstructionRequest) (*reconstructionPreview, error) {
	ask, err := readReconstruction(r, q)
	if err != nil {
		return nil, err
	}
	preview, err := h.previewOf(r.Context(), userID, ask)
	return (*reconstructionPreview)(preview), err
}

//openapi:schema TripReconstructionPreviewDto
type reconstructionPreview Preview

//openapi:schema TripReconstructionCommitResponseDto
type reconstructionCommit struct {
	GroupID     uuid.UUID  `json:"groupId"`
	Corrections int        `json:"corrections" openapi:"format=int64"`
	From        Micros     `json:"regenerationStartTime"`
	JobID       *uuid.UUID `json:"jobId" openapi:"as=string"`
	Warning     *string    `json:"regenerationWarning"`
}

// Save a trip reconstruction
//
// Saves the reconstruction segments as one correction group scoped to the planned trip's dates and starts a timeline regeneration. No GPS points are
// created or changed.
func (h *handler) saveReconstruction(r *http.Request, userID uuid.UUID, body reconstructionRequest) (reconstructionCommit, error) {
	ask, err := readReconstruction(r, body)
	if err != nil {
		return reconstructionCommit{}, err
	}
	done, err := h.apply(r.Context(), userID, func(e *editor) ([]*generation.Edit, error) {
		q, err := ask(e)
		if err != nil {
			return nil, err
		}
		return e.save(r.Context(), q)
	})
	if err != nil {
		return reconstructionCommit{}, err
	}
	response := reconstructionCommit{done.GroupID, len(done.Edits), minimum(done.Edits, func(c Correction) Micros { return c.AffectedFrom }), done.TimelineJobID, nil}
	if done.TimelineJobQueued {
		response.Warning = new("A timeline regeneration is already running; this change is applied when it finishes.")
	}
	return response, nil
}
