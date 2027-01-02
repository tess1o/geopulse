package campaign

import (
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, s *Service) {
	h, api := &handler{s}, r.API("Admin: Timeline Regeneration")
	api.AdminView("GET /admin/timeline-regeneration-campaigns", "AdminTimelineRegenerationCampaignResource_listCampaigns", h.list)
	api.Admin("POST /admin/timeline-regeneration-campaigns", "AdminTimelineRegenerationCampaignResource_createCampaign", h.create, web.Created)
	api.Admin("POST /admin/timeline-regeneration-campaigns/preview", "AdminTimelineRegenerationCampaignResource_previewCampaign", h.preview)
	api.AdminView("GET /admin/timeline-regeneration-campaigns/{campaignId}", "AdminTimelineRegenerationCampaignResource_getCampaign", h.details)
	api.Admin("POST /admin/timeline-regeneration-campaigns/{campaignId}/retry-failed", "AdminTimelineRegenerationCampaignResource_retryFailed", h.retry)
}

type handler struct{ service *Service }

//openapi:schema CreateTimelineRegenerationCampaignRequest
type request struct {
	CampaignKey  string     `json:"campaignKey" example:"stay-detection-2025-06"`
	AffectedFrom *time.Time `json:"affectedFrom" example:"2025-01-01T00:00:00Z"`
	Reason       string     `json:"reason" example:"Changed default stay detection radius"`
}

type createRequest struct{ Body request }

func (q *createRequest) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, q.Body.read)
}

//openapi:schema TimelineRegenerationCampaignPreviewRequest
type previewBody struct {
	AffectedFrom *time.Time `json:"affectedFrom" example:"2025-01-01T00:00:00Z"`
}

type previewRequest struct{ affectedFrom *time.Time }

func (q *previewRequest) Read(p *web.Parameters) {
	p.BodyWith(&previewBody{}, func(w http.ResponseWriter, r *http.Request) error {
		var body request
		err := body.read(w, r)
		q.affectedFrom = body.AffectedFrom
		return err
	})
}

func (q *request) read(w http.ResponseWriter, r *http.Request) error {
	if _, err := web.ReadOptionalJSON(w, r, q, 1<<20); err != nil {
		return err
	}
	if q.AffectedFrom != nil {
		q.AffectedFrom = new(q.AffectedFrom.UTC())
	}
	return nil
}

type campaignRequest struct{ ID uuid.UUID }

func (q *campaignRequest) Read(p *web.Parameters) {
	p.Path("campaignId", &q.ID, "Campaign ID.")
}

//openapi:schema TimelineRegenerationCampaignPreviewDTO
type preview struct {
	AffectedFrom  *time.Time `json:"affectedFrom"`
	AffectedUsers int        `json:"affectedUsers"`
}

// Preview a regeneration campaign
//
// Returns how many users have GPS data at or after `affectedFrom` and would be included in a regeneration campaign starting from that time.
func (h *handler) preview(r *http.Request, _ uuid.UUID, q previewRequest) (preview, error) {
	if q.affectedFrom == nil {
		return preview{}, invalid("affectedFrom is required")
	}
	users, err := h.service.store.countAffected(r.Context(), *q.affectedFrom)
	return preview{AffectedFrom: q.affectedFrom, AffectedUsers: users}, err
}

// Start a regeneration campaign
//
// Starts regenerating the timelines of all affected users from `affectedFrom`, for example after changing global timeline settings. Users are processed
// in the background. The campaign is recorded in the audit log.
//
//openapi:answer Campaign created
func (h *handler) create(r *http.Request, admin uuid.UUID, q createRequest) (*Campaign, error) {
	return h.service.create(r.Context(), &q.Body, who{admin, web.ClientIP(r)})
}

// List regeneration campaigns
//
// Returns all timeline regeneration campaigns with their status and progress counts.
func (h *handler) list(r *http.Request, _ uuid.UUID, _ web.None) ([]Campaign, error) {
	return h.service.store.list(r.Context())
}

// Get a regeneration campaign
//
// Returns a campaign with its progress and the users whose regeneration failed, with the errors.
func (h *handler) details(r *http.Request, _ uuid.UUID, q campaignRequest) (details, error) {
	return h.service.details(r.Context(), q.ID)
}

// Retry failed users
//
// Queues the users whose regeneration failed in a campaign again.
func (h *handler) retry(r *http.Request, admin uuid.UUID, q campaignRequest) (*Campaign, error) {
	return h.service.retry(r.Context(), q.ID, who{admin, web.ClientIP(r)})
}
