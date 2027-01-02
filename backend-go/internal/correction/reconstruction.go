package correction

import (
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// The page of a planned trip lets users enter what they did when nothing was recorded. That makes the same corrections as filling a time of the timeline; only the
// requests and answers look different.

//openapi:schema TripReconstructionRequestDto
type reconstructionRequest struct {
	TripID   *int64     `json:"tripId" example:"7"`
	Segments []*segment `json:"segments"`
	// Correction group to replace, from a preview warning
	ReplacesGroupID *uuid.UUID `json:"replacesGroupId"`
	PreviewToken    *string    `json:"previewToken"`
}

//openapi:schema TripReconstructionSegmentDto
type segment struct {
	SegmentType  string                `json:"segmentType" example:"TRIP" openapi:"required"`
	StartTime    Micros                `json:"startTime" example:"2025-06-01T09:00:00Z" openapi:"required"`
	EndTime      Micros                `json:"endTime" example:"2025-06-01T11:30:00Z" openapi:"required"`
	LocationName *string               `json:"locationName" example:"Train to Lviv"`
	Latitude     *float64              `json:"latitude" example:"49.8397"`
	Longitude    *float64              `json:"longitude" example:"24.0297"`
	MovementType *string               `json:"movementType" example:"TRAIN"`
	Waypoints    []generation.Waypoint `json:"waypoints"` // with both ends
}

func (q *reconstructionRequest) Validate(c *problem.Check) {
	c.NotEmpty("segments", len(q.Segments), "At least one segment is required")
	for i, s := range q.Segments {
		if s == nil {
			continue
		}
		c.In("segments["+strconv.Itoa(i)+"]", func(c *problem.Check) {
			c.NotBlank("segmentType", s.SegmentType, "segmentType is required")
			c.Given("startTime", s.StartTime != 0, "startTime is required")
			c.Given("endTime", s.EndTime != 0, "endTime is required")
			c.Length("locationName", s.LocationName, 0, maxName, "locationName cannot exceed 500 characters")
			c.BetweenWith("latitude", s.Latitude, -90, 90, "Latitude must be >= -90", "Latitude must be <= 90")
			c.BetweenWith("longitude", s.Longitude, -180, 180, "Longitude must be >= -180", "Longitude must be <= 180")
			problem.Each(c, "waypoints", s.Waypoints, func(p *generation.Waypoint, c *problem.Check) {
				c.Given("latitude", p.Latitude != nil, "Waypoint latitude is required")
				c.Given("longitude", p.Longitude != nil, "Waypoint longitude is required")
				c.BetweenWith("latitude", p.Latitude, -90, 90, "Waypoint latitude must be >= -90", "Waypoint latitude must be <= 90")
				c.BetweenWith("longitude", p.Longitude, -180, 180, "Waypoint longitude must be >= -180", "Waypoint longitude must be <= 180")
			})
		})
	}
}

func errReconstruction() error {
	return problem.BadRequest("INVALID_TRIP_RECONSTRUCTION", "Invalid reconstruction request")
}

// request turns the segments into activities.
func (q *reconstructionRequest) request() (*request, error) {
	out := &request{TripID: q.TripID, PreviewToken: q.PreviewToken}
	if q.TripID != nil && *q.TripID <= 0 {
		out.TripID = nil
	}
	if q.ReplacesGroupID != nil {
		out.ReplacesGroupID = new(q.ReplacesGroupID.String())
	}
	for _, s := range q.Segments {
		if s == nil || s.EndTime <= s.StartTime {
			return nil, errReconstruction()
		}
		a := activity{SegmentType: strings.ToUpper(strings.TrimSpace(s.SegmentType)), StartTime: s.StartTime, EndTime: s.EndTime, Reconstruction: true}
		switch {
		case a.SegmentType == "STAY" && s.Latitude != nil && s.Longitude != nil:
			a.Latitude, a.Longitude = s.Latitude, s.Longitude
			if name := blank(s.LocationName); name != nil {
				a.LocationName = new(strings.TrimSpace(*name))
			}
		case a.SegmentType == "TRIP" && len(s.Waypoints) >= 2:
			kind := string(generation.Car)
			if given := blank(s.MovementType); given != nil {
				kind = strings.ToUpper(strings.TrimSpace(*given))
			}
			if !slices.Contains(movementTypes, generation.TripType(kind)) {
				return nil, errReconstruction()
			}
			first, last := s.Waypoints[0], s.Waypoints[len(s.Waypoints)-1]
			a.MovementType, a.Waypoints = &kind, s.Waypoints[1:len(s.Waypoints)-1]
			a.StartPlace, a.EndPlace = &position{Latitude: first.Latitude, Longitude: first.Longitude}, &position{Latitude: last.Latitude, Longitude: last.Longitude}
		default:
			return nil, errReconstruction()
		}
		out.Activities = append(out.Activities, a)
	}
	slices.SortStableFunc(out.Activities, func(a, b activity) int { return int(max(-1, min(1, a.StartTime-b.StartTime))) })
	for i := 1; i < len(out.Activities); i++ {
		if out.Activities[i].StartTime < out.Activities[i-1].EndTime {
			return nil, errReconstruction()
		}
	}
	out.ContextStart, out.ContextEnd = out.Activities[0].StartTime, out.Activities[len(out.Activities)-1].EndTime
	return out, nil
}

// earlierReconstruction returns the group a new reconstruction replaces without asking: the only one that was entered on this page for this time. When there are
// several, or other corrections, the user has to decide.
func (e *editor) earlierReconstruction(q *request) *string {
	var group *string
	for _, edit := range e.history {
		sameTrip := q.TripID == nil || edit.Payload.TripID != nil && *edit.Payload.TripID == *q.TripID
		if edit.Status != active || !edit.Payload.Reconstruction || !sameTrip || edit.AffectedFrom >= q.ContextEnd || edit.AffectedTo <= q.ContextStart {
			continue
		}
		if id := edit.GroupID.String(); group == nil {
			group = &id
		} else if *group != id {
			return nil
		}
	}
	return group
}
