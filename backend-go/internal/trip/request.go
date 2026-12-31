package trip

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type createRequest struct {
	Name      string     `json:"name"`
	StartTime *time.Time `json:"startTime"`
	EndTime   *time.Time `json:"endTime"`
	Color     *string    `json:"color"`
	Notes     *string    `json:"notes"`
}

type updateRequest struct {
	createRequest
	Status status `json:"status"`
}

type status string

func (s *status) UnmarshalText(text []byte) error {
	return web.OneOf(s, text, "UNPLANNED", "UPCOMING", "ACTIVE", "COMPLETED", "CANCELLED")
}

var color = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func (q *createRequest) Validate(c *problem.Check) {
	c.NotBlank("name", q.Name, "Trip name cannot be empty")
	c.MaxLength("name", q.Name, 150, "Trip name cannot exceed 150 characters")
	c.Pattern("color", q.Color, color, "Color must be a valid hex color code (e.g., #FF6B6B)")
	c.Length("notes", q.Notes, 0, 4000, "Notes cannot exceed 4000 characters")
}

func (q *createRequest) values() Values {
	return Values{Name: strings.TrimSpace(q.Name), Start: q.StartTime, End: q.EndTime, Color: q.Color, Notes: q.Notes}
}

func (q *updateRequest) values() Values {
	v := q.createRequest.values()
	v.Status = string(q.Status)
	return v
}

type shareRequest struct {
	AccessRole role `json:"accessRole"`
}

type role string

func (r *role) UnmarshalText(text []byte) error { return web.OneOf(r, text, "VIEW", "EDIT") }

func (q *shareRequest) Validate(c *problem.Check) {
	c.Given("accessRole", q.AccessRole != "", "accessRole is required")
}

type stopRequest struct {
	Title      string   `json:"title"`
	Notes      *string  `json:"notes"`
	Latitude   *float64 `json:"latitude"`
	Longitude  *float64 `json:"longitude"`
	PlannedDay *Day     `json:"plannedDay"`
	Priority   priority `json:"priority"`
	TravelMode *mode    `json:"travelMode"`
	OrderIndex *int     `json:"orderIndex"`
}

type (
	priority string
	mode     string
)

func (p *priority) UnmarshalText(text []byte) error { return web.OneOf(p, text, "OPTIONAL", "MUST") }

func (m *mode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, "WALK", "BICYCLE", "DRIVE", "STRAIGHT")
}

func (q *stopRequest) Validate(c *problem.Check) {
	c.NotBlank("title", q.Title, "Title cannot be empty")
	c.MaxLength("title", q.Title, 255, "Title cannot exceed 255 characters")
	c.Length("notes", q.Notes, 0, 2000, "Notes cannot exceed 2000 characters")
	c.BetweenWith("latitude", q.Latitude, -90, 90, "Latitude must be >= -90", "Latitude must be <= 90")
	c.BetweenWith("longitude", q.Longitude, -180, 180, "Longitude must be >= -180", "Longitude must be <= 180")
	c.Range("orderIndex", q.OrderIndex, 0, 1<<31-1, "Order index must be non-negative", "")
}

func (q *stopRequest) values() StopValues {
	return StopValues{strings.TrimSpace(q.Title), q.Notes, q.Latitude, q.Longitude, q.PlannedDay, string(q.Priority), (*string)(q.TravelMode), q.OrderIndex}
}

type orderRequest struct {
	Items []*struct {
		ID         *int64 `json:"id"`
		PlannedDay *Day   `json:"plannedDay"`
	} `json:"items"`
}

func (q *orderRequest) Validate(c *problem.Check) {
	c.Given("items", q.Items != nil, "Items are required")
	for i, item := range q.Items {
		if item != nil {
			c.In("items["+itoa(i)+"]", func(c *problem.Check) { c.Given("id", item.ID != nil, "Item id is required") })
		}
	}
}

func (q *orderRequest) order() (order []StopOrder) {
	for _, item := range q.Items {
		if item == nil {
			order = append(order, StopOrder{}) // no stop has this ID
			continue
		}
		order = append(order, StopOrder{*item.ID, item.PlannedDay})
	}
	return order
}

type overrideRequest struct {
	Action    string     `json:"action"`
	VisitedAt *time.Time `json:"visitedAt"`
}

// readPeriod reads a part of a trip. What is not given is nil.
func readPeriod(r *http.Request) (from, to *time.Time, err error) {
	for name, t := range map[string]**time.Time{"from": &from, "to": &to} {
		if strings.TrimSpace(r.URL.Query().Get(name)) == "" {
			continue
		}
		var at time.Time
		if err := web.Instant(r, name, &at); err != nil {
			return nil, nil, errPeriod()
		}
		*t = &at
	}
	return from, to, nil
}
