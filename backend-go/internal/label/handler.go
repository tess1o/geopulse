package label

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Timeline Labels")
	api.User("GET /timeline-labels", "TimelineLabelResource_getTimelineLabels", h.list)
	api.User("GET /timeline-labels/active", "TimelineLabelResource_getActiveLabel", h.active, web.Also(204, "No active timeline label"))
	api.User("GET /timeline-labels/check-overlaps", "TimelineLabelResource_checkOverlaps", h.overlaps)
	api.User("POST /timeline-labels", "TimelineLabelResource_createTimelineLabel", h.create, web.Created)
	api.User("PUT /timeline-labels/{id}", "TimelineLabelResource_updateTimelineLabel", h.update)
	api.User("DELETE /timeline-labels/{id}", "TimelineLabelResource_deleteTimelineLabel", h.delete)
}

type listRequest struct{ From, To string }

func (q *listRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant.", "2025-06-30T23:59:59Z")
}

type overlapsRequest struct {
	Start, End string
	Exclude    *int64
	excludeErr error
}

func (q *overlapsRequest) Read(p *web.Parameters) {
	p.Query("startTime", &q.Start, "Start of the proposed range, as an ISO-8601 instant.", "2025-06-01T00:00:00Z")
	p.Query("endTime", &q.End, "End of the proposed range, as an ISO-8601 instant.", "2025-06-07T23:59:59Z")
	p.QueryWith("excludeId", &q.Exclude, func(text string) error {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			q.excludeErr = problem.NotFound("NOT_FOUND", "Invalid value for excludeId")
		} else {
			q.Exclude = &n
		}
		return nil
	}, "Label ID to ignore, for example the label being edited.")
}

type updateRequest struct {
	ID   int64
	Body updateLabel
}

func (q *updateRequest) Read(p *web.Parameters) {
	p.Path("id", &q.ID, "Timeline label ID.")
	p.Body(&q.Body)
}

type deleteRequest struct {
	ID   int64
	Mode string
}

func (q *deleteRequest) Read(p *web.Parameters) {
	p.Path("id", &q.ID, "Timeline label ID.")
	q.Mode = "unlink_only"
	p.Query("mode", &q.Mode, "`unlink_only` (default) keeps the linked trip and removes the link; `delete_both` deletes the trip too.")
}

func errRange(detail string) error { return problem.BadRequest("INVALID_TIMELINE_LABEL_RANGE", detail) }

// period reads two parameters that belong together.
func period(start, end, first, second string) (from, to time.Time, err error) {
	if start == "" || end == "" {
		return from, to, errRange(first + " and " + second + " must be provided together")
	}
	if from, err = time.Parse(time.RFC3339, start); err == nil {
		to, err = time.Parse(time.RFC3339, end)
	}
	if err != nil {
		err = errRange(first + " and " + second + " must be valid ISO-8601 instants")
	}
	return from, to, err
}

// List timeline labels
//
// Returns all timeline labels of the signed-in user, or only those that overlap a time range when `from` and `to` are given (both are required
// together).
func (h handler) list(r *http.Request, userID uuid.UUID, q listRequest) ([]Label, error) {
	if q.From == "" && q.To == "" {
		return store{h.db}.all(r.Context(), userID)
	}
	from, to, err := period(q.From, q.To, "from", "to")
	if err != nil {
		return nil, err
	}
	if from.After(to) {
		return nil, errRange("from must not be after to")
	}
	return store{h.db}.overlapping(r.Context(), userID, from, to, nil)
}

// Find overlapping labels
//
// Returns the existing labels that a proposed time range would overlap. Overlaps are allowed; use this to warn before creating or moving a label.
func (h handler) overlaps(r *http.Request, userID uuid.UUID, q overlapsRequest) ([]Label, error) {
	from, to, err := period(q.Start, q.End, "startTime", "endTime")
	if err != nil {
		return nil, err
	}
	if !to.After(from) {
		return nil, errRange("endTime must be after startTime")
	}
	if q.excludeErr != nil {
		return nil, q.excludeErr
	}
	return store{h.db}.overlapping(r.Context(), userID, from, to, q.Exclude)
}

// Get the active label
//
// Returns the label that the OwnTracks app is currently recording (created from an OwnTracks tag), or `204 No Content` when there is none. Active labels
// cannot be edited or deleted until they are completed.
//
//openapi:answer Active timeline label
func (h handler) active(r *http.Request, userID uuid.UUID, _ web.None) (web.Maybe[Label], error) {
	label, err := store{h.db}.active(r.Context(), userID)
	return web.Maybe[Label]{Value: label}, err
}

// Create a timeline label
//
// Creates a named, colored label for a time range. Labels marked as presets appear as quick date-range choices in the web app.
//
//openapi:answer Timeline label created
func (h handler) create(r *http.Request, userID uuid.UUID, body labelRequest) (*Label, error) {
	return h.Create(r.Context(), userID, body.values())
}

// Update a timeline label
//
// Changes the name, time range, color, or preset flag of a label. If a trip was created from the label, the trip is updated to match.
func (h handler) update(r *http.Request, userID uuid.UUID, q updateRequest) (*Label, error) {
	return h.Update(r.Context(), userID, q.ID, (*labelRequest)(&q.Body).values())
}

// Delete a timeline label
//
// Deletes a label. If a trip was created from it, `mode` decides what happens to the trip.
//
//openapi:answer Timeline label deleted
func (h handler) delete(r *http.Request, userID uuid.UUID, q deleteRequest) (web.None, error) {
	withTrip := strings.EqualFold(q.Mode, "delete_both")
	if !withTrip && !strings.EqualFold(q.Mode, "unlink_only") {
		return web.None{}, problem.BadRequest("INVALID_TIMELINE_LABEL_DELETE_MODE", "Invalid delete mode. Supported values: unlink_only, delete_both")
	}
	return web.None{}, h.Delete(r.Context(), userID, q.ID, withTrip)
}
