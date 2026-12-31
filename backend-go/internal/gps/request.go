package gps

import (
	"errors"
	"net/http"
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

// period reads from and to. They default to all time until now.
func period(r *http.Request) (from, to time.Time, err error) {
	from, to = time.Unix(0, 0).UTC(), time.Now().UTC()
	if err := errors.Join(web.Instant(r, "from", &from), web.Instant(r, "to", &to)); err != nil {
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

// readFilter ignores times and sources it does not know, as the Java backend does.
func readFilter(r *http.Request) (f Filter, err error) {
	for name, value := range map[string]**float64{"accuracyMin": &f.AccuracyMin, "accuracyMax": &f.AccuracyMax, "speedMin": &f.SpeedMin, "speedMax": &f.SpeedMax} {
		if *value, err = web.Number(r, name); err != nil {
			return f, err
		}
	}
	const lastSecond = 24*time.Hour - time.Second
	f.From, f.To = instantOrDay(r, "from", 0), instantOrDay(r, "to", lastSecond)
	for name := range strings.SplitSeq(r.URL.Query().Get("sourceTypes"), ",") {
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

func instantOrDay(r *http.Request, name string, later time.Duration) *time.Time {
	text := strings.TrimSpace(r.URL.Query().Get(name))
	if t, err := time.Parse(time.RFC3339, text); err == nil {
		return &t
	}
	if day, err := time.Parse(time.DateOnly, text); err == nil {
		return new(day.Add(later))
	}
	return nil
}

func readIDs(r *http.Request) (ids []int64, err error) {
	for text := range strings.SplitSeq(r.URL.Query().Get("ids"), ",") {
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

func readPage(r *http.Request) (*pageQuery, error) {
	q := &pageQuery{page: 1, size: 50, Order: Order{By: "timestamp"}}
	if err := errors.Join(web.Int(r, "page", &q.page), web.Int(r, "size", &q.size)); err != nil {
		return nil, problem.NotFound("NOT_FOUND", "A parameter has an invalid value")
	}
	const most = 1000
	switch {
	case q.page < 1:
		return nil, problem.BadRequest("INVALID_PAGE", "Page number must be greater than 0").With(map[string]any{"min": 1})
	case q.size < 1 || q.size > most:
		return nil, badLimit(most)
	}
	switch by := column(strings.ToLower(r.URL.Query().Get("sortBy"))); by {
	case "timestamp", "altitude", "battery", "velocity", "accuracy":
		q.By = by
	}
	switch direction := r.URL.Query().Get("sortDirection"); strings.ToLower(direction) {
	case "asc":
		q.Ascending = true
	case "desc", "":
	default:
		return nil, invalidQuery("Sort order must be 'asc' or 'desc'").With(map[string]any{"sortOrder": direction})
	}
	var err error
	q.Filter, err = readFilter(r)
	return q, err
}

type editRequest struct {
	Coordinates *struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	} `json:"coordinates"`
	Velocity *float64 `json:"velocity"`
	Accuracy *float64 `json:"accuracy"`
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

type editsRequest struct {
	Edits []struct {
		ID *int64 `json:"id"`
		editRequest
	} `json:"edits"`
}

func (q *editsRequest) Validate(c *problem.Check) {
	const most = 1000
	c.NotEmpty("edits", len(q.Edits), "Edits list cannot be empty")
	c.MostItems("edits", len(q.Edits), most, "At most "+strconv.Itoa(most)+" GPS points can be edited at once")
	for i := range q.Edits {
		e := &q.Edits[i]
		c.In("edits["+strconv.Itoa(i)+"]", func(c *problem.Check) {
			c.Given("id", e.ID != nil, "GPS point ID is required")
			e.Validate(c)
		})
	}
}

type deleteRequest struct {
	IDs []*int64 `json:"gpsPointIds"`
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
