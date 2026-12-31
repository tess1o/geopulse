package weather

import (
	"math"
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /weather/status", h.status)
	r.User("GET /weather/samples", h.samples)
	r.AdminView("GET /admin/weather/status", h.report)
	r.Admin("POST /admin/weather/backfill", h.backfill)
	r.Admin("POST /admin/weather/process-now", h.processNow)
	r.Admin("POST /admin/settings/weather/connection-tests", h.test)
}

func (h handler) status(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	status, err := h.statusOf(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, status)
}

func (h handler) samples(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to, err := web.TimeRange(r, "INVALID_DATE_RANGE")
	if err != nil {
		return err
	}
	south, north, err := bounds(r, "minLat", "maxLat")
	if err != nil {
		return err
	}
	west, east, err := bounds(r, "minLon", "maxLon")
	if err != nil {
		return err
	}
	list := sampleList{Units: units}
	if list.Status, err = h.statusOf(r.Context()); err != nil {
		return err
	}
	if list.Enabled {
		if list.Samples, err = (store{h.db}).samples(r.Context(), userID, from, to, south, north, west, east); err != nil {
			return err
		}
	}
	return web.WriteJSON(w, list)
}

// bounds reads two optional coordinates in any order. Unless both are given there is no limit.
func bounds(r *http.Request, minName, maxName string) (low, high float64, err error) {
	a, err := web.Number(r, minName)
	if err != nil {
		return 0, 0, err
	}
	b, err := web.Number(r, maxName)
	if err != nil || a == nil || b == nil {
		return math.Inf(-1), math.Inf(1), err
	}
	return min(*a, *b), max(*a, *b), nil
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func (h handler) report(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	answer, err := h.Report(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, answer)
}

type backfillRequest struct {
	UserID    *uuid.UUID `json:"userId"`
	StartTime *time.Time `json:"startTime"`
	EndTime   *time.Time `json:"endTime"`
}

func (h handler) backfill(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	var body backfillRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	users, err := h.Backfill(r.Context(), body.UserID, body.StartTime, body.EndTime)
	if err != nil {
		return err
	}
	return web.WriteAccepted(w, accepted{true, h.Wake("admin backfill"), users})
}

func (h handler) processNow(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	queue, err := store{h.db}.state(r.Context(), time.Hour)
	if err != nil {
		return err
	}
	return web.WriteAccepted(w, accepted{true, h.Wake("admin resume processing"), queue.Ranges})
}

func (h handler) test(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	result, err := h.TestConnection(web.WithoutTimeout(r))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, result)
}
