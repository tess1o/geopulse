package trip

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"time"
	"uuid"
)

type Trip struct {
	ID              int64      `json:"id"`
	UserID          uuid.UUID  `json:"userId"`
	OwnerFullName   *string    `json:"ownerFullName"`
	TimelineLabelID *int64     `json:"timelineLabelId"`
	Name            string     `json:"name"`
	StartTime       *time.Time `json:"startTime"`
	EndTime         *time.Time `json:"endTime"`
	Status          string     `json:"status"`
	Color           *string    `json:"color"`
	Notes           *string    `json:"notes"`
	IsOwner         bool       `json:"isOwner"`
	AccessRole      string     `json:"accessRole"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// Collaborator is a friend a trip is shared with.
type Collaborator struct {
	UserID     uuid.UUID `json:"userId"`
	FullName   *string   `json:"fullName"`
	Email      string    `json:"email"`
	Avatar     *string   `json:"avatar"`
	AccessRole string    `json:"accessRole"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Stop is an item of the plan. Whether it was visited is decided by the timeline, or by the user.
type Stop struct {
	ID              int64      `json:"id"`
	TripID          int64      `json:"tripId"`
	Title           string     `json:"title"`
	Notes           *string    `json:"notes"`
	Latitude        *float64   `json:"latitude"`
	Longitude       *float64   `json:"longitude"`
	PlannedDay      *Day       `json:"plannedDay"`
	Priority        string     `json:"priority"`
	TravelMode      *string    `json:"travelMode"` // to get there; nil: depends on the distance
	OrderIndex      int        `json:"orderIndex"`
	IsVisited       bool       `json:"isVisited"`
	VisitConfidence *float64   `json:"visitConfidence"`
	VisitSource     *string    `json:"visitSource"`
	VisitedAt       *time.Time `json:"visitedAt"`
	OverrideState   *string    `json:"manualOverrideState"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// Day is a date without a time and a time zone.
type Day string

func (d *Day) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	date, _, _ := strings.Cut(text, "T") // some clients send a time as well
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return errors.New("not a date")
	}
	*d = Day(date)
	return nil
}

// Suggestion tells which stay a stop was probably visited with.
type Suggestion struct {
	PlanItemID          int64      `json:"planItemId"`
	PlanItemTitle       string     `json:"planItemTitle"`
	MatchedStayID       *int64     `json:"matchedStayId"`
	MatchedLocationName *string    `json:"matchedLocationName"`
	MatchedStayStart    *time.Time `json:"matchedStayStart"`
	MatchedStayDuration *int64     `json:"matchedStayDurationSeconds"`
	DistanceMeters      *float64   `json:"distanceMeters"`
	Confidence          *float64   `json:"confidence"`
	Decision            string     `json:"decision"`
	Applied             bool       `json:"applied"`
	Reason              *string    `json:"reason"`
}

type Summary struct {
	TripID             int64      `json:"tripId"`
	TripName           string     `json:"tripName"`
	Status             string     `json:"status"`
	StartTime          *time.Time `json:"startTime"`
	EndTime            *time.Time `json:"endTime"`
	PlanItemsTotal     int        `json:"planItemsTotal"`
	PlanItemsVisited   int        `json:"planItemsVisited"`
	PlanCompletionRate float64    `json:"planCompletionRate" db:"-"` // percent
	TimelineStays      int64      `json:"timelineStays"`
	TimelineTrips      int64      `json:"timelineTrips"`
	TotalDistance      int64      `json:"totalDistanceMeters"`
	TotalDuration      int64      `json:"totalTripDurationSeconds"`
	ActualPlaces       int64      `json:"actualPlacesCount"`
}

// Plan is the line through the stops.
type Plan struct {
	RoutingAvailable bool  `json:"routingAvailable"`
	Legs             []Leg `json:"legs"`
}

type Leg struct {
	FromItemID      int64        `json:"fromItemId"`
	ToItemID        int64        `json:"toItemId"`
	RequestedMode   *string      `json:"requestedMode"`
	ResolvedMode    string       `json:"resolvedMode"`
	Routed          bool         `json:"routed"` // else it is a straight line
	Coordinates     [][2]float64 `json:"coordinates"`
	DistanceMeters  float64      `json:"distanceMeters"`
	DurationSeconds *float64     `json:"durationSeconds"`
}
