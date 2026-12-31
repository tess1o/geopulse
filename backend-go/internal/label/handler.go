package label

import (
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /timeline-labels", h.list)
	r.User("GET /timeline-labels/active", h.active)
	r.User("GET /timeline-labels/check-overlaps", h.overlaps)
	r.User("POST /timeline-labels", h.create)
	r.User("PUT /timeline-labels/{id}", h.update)
	r.User("DELETE /timeline-labels/{id}", h.delete)
}

func errRange(detail string) error { return problem.BadRequest("INVALID_TIMELINE_LABEL_RANGE", detail) }

// period reads two parameters that belong together.
func period(r *http.Request, first, second string) (from, to time.Time, err error) {
	if query := r.URL.Query(); !query.Has(first) || !query.Has(second) {
		return from, to, errRange(first + " and " + second + " must be provided together")
	}
	if err = web.Instant(r, first, &from); err == nil {
		err = web.Instant(r, second, &to)
	}
	if err != nil {
		err = errRange(first + " and " + second + " must be valid ISO-8601 instants")
	}
	return from, to, err
}

func (h handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	query := r.URL.Query()
	if !query.Has("from") && !query.Has("to") {
		return write(w)(store{h.db}.all(r.Context(), userID))
	}
	from, to, err := period(r, "from", "to")
	if err != nil {
		return err
	}
	if from.After(to) {
		return errRange("from must not be after to")
	}
	return write(w)(store{h.db}.overlapping(r.Context(), userID, from, to, nil))
}

func (h handler) overlaps(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to, err := period(r, "startTime", "endTime")
	if err != nil {
		return err
	}
	if !to.After(from) {
		return errRange("endTime must be after startTime")
	}
	except, err := web.Integer(r, "excludeId")
	if err != nil {
		return err
	}
	return write(w)(store{h.db}.overlapping(r.Context(), userID, from, to, except))
}

func write(w http.ResponseWriter) func([]Label, error) error {
	return func(labels []Label, err error) error {
		if err != nil {
			return err
		}
		return web.WriteJSON(w, labels)
	}
}

func (h handler) active(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	label, err := store{h.db}.active(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteOptional(w, label)
}

func (h handler) create(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body labelRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	label, err := h.Create(r.Context(), userID, body.values())
	if err != nil {
		return err
	}
	return web.WriteCreated(w, label)
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var body labelRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	label, err := h.Update(r.Context(), userID, id, body.values())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, label)
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	withTrip := false
	switch mode := r.URL.Query().Get("mode"); {
	case strings.EqualFold(mode, "delete_both"):
		withTrip = true
	case r.URL.Query().Has("mode") && !strings.EqualFold(mode, "unlink_only"):
		return problem.BadRequest("INVALID_TIMELINE_LABEL_DELETE_MODE", "Invalid delete mode. Supported values: unlink_only, delete_both")
	}
	if err := h.Delete(r.Context(), userID, id, withTrip); err != nil {
		return err
	}
	return web.NoContent(w)
}
