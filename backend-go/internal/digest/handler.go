package digest

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Digests")
	api.User("GET /digests/monthly", "DigestResource_getMonthlyDigest", h.monthly, web.Fails(400, "Invalid digest period"))
	api.User("GET /digests/yearly", "DigestResource_getYearlyDigest", h.yearly, web.Fails(400, "Invalid digest year"))
	api.User("GET /digests/monthly-replay", "DigestResource_getMonthlyReplay", h.monthlyReplay, web.Fails(400, "Invalid digest period"))
	api.User("GET /digests/yearly-replay", "DigestResource_getYearlyReplay", h.yearlyReplay, web.Fails(400, "Invalid digest year"))
	api.User("GET /digests/pdf", "DigestResource_exportPdf", h.pdf, web.Sends("application/pdf"), web.Fails(400, "Invalid export parameters"))
	api.User("GET /digest-heatmaps/monthly", "DigestHeatmapResource_getMonthlyHeatmap", h.monthlyHeat, web.Fails(400, "Invalid heatmap period or layer"))
	api.User("GET /digest-heatmaps/yearly", "DigestHeatmapResource_getYearlyHeatmap", h.yearlyHeat, web.Fails(400, "Invalid heatmap year or layer"))
	api.User("GET /digest-heatmaps/range", "DigestHeatmapResource_getRangeHeatmap", h.heatmapOfRange, web.Fails(400, "Invalid heatmap range or layer"))
}

type yearRequest struct{ Year *int }

func (q *yearRequest) Read(p *web.Parameters) {
	p.Query("year", &q.Year, "Year, from 2000 to 2100.", 2025)
}

type monthRequest struct {
	yearRequest
	Month *int
}

func (q *monthRequest) Read(p *web.Parameters) {
	p.Query("month", &q.Month, "Month, from 1 to 12.", 6)
	q.yearRequest.Read(p)
}

type pdfRequest struct {
	Month, Year   *int
	ViewMode      string
	IncludePhotos bool
}

func (q *pdfRequest) Read(p *web.Parameters) {
	p.Query("viewMode", &q.ViewMode, "`monthly` or `yearly`.", "monthly")
	p.Query("includePhotos", &q.IncludePhotos, "Include photos from Immich. Defaults to `false`.")
	// Period parsing depends on the view mode and reports errors in that order.
	p.QueryWith("month", &q.Month, q.readPeriodNumber("month", &q.Month), "Month, from 1 to 12. Required when `viewMode` is `monthly`.", 6)
	p.QueryWith("year", &q.Year, q.readPeriodNumber("year", &q.Year), "Year, from 2000 to 2100.", 2025)
}

func (q *pdfRequest) readPeriodNumber(name string, dst **int) func(string) error {
	return func(text string) error {
		if q.ViewMode != "monthly" && (q.ViewMode != "yearly" || name == "month") {
			return nil
		}
		n, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return problem.NotFound("NOT_FOUND", "Invalid value for "+name)
		}
		*dst = new(int(n))
		return nil
	}
}

type monthlyHeatRequest struct {
	monthRequest
	Layer string
}

func (q *monthlyHeatRequest) Read(p *web.Parameters) {
	q.monthRequest.Read(p)
	p.Query("layer", &q.Layer, "What to include: `stays`, `trips`, or `combined` (default).", "stays")
}

type yearlyHeatRequest struct {
	yearRequest
	Layer string
}

func (q *yearlyHeatRequest) Read(p *web.Parameters) {
	q.yearRequest.Read(p)
	p.Query("layer", &q.Layer, "What to include: `stays`, `trips`, or `combined` (default).", "stays")
}

type rangeHeatRequest struct{ From, To, Layer string }

func (q *rangeHeatRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Required.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Required.", "2025-06-30T23:59:59Z")
	p.Query("layer", &q.Layer, "What to include: `stays`, `trips`, or `combined` (default).", "stays")
}

// Get a monthly digest
//
// Returns the digest of a calendar month in the user's timezone: key metrics such as distance and time, top places, highlights, milestones, activity
// charts, and a comparison with the previous month.
//
//openapi:answer Monthly digest retrieved
func (h handler) monthly(r *http.Request, userID uuid.UUID, q monthRequest) (*Digest, error) {
	p, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.Of(r.Context(), userID, p)
}

// Get a yearly digest
//
// Returns the digest of a calendar year in the user's timezone, with the same sections as the monthly digest and a comparison with the previous year.
//
//openapi:answer Yearly digest retrieved
func (h handler) yearly(r *http.Request, userID uuid.UUID, q yearRequest) (*Digest, error) {
	p, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.Of(r.Context(), userID, p)
}

// Get a monthly cinematic replay
//
// Returns at most one chapter per seven days of the month (days 1–7, 8–14, 15–21, 22–28 and 29–31) in the user's timezone, chosen like the chapters of
// the yearly replay.
//
//openapi:answer Monthly cinematic replay data retrieved
func (h handler) monthlyReplay(r *http.Request, userID uuid.UUID, q monthRequest) (*Replay, error) {
	p, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.Replay(r.Context(), userID, p)
}

// Get a yearly cinematic replay
//
// Returns at most one chapter per month in the user's timezone, each with a bounded path: a named trip from the Trips feature that starts that month, or
// else the month's longest timeline trip with the places it started and ended at.
//
//openapi:answer Yearly cinematic replay data retrieved
func (h handler) yearlyReplay(r *http.Request, userID uuid.UUID, q yearRequest) (*Replay, error) {
	p, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.Replay(r.Context(), userID, p)
}

const (
	firstYear, lastYear = 2000, 2100
	invalidMonth        = "INVALID_DIGEST_MONTH"
)

func (q yearRequest) period() (p Period, err error) {
	if q.Year != nil {
		p.Year = *q.Year
	}
	if p.Year < firstYear || p.Year > lastYear {
		return p, problem.BadRequest("INVALID_DIGEST_YEAR", "Invalid year. Must be between 2000 and 2100").With(map[string]any{"year": p.Year, "min": firstYear, "max": lastYear})
	}
	return p, nil
}

func (q monthRequest) period() (Period, error) {
	p, err := q.yearRequest.period()
	if err != nil {
		return p, err
	}
	var month int
	if q.Month != nil {
		month = *q.Month
	}
	if month < 1 || month > 12 {
		return p, problem.BadRequest(invalidMonth, "Invalid month. Must be between 1 and 12").With(map[string]any{"month": month, "min": 1, "max": 12})
	}
	p.Month = &month
	return p, nil
}

// Download a digest as PDF
//
// Generates the monthly or yearly digest ("Rewind") as a PDF file, optionally with Immich photos.
//
//openapi:answer Generated Rewind PDF
func (h handler) pdf(r *http.Request, userID uuid.UUID, q pdfRequest) (web.Raw, error) {
	mode := q.ViewMode
	if mode != "monthly" && mode != "yearly" {
		if mode == "" {
			mode = "null"
		}
		return nil, problem.BadRequest("INVALID_DIGEST_VIEW_MODE", "viewMode must be monthly or yearly").With(map[string]any{"viewMode": mode})
	}
	y := yearRequest{Year: q.Year}
	var p Period
	var err error
	if mode == "monthly" {
		p, err = (monthRequest{yearRequest: y, Month: q.Month}).period()
	} else {
		p, err = y.period()
	}
	if e, ok := errors.AsType[*problem.Error](err); ok && e.Code == invalidMonth {
		e.Detail = "A month between 1 and 12 is required for monthly exports"
		if q.Month == nil {
			e.Parameters["month"] = ""
		}
	}
	if err != nil {
		return nil, err
	}
	file, err := h.PDF(r.Context(), userID, p, q.IncludePhotos)
	if err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter) error {
		return web.WriteFile(w, "geopulse-rewind-"+p.String()+".pdf", "application/pdf", func(w io.Writer) error {
			_, err := w.Write(file)
			return err
		})
	}, nil
}

// layer says what a heatmap shows: stays, trips, or both when it is empty.
type layer string

func readLayer(text string) (layer, error) {
	l := layer(strings.ToLower(strings.TrimSpace(text)))
	if !slices.Contains([]layer{"", "combined", "stays", "trips"}, l) {
		return l, problem.BadRequest("INVALID_HEATMAP_LAYER", "Invalid layer. Must be one of: stays, trips, combined").With(map[string]any{"layer": text})
	}
	return l, nil
}

// Get a monthly heatmap
//
// Returns heatmap points for a calendar month in the user's timezone. Each point has coordinates, a place name when known, the number of visits, and the
// time spent, for drawing a heatmap.
//
//openapi:answer Monthly heatmap retrieved
func (h handler) monthlyHeat(r *http.Request, userID uuid.UUID, q monthlyHeatRequest) ([]Heat, error) {
	p, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.heatmap(r, userID, p, q.Layer)
}

// Get a yearly heatmap
//
// Returns heatmap points for a calendar year in the user's timezone. Each point has coordinates, a place name when known, the number of visits, and the
// time spent, for drawing a heatmap.
//
//openapi:answer Yearly heatmap retrieved
func (h handler) yearlyHeat(r *http.Request, userID uuid.UUID, q yearlyHeatRequest) ([]Heat, error) {
	p, err := q.period()
	if err != nil {
		return nil, err
	}
	return h.heatmap(r, userID, p, q.Layer)
}

func (h handler) heatmap(r *http.Request, userID uuid.UUID, p Period, text string) ([]Heat, error) {
	l, err := readLayer(text)
	if err != nil {
		return nil, err
	}
	who, err := store{h.db, userID}.reader(r.Context())
	if err != nil {
		return nil, err
	}
	from, next := p.days(who.Zone)
	return h.heatmapBetween(r, userID, from, next.Add(-time.Microsecond), l)
}

// Get a heatmap for a range
//
// Returns heatmap points for a custom time range. Each point has coordinates, a place name when known, the number of visits, and the time spent, for
// drawing a heatmap.
//
//openapi:answer Heatmap range retrieved
func (h handler) heatmapOfRange(r *http.Request, userID uuid.UUID, q rangeHeatRequest) ([]Heat, error) {
	invalid := func(detail string) error { return problem.BadRequest("INVALID_HEATMAP_RANGE", detail) }
	if strings.TrimSpace(q.From) == "" || strings.TrimSpace(q.To) == "" {
		return nil, invalid("startTime and endTime are required")
	}
	from, fromErr := time.Parse(time.RFC3339, q.From)
	to, toErr := time.Parse(time.RFC3339, q.To)
	if fromErr != nil || toErr != nil {
		return nil, invalid("startTime and endTime must be valid ISO-8601 timestamps")
	}
	if to.Before(from) {
		return nil, invalid("endTime must be after startTime")
	}
	l, err := readLayer(q.Layer)
	if err != nil {
		return nil, err
	}
	return h.heatmapBetween(r, userID, from, to, l)
}

func (h handler) heatmapBetween(r *http.Request, userID uuid.UUID, from, to time.Time, l layer) (_ []Heat, err error) {
	db, spots := store{h.db, userID}, []Heat{}
	if l != "trips" {
		if spots, err = db.stayHeat(r.Context(), from, to); err != nil {
			return nil, err
		}
	}
	if l != "stays" {
		trips, err := db.tripHeat(r.Context(), from, to)
		if err != nil {
			return nil, err
		}
		spots = append(spots, trips...)
	}
	return slices.DeleteFunc(spots, func(s Heat) bool { return s.Latitude == 0 && s.Longitude == 0 }), nil
}
