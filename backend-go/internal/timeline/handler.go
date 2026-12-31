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
	r.User("GET /timeline", h.Get)
	r.User("GET /timeline/count", h.Count)
	r.User("GET /timeline/multi-user", h.compareUsers)
	r.User("GET /timeline/location-lookup", h.locationLookup)
	r.User("GET /timeline/stays/{id}/explanation", h.explanationOf("STAY"))
	r.User("GET /timeline/trips/{id}/explanation", h.explanationOf("TRIP"))
	r.User("GET /timeline/data-gaps/{id}/explanation", h.explanationOf("DATA_GAP"))
	r.User("GET /users/me/status", h.currentStatus)
}

// Get is GET /timeline.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to, err := web.TimeRange(r, "INVALID_TIMELINE_REQUEST")
	if err != nil {
		return err
	}
	out, err := h.Between(r.Context(), userID, from, to, true, strings.EqualFold(r.URL.Query().Get("includeLocationTimezones"), "true"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

// Between returns the timeline of a period. Only the owner sees that there are corrections.
func (h *Handler) Between(ctx context.Context, userID uuid.UUID, from, to time.Time, owner, withZones bool) (*Timeline, error) {
	out, err := h.store.read(ctx, userID, from, to, owner)
	if err == nil && withZones {
		err = out.addLocationTimezones(ctx, h.zones)
	}
	return out, err
}

// Count is GET /timeline/count.
func (h *Handler) Count(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to, err := web.TimeRange(r, "INVALID_TIMELINE_REQUEST")
	if err != nil {
		return err
	}
	count, err := h.store.Count(r.Context(), userID, from, to)
	if err != nil {
		return err
	}
	count.Limit = h.itemLimit
	return web.WriteJSON(w, count)
}

func (h *Handler) locationLookup(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	lat, err := web.Number(r, "latitude")
	if err != nil {
		return err
	}
	lon, err := web.Number(r, "longitude")
	if err != nil {
		return err
	}
	if lat == nil || lon == nil {
		return problem.BadRequest("INVALID_LOCATION_LOOKUP", "latitude and longitude are required")
	}
	if !(math.Abs(*lat) <= 90 && math.Abs(*lon) <= 180) {
		err := problem.BadRequest("INVALID_LOCATION_LOOKUP", "Invalid location")
		if math.Abs(*lat) < math.Inf(1) && math.Abs(*lon) < math.Inf(1) {
			err.With(map[string]any{"latitude": *lat, "longitude": *lon})
		}
		return err
	}
	out, err := h.locate(r.Context(), userID, *lat, *lon, strings.EqualFold(r.URL.Query().Get("includeLocationTimezones"), "true"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h *Handler) currentStatus(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	out, err := h.store.statusAt(r.Context(), userID, time.Now().UTC())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h *Handler) compareUsers(w http.ResponseWriter, r *http.Request, viewer uuid.UUID) error {
	from, to, err := web.TimeRange(r, "INVALID_TIMELINE_REQUEST")
	if err != nil {
		return err
	}
	var selected []uuid.UUID
	if ids := r.URL.Query().Get("userIds"); strings.TrimSpace(ids) != "" {
		for raw := range strings.SplitSeq(strings.TrimRight(ids, ","), ",") {
			id, err := uuid.Parse(strings.TrimSpace(raw))
			if err != nil {
				return problem.BadRequest("INVALID_TIMELINE_REQUEST", "Invalid user ID format")
			}
			selected = append(selected, id)
		}
	}
	out, err := h.compare(r.Context(), viewer, selected, from, to)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, out)
}

func (h *Handler) explanationOf(kind string) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		id, err := web.PathID(r, "id")
		if err != nil {
			return err
		}
		out, err := h.explain(r.Context(), userID, id, kind)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, out)
	}
}
