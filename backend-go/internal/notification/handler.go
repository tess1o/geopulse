package notification

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /notifications", h.list)
	r.User("GET /notifications/unread-count", h.unread)
	r.User("PATCH /notifications/{id}/read-status", h.markSeen)
	r.User("PATCH /notifications/read-status", h.markAllSeen)
	r.User("GET /notifications/preferences", h.preferences)
	r.User("PUT /notifications/preferences", h.changePreferences)
	r.User("POST /notifications/release/current", h.announceRelease)
}

func (h handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q, err := readListQuery(r)
	if err != nil {
		return err
	}
	items, total, err := store{h.db}.page(r.Context(), userID, q.filter, q.page, q.size)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Items         []Notification `json:"items"`
		Page          int            `json:"page"`
		Size          int            `json:"size"`
		TotalElements int64          `json:"totalElements"`
		TotalPages    int64          `json:"totalPages"`
	}{items, q.page, q.size, total, (total + int64(q.size) - 1) / int64(q.size)})
}

func (h handler) unread(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	count, latest, err := store{h.db}.unread(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Count          int64  `json:"count"`
		LatestUnreadID *int64 `json:"latestUnreadId"`
	}{count, latest})
}

func (h handler) markSeen(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	n, err := h.MarkSeen(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, n)
}

func (h handler) markAllSeen(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	count, err := h.MarkAllSeen(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]int64{"updatedCount": count})
}

func (h handler) preferences(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	p, err := h.Preferences(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, p)
}

func (h handler) changePreferences(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q := newPreferencesRequest()
	if err := web.ReadJSON(w, r, q); err != nil {
		return err
	}
	p, err := h.ChangePreferences(r.Context(), userID, q.preferences())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, p)
}

func (h handler) announceRelease(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	a, err := h.AnnounceRelease(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, a)
}
