package weather

import (
	"math"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Weather")
	api.User("GET /weather/status", "WeatherResource_getStatus", h.status)
	api.User("GET /weather/samples", "WeatherResource_getSamples", h.samples)
	admin := r.API("Admin: Weather")
	admin.AdminView("GET /admin/weather/status", "AdminWeatherResource_status", h.report)
	admin.Admin("POST /admin/weather/backfill", "AdminWeatherResource_backfill", h.backfill, web.Accepted)
	admin.Admin("POST /admin/weather/process-now", "AdminWeatherResource_processNow", h.processNow, web.Accepted)
	settings := r.API("Admin: System Settings")
	settings.Admin("POST /admin/settings/weather/connection-tests", "AdminSettingsResource_testWeatherConnection", h.test, web.Internal)
}

// Get weather integration status
//
// Returns whether the weather integration is enabled and configured on this server, and which provider it uses.
func (h handler) status(r *http.Request, _ uuid.UUID, _ web.None) (Status, error) {
	return h.statusOf(r.Context())
}

type samplesQuery struct {
	From, To                 string
	South, North, West, East *float64
	boundErr                 error
}

func (q *samplesQuery) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-30T23:59:59Z")
	p.QueryWith("minLat", &q.South, q.readBound("minLat", &q.South), "Southern edge of the bounding box, in degrees.")
	p.QueryWith("maxLat", &q.North, q.readBound("maxLat", &q.North), "Northern edge of the bounding box, in degrees.")
	p.QueryWith("minLon", &q.West, q.readBound("minLon", &q.West), "Western edge of the bounding box, in degrees.")
	p.QueryWith("maxLon", &q.East, q.readBound("maxLon", &q.East), "Eastern edge of the bounding box, in degrees.")
}

func (q *samplesQuery) readBound(name string, value **float64) func(string) error {
	return func(text string) error {
		if q.boundErr != nil {
			return nil
		}
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			q.boundErr = problem.NotFound("NOT_FOUND", "Invalid value for "+name)
		} else {
			*value = &number
		}
		return nil
	}
}

// Get weather samples
//
// Returns the weather samples recorded for the signed-in user's GPS data in a time range, optionally inside a bounding box, with units and provider
// attribution. Empty when the weather integration is disabled.
func (h handler) samples(r *http.Request, userID uuid.UUID, q samplesQuery) (list sampleList, err error) {
	from, to, err := web.TimeRange(r, "INVALID_DATE_RANGE")
	if err != nil {
		return list, err
	}
	if q.boundErr != nil {
		return list, q.boundErr
	}
	south, north := bounds(q.South, q.North)
	west, east := bounds(q.West, q.East)
	list.Units = units
	if list.Status, err = h.statusOf(r.Context()); err != nil {
		return list, err
	}
	if list.Enabled {
		list.Samples, err = (store{h.db}).samples(r.Context(), userID, from, to, south, north, west, east)
	}
	return list, err
}

// bounds treats coordinates in either order. Unless both are given there is no limit.
func bounds(a, b *float64) (low, high float64) {
	if a == nil || b == nil {
		return math.Inf(-1), math.Inf(1)
	}
	return min(*a, *b), max(*a, *b)
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// Get weather pipeline status
//
// Returns the state of the weather pipeline: provider, daily request quota and usage, queued work by status, and why fetching is blocked, if it is.
func (h handler) report(r *http.Request, _ uuid.UUID, _ web.None) (*Report, error) {
	return h.Report(r.Context())
}

//openapi:schema WeatherBackfillRequest
type backfillRequest struct {
	UserID    *uuid.UUID `json:"userId" example:"3fa85f64-5717-4562-b3fc-2c963f66afa6"`
	StartTime *time.Time `json:"startTime" example:"2025-01-01T00:00:00Z"`
	EndTime   *time.Time `json:"endTime" example:"2025-06-30T23:59:59Z"`
}

// Backfill weather data
//
// Queues fetching historical weather for GPS data in a time range, for one user (`userId`) or for all users, and wakes the weather worker. Returns `202
// Accepted` with the number of queued user ranges.
//
//openapi:answer Backfill accepted
func (h handler) backfill(r *http.Request, _ uuid.UUID, body backfillRequest) (accepted, error) {
	users, err := h.Backfill(r.Context(), body.UserID, body.StartTime, body.EndTime)
	if err != nil {
		return accepted{}, err
	}
	return accepted{true, h.Wake("admin backfill"), users}, nil
}

// Process the weather queue now
//
// Wakes the weather worker to process queued work immediately, for example after a provider quota resets.
//
//openapi:answer Processing accepted
func (h handler) processNow(r *http.Request, _ uuid.UUID, _ web.None) (accepted, error) {
	queue, err := store{h.db}.state(r.Context(), time.Hour)
	if err != nil {
		return accepted{}, err
	}
	return accepted{true, h.Wake("admin resume processing"), queue.Ranges}, nil
}

// Test the weather provider
//
// Checks that the configured weather provider can be reached with the saved settings.
func (h handler) test(r *http.Request, _ uuid.UUID, _ web.None) (*TestResult, error) {
	return h.TestConnection(web.WithoutTimeout(r))
}
