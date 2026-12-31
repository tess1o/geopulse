package note

import (
	"net/http"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /notes/search", h.search)
	r.User("GET /notes/map-markers", h.markers)
	r.User("POST /notes", h.create)
	r.User("PATCH /notes/{id}", h.update)
	r.User("DELETE /notes/{id}", h.delete)
	r.User("GET /integrations/memos", h.preferences)
	r.User("PUT /integrations/memos", h.updatePreferences)
	r.User("POST /integrations/memos/connection-tests", h.test)
}

func query(r *http.Request) (q Query, err error) {
	if q.From, q.To, err = web.TimeRange(r, "INVALID_NOTE_RANGE"); err != nil {
		return q, err
	}
	q.OnlyLocal = r.URL.Query().Has("includeExternal") && !strings.EqualFold(r.URL.Query().Get("includeExternal"), "true")
	return q, nil
}

func (h handler) search(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q, err := query(r)
	if err != nil {
		return err
	}
	var near [3]*float64
	for i, name := range []string{"latitude", "longitude", "radiusMeters"} {
		if near[i], err = web.Number(r, name); err != nil {
			return err
		}
	}
	if near[2] != nil && *near[2] > 0 {
		q.Near, q.Radius = place(near[0], near[1]), *near[2]
	}
	limit, err := web.Integer(r, "limit")
	if err != nil {
		return err
	}
	if limit != nil {
		q.Limit = int(min(*limit, maxLimit))
	}
	notes, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, Counted(notes))
}

func (h handler) markers(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q, err := query(r)
	if err != nil {
		return err
	}
	precision := defaultPrecision
	if wanted, err := web.Integer(r, "coordinatePrecision"); err != nil {
		return err
	} else if wanted != nil {
		precision = int(max(minPrecision, min(*wanted, maxPrecision)))
	}
	q.Limit = maxLimit
	notes, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return err
	}
	grouped, located := markers(notes, precision)
	return web.WriteJSON(w, map[string]any{"markers": grouped, "totalNotes": len(notes), "locatedNotes": located})
}

func (h handler) create(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body createRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	n := New{Destination: body.Destination, Title: body.Title, Content: body.ContentMarkdown, EventTime: body.EventTime, Anchor: atTime, AnchorID: body.AnchorID,
		Location: place(body.Latitude, body.Longitude), Visibility: body.Visibility}
	replace(&n.Anchor, body.AnchorType)
	note, err := h.Create(r.Context(), userID, n)
	if err != nil {
		return err
	}
	return web.WriteCreated(w, note)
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
	note, err := h.Update(r.Context(), userID, id, Change{body.Title, body.ContentMarkdown, body.EventTime, place(body.Latitude, body.Longitude)})
	if err != nil {
		return err
	}
	return web.WriteJSON(w, note)
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Delete(r.Context(), userID, id); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) preferences(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	p, err := h.Preferences(r.Context(), userID)
	if err != nil {
		return err
	}
	if p != nil && p.APIKey != "" {
		p.APIKey = mask
	}
	return web.WriteOptional(w, p)
}

func (h handler) updatePreferences(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body preferencesRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	err := h.UpdatePreferences(r.Context(), userID, PreferencesUpdate{body.ServerURL, body.APIKey, *body.Enabled, body.DefaultSaveDestination, body.DefaultVisibility,
		body.MaxNotesPerRequest, body.MaxContentBytes, body.SearchCacheEnabled, body.IncludeTags, body.ExcludeTags})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) test(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body testRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	result, err := h.Test(r.Context(), userID, body.ServerURL, body.APIKey)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, result)
}
