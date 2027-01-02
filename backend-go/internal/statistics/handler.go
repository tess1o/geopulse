package statistics

import (
	"context"
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Users knows in which time zone somebody lives.
type Users interface {
	Zone(ctx context.Context, userID uuid.UUID) (*time.Location, error)
}

type handler struct {
	*Service
	users Users
}

func Routes(r *web.Router, service *Service, users Users) {
	h, api := handler{service, users}, r.API("Statistics")
	api.User("GET /statistics", "StatisticsResource_getRangeStatistics", h.period)
	api.User("GET /statistics/weekly", "StatisticsResource_getWeeklyStatistics", h.weekly)
	api.User("GET /statistics/monthly", "StatisticsResource_getMonthlyStatistics", h.monthly)
}

type periodRequest struct{ From, To string }

func (q *periodRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-30T23:59:59Z")
}

// Get statistics for a range
//
// Returns movement statistics for a time range: total distance, time moving, daily average distance, average speed, unique places, most active day, top
// places, frequent routes, and distance charts by movement type. Charts are grouped by day for ranges shorter than 10 days and by week otherwise. Days
// and weeks follow the user's timezone.
func (h handler) period(r *http.Request, userID uuid.UUID, _ periodRequest) (*Statistics, error) {
	from, to, err := web.TimeRange(r, "INVALID_STATISTICS_RANGE")
	if err != nil {
		return nil, err
	}
	local, err := h.users.Zone(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	return h.Of(r.Context(), userID, Period{From: from, To: to, Zone: local})
}

// Get statistics for the last 7 days
//
// Returns the same statistics as the range endpoint for the last 7 days up to the end of today in the user's timezone, with charts grouped by day.
func (h handler) weekly(r *http.Request, userID uuid.UUID, _ web.None) (*Statistics, error) {
	return h.last(r, userID, 7)
}

// Get statistics for the last 30 days
//
// Returns the same statistics as the range endpoint for the last 30 days up to the end of today in the user's timezone, with charts grouped by week.
func (h handler) monthly(r *http.Request, userID uuid.UUID, _ web.None) (*Statistics, error) {
	return h.last(r, userID, 30)
}

func (h handler) last(r *http.Request, userID uuid.UUID, days int) (*Statistics, error) {
	local, err := h.users.Zone(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	year, month, day := time.Now().In(local).Date()
	midnight := func(day int) time.Time { return time.Date(year, month, day, 0, 0, 0, 0, local) }
	return h.Of(r.Context(), userID, Period{From: midnight(day - days), To: midnight(day + 1).Add(-time.Second), Zone: local})
}
