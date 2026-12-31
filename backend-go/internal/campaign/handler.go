package campaign

import (
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, s *Service) {
	h := &handler{s}
	r.AdminView("GET /admin/timeline-regeneration-campaigns", h.list)
	r.Admin("POST /admin/timeline-regeneration-campaigns", h.create)
	r.Admin("POST /admin/timeline-regeneration-campaigns/preview", h.preview)
	r.AdminView("GET /admin/timeline-regeneration-campaigns/{id}", h.details)
	r.Admin("POST /admin/timeline-regeneration-campaigns/{id}/retry-failed", h.retry)
}

type handler struct{ service *Service }

type request struct {
	CampaignKey  string     `json:"campaignKey"`
	AffectedFrom *time.Time `json:"affectedFrom"`
	Reason       string     `json:"reason"`
}

func read(w http.ResponseWriter, r *http.Request) (*request, error) {
	q := &request{}
	if _, err := web.ReadOptionalJSON(w, r, q, 1<<20); err != nil {
		return nil, err
	}
	if q.AffectedFrom != nil {
		q.AffectedFrom = new(q.AffectedFrom.UTC())
	}
	return q, nil
}

func (h *handler) preview(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	q, err := read(w, r)
	if err != nil {
		return err
	}
	if q.AffectedFrom == nil {
		return invalid("affectedFrom is required")
	}
	users, err := h.service.store.countAffected(r.Context(), *q.AffectedFrom)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]any{"affectedFrom": q.AffectedFrom, "affectedUsers": users})
}

func (h *handler) create(w http.ResponseWriter, r *http.Request, admin uuid.UUID) error {
	q, err := read(w, r)
	if err != nil {
		return err
	}
	c, err := h.service.create(r.Context(), q, who{admin, web.ClientIP(r)})
	if err != nil {
		return err
	}
	return web.WriteCreated(w, c)
}

func (h *handler) list(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	all, err := h.service.store.list(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, all)
}

func (h *handler) details(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	d, err := h.service.details(r.Context(), id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, d)
}

func (h *handler) retry(w http.ResponseWriter, r *http.Request, admin uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	c, err := h.service.retry(r.Context(), id, who{admin, web.ClientIP(r)})
	if err != nil {
		return err
	}
	return web.WriteJSON(w, c)
}
