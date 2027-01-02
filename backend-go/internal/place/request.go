package place

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema UpdatePlaceNameRequest
type renameRequest struct {
	Name string `json:"name" example:"Home"`
	// Revision of the favorite's history the new name is based on. When given, the rename is refused if the history was changed since.
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *renameRequest) Validate(c *problem.Check) {
	c.NotBlank("name", q.Name, "must not be blank")
	c.MaxLength("name", strings.TrimSpace(q.Name), 100, "Favorite name cannot exceed 100 characters")
}

type placeRequest struct {
	ID   int64
	Type string
}

func (q placeRequest) where() Where {
	for _, kind := range []Kind{Favorite, Address} {
		if strings.EqualFold(q.Type, string(kind)) {
			return Where{Kind: kind, ID: q.ID}
		}
	}
	return Where{ID: q.ID}
}

type detailsRequest struct {
	placeRequest
	IncludeZones bool
}

type renamePlaceRequest struct {
	placeRequest
	Body renameRequest
}

type photoRequest struct {
	placeRequest
	Radius float64
}

type visitOrder struct{ SortBy, Direction string }

type visitRequest struct {
	visitOrder
	Page, Size   int
	IncludeZones bool
}

type placeVisitsRequest struct {
	placeRequest
	visitRequest
}

type placeExportRequest struct {
	placeRequest
	visitOrder
}

type cityVisitsRequest struct {
	Name string
	visitRequest
}

type countryVisitsRequest struct {
	Name string
	visitRequest
}

type cityExportRequest struct {
	Name string
	visitOrder
}

type countryExportRequest struct {
	Name string
	visitOrder
}

type cityRequest struct{ Name string }
type countryRequest struct{ Name string }

type searchRequest struct{ Text, Type, At string }

type mapRequest struct {
	From, To                       string
	MinVisits, Limit               int
	MinLat, MaxLat, MinLon, MaxLon *float64
}

type planSearchRequest struct {
	Text, At    string
	Limit       *int
	Lat, Lon    *float64
	positionErr error
}

type suggestRequest struct{ Lat, Lon *float64 }

// The position is parsed after checking the search text.
func (q *planSearchRequest) coordinate(name string, dst **float64) func(string) error {
	return func(text string) error {
		n, err := strconv.ParseFloat(text, 64)
		if err == nil {
			*dst = &n
		} else if q.positionErr == nil {
			q.positionErr = problem.NotFound("NOT_FOUND", "Invalid value for "+name)
		}
		return nil
	}
}

const minSearch = 2

// tooShort counts like Java and JavaScript do: an emoji is two characters.
func tooShort(text string) bool { return len(utf16.Encode([]rune(text))) < minSearch }

func errSearch(detail string) error { return problem.BadRequest("INVALID_LOCATION_SEARCH", detail) }

func (q searchRequest) search() (text string, at *time.Time, err error) {
	text = strings.TrimSpace(q.Text)
	if tooShort(text) {
		return "", nil, errSearch("Search query must be at least 2 characters")
	}
	if at, err = optionalInstant(q.At); err != nil {
		return "", nil, errSearch("at must be an ISO-8601 instant")
	}
	return text, at, nil
}

func optionalInstant(text string) (*time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, text)
	return &t, err
}

func (q mapRequest) filter() (f MapFilter, err error) {
	f.MinVisits, f.Limit = q.MinVisits, q.Limit
	if f.From, err = optionalInstant(q.From); err == nil {
		f.To, err = optionalInstant(q.To)
	}
	if err != nil {
		return f, problem.BadRequest("INVALID_DATE_RANGE", "Dates must use ISO-8601 format")
	}
	bounds := []*float64{q.MinLat, q.MaxLat, q.MinLon, q.MaxLon}
	var given int
	for _, edge := range bounds {
		if edge != nil {
			given++
		}
	}
	switch {
	case given == 0:
		return f, nil
	case given < 4:
		return f, problem.BadRequest("INVALID_BOUNDING_BOX", "Viewport filter requires minLat, maxLat, minLon and maxLon")
	}
	for _, edge := range bounds {
		if math.IsNaN(*edge) || math.IsInf(*edge, 0) {
			return f, problem.BadRequest("INVALID_BOUNDING_BOX", "Viewport bounds must be finite numbers")
		}
	}
	f.View = &View{*q.MinLat, *q.MaxLat, *q.MinLon, *q.MaxLon}
	return f, nil
}

func errPlanSearch(detail string) *problem.Error {
	return problem.BadRequest("INVALID_TRIP_SEARCH", detail)
}

// readPosition returns nil when no coordinate is given.
func readPosition(lat, lon *float64) (*geocode.Position, error) {
	switch {
	case lat == nil && lon == nil:
		return nil, nil
	case lat == nil || lon == nil:
		return nil, errPlanSearch("lat and lon must be provided together")
	case !(math.Abs(*lat) <= 90 && math.Abs(*lon) <= 180):
		return nil, errPlanSearch("Invalid lat/lon values")
	}
	return &geocode.Position{Lat: *lat, Lon: *lon}, nil
}

func (q *placeRequest) Read(p *web.Parameters) {
	p.Path("id", &q.ID, "ID of the favorite or geocoding result.")
	p.Path("type", &q.Type, "`favorite` for a favorite place or area, `geocoding` for a reverse-geocoded location.", "favorite")
}

func (q *detailsRequest) Read(p *web.Parameters) {
	q.placeRequest.Read(p)
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone of the place (`locationTimezone`), resolved from the nearest GeoNames city. Defaults to `false`.")
}

func (q *renamePlaceRequest) Read(p *web.Parameters) {
	p.Path("id", &q.ID, "Favorite ID.")
	p.Path("type", &q.Type, "Must be `favorite`.", "favorite")
	p.Body(&q.Body)
}

func (q *photoRequest) Read(p *web.Parameters) {
	q.placeRequest.Read(p)
	q.Radius = 100
	p.Query("radiusMeters", &q.Radius, "Include stays within this distance of the place, in meters (up to 5000). Defaults to 100.")
}

func (q *visitOrder) Read(p *web.Parameters) {
	q.SortBy, q.Direction = "timestamp", "desc"
	p.Query("sortBy", &q.SortBy, "Sort field: `timestamp` or `stayDuration`. Defaults to `timestamp`.")
	p.Query("sortDirection", &q.Direction, "Sort direction: `asc` or `desc`. Defaults to `desc`.")
}

func (q *placeVisitsRequest) Read(p *web.Parameters) {
	q.placeRequest.Read(p)
	q.visitRequest.read(p)
	p.Query("size", &q.Size, "Page size, up to 200. Defaults to 50.")
}

func (q *placeExportRequest) Read(p *web.Parameters) {
	q.placeRequest.Read(p)
	q.visitOrder.Read(p)
}

func (q *cityVisitsRequest) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "City name, URL-encoded, exactly as returned by `GET /api/v1/location-analytics/cities`.")
	q.visitRequest.Read(p)
}

func (q *countryVisitsRequest) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "Country name, URL-encoded, exactly as returned by `GET /api/v1/location-analytics/countries`.")
	q.visitRequest.Read(p)
}

func (q *cityExportRequest) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "City name, URL-encoded, exactly as returned by `GET /api/v1/location-analytics/cities`.")
	q.visitOrder.Read(p)
}

func (q *countryExportRequest) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "Country name, URL-encoded, exactly as returned by `GET /api/v1/location-analytics/countries`.")
	q.visitOrder.Read(p)
}

func (q *cityRequest) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "City name, URL-encoded, exactly as returned by `GET /api/v1/location-analytics/cities`.", "Lisbon")
}

func (q *countryRequest) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "Country name, URL-encoded, exactly as returned by `GET /api/v1/location-analytics/countries`.", "Portugal")
}

func (q *searchRequest) Read(p *web.Parameters) {
	p.Query("q", &q.Text, "Search text, at least 2 characters.", "Lisb")
	p.Query("at", &q.At, "Visit time as an ISO-8601 instant; favorite versions that apply then come first.")
	p.Query("type", &q.Type, "Limit results to `place`, `city`, or `country`. Defaults to all.")
}

func (q *mapRequest) Read(p *web.Parameters) {
	q.MinVisits, q.Limit = 1, 3000
	p.Query("minVisits", &q.MinVisits, "Only places with at least this many visits. Defaults to 1.")
	p.Query("limit", &q.Limit, "Maximum number of places. Defaults to 3000.")
	p.Query("minLat", &q.MinLat, "Southern edge of the viewport, in degrees.")
	p.Query("maxLat", &q.MaxLat, "Northern edge of the viewport, in degrees.")
	p.Query("minLon", &q.MinLon, "Western edge of the viewport, in degrees.")
	p.Query("maxLon", &q.MaxLon, "Eastern edge of the viewport, in degrees.")
	p.Query("from", &q.From, "Only visits after this ISO-8601 instant.", "2025-01-01T00:00:00Z")
	p.Query("to", &q.To, "Only visits before this ISO-8601 instant.", "2025-12-31T23:59:59Z")
}

func (q *planSearchRequest) Read(p *web.Parameters) {
	p.Query("q", &q.Text, "Search text, at least 2 characters.", "Louvre")
	p.Query("limit", &q.Limit, "Maximum number of results.")
	p.QueryWith("latitude", &q.Lat, q.coordinate("latitude", &q.Lat), "Latitude to bias results toward. Use together with `longitude`.")
	p.QueryWith("longitude", &q.Lon, q.coordinate("longitude", &q.Lon), "Longitude to bias results toward.")
	p.Query("at", &q.At, "When the place will be visited, as an ISO-8601 instant. Favorites that apply then come first; each favorite says whether it applies then. Now when absent.")
}

func (q *suggestRequest) Read(p *web.Parameters) {
	p.Query("latitude", &q.Lat, "Latitude in decimal degrees.", 48.8606)
	p.Query("longitude", &q.Lon, "Longitude in decimal degrees.", 2.3376)
}

func (q *visitRequest) Read(p *web.Parameters) {
	q.read(p)
	p.Query("size", &q.Size, "Page size. Defaults to 50.")
}

func (q *visitRequest) read(p *web.Parameters) {
	q.visitOrder.Read(p)
	q.Size = 50
	p.Query("page", &q.Page, "Page number, starting at 0.")
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone of each visit (`locationTimezone`), resolved from the nearest GeoNames city. Defaults to `false`.")
}
