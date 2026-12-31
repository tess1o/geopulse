package memories

import (
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	h := handler{s}
	r.User("GET /memories", h.edition)
	r.User("GET /memories/photos", h.preview)
	r.User("GET /memories/hidden", h.hidden)
	r.User("POST /memories/hidden", h.hide)
	r.User("DELETE /memories/hidden/{id}", h.unhide)
}

func (h handler) edition(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	e, err := h.Edition(r.Context(), userID, r.URL.Query().Get("edition"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, e)
}

func (h handler) preview(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	const longest = 400 * 24 * time.Hour
	wrong := func(detail string) error { return problem.BadRequest("INVALID_MEMORY_PHOTO_RANGE", detail) }
	limit := 3
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	q := r.URL.Query()
	from, e1 := time.Parse(time.RFC3339, q.Get("start"))
	to, e2 := time.Parse(time.RFC3339, q.Get("end"))
	switch {
	case limit < 1 || limit > 6:
		return wrong("limit must be 1 to 6")
	case !q.Has("start") || !q.Has("end"):
		return wrong("start and end are required")
	case e1 != nil || e2 != nil:
		return wrong("start and end must be ISO-8601 instants")
	case !from.Before(to) || to.Sub(from) > longest:
		return wrong("start must be before end, at most 400 days apart")
	}
	sample := h.photos.Preview(r.Context(), userID, from, to, limit)
	if sample.Photos == nil {
		sample.Photos = []immich.Photo{}
	}
	return web.WriteJSON(w, photosResponse{sample.Photos, sample.Looked, sample.Complete})
}

func (h handler) hidden(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	rules, err := store{h.db, userID}.rules(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, rules)
}

type ruleKind string

func (k *ruleKind) UnmarshalText(text []byte) error {
	return web.OneOf(k, text, "MEMORY", "EVENT", "PLACE", "CITY", "COUNTRY", "DATES")
}

type hideRequest struct {
	Kind       ruleKind `json:"kind"`
	SubjectKey string   `json:"subjectKey"`
	Label      string   `json:"label"`
	DateFrom   *day     `json:"dateFrom"`
	DateTo     *day     `json:"dateTo"`
}

func (q *hideRequest) Validate(c *problem.Check) { c.Given("kind", q.Kind != "", "must not be null") }

func (h handler) hide(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body hideRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	rule, created, err := h.Hide(r.Context(), userID, Rule{Kind: string(body.Kind), SubjectKey: body.SubjectKey, Label: body.Label, DateFrom: body.DateFrom, DateTo: body.DateTo})
	if err != nil {
		return err
	}
	if created {
		return web.WriteCreated(w, rule)
	}
	return web.WriteJSON(w, rule)
}

func (h handler) unhide(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Unhide(r.Context(), userID, id); err != nil {
		return err
	}
	return web.NoContent(w)
}
