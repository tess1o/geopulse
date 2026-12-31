package digest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /digests/monthly", forPeriod(month, h.Of))
	r.User("GET /digests/yearly", forPeriod(year, h.Of))
	r.User("GET /digests/monthly-replay", forPeriod(month, h.Replay))
	r.User("GET /digests/yearly-replay", forPeriod(year, h.Replay))
	r.User("GET /digests/pdf", h.pdf)
	r.User("GET /digest-heatmaps/monthly", h.heatmap(month))
	r.User("GET /digest-heatmaps/yearly", h.heatmap(year))
	r.User("GET /digest-heatmaps/range", h.heatmapOfRange)
}

func forPeriod[T any](read func(*http.Request) (Period, error), answer func(context.Context, uuid.UUID, Period) (T, error)) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		p, err := read(r)
		if err != nil {
			return err
		}
		v, err := answer(r.Context(), userID, p)
		if err != nil {
			return err
		}
		return web.WriteJSON(w, v)
	}
}

const (
	firstYear, lastYear = 2000, 2100
	invalidMonth        = "INVALID_DIGEST_MONTH"
)

func year(r *http.Request) (p Period, err error) {
	if err = web.Int(r, "year", &p.Year); err != nil {
		return p, err
	}
	if p.Year < firstYear || p.Year > lastYear {
		return p, problem.BadRequest("INVALID_DIGEST_YEAR", "Invalid year. Must be between 2000 and 2100").With(map[string]any{"year": p.Year, "min": firstYear, "max": lastYear})
	}
	return p, nil
}

func month(r *http.Request) (Period, error) {
	var month int
	if err := web.Int(r, "month", &month); err != nil {
		return Period{}, err
	}
	p, err := year(r)
	if err != nil {
		return p, err
	}
	if month < 1 || month > 12 {
		return p, problem.BadRequest(invalidMonth, "Invalid month. Must be between 1 and 12").With(map[string]any{"month": month, "min": 1, "max": 12})
	}
	p.Month = &month
	return p, nil
}

func (h handler) pdf(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q := r.URL.Query()
	mode := q.Get("viewMode")
	read, ok := map[string]func(*http.Request) (Period, error){"monthly": month, "yearly": year}[mode]
	if !ok {
		if mode == "" {
			mode = "null"
		}
		return problem.BadRequest("INVALID_DIGEST_VIEW_MODE", "viewMode must be monthly or yearly").With(map[string]any{"viewMode": mode})
	}
	p, err := read(r)
	if e, ok := errors.AsType[*problem.Error](err); ok && e.Code == invalidMonth {
		e.Detail = "A month between 1 and 12 is required for monthly exports"
		if !q.Has("month") {
			e.Parameters["month"] = ""
		}
	}
	if err != nil {
		return err
	}
	file, err := h.PDF(r.Context(), userID, p, strings.EqualFold(q.Get("includePhotos"), "true"))
	if err != nil {
		return err
	}
	return web.WriteFile(w, "geopulse-rewind-"+p.String()+".pdf", "application/pdf", func(w io.Writer) error {
		_, err := w.Write(file)
		return err
	})
}

// layer says what a heatmap shows: stays, trips, or both when it is empty.
type layer string

func readLayer(r *http.Request) (layer, error) {
	text := r.URL.Query().Get("layer")
	l := layer(strings.ToLower(strings.TrimSpace(text)))
	if !slices.Contains([]layer{"", "combined", "stays", "trips"}, l) {
		return l, problem.BadRequest("INVALID_HEATMAP_LAYER", "Invalid layer. Must be one of: stays, trips, combined").With(map[string]any{"layer": text})
	}
	return l, nil
}

func (h handler) heatmap(read func(*http.Request) (Period, error)) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		p, err := read(r)
		if err != nil {
			return err
		}
		l, err := readLayer(r)
		if err != nil {
			return err
		}
		who, err := store{h.db, userID}.reader(r.Context())
		if err != nil {
			return err
		}
		from, next := p.days(who.Zone)
		return h.writeHeatmap(w, r, userID, from, next.Add(-time.Microsecond), l)
	}
}

func (h handler) heatmapOfRange(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	invalid := func(detail string) error { return problem.BadRequest("INVALID_HEATMAP_RANGE", detail) }
	if q := r.URL.Query(); strings.TrimSpace(q.Get("from")) == "" || strings.TrimSpace(q.Get("to")) == "" {
		return invalid("startTime and endTime are required")
	}
	var from, to time.Time
	if web.Instant(r, "from", &from) != nil || web.Instant(r, "to", &to) != nil {
		return invalid("startTime and endTime must be valid ISO-8601 timestamps")
	}
	if to.Before(from) {
		return invalid("endTime must be after startTime")
	}
	l, err := readLayer(r)
	if err != nil {
		return err
	}
	return h.writeHeatmap(w, r, userID, from, to, l)
}

func (h handler) writeHeatmap(w http.ResponseWriter, r *http.Request, userID uuid.UUID, from, to time.Time, l layer) (err error) {
	db, spots := store{h.db, userID}, []Heat{}
	if l != "trips" {
		if spots, err = db.stayHeat(r.Context(), from, to); err != nil {
			return err
		}
	}
	if l != "stays" {
		trips, err := db.tripHeat(r.Context(), from, to)
		if err != nil {
			return err
		}
		spots = append(spots, trips...)
	}
	return web.WriteJSON(w, slices.DeleteFunc(spots, func(s Heat) bool { return s.Latitude == 0 && s.Longitude == 0 }))
}
