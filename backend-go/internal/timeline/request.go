package timeline

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type timeRange struct{ From, To string }

func (q timeRange) period() (from, to time.Time, err error) {
	from, to = time.Unix(0, 0).UTC(), time.Now().UTC()
	const code = "INVALID_TIMELINE_REQUEST"
	if q.From != "" {
		from, err = time.Parse(time.RFC3339, q.From)
	}
	if err == nil && q.To != "" {
		to, err = time.Parse(time.RFC3339, q.To)
	}
	if err != nil {
		return from, to, problem.BadRequest(code, "Invalid time format. Use ISO-8601 format")
	}
	if from.After(to) {
		return from, to, problem.BadRequest(code, "Start time must be before end time")
	}
	return from, to, nil
}

type timelineRequest struct {
	timeRange
	IncludeZones bool
}

type countRequest struct{ timeRange }

type compareRequest struct {
	timeRange
	Users string
}

type locationRequest struct {
	Lat, Lon     *float64
	IncludeZones bool
}

type stayRequest struct{ ID int64 }
type tripRequest struct{ ID int64 }
type gapRequest struct{ ID int64 }

func (q *timelineRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-07T23:59:59Z")
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone of each stay, trip endpoint, and data gap (`locationTimezone`, `startLocationTimezone`, `endLocationTimezone`), resolved from the nearest GeoNames city. Defaults to `false`.")
}

func (q *countRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-07T23:59:59Z")
}

func (q *compareRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-07T23:59:59Z")
	p.Query("userIds", &q.Users, "Comma-separated user IDs to include. Each must be the signed-in user or a friend who granted timeline access.")
}

func (q *locationRequest) Read(p *web.Parameters) {
	p.Query("latitude", &q.Lat, "Latitude in decimal degrees.", 50.4501)
	p.Query("longitude", &q.Lon, "Longitude in decimal degrees.", 30.5234)
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone (`locationTimezone`), resolved from the nearest GeoNames city. Defaults to `false`.")
}

func (q *stayRequest) Read(p *web.Parameters) {
	p.Path("stayId", &q.ID, "Stay ID, as returned by the timeline.")
}

func (q *tripRequest) Read(p *web.Parameters) {
	p.Path("tripId", &q.ID, "Trip ID, as returned by the timeline.")
}

func (q *gapRequest) Read(p *web.Parameters) {
	p.Path("gapId", &q.ID, "Data gap ID, as returned by the timeline.")
}
