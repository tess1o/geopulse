package geofence

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Geofences")
	api.User("GET /geofences/rules", "GeofenceResource_getRules", h.rules)
	api.User("POST /geofences/rules", "GeofenceResource_createRule", h.createRule, web.Created)
	api.User("PATCH /geofences/rules/{ruleId}", "GeofenceResource_updateRule", h.updateRule)
	api.User("DELETE /geofences/rules/{ruleId}", "GeofenceResource_deleteRule", h.deleteRule)
	api.User("GET /geofences/events", "GeofenceResource_getEvents", h.events, web.Fails(400, "Invalid filter or sort field"))
	api.User("GET /geofences/events/unread-count", "GeofenceResource_getUnreadEventCount", h.unread)
	api.User("PATCH /geofences/events/read-status", "GeofenceResource_markAllEventsSeen", h.markAllSeen)
	api.User("PATCH /geofences/events/{eventId}/read-status", "GeofenceResource_markEventSeen", h.markSeen)
	api.User("GET /geofences/templates", "GeofenceResource_getTemplates", h.templates)
	api.User("POST /geofences/templates", "GeofenceResource_createTemplate", h.createTemplate, web.Created)
	api.User("GET /geofences/templates/capabilities", "GeofenceResource_getTemplateCapabilities", h.capabilities, web.Internal)
	api.User("POST /geofences/templates/connection-tests", "GeofenceResource_testTemplateConnection", h.tryTemplate, web.Internal)
	api.User("PATCH /geofences/templates/{templateId}", "GeofenceResource_updateTemplate", h.updateTemplate)
	api.User("DELETE /geofences/templates/{templateId}", "GeofenceResource_deleteTemplate", h.deleteTemplate)
}

// List geofence rules
//
// Returns the geofence rules of the signed-in user.
func (h handler) rules(r *http.Request, userID uuid.UUID, _ web.None) ([]Rule, error) {
	return store{h.db}.rules(r.Context(), userID)
}

// Create a geofence rule
//
// Creates a rule that watches a rectangular area for one or more people (yourself or friends who share their live location with you) and records an
// event when they enter, leave, or both. `cooldownSeconds` suppresses repeated events, and templates choose how each event is delivered.
//
//openapi:answer Geofence rule created
func (h handler) createRule(r *http.Request, userID uuid.UUID, q createRuleRequest) (*Rule, error) {
	return h.CreateRule(r.Context(), userID, q.values())
}

// Update a geofence rule
//
// Changes some fields of a geofence rule; fields that are not sent stay unchanged.
func (h handler) updateRule(r *http.Request, userID uuid.UUID, q updateRule) (*Rule, error) {
	return h.UpdateRule(r.Context(), userID, q.ID, q.Body.values())
}

// Delete a geofence rule
//
// Deletes a geofence rule.
//
//openapi:answer Geofence rule deleted
func (h handler) deleteRule(r *http.Request, userID uuid.UUID, q ruleID) (web.None, error) {
	return web.None{}, h.DeleteRule(r.Context(), userID, q.ID)
}

// List geofence events
//
// Returns enter and leave events recorded by the signed-in user's rules, one page at a time, with filters. To poll for new events, pass `afterId` with
// the largest event `id` seen so far: only newer events are returned, oldest first, and the sort parameters are ignored.
func (h handler) events(r *http.Request, userID uuid.UUID, q eventsQuery) (page web.PageOf[Event], err error) {
	search, err := q.search()
	if err != nil {
		return page, err
	}
	events, total, err := store{h.db}.events(r.Context(), userID, search)
	return web.Page{Number: search.Page, Size: search.Size}.Of(events, total), err
}

// Count unread geofence events
//
// Returns the number of geofence events not yet marked as seen.
func (h handler) unread(r *http.Request, userID uuid.UUID, _ web.None) (unreadCount, error) {
	n, err := store{h.db}.unread(r.Context(), userID)
	return unreadCount{n}, err
}

// Mark all geofence events as seen
//
// Marks every unread geofence event as seen and returns how many were updated.
func (h handler) markAllSeen(r *http.Request, userID uuid.UUID, _ web.None) (updatedCount, error) {
	n, err := h.MarkAllSeen(r.Context(), userID)
	return updatedCount{n}, err
}

// Mark a geofence event as seen
//
// Marks one geofence event as seen.
func (h handler) markSeen(r *http.Request, userID uuid.UUID, q eventID) (*Event, error) {
	return h.MarkSeen(r.Context(), userID, q.ID)
}

// List notification templates
//
// Returns the notification templates of the signed-in user. A template defines the title and body of a geofence notification and where it is sent:
// in-app, through Apprise, or both. For an API token without full access, `destination` is left out, since Apprise URLs often contain secrets.
func (h handler) templates(r *http.Request, userID uuid.UUID, _ web.None) ([]Template, error) {
	templates, err := store{h.db}.templates(r.Context(), userID)
	if !web.WhoIs(r).Allows(web.ScopeAll) {
		for i := range templates {
			templates[i].Destination = nil // it may contain passwords
		}
	}
	return templates, err
}

// Create a notification template
//
// Creates a notification template. The title and body can contain placeholders filled in from the event, such as `{{subjectName}}`, `{{eventVerb}}`,
// `{{geofenceName}}`, `{{timestamp}}`, `{{lat}}`, and `{{lon}}`. A template can be the default for enter or leave events.
//
//openapi:answer Notification template created
func (h handler) createTemplate(r *http.Request, userID uuid.UUID, q createTemplateRequest) (*Template, error) {
	return h.SaveTemplate(r.Context(), userID, nil, q.values())
}

// Update a notification template
//
// Changes some fields of a notification template; fields that are not sent stay unchanged.
func (h handler) updateTemplate(r *http.Request, userID uuid.UUID, q updateTemplate) (*Template, error) {
	return h.SaveTemplate(r.Context(), userID, &q.ID, q.Body.values())
}

// Delete a notification template
//
// Deletes a notification template.
//
//openapi:answer Notification template deleted
func (h handler) deleteTemplate(r *http.Request, userID uuid.UUID, q templateID) (web.None, error) {
	return web.None{}, h.DeleteTemplate(r.Context(), userID, q.ID)
}

// Get notification delivery options
//
// Returns whether Apprise delivery is enabled and configured on this server, so clients know which template destinations work.
func (h handler) capabilities(r *http.Request, _ uuid.UUID, _ web.None) (capabilities, error) {
	enabled, configured, err := h.apprise.Status(r.Context())
	return capabilities{enabled, configured}, err
}

// Send a test notification
//
// Sends a test message through Apprise with the given destination settings and returns the result.
func (h handler) tryTemplate(r *http.Request, _ uuid.UUID, q tryRequest) (apprise.Result, error) {
	return h.Try(web.WithoutTimeout(r), q.route(), q.Title, q.Body), nil
}
