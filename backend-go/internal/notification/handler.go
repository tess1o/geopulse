package notification

import (
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Notifications")
	api.User("GET /notifications", "NotificationResource_getNotifications", h.list)
	api.User("GET /notifications/unread-count", "NotificationResource_getUnreadCount", h.unread)
	api.User("PATCH /notifications/{notificationId}/read-status", "NotificationResource_markSeen", h.markSeen)
	api.User("PATCH /notifications/read-status", "NotificationResource_markAllSeen", h.markAllSeen)
	api.User("GET /notifications/preferences", "NotificationResource_getPreferences", h.preferences)
	api.User("PUT /notifications/preferences", "NotificationResource_updatePreferences", h.changePreferences)
	api.User("POST /notifications/release/current", "NotificationResource_currentReleaseAnnouncement", h.announceRelease, web.Internal)
}

// List notifications
//
// Returns the signed-in user's in-app notifications, newest first, one page at a time, with optional filters.
func (h handler) list(r *http.Request, userID uuid.UUID, q listQuery) (web.PageOf[Notification], error) {
	items, total, err := store{h.db}.page(r.Context(), userID, q.filter, q.Number, q.Size)
	return q.Page.Of(items, total), err
}

//openapi:schema UnreadCountDto
type unreadCount struct {
	Count          int64  `json:"count"`
	LatestUnreadID *int64 `json:"latestUnreadId"`
}

// Count unread notifications
//
// Returns the number of notifications the signed-in user has not seen yet.
func (h handler) unread(r *http.Request, userID uuid.UUID, _ web.None) (unreadCount, error) {
	count, latest, err := store{h.db}.unread(r.Context(), userID)
	return unreadCount{count, latest}, err
}

type notificationID struct{ ID int64 }

func (q *notificationID) Read(p *web.Parameters) { p.Path("notificationId", &q.ID, "Notification ID.") }

// Mark a notification as seen
//
// Marks one notification as seen.
func (h handler) markSeen(r *http.Request, userID uuid.UUID, q notificationID) (*Notification, error) {
	return h.MarkSeen(r.Context(), userID, q.ID)
}

//openapi:schema UpdatedCountResponse
type updatedCount struct {
	Count int64 `json:"updatedCount"`
}

// Mark all notifications as seen
//
// Marks every unseen notification as seen and returns how many were updated.
func (h handler) markAllSeen(r *http.Request, userID uuid.UUID, _ web.None) (updatedCount, error) {
	count, err := h.MarkAllSeen(r.Context(), userID)
	return updatedCount{count}, err
}

// Get notification preferences
//
// Returns the signed-in user's notification preferences: GPS health alerts (and how many minutes without data count as silence), Rewind digest
// notifications, weekly Memories notifications, and release announcements.
func (h handler) preferences(r *http.Request, userID uuid.UUID, _ web.None) (*Preferences, error) {
	return h.Preferences(r.Context(), userID)
}

// Update notification preferences
//
// Updates the signed-in user's notification preferences.
func (h handler) changePreferences(r *http.Request, userID uuid.UUID, q preferencesInput) (*Preferences, error) {
	return h.ChangePreferences(r.Context(), userID, q.Body.preferences())
}

// Get the release announcement
//
// Returns the "What's new" announcement for the running GeoPulse version and records it as a notification for the signed-in user the first time. Returns
// no announcement when the user turned release announcements off.
func (h handler) announceRelease(r *http.Request, userID uuid.UUID, _ web.None) (*Announcement, error) {
	return h.AnnounceRelease(r.Context(), userID)
}

//openapi:schema UserNotificationDto
type Notification struct {
	ID             int64                    `json:"id"`
	Source         source                   `json:"source"`
	Type           notificationType         `json:"type"`
	Title          *string                  `json:"title"`
	Message        string                   `json:"message"`
	OccurredAt     time.Time                `json:"occurredAt"`
	SeenAt         *time.Time               `json:"seenAt"`
	Seen           bool                     `json:"seen"`
	DeliveryStatus *deliveryStatus          `json:"deliveryStatus"` // to another service, or nil
	ObjectRef      *string                  `json:"objectRef"`
	Metadata       web.JSON[map[string]any] `json:"metadata"`
}

//openapi:schema GeofenceDeliveryStatus
type deliveryStatus string

const (
	deliveryPending deliveryStatus = "PENDING"
	deliverySent    deliveryStatus = "SENT"
	deliveryFailed  deliveryStatus = "FAILED"
	deliverySkipped deliveryStatus = "SKIPPED"
)
