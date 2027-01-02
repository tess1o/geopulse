package trip

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema CreateTripDto
type createRequest struct {
	Name      string     `json:"name" example:"Lviv weekend"`
	StartTime *time.Time `json:"startTime" example:"2025-06-06T00:00:00Z"`
	EndTime   *time.Time `json:"endTime" example:"2025-06-08T23:59:59Z"`
	Color     *string    `json:"color" example:"#3b82f6"`
	Notes     *string    `json:"notes" example:"Book the train in advance."`
}

//openapi:schema UpdateTripDto
type updateRequest struct {
	createRequest
	Status status `json:"status" example:"UPCOMING"`
}

//openapi:schema TripStatus1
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

//openapi:schema UpdateTripCollaboratorDto
type shareRequest struct {
	AccessRole role `json:"accessRole" example:"VIEW"`
}

//openapi:schema TripCollaboratorAccessRole
type role string

func (r *role) UnmarshalText(text []byte) error { return web.OneOf(r, text, "VIEW", "EDIT") }

func (q *shareRequest) Validate(c *problem.Check) {
	c.Given("accessRole", q.AccessRole != "", "accessRole is required")
}

//openapi:schema CreateTripPlanItemDto
type stopRequest struct {
	Title      string   `json:"title" example:"Lviv Opera House"`
	Notes      *string  `json:"notes" example:"Evening performance at 19:00"`
	Latitude   *float64 `json:"latitude" example:"49.8441"`
	Longitude  *float64 `json:"longitude" example:"24.0262"`
	PlannedDay *Day     `json:"plannedDay" example:"2025-06-07" openapi:"as=LocalDate"`
	Priority   priority `json:"priority" example:"MUST"`
	TravelMode *mode    `json:"travelMode" example:"WALK"`
	OrderIndex *int     `json:"orderIndex" example:"0"`
}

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

//openapi:schema ReorderTripPlanItemsDto
type orderRequest struct {
	Items []*orderItem `json:"items"`
}

func (q *orderRequest) Validate(c *problem.Check) {
	c.Given("items", q.Items != nil, "Items are required")
	for i, item := range q.Items {
		if item != nil {
			c.In("items["+strconv.Itoa(i)+"]", func(c *problem.Check) { c.Given("id", item.ID != nil, "Item id is required") })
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

//openapi:schema TripVisitOverrideRequestDto
type overrideRequest struct {
	Action    string     `json:"action" example:"CONFIRM_VISITED"`
	VisitedAt *time.Time `json:"visitedAt" example:"2025-06-07T18:30:00Z"`
}

//openapi:schema Entry
type orderItem struct {
	ID         *int64 `json:"id" example:"31" openapi:"required"`
	PlannedDay *Day   `json:"plannedDay" example:"2025-06-07" openapi:"as=LocalDate"`
}

//openapi:schema UpdateTripPlanItemDto
type updateStopRequest stopRequest

func (q *updateStopRequest) Validate(c *problem.Check) { (*stopRequest)(q).Validate(c) }

func (q *updateStopRequest) values() StopValues { return (*stopRequest)(q).values() }

type listRequest struct{ Status string }
type tripID struct{ ID int64 }
type labelRequest struct{ ID int64 }
type planID struct{ ID int64 }

type deleteTripRequest struct {
	tripID
	Mode string
}

type editTripRequest struct {
	tripID
	Body updateRequest
}

type collaboratorRequest struct {
	tripID
	Friend string
}

type shareTripRequest struct {
	collaboratorRequest
	Body shareRequest
}

type itemID struct {
	planID
	Item int64
}

type planBody[T any] struct {
	planID
	Body T
}

func (q *planBody[T]) Read(p *web.Parameters) {
	q.planID.Read(p)
	p.Body(&q.Body)
}

type itemBody[T any] struct {
	itemID
	Body T
}

func (q *itemBody[T]) Read(p *web.Parameters) {
	q.itemID.Read(p)
	p.Body(&q.Body)
}

type workspaceRequest struct {
	planID
	From, To string
}

type timelineRequest struct {
	workspaceRequest
	IncludeZones bool
}

func (q workspaceRequest) period() (from, to *time.Time, err error) {
	for t, text := range map[**time.Time]string{&from: q.From, &to: q.To} {
		if strings.TrimSpace(text) == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return nil, nil, errPeriod()
		}
		*t = &at
	}
	return from, to, nil
}

func (q *editTripRequest) Read(p *web.Parameters) {
	q.tripID.Read(p)
	p.Body(&q.Body)
}

func (q *shareTripRequest) Read(p *web.Parameters) {
	p.Body(&q.Body)
	q.collaboratorRequest.Read(p)
}

func (q *listRequest) Read(p *web.Parameters) {
	p.Query("status", &q.Status, "Only trips with this status: `UNPLANNED`, `UPCOMING`, `ACTIVE`, `COMPLETED`, or `CANCELLED`.", "UPCOMING")
}

func (q *tripID) Read(p *web.Parameters) {
	p.Path("id", &q.ID, "Trip ID.")
}

func (q *labelRequest) Read(p *web.Parameters) {
	p.Path("timelineLabelId", &q.ID, "Timeline label ID.")
}

func (q *deleteTripRequest) Read(p *web.Parameters) {
	q.tripID.Read(p)
	q.Mode = "unlink_only"
	p.Query("mode", &q.Mode, "`unlink_only` (default) keeps the linked timeline label; `delete_both` deletes it too.")
}

func (q *collaboratorRequest) Read(p *web.Parameters) {
	q.tripID.Read(p)
	p.Path("friendId", &q.Friend, "User ID of the friend.")
}

func (q *planID) Read(p *web.Parameters) {
	p.Path("tripId", &q.ID, "Trip ID.")
}

func (q *itemID) Read(p *web.Parameters) {
	q.planID.Read(p)
	p.Path("itemId", &q.Item, "Plan item ID.")
}

func (q *workspaceRequest) Read(p *web.Parameters) {
	q.planID.Read(p)
	p.Query("from", &q.From, "Start of the range, as an ISO-8601 instant. Defaults to the trip start; must be within the trip.")
	p.Query("to", &q.To, "End of the range, as an ISO-8601 instant. Defaults to the trip end; must be within the trip.")
}

func (q *timelineRequest) Read(p *web.Parameters) {
	q.workspaceRequest.Read(p)
	p.Query("includeLocationTimezones", &q.IncludeZones, "Add the local timezone of each stay, trip endpoint, and data gap, resolved from the nearest GeoNames city. Defaults to `false`.")
}

const (
	statusUnplanned status = "UNPLANNED"
	statusUpcoming  status = "UPCOMING"
	statusActive    status = "ACTIVE"
	statusCompleted status = "COMPLETED"
	statusCancelled status = "CANCELLED"
)

const (
	roleView role = "VIEW"
	roleEdit role = "EDIT"
)

//openapi:schema TripPlanItemPriority
type priority string

const (
	priorityOptional priority = "OPTIONAL"
	priorityMust     priority = "MUST"
)

//openapi:schema TripPlanItemTravelMode
type mode string

const (
	modeWalk     mode = "WALK"
	modeBicycle  mode = "BICYCLE"
	modeDrive    mode = "DRIVE"
	modeStraight mode = "STRAIGHT"
)
