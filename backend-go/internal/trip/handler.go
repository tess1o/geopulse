package trip

import (
	"net/http"
	"slices"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Trips")
	plans := r.API("Trip Planning")
	api.User("GET /trips", "TripResource_getTrips", h.list)
	api.User("POST /trips", "TripResource_createTrip", h.create, web.Created)
	api.User("POST /trips/from-timeline-label/{timelineLabelId}", "TripResource_createTripFromTimelineLabel", h.createFromLabel, web.Created)
	api.User("GET /trips/{id}", "TripResource_getTrip", h.get)
	api.User("PUT /trips/{id}", "TripResource_updateTrip", h.update)
	api.User("DELETE /trips/{id}", "TripResource_deleteTrip", h.delete)
	api.User("DELETE /trips/{id}/timeline-label", "TripResource_unlinkTripFromTimelineLabel", h.unlink)
	api.User("GET /trips/{id}/collaborators", "TripResource_getTripCollaborators", h.collaborators)
	api.User("PUT /trips/{id}/collaborators/{friendId}", "TripResource_upsertTripCollaborator", h.share)
	api.User("DELETE /trips/{id}/collaborators/{friendId}", "TripResource_removeTripCollaborator", h.stopSharing)
	plans.User("GET /trips/{tripId}/plan-items", "TripPlanItemResource_getPlanItems", h.stops)
	plans.User("GET /trips/{tripId}/plan-items/route", "TripPlanItemResource_getPlanRoute", h.route)
	plans.User("PUT /trips/{tripId}/plan-items/order", "TripPlanItemResource_reorderPlanItems", h.reorder)
	plans.User("PUT /trips/{tripId}/plan-items/{itemId}", "TripPlanItemResource_updatePlanItem", h.updateStop)
	plans.User("DELETE /trips/{tripId}/plan-items/{itemId}", "TripPlanItemResource_deletePlanItem", h.deleteStop)
	plans.User("PUT /trips/{tripId}/plan-items/{itemId}/visit-override", "TripPlanItemResource_applyVisitOverride", h.override)
	api.User("GET /trips/{tripId}/visit-suggestions", "TripVisitMatchingResource_getVisitSuggestions", h.suggestions)
	api.User("GET /trips/{tripId}/summary", "TripSummaryResource_getTripSummary", h.summary)
	api.User("GET /trips/{tripId}/timeline", "TripWorkspaceDataResource_getTripTimeline", h.timeline)
	api.User("GET /trips/{tripId}/path", "TripWorkspaceDataResource_getTripPath", h.path)
	// The collection route overlaps the label route at /trips/from-timeline-label/plan-items.
	plans.User("POST /trips/{tripId}/plan-items", "TripPlanItemResource_createPlanItem", h.addStop, web.Created, web.On("POST /trips/{tripId}/{what}", "what", "plan-items"))
}

// List trips
//
// Returns the trips the signed-in user owns and the trips shared with them as a collaborator.
func (h handler) list(r *http.Request, userID uuid.UUID, q listRequest) ([]Trip, error) {
	status := strings.ToUpper(strings.TrimSpace(q.Status))
	if status == "ALL" {
		status = ""
	}
	if !slices.Contains([]string{"", unplanned, "UPCOMING", "ACTIVE", "COMPLETED", cancelled}, status) {
		return nil, errInvalid()
	}
	return store{h.db}.trips(r.Context(), userID, status)
}

// Create a trip
//
// Creates a trip for a date range. The status follows the dates (upcoming, active, completed) unless set otherwise.
//
//openapi:answer Trip created
func (h handler) create(r *http.Request, userID uuid.UUID, body createRequest) (*Trip, error) {
	return h.Create(r.Context(), userID, body.values())
}

// Create a trip from a timeline label
//
// Creates a trip with the name, dates, and color of an existing timeline label and links the two. Later changes to the label update the trip.
//
//openapi:answer Trip created
func (h handler) createFromLabel(r *http.Request, userID uuid.UUID, q labelRequest) (*Trip, error) {
	return h.CreateFromLabel(r.Context(), userID, q.ID)
}

// Get a trip
//
// Returns a trip with its name, dates, status, color, and the timeline label it is linked to, if any.
func (h handler) get(r *http.Request, userID uuid.UUID, q tripID) (*Trip, error) {
	return h.trip(r.Context(), h.db, userID, q.ID, mayRead)
}

// Update a trip
//
// Changes the name, dates, status, color, or notes of a trip.
func (h handler) update(r *http.Request, userID uuid.UUID, q editTripRequest) (*Trip, error) {
	return h.Update(r.Context(), userID, q.ID, q.Body.values())
}

// Delete a trip
//
// Deletes a trip. If the trip is linked to a timeline label, `mode` decides what happens to the label.
func (h handler) delete(r *http.Request, userID uuid.UUID, q deleteTripRequest) (web.None, error) {
	mode := q.Mode
	withLabel := strings.EqualFold(mode, "delete_both")
	if mode != "" && !withLabel && !strings.EqualFold(mode, "unlink_only") {
		return web.None{}, problem.BadRequest("INVALID_TRIP_REQUEST", "Invalid delete mode").With(map[string]any{"mode": mode, "allowedValues": "unlink_only,delete_both"})
	}
	if err := h.Delete(r.Context(), userID, q.ID, withLabel); err != nil {
		return web.None{}, err
	}
	return web.None{}, nil
}

// Unlink a trip from its timeline label
//
// Removes the link between a trip and its timeline label. Both are kept; changes to one no longer affect the other.
func (h handler) unlink(r *http.Request, userID uuid.UUID, q tripID) (*Trip, error) {
	return h.Unlink(r.Context(), userID, q.ID)
}

// List trip collaborators
//
// Returns the friends a trip is shared with and their access level (`VIEW` or `EDIT`).
func (h handler) collaborators(r *http.Request, userID uuid.UUID, q tripID) ([]Collaborator, error) {
	return h.Collaborators(r.Context(), userID, q.ID)
}

// Share a trip with a friend
//
// Adds a friend as a collaborator on a trip, or changes their access level: `VIEW` lets them see the trip, `EDIT` also lets them change the plan.
func (h handler) share(r *http.Request, userID uuid.UUID, q shareTripRequest) (*Collaborator, error) {
	friend, err := uuid.Parse(q.Friend)
	if err != nil {
		return nil, errInvalid()
	}
	return h.Share(r.Context(), userID, q.ID, friend, string(q.Body.AccessRole))
}

// Stop sharing a trip with a friend
//
// Removes a collaborator from a trip.
func (h handler) stopSharing(r *http.Request, userID uuid.UUID, q collaboratorRequest) (web.None, error) {
	friend, err := uuid.Parse(q.Friend)
	if err != nil {
		return web.None{}, errInvalid()
	}
	if err := h.StopSharing(r.Context(), userID, q.ID, friend); err != nil {
		return web.None{}, err
	}
	return web.None{}, nil
}

// List plan items
//
// Returns the places planned for a trip, in plan order, with their visit status.
func (h handler) stops(r *http.Request, userID uuid.UUID, q planID) ([]Stop, error) {
	return h.Stops(r.Context(), userID, q.ID)
}

// Add a plan item
//
// Adds a place to visit to a trip. Requires edit access to the trip.
//
//openapi:answer Plan item created
func (h handler) addStop(r *http.Request, userID uuid.UUID, q planBody[stopRequest]) (*Stop, error) {
	return h.AddStop(r.Context(), userID, q.ID, q.Body.values())
}

// Get the planned route
//
// Returns a line through the trip's plan items in plan order. Each leg follows roads or paths when a Valhalla routing server is configured, and is a
// straight line otherwise, or when it is too long to route.
func (h handler) route(r *http.Request, userID uuid.UUID, q planID) (*Plan, error) {
	return h.Route(r.Context(), userID, q.ID)
}

// Reorder plan items
//
// Sets the order of the trip's plan items. Returns the items in their new order.
func (h handler) reorder(r *http.Request, userID uuid.UUID, q planBody[orderRequest]) ([]Stop, error) {
	return h.Reorder(r.Context(), userID, q.ID, q.Body.order())
}

// Update a plan item
//
// Changes a plan item, such as its title, location, planned day, or notes.
func (h handler) updateStop(r *http.Request, userID uuid.UUID, q itemBody[updateStopRequest]) (*Stop, error) {
	return h.UpdateStop(r.Context(), userID, q.ID, q.Item, q.Body.values())
}

// Delete a plan item
//
// Removes a place from the trip plan.
func (h handler) deleteStop(r *http.Request, userID uuid.UUID, q itemID) (web.None, error) {
	if err := h.DeleteStop(r.Context(), userID, q.ID, q.Item); err != nil {
		return web.None{}, err
	}
	return web.None{}, nil
}

// Mark a plan item as visited or not
//
// Overrides automatic visit matching for a plan item: `CONFIRM_VISITED` (optionally with `visitedAt`), `REJECT_VISIT`, or `RESET_TO_AUTO`.
func (h handler) override(r *http.Request, userID uuid.UUID, q itemBody[overrideRequest]) (*Stop, error) {
	return h.Override(r.Context(), userID, q.ID, q.Item, strings.ToUpper(strings.TrimSpace(q.Body.Action)), q.Body.VisitedAt)
}

// Get visit suggestions
//
// Returns stays that GeoPulse matched to the trip's plan items, with distance, confidence, and whether each match was applied. Confirm or override a
// match with `PUT /api/v1/trips/{tripId}/plan-items/{itemId}/visit-override`.
func (h handler) suggestions(r *http.Request, userID uuid.UUID, q planID) ([]Suggestion, error) {
	return h.Suggestions(r.Context(), userID, q.ID)
}

// Get a trip summary
//
// Returns totals for a trip: plan items visited out of planned, number of stays and movements, distance, and time spent moving.
func (h handler) summary(r *http.Request, userID uuid.UUID, q planID) (*Summary, error) {
	return h.Summary(r.Context(), userID, q.ID)
}

// Get the timeline of a trip
//
// Returns the stays, trips, and data gaps of the trip owner during the trip. Collaborators see the owner's timeline. Optionally narrow the range within
// the trip dates.
func (h handler) timeline(r *http.Request, userID uuid.UUID, q timelineRequest) (*timeline.Timeline, error) {
	from, to, err := q.period()
	if err != nil {
		return nil, err
	}
	out, err := h.Timeline(r.Context(), userID, q.ID, from, to, q.IncludeZones)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Get the GPS path of a trip
//
// Returns the trip owner's GPS path during the trip for drawing on a map. Optionally narrow the range within the trip dates.
func (h handler) path(r *http.Request, userID uuid.UUID, q workspaceRequest) (*gps.Path, error) {
	from, to, err := q.period()
	if err != nil {
		return nil, err
	}
	out, err := h.Path(r.Context(), userID, q.ID, from, to)
	if err != nil {
		return nil, err
	}
	return out, nil
}
