package place

import (
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type renameRequest struct {
	Name             string `json:"name"`
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *renameRequest) Validate(c *problem.Check) {
	c.NotBlank("name", q.Name, "must not be blank")
	c.MaxLength("name", strings.TrimSpace(q.Name), 100, "Favorite name cannot exceed 100 characters")
}

// readPlace reads the type and the ID of a place. A type nobody knows is a place that does not exist.
func readPlace(r *http.Request) (Where, error) {
	id, err := web.PathID(r, "id")
	if err != nil {
		return Where{}, err
	}
	where := Where{ID: id}
	for _, kind := range []Kind{Favorite, Address} {
		if strings.EqualFold(r.PathValue("type"), string(kind)) {
			where.Kind = kind
		}
	}
	return where, nil
}

func readPage(r *http.Request) (*Page, error) {
	page := &Page{Size: 50}
	page.SortBy, page.Ascending = readOrder(r)
	if err := web.Int(r, "page", &page.Number); err != nil {
		return nil, err
	}
	return page, web.Int(r, "size", &page.Size)
}

func readOrder(r *http.Request) (sortBy string, ascending bool) {
	q := r.URL.Query()
	return q.Get("sortBy"), strings.EqualFold(q.Get("sortDirection"), "asc")
}

func wantsZones(r *http.Request) bool {
	return strings.EqualFold(r.URL.Query().Get("includeLocationTimezones"), "true")
}

const minSearch = 2

// tooShort counts like Java and JavaScript do: an emoji is two characters.
func tooShort(text string) bool { return len(utf16.Encode([]rune(text))) < minSearch }

func errSearch(detail string) error { return problem.BadRequest("INVALID_LOCATION_SEARCH", detail) }

func readSearch(r *http.Request) (text string, at *time.Time, err error) {
	text = strings.TrimSpace(r.URL.Query().Get("q"))
	if tooShort(text) {
		return "", nil, errSearch("Search query must be at least 2 characters")
	}
	if at, err = optionalInstant(r, "at"); err != nil {
		return "", nil, errSearch("at must be an ISO-8601 instant")
	}
	return text, at, nil
}

// optionalInstant returns nil when the parameter is missing or blank.
func optionalInstant(r *http.Request, name string) (*time.Time, error) {
	text := strings.TrimSpace(r.URL.Query().Get(name))
	if text == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, text)
	return &t, err
}

func readMapFilter(r *http.Request) (f MapFilter, err error) {
	f.MinVisits, f.Limit = 1, 3000
	if err = web.Int(r, "minVisits", &f.MinVisits); err != nil {
		return f, err
	}
	if err = web.Int(r, "limit", &f.Limit); err != nil {
		return f, err
	}
	var view View
	given := 0
	for name, value := range map[string]*float64{"minLat": &view.South, "maxLat": &view.North, "minLon": &view.West, "maxLon": &view.East} {
		number, err := web.Number(r, name)
		if err != nil {
			return f, err
		}
		if number != nil {
			*value = *number
			given++
		}
	}
	if f.From, err = optionalInstant(r, "from"); err == nil {
		f.To, err = optionalInstant(r, "to")
	}
	if err != nil {
		return f, problem.BadRequest("INVALID_DATE_RANGE", "Dates must use ISO-8601 format")
	}
	switch {
	case given == 0:
		return f, nil
	case given < 4:
		return f, problem.BadRequest("INVALID_BOUNDING_BOX", "Viewport filter requires minLat, maxLat, minLon and maxLon")
	}
	for _, edge := range []float64{view.South, view.North, view.West, view.East} {
		if math.IsNaN(edge) || math.IsInf(edge, 0) {
			return f, problem.BadRequest("INVALID_BOUNDING_BOX", "Viewport bounds must be finite numbers")
		}
	}
	f.View = &view
	return f, nil
}

func errPlanSearch(detail string) *problem.Error {
	return problem.BadRequest("INVALID_TRIP_SEARCH", detail)
}

// readPosition returns nil when no coordinate is given.
func readPosition(r *http.Request) (*geocode.Position, error) {
	lat, err := web.Number(r, "latitude")
	if err != nil {
		return nil, err
	}
	lon, err := web.Number(r, "longitude")
	switch {
	case err != nil:
		return nil, err
	case lat == nil && lon == nil:
		return nil, nil
	case lat == nil || lon == nil:
		return nil, errPlanSearch("lat and lon must be provided together")
	case !(math.Abs(*lat) <= 90 && math.Abs(*lon) <= 180):
		return nil, errPlanSearch("Invalid lat/lon values")
	}
	return &geocode.Position{Lat: *lat, Lon: *lon}, nil
}
