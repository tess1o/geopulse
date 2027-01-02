// Package timeline serves the stays, trips and data gaps of a user.
package timeline

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type Handler struct {
	store            *Store
	itemLimit        int
	zones            *geonames.Zones
	paths            Paths
	configs          *timelineconfig.Store
	duplicateMinutes int
}

func NewHandler(store *Store, itemLimit int, zones *geonames.Zones, paths Paths, configs *timelineconfig.Store, duplicateMinutes int) *Handler {
	return &Handler{store, itemLimit, zones, paths, configs, duplicateMinutes}
}

func (h *Handler) Routes(r *web.Router) {
	api := r.API("Timeline")
	api.User("GET /timeline", "StreamingTimelineResource_getTimeline", h.Get)
	api.User("GET /timeline/count", "StreamingTimelineResource_getTimelineCount", h.Count)
	api.User("GET /timeline/multi-user", "StreamingTimelineResource_getMultiUserTimeline", h.compareUsers)
	api.User("GET /timeline/location-lookup", "StreamingTimelineResource_lookupLocation", h.locationLookup, web.Internal)
	api.User("GET /timeline/stays/{stayId}/explanation", "StreamingTimelineResource_explainStay", h.explainStay, web.Internal)
	api.User("GET /timeline/trips/{tripId}/explanation", "StreamingTimelineResource_explainTrip", h.explainTrip, web.Internal)
	api.User("GET /timeline/data-gaps/{gapId}/explanation", "StreamingTimelineResource_explainDataGap", h.explainGap, web.Internal)
	api.User("GET /users/me/status", "CurrentStatusResource_getStatus", h.currentStatus)
}

// Get the timeline
//
// Returns the stays, trips, and data gaps that overlap a time range, in chronological order. Items that start before `from` or end after `to` are
// included. Large ranges can return many items; check the size first with `GET /api/v1/timeline/count`.
func (h *Handler) Get(r *http.Request, userID uuid.UUID, q timelineRequest) (*Timeline, error) {
	from, to, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.Between(r.Context(), userID, from, to, true, q.IncludeZones)
}

// Between returns the timeline of a period. Only the owner sees that there are corrections.
func (h *Handler) Between(ctx context.Context, userID uuid.UUID, from, to time.Time, owner, withZones bool) (*Timeline, error) {
	out, err := h.store.read(ctx, userID, from, to, owner)
	if err == nil && withZones {
		err = out.addLocationTimezones(ctx, h.zones)
	}
	return out, err
}

// Count timeline items
//
// Returns the number of stays, trips, and data gaps in a time range, and the maximum number of items the web app shows at once. Use it to decide whether
// a range is small enough to load.
func (h *Handler) Count(r *http.Request, userID uuid.UUID, q countRequest) (Count, error) {
	from, to, err := q.period()
	if err != nil {
		return Count{}, err
	}
	count, err := h.store.Count(r.Context(), userID, from, to)
	if err != nil {
		return Count{}, err
	}
	count.Limit = h.itemLimit
	return count, nil
}

// Look up visits near a point
//
// Finds what you know about a map point: favorites that contain it, earlier stays matched to it, and the nearest stays, within a search radius.
func (h *Handler) locationLookup(r *http.Request, userID uuid.UUID, q locationRequest) (*lookupResponse, error) {
	lat, lon := q.Lat, q.Lon
	if lat == nil || lon == nil {
		return nil, problem.BadRequest("INVALID_LOCATION_LOOKUP", "latitude and longitude are required")
	}
	if !(math.Abs(*lat) <= 90 && math.Abs(*lon) <= 180) {
		err := problem.BadRequest("INVALID_LOCATION_LOOKUP", "Invalid location")
		if math.Abs(*lat) < math.Inf(1) && math.Abs(*lon) < math.Inf(1) {
			err.With(map[string]any{"latitude": *lat, "longitude": *lon})
		}
		return nil, err
	}
	return h.locate(r.Context(), userID, *lat, *lon, q.IncludeZones)
}

// Get current status
//
// Returns what the signed-in user is doing now (`STAY`, `TRIP`, `DATA_GAP`, `UNKNOWN` when the timeline has not been generated yet, or `NO_DATA`), with
// the place or trip, the latest GPS point, and totals for today in the user's timezone. Durations are counted to now. The timeline itself is updated
// every few minutes, so a new stay or trip can appear with that delay. Meant for dashboards and home automation polling every minute or so; a client
// that wants "stay started" or "trip ended" events compares successive responses.
func (h *Handler) currentStatus(r *http.Request, userID uuid.UUID, _ web.None) (*currentStatus, error) {
	return h.store.statusAt(r.Context(), userID, time.Now().UTC())
}

// Get timelines of several users
//
// Returns the timelines of the signed-in user and of friends who share their timeline, for the same time range, so they can be compared. Without
// `userIds`, includes the signed-in user and every friend who granted timeline access.
func (h *Handler) compareUsers(r *http.Request, viewer uuid.UUID, q compareRequest) (*comparison, error) {
	from, to, err := q.period()
	if err != nil {
		return nil, err
	}
	var selected []uuid.UUID
	if ids := q.Users; strings.TrimSpace(ids) != "" {
		for raw := range strings.SplitSeq(strings.TrimRight(ids, ","), ",") {
			id, err := uuid.Parse(strings.TrimSpace(raw))
			if err != nil {
				return nil, problem.BadRequest("INVALID_TIMELINE_REQUEST", "Invalid user ID format")
			}
			selected = append(selected, id)
		}
	}
	return h.compare(r.Context(), viewer, selected, from, to)
}

// Explain a stay
//
// Why the timeline engine created this stay as it is: its recorded reasons, its GPS points and a few before and after it, which points were left out for
// their accuracy, and which points started and ended it.
func (h *Handler) explainStay(r *http.Request, userID uuid.UUID, q stayRequest) (*explanationDetails, error) {
	return h.explain(r.Context(), userID, q.ID, "STAY")
}

// Explain a trip
//
// Why the timeline engine created this trip as it is: its recorded reasons, its GPS points and a few before and after it, which points were left out for
// their accuracy, and which points started and ended it. For why it has its movement type, see `GET /api/v1/trips/{tripId}/timeline/classification`.
func (h *Handler) explainTrip(r *http.Request, userID uuid.UUID, q tripRequest) (*explanationDetails, error) {
	return h.explain(r.Context(), userID, q.ID, "TRIP")
}

// Explain a data gap
//
// Why the timeline has a data gap here: its recorded reason, the last point before it and the first point after it, and any points inside it that were
// left out for their accuracy.
func (h *Handler) explainGap(r *http.Request, userID uuid.UUID, q gapRequest) (*explanationDetails, error) {
	return h.explain(r.Context(), userID, q.ID, "DATA_GAP")
}
