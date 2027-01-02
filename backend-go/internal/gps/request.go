package gps

import (
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func invalidQuery(detail string) *problem.Error {
	return problem.BadRequest("INVALID_GPS_QUERY", detail)
}

// The bounds default to all time until now.
func (q rangeRequest) period() (from, to time.Time, err error) {
	from, to = time.Unix(0, 0).UTC(), time.Now().UTC()
	if q.From != "" {
		from, err = time.Parse(time.RFC3339, q.From)
	}
	if err == nil && q.To != "" {
		to, err = time.Parse(time.RFC3339, q.To)
	}
	if err != nil {
		return from, to, invalidQuery("Invalid time format. Use ISO-8601 format (e.g., 2023-01-01T00:00:00Z)")
	}
	return from, to, nil
}

func badLimit(most int) error {
	return problem.BadRequest("INVALID_LIMIT", "Limit must be between 1 and "+strconv.Itoa(most)).With(map[string]any{"min": 1, "max": most})
}

// Filter selects points. Nil and empty values do not count.
type Filter struct {
	From, To                 *time.Time
	AccuracyMin, AccuracyMax *float64
	SpeedMin, SpeedMax       *float64
	Sources                  []string
	IDs                      []int64
}

// narrows tells whether there is more than a period.
func (f *Filter) narrows() bool {
	return f.AccuracyMin != nil || f.AccuracyMax != nil || f.SpeedMin != nil || f.SpeedMax != nil || len(f.Sources) > 0 || len(f.IDs) > 0
}

// The filter ignores dates and source types it does not recognize.
func (q filterRequest) filter() (Filter, error) {
	if q.err != nil {
		return Filter{}, q.err
	}
	const lastSecond = 24*time.Hour - time.Second
	f := Filter{
		From: instantOrDay(q.From, 0), To: instantOrDay(q.To, lastSecond),
		AccuracyMin: q.AccuracyMin, AccuracyMax: q.AccuracyMax, SpeedMin: q.SpeedMin, SpeedMax: q.SpeedMax,
	}
	for name := range strings.SplitSeq(q.Sources, ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if !gpssource.IsType(name) {
			f.Sources = nil
			break
		}
		f.Sources = append(f.Sources, name)
	}
	return f, nil
}

func instantOrDay(text string, later time.Duration) *time.Time {
	text = strings.TrimSpace(text)
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return &t
	}
	if day, err := time.Parse(time.DateOnly, text); err == nil {
		return new(day.Add(later))
	}
	return nil
}

func readIDs(text string) (ids []int64, err error) {
	for text := range strings.SplitSeq(text, ",") {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, invalidQuery("Invalid GPS point IDs format")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// Order is how the table is sorted.
type Order struct {
	By        column
	Ascending bool
}

type column string

type pageQuery struct {
	Filter
	Order
	page, size int
}

func (in pageRequest) search() (*pageQuery, error) {
	q := &pageQuery{page: in.Page, size: in.Size, Order: Order{By: "timestamp"}}
	const most = 1000
	switch {
	case q.page < 1:
		return nil, problem.BadRequest("INVALID_PAGE", "Page number must be greater than 0").With(map[string]any{"min": 1})
	case q.size < 1 || q.size > most:
		return nil, badLimit(most)
	}
	switch by := column(strings.ToLower(in.By)); by {
	case "timestamp", "altitude", "battery", "velocity", "accuracy":
		q.By = by
	}
	switch direction := in.Direction; strings.ToLower(direction) {
	case "asc":
		q.Ascending = true
	case "desc", "":
	default:
		return nil, invalidQuery("Sort order must be 'asc' or 'desc'").With(map[string]any{"sortOrder": direction})
	}
	var err error
	q.Filter, err = in.filter()
	return q, err
}

//openapi:schema EditGpsPointDto
type editRequest struct {
	Coordinates *editCoordinates `json:"coordinates" openapi:"required"`
	Velocity    *float64         `json:"velocity" example:"4.8"`
	Accuracy    *float64         `json:"accuracy" example:"12.0"`
}

func (q *editRequest) Validate(c *problem.Check) {
	c.Given("coordinates", q.Coordinates != nil, "Coordinates are required")
	if at := q.Coordinates; at != nil {
		c.In("coordinates", func(c *problem.Check) {
			c.Given("lat", at.Lat != nil, "Latitude is required")
			c.Between("lat", at.Lat, -90, 90, "Latitude must be between -90 and 90")
			c.Given("lng", at.Lng != nil, "Longitude is required")
			c.Between("lng", at.Lng, -180, 180, "Longitude must be between -180 and 180")
		})
	}
	c.NotNegative("velocity", q.Velocity, "Velocity must be zero or positive")
	c.NotNegative("accuracy", q.Accuracy, "Accuracy must be zero or positive")
}

func (q *editRequest) edit(id int64) Edit {
	return Edit{id, *q.Coordinates.Lat, *q.Coordinates.Lng, q.Velocity, q.Accuracy}
}

//openapi:schema GpsPointEditItem
type editItem struct {
	editRequest
	ID *int64 `json:"id" example:"101" openapi:"required"`
}

//openapi:schema BulkEditGpsPointsDto
type editsRequest struct {
	Edits []editItem `json:"edits"`
}

func (q *editItem) Validate(c *problem.Check) {
	q.editRequest.Validate(c)
	c.Given("id", q.ID != nil, "GPS point ID is required")
}

func (q *editsRequest) Validate(c *problem.Check) {
	const most = 1000
	c.NotEmpty("edits", len(q.Edits), "Edits list cannot be empty")
	c.MostItems("edits", len(q.Edits), most, "At most "+strconv.Itoa(most)+" GPS points can be edited at once")
	for i := range q.Edits {
		e := &q.Edits[i]
		c.In("edits["+strconv.Itoa(i)+"]", func(c *problem.Check) {
			c.Given("id", e.ID != nil, "GPS point ID is required")
			e.editRequest.Validate(c)
		})
	}
}

//openapi:schema BulkDeleteGpsPointsDto
type deleteRequest struct {
	IDs []*int64 `json:"gpsPointIds" example:"[101, 102, 103]"`
}

func (q *deleteRequest) Validate(c *problem.Check) {
	c.NotEmpty("gpsPointIds", len(q.IDs), "GPS point IDs list cannot be empty")
}

func (q *deleteRequest) ids() (ids []int64) {
	for _, id := range q.IDs {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	return ids
}

//openapi:schema CoordinatesDto
type editCoordinates struct {
	Lat *float64 `json:"lat" openapi:"required" example:"50.4501"`
	Lng *float64 `json:"lng" openapi:"required" example:"30.5234"`
}

type rangeRequest struct{ From, To string }

func (q *rangeRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 instant. Defaults to now.", "2025-06-30T23:59:59Z")
}

type pathRequest struct {
	rangeRequest
	Simplify bool
}

func (q *pathRequest) Read(p *web.Parameters) {
	q.rangeRequest.Read(p)
	q.Simplify = true
	p.Query("simplify", &q.Simplify, "Simplify the path to fewer points. Defaults to `true`.")
}

type dotsRequest struct {
	rangeRequest
	Limit int
}

func (q *dotsRequest) Read(p *web.Parameters) {
	q.Limit = 10_000
	p.Query("limit", &q.Limit, "Maximum number of points to return, from 1 to 25000. Defaults to 10000.")
	q.rangeRequest.Read(p)
}

type filterRequest struct {
	rangeRequest
	AccuracyMin, AccuracyMax, SpeedMin, SpeedMax *float64
	Sources                                      string
	err                                          error
}

func (q *filterRequest) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range: an ISO-8601 instant, or a date (`YYYY-MM-DD`, start of day UTC).", "2025-06-01")
	p.Query("to", &q.To, "End of the time range: an ISO-8601 instant, or a date (`YYYY-MM-DD`, end of day UTC).", "2025-06-30")
	p.QueryWith("accuracyMin", &q.AccuracyMin, q.number("accuracyMin", &q.AccuracyMin), "Minimum reported accuracy, in meters.")
	p.QueryWith("accuracyMax", &q.AccuracyMax, q.number("accuracyMax", &q.AccuracyMax), "Maximum reported accuracy, in meters.")
	p.QueryWith("speedMin", &q.SpeedMin, q.number("speedMin", &q.SpeedMin), "Minimum speed, in km/h.")
	p.QueryWith("speedMax", &q.SpeedMax, q.number("speedMax", &q.SpeedMax), "Maximum speed, in km/h.")
	p.Query("sourceTypes", &q.Sources, "Comma-separated source types to include: `OWNTRACKS`, `GPSLOGGER`, `OVERLAND`, `TRACCAR`, `GOOGLE_TIMELINE`, `GPX`, `DAWARICH`, `HOME_ASSISTANT`, `GEOJSON`, `CSV`, `COLOTA`, `MANUAL`, `MOBILE_APP`.", "OWNTRACKS,GPX")
}

// Save the error so the page and sort checks still run first.
func (q *filterRequest) number(name string, dst **float64) func(string) error {
	return func(text string) error {
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			if q.err == nil {
				q.err = problem.NotFound("NOT_FOUND", "Invalid value for "+name)
			}
		} else {
			*dst = &n
		}
		return nil
	}
}

type csvRequest struct {
	filterRequest
	IDs string
}

func (q *csvRequest) Read(p *web.Parameters) {
	q.filterRequest.Read(p)
	p.Query("ids", &q.IDs, "Comma-separated GPS point IDs to export.", "101,102,103")
}

type pageRequest struct {
	filterRequest
	Page, Size    int
	By, Direction string
	IncludeZones  bool
}

func (q *pageRequest) Read(p *web.Parameters) {
	q.Page, q.Size, q.By, q.Direction = 1, 50, "timestamp", "desc"
	p.QueryWith("page", &q.Page, pageNumber(&q.Page), "Page number, starting at 1.")
	p.QueryWith("size", &q.Size, pageNumber(&q.Size), "Page size, from 1 to 1000. Defaults to 50.")
	p.Query("sortBy", &q.By, "Sort field: `timestamp`, `altitude`, `battery`, `velocity`, or `accuracy`. Defaults to `timestamp`.")
	p.Query("sortDirection", &q.Direction, "Sort direction: `asc` or `desc`. Defaults to `desc`.")
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone of each point (`locationTimezone`), resolved from the nearest GeoNames city. Defaults to `false`.")
	q.filterRequest.Read(p)
}

func pageNumber(out *int) func(string) error {
	return func(text string) error {
		n, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return problem.NotFound("NOT_FOUND", "A parameter has an invalid value")
		}
		*out = int(n)
		return nil
	}
}

type pointID struct{ ID int64 }

func (q *pointID) Read(p *web.Parameters) {
	p.Path("pointId", &q.ID, "GPS point ID.")
}

type placeRequest struct {
	pointID
	IncludeZones bool
}

func (q *placeRequest) Read(p *web.Parameters) {
	q.pointID.Read(p)
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone (`locationTimezone`), resolved from the nearest GeoNames city. Defaults to `false`.")
}

type pointEdit struct {
	pointID
	Body editRequest
}

func (q *pointEdit) Read(p *web.Parameters) {
	q.pointID.Read(p)
	p.Body(&q.Body)
}

type sourceRequest struct{ Type string }

func (q *sourceRequest) Read(p *web.Parameters) {
	p.Path("sourceType", &q.Type, "Source type, for example IMMICH.")
}
