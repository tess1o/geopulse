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
	h := handler{service, users}
	r.User("GET /statistics", h.period)
	r.User("GET /statistics/weekly", h.last(7))
	r.User("GET /statistics/monthly", h.last(30))
}

func (h handler) period(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to, err := web.TimeRange(r, "INVALID_STATISTICS_RANGE")
	if err != nil {
		return err
	}
	local, err := h.users.Zone(r.Context(), userID)
	if err != nil {
		return err
	}
	return h.write(w, r, userID, Period{From: from, To: to, Zone: local})
}

// last begins at midnight some days ago and ends with today.
func (h handler) last(days int) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		local, err := h.users.Zone(r.Context(), userID)
		if err != nil {
			return err
		}
		year, month, day := time.Now().In(local).Date()
		midnight := func(day int) time.Time { return time.Date(year, month, day, 0, 0, 0, 0, local) }
		return h.write(w, r, userID, Period{From: midnight(day - days), To: midnight(day + 1).Add(-time.Second), Zone: local})
	}
}

func (h handler) write(w http.ResponseWriter, r *http.Request, userID uuid.UUID, p Period) error {
	statistics, err := h.Of(r.Context(), userID, p)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, statistics)
}
