package trip

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /trips", h.list)
	r.User("POST /trips", h.create)
	r.User("GET /trips/{id}", h.get)
	r.User("PUT /trips/{id}", h.update)
	r.User("DELETE /trips/{id}", h.delete)
	r.User("DELETE /trips/{id}/timeline-label", h.unlink)
	r.User("GET /trips/{id}/collaborators", h.collaborators)
	r.User("PUT /trips/{id}/collaborators/{friend}", h.share)
	r.User("DELETE /trips/{id}/collaborators/{friend}", h.stopSharing)

	r.User("GET /trips/{id}/plan-items", h.stops)
	// Two endpoints: POST /trips/{id}/plan-items and POST /trips/from-timeline-label/{label}. The mux does not accept both, because an address could be meant for either.
	r.User("POST /trips/{id}/{what}", h.addStopOrCreateFromLabel)
	r.User("GET /trips/{id}/plan-items/route", h.route)
	r.User("PUT /trips/{id}/plan-items/order", h.reorder)
	r.User("PUT /trips/{id}/plan-items/{item}", h.updateStop)
	r.User("DELETE /trips/{id}/plan-items/{item}", h.deleteStop)
	r.User("PUT /trips/{id}/plan-items/{item}/visit-override", h.override)
	r.User("GET /trips/{id}/visit-suggestions", h.suggestions)

	r.User("GET /trips/{id}/summary", h.summary)
	r.User("GET /trips/{id}/timeline", h.timeline)
	r.User("GET /trips/{id}/path", h.path)
}

func itoa(i int) string { return strconv.Itoa(i) }

// respond sends an answer, or the error.
func respond[T any](w http.ResponseWriter) func(T, error) error {
	return func(v T, err error) error {
		if err != nil {
			return err
		}
		return web.WriteJSON(w, v)
	}
}

func created[T any](w http.ResponseWriter) func(T, error) error {
	return func(v T, err error) error {
		if err != nil {
			return err
		}
		return web.WriteCreated(w, v)
	}
}

func (h handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	status := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "ALL" {
		status = ""
	}
	if !slices.Contains([]string{"", unplanned, "UPCOMING", "ACTIVE", "COMPLETED", cancelled}, status) {
		return errInvalid()
	}
	return respond[[]Trip](w)(store{h.db}.trips(r.Context(), userID, status))
}

func (h handler) create(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body createRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return created[*Trip](w)(h.Create(r.Context(), userID, body.values()))
}

func (h handler) addStopOrCreateFromLabel(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	switch {
	case r.PathValue("id") == "from-timeline-label":
		return h.createFromLabel(w, r, userID)
	case r.PathValue("what") == "plan-items":
		return h.addStop(w, r, userID)
	}
	return problem.NotFound("NOT_FOUND", "Resource not found")
}

func (h handler) createFromLabel(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	label, err := web.PathID(r, "what")
	if err != nil {
		return err
	}
	return created[*Trip](w)(h.CreateFromLabel(r.Context(), userID, label))
}

func (h handler) get(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[*Trip](w)(h.trip(r.Context(), h.db, userID, id, mayRead))
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var body updateRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return respond[*Trip](w)(h.Update(r.Context(), userID, id, body.values()))
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	mode := r.URL.Query().Get("mode")
	withLabel := strings.EqualFold(mode, "delete_both")
	if mode != "" && !withLabel && !strings.EqualFold(mode, "unlink_only") {
		return problem.BadRequest("INVALID_TRIP_REQUEST", "Invalid delete mode").With(map[string]any{"mode": mode, "allowedValues": "unlink_only,delete_both"})
	}
	if err := h.Delete(r.Context(), userID, id, withLabel); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) unlink(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[*Trip](w)(h.Unlink(r.Context(), userID, id))
}

func (h handler) collaborators(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[[]Collaborator](w)(h.Collaborators(r.Context(), userID, id))
}

// readFriend reads the trip and the friend of an address.
func readFriend(r *http.Request) (id int64, friend uuid.UUID, err error) {
	if id, err = web.PathID(r, "id"); err != nil {
		return id, friend, err
	}
	if friend, err = uuid.Parse(r.PathValue("friend")); err != nil {
		err = errInvalid()
	}
	return id, friend, err
}

func (h handler) share(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body shareRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	id, friend, err := readFriend(r)
	if err != nil {
		return err
	}
	return respond[*Collaborator](w)(h.Share(r.Context(), userID, id, friend, string(body.AccessRole)))
}

func (h handler) stopSharing(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, friend, err := readFriend(r)
	if err != nil {
		return err
	}
	if err := h.StopSharing(r.Context(), userID, id, friend); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) stops(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[[]Stop](w)(h.Stops(r.Context(), userID, id))
}

func (h handler) addStop(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var body stopRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return created[*Stop](w)(h.AddStop(r.Context(), userID, id, body.values()))
}

func (h handler) route(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[*Plan](w)(h.Route(r.Context(), userID, id))
}

func (h handler) reorder(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var body orderRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return respond[[]Stop](w)(h.Reorder(r.Context(), userID, id, body.order()))
}

// readStop reads the trip and the stop of an address.
func readStop(r *http.Request) (id, item int64, err error) {
	if id, err = web.PathID(r, "id"); err == nil {
		item, err = web.PathID(r, "item")
	}
	return id, item, err
}

func (h handler) updateStop(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, item, err := readStop(r)
	if err != nil {
		return err
	}
	var body stopRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return respond[*Stop](w)(h.UpdateStop(r.Context(), userID, id, item, body.values()))
}

func (h handler) deleteStop(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, item, err := readStop(r)
	if err != nil {
		return err
	}
	if err := h.DeleteStop(r.Context(), userID, id, item); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) override(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, item, err := readStop(r)
	if err != nil {
		return err
	}
	var body overrideRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	return respond[*Stop](w)(h.Override(r.Context(), userID, id, item, strings.ToUpper(strings.TrimSpace(body.Action)), body.VisitedAt))
}

func (h handler) suggestions(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[[]Suggestion](w)(h.Suggestions(r.Context(), userID, id))
}

func (h handler) summary(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	return respond[*Summary](w)(h.Summary(r.Context(), userID, id))
}

func (h handler) timeline(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	from, to, err := readPeriod(r)
	if err != nil {
		return err
	}
	out, err := h.Timeline(r.Context(), userID, id, from, to, strings.EqualFold(r.URL.Query().Get("includeLocationTimezones"), "true"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h handler) path(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	from, to, err := readPeriod(r)
	if err != nil {
		return err
	}
	out, err := h.Path(r.Context(), userID, id, from, to)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}
