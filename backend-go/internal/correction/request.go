package correction

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// request is either one operation on an event (op) or activities that fill a time.
//
//openapi:schema TimelineCorrectionRequest
type request struct {
	Op           correctionOp       `json:"op"`
	AnchorStart  Micros             `json:"anchorStart"`
	AnchorEnd    Micros             `json:"anchorEnd"`
	AffectedFrom Micros             `json:"affectedFrom"`
	AffectedTo   Micros             `json:"affectedTo"`
	Payload      generation.Payload `json:"payload"`
	FavoriteID   *int64             `json:"favoriteId"` // the place may also be here instead of in the payload
	GeocodingID  *int64             `json:"geocodingId"`
	Latitude     *float64           `json:"latitude"`
	Longitude    *float64           `json:"longitude"`
	PlaceName    *string            `json:"placeName"`

	TripID       *int64     `json:"tripId"` // the planned trip the activities belong to
	Activities   []activity `json:"activities"`
	ContextStart Micros     `json:"contextStart"` // the period to show in the preview
	ContextEnd   Micros     `json:"contextEnd"`

	PreviewToken    *string `json:"previewToken"`
	ReplacesGroupID *string `json:"replacesGroupId" openapi:"as=UUID"`
}

// Validate describes constraints on activities checked by the editor after decoding.
func (q *request) Validate(c *problem.Check) {
	problem.Each(c, "activities", q.Activities, func(a *activity, c *problem.Check) {
		c.NotBlank("segmentType", a.SegmentType, "Choose stayed at a place or travelled")
	})
}

//openapi:schema Activity
type activity struct {
	SegmentType    string                `json:"segmentType" example:"TRIP" openapi:"required"` // STAY or TRIP
	StartTime      Micros                `json:"startTime" example:"2025-06-01T09:00:00Z" openapi:"required"`
	EndTime        Micros                `json:"endTime" example:"2025-06-01T11:30:00Z" openapi:"required"`
	LocationName   *string               `json:"locationName" example:"Train to Lviv" openapi:"maxLength=500"`
	Latitude       *float64              `json:"latitude" example:"49.8397" openapi:"min=-90,max=90"`
	Longitude      *float64              `json:"longitude" example:"24.0297" openapi:"min=-180,max=180"`
	MovementType   *string               `json:"movementType" example:"TRAIN"`
	Waypoints      []generation.Waypoint `json:"waypoints"` // between the start and the end
	FavoriteID     *int64                `json:"favoriteId"`
	GeocodingID    *int64                `json:"geocodingId"`
	StartPlace     *position             `json:"startPlace"`
	EndPlace       *position             `json:"endPlace"`
	VisitName      *string               `json:"visitName" openapi:"maxLength=500"`
	Reconstruction bool                  `json:"reconstruction"`
}

func (p *activity) place() Place {
	return Place{LocationName: p.LocationName, Latitude: p.Latitude, Longitude: p.Longitude, FavoriteID: p.FavoriteID, GeocodingID: p.GeocodingID}
}

//openapi:schema Place1
type position struct {
	FavoriteID   *int64   `json:"favoriteId,omitzero"`
	GeocodingID  *int64   `json:"geocodingId,omitzero"`
	Latitude     *float64 `json:"latitude,omitzero"`
	Longitude    *float64 `json:"longitude,omitzero"`
	LocationName *string  `json:"locationName,omitzero"`
}

func (p position) place() Place {
	return Place{LocationName: p.LocationName, Latitude: p.Latitude, Longitude: p.Longitude, FavoriteID: p.FavoriteID, GeocodingID: p.GeocodingID}
}

type Place = generation.PlaceRef

var movementTypes = []generation.TripType{generation.Walk, generation.Bicycle, generation.Running, generation.Car, generation.Motorcycle,
	generation.PublicTransport, generation.Train, generation.Flight, "BOAT", generation.Unknown}

const maxName = 500

// edits turns the request into edits with resolved places. They have no ID yet.
func (e *editor) edits(ctx context.Context, q *request) ([]*generation.Edit, error) {
	if q.ReplacesGroupID != nil && strings.TrimSpace(*q.ReplacesGroupID) != "" {
		group, err := uuid.Parse(*q.ReplacesGroupID)
		if err != nil {
			return nil, invalid("Invalid correction group id")
		}
		e.replaces = &group
	}
	if q.Activities != nil {
		return e.fill(ctx, q)
	}
	edit := &generation.Edit{Kind: ops[q.Op], AnchorStart: q.AnchorStart, AnchorEnd: q.AnchorEnd,
		AffectedFrom: q.AffectedFrom, AffectedTo: q.AffectedTo, Payload: q.Payload}
	if edit.Kind == "" || q.AnchorStart == 0 || q.AnchorEnd == 0 || q.AnchorEnd < q.AnchorStart {
		return nil, invalid("An operation and a valid anchor interval are required")
	}
	point := q.AnchorStart == q.AnchorEnd // a trip without duration, between two stays
	switch {
	case point && edit.Kind == generation.RemoveEvent && q.Payload.Resolution != "DISMISS":
		return nil, invalid("A zero-duration transition must be dismissed without filling time")
	case point && edit.Kind != generation.SetMovementType && edit.Kind != generation.SetTimes && edit.Kind != generation.RemoveEvent:
		return nil, invalid("This edit requires a positive anchor interval")
	}
	if edit.AffectedFrom == 0 {
		edit.AffectedFrom = edit.AnchorStart
	}
	if edit.AffectedTo == 0 {
		edit.AffectedTo = edit.AnchorEnd
		if point {
			edit.AffectedTo += 1_000_000
		}
	}
	if edit.AffectedTo <= edit.AffectedFrom {
		return nil, invalid("Affected end must be after affected start")
	}
	if edit.Kind == generation.SetPlace || edit.Kind == generation.ForceStay {
		p := &edit.Payload.PlaceRef
		p.FavoriteID, p.GeocodingID = first(p.FavoriteID, q.FavoriteID), first(p.GeocodingID, q.GeocodingID)
		p.Latitude, p.Longitude = first(p.Latitude, q.Latitude), first(p.Longitude, q.Longitude)
		p.LocationName = first(p.LocationName, q.PlaceName)
	}
	if err := e.resolve(ctx, edit); err != nil {
		return nil, err
	}
	return []*generation.Edit{edit}, e.widen(ctx, edit)
}

func first[T any](a, b *T) *T {
	if a != nil {
		return a
	}
	return b
}

// widen makes the affected period cover the neighbors that the edit may change too.
func (e *editor) widen(ctx context.Context, edit *generation.Edit) error {
	n := 0
	switch edit.Kind {
	case generation.SetTimes, generation.RemoveEvent:
		n = 1
	case generation.Merge:
		n = 2
	default:
		return nil
	}
	neighbors, err := e.Neighbors(ctx, edit.AnchorStart, edit.AnchorEnd, n)
	for _, event := range neighbors {
		edit.AffectedFrom, edit.AffectedTo = min(edit.AffectedFrom, event.Start), max(edit.AffectedTo, event.End)
	}
	return err
}

// resolve checks the new values and completes the places in them.
func (e *editor) resolve(ctx context.Context, edit *generation.Edit) error {
	p := &edit.Payload
	p.Type = string(opOf(edit.Kind))
	if p.TripID != nil {
		if err := e.checkTrip(ctx, *p.TripID, edit.AnchorStart, edit.AnchorEnd); err != nil {
			return err
		}
	}
	switch edit.Kind {
	case generation.ForceStay, generation.SetPlace:
		named := p.LocationNameCustom && (edit.Kind == generation.ForceStay || blank(p.LocationName) != nil)
		if err := e.resolvePlace(ctx, &p.PlaceRef, named); err != nil {
			return err
		}
		if p.Latitude == nil || p.Longitude == nil {
			return invalid("Choose a place with valid coordinates")
		}
		edit.PlaceFavoriteID, edit.PlaceGeocodingID, edit.PlaceName = p.FavoriteID, p.GeocodingID, p.LocationName
		edit.PlaceLatitude, edit.PlaceLongitude = p.Latitude, p.Longitude
	case generation.ForceTrip:
		start, end := p.StartPlace(), p.EndPlace()
		for _, place := range []*Place{&start, &end} {
			if err := e.resolvePlace(ctx, place, false); err != nil {
				return err
			}
		}
		if start.Latitude == nil || end.Latitude == nil {
			return invalid("Choose both trip endpoints")
		}
		p.SetStartPlace(start)
		p.SetEndPlace(end)
		if p.MovementType != "" && !slices.Contains(movementTypes, p.MovementType) {
			return invalid("Invalid correction payload")
		}
		if p.ActivityCorrection = p.ActivityCorrection || p.Waypoints != nil; p.ActivityCorrection {
			return generation.Route(p.Waypoints).Validate()
		}
	case generation.SetVisitName:
		if p.VisitName == nil || utf8.RuneCountInString(*p.VisitName) > maxName {
			return invalid("Visit name is required")
		}
		p.VisitName = new(strings.TrimSpace(*p.VisitName))
	case generation.SetMovementType:
		if !slices.Contains(movementTypes, p.MovementType) {
			return invalid("Choose a movement type")
		}
	case generation.SetTimes:
		if p.Start == 0 || p.End == 0 {
			return invalid("Choose a start and an end")
		}
	case generation.SetRoute:
		return generation.Route(p.Waypoints).Validate()
	case generation.Merge:
		if p.Direction != "PREVIOUS" && p.Direction != "NEXT" {
			return invalid("Choose a merge direction")
		}
	case generation.RemoveEvent:
		if !slices.Contains([]string{"GAP", "EXTEND_PREVIOUS", "EXTEND_NEXT", "MERGE", "DISMISS"}, p.Resolution) {
			return invalid("Choose how the removed time is filled")
		}
	}
	return nil
}

func blank(text *string) *string {
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil
	}
	return text
}

// resolvePlace takes the coordinate and the name from the favorite or address a place refers to. A place the user named
// keeps its name.
func (e *editor) resolvePlace(ctx context.Context, p *Place, named bool) error {
	var place *found
	var err error
	switch {
	case p.FavoriteID != nil && p.GeocodingID != nil:
		return invalid("A place edit cannot reference both a favorite and a geocoded place")
	case p.FavoriteID != nil:
		place, err = e.store.favorite(ctx, e.UserID, *p.FavoriteID)
		if err == nil && place == nil {
			return invalid("Favorite place not found or access denied")
		}
		if named && (p.Latitude != nil || p.Longitude != nil) && place != nil {
			place.Lat, place.Lon = p.Latitude, p.Longitude
		}
	case p.GeocodingID != nil:
		place, err = store{e.Addresses}.address(ctx, e.UserID, *p.GeocodingID)
		if err == nil && place == nil {
			return invalid("Geocoded place not found or access denied")
		}
	}
	if err != nil {
		return err
	}
	if place != nil {
		if !named {
			p.LocationName = &place.Name
		}
		if place.Lat != nil {
			p.Latitude, p.Longitude = place.Lat, place.Lon
		}
	}
	switch {
	case (p.Latitude == nil) != (p.Longitude == nil):
		return invalid("A place requires both coordinates")
	case p.Latitude != nil && !generation.ValidCoordinate(*p.Latitude, *p.Longitude):
		return invalid("Place coordinates must be valid")
	}
	return nil
}

// checkTrip makes sure that a planned trip belongs to the user and covers a period.
func (e *editor) checkTrip(ctx context.Context, id int64, from, to Micros) error {
	t, err := e.store.plannedTrip(ctx, e.UserID, id)
	if err != nil {
		return err
	}
	if t == nil {
		return problem.NotFound("TRIP_NOT_FOUND", "Trip not found")
	}
	if t.StartTime == nil || t.EndTime == nil || from.Time().Before(*t.StartTime) || to.Time().After(*t.EndTime) {
		return invalid("Activities must be within the planned trip dates")
	}
	return nil
}

// fill makes one edit of each activity.
func (e *editor) fill(ctx context.Context, q *request) ([]*generation.Edit, error) {
	if len(q.Activities) == 0 || len(q.Activities) > 100 {
		return nil, invalid("Provide between 1 and 100 activities")
	}
	now := Micros(time.Now().UnixMicro())
	for _, a := range q.Activities {
		// Only a planned trip may lie in the future.
		if a.StartTime == 0 || a.EndTime <= a.StartTime || q.TripID == nil && a.EndTime > now {
			return nil, invalid("Each activity needs a positive interval ending in the past")
		}
		if a.LocationName != nil && utf8.RuneCountInString(*a.LocationName) > maxName || a.VisitName != nil && utf8.RuneCountInString(*a.VisitName) > maxName {
			return nil, problem.BadRequest("VALIDATION_FAILED", "Names can have at most 500 characters")
		}
	}
	slices.SortStableFunc(q.Activities, func(a, b activity) int { return int(max(-1, min(1, a.StartTime-b.StartTime))) })
	if q.TripID != nil {
		if err := e.checkTrip(ctx, *q.TripID, q.Activities[0].StartTime, q.Activities[len(q.Activities)-1].EndTime); err != nil {
			return nil, err
		}
	}
	var edits []*generation.Edit
	for i := range q.Activities {
		a := &q.Activities[i]
		if i > 0 && a.StartTime < q.Activities[i-1].EndTime {
			return nil, invalid("Activities cannot overlap")
		}
		edit := &generation.Edit{AnchorStart: a.StartTime, AnchorEnd: a.EndTime, AffectedFrom: a.StartTime, AffectedTo: a.EndTime}
		var err error
		switch a.SegmentType {
		case "STAY":
			err = e.fillStay(ctx, a, edit)
		case "TRIP":
			err = e.fillTrip(ctx, a, edit)
		default:
			err = invalid("Choose stayed at a place or travelled")
		}
		if err != nil {
			return nil, err
		}
		edit.Payload.ActivityCorrection, edit.Payload.Reconstruction, edit.Payload.TripID = true, a.Reconstruction, q.TripID
		if err := e.resolve(ctx, edit); err != nil {
			return nil, err
		}
		edits = append(edits, edit)
	}
	return edits, nil
}

func (e *editor) fillStay(ctx context.Context, a *activity, edit *generation.Edit) error {
	edit.Kind = generation.ForceStay
	p := &edit.Payload
	p.PlaceRef = a.place()
	if a.FavoriteID == nil && a.GeocodingID == nil && a.Latitude != nil && a.Longitude != nil {
		if !generation.ValidCoordinate(*a.Latitude, *a.Longitude) {
			return invalid("Place coordinates must be valid")
		}
		// Only a coordinate: take the place that is known there, as for a recorded stay.
		place, err := e.PlaceAt(ctx, *a.Latitude, *a.Longitude, a.StartTime)
		if err != nil {
			return err
		}
		if place.FavoriteID != 0 {
			p.FavoriteID = &place.FavoriteID
		}
		if place.GeocodingID != 0 {
			p.GeocodingID = &place.GeocodingID
		}
		if blank(a.LocationName) == nil {
			p.LocationName = &place.Name
		}
	}
	if blank(a.LocationName) != nil && a.FavoriteID == nil && a.GeocodingID == nil {
		p.LocationNameCustom = true
	} else if blank(p.LocationName) == nil {
		p.ResolveLocationName = true
	}
	if name := blank(a.VisitName); name != nil {
		p.VisitName = new(strings.TrimSpace(*name))
	}
	// A stop during a trip splits the trip.
	events, err := e.Events(ctx, a.StartTime, a.EndTime)
	for _, event := range events {
		if event.Kind == generation.Trip && event.Start <= a.StartTime && event.End > a.EndTime {
			edit.AffectedFrom, edit.AffectedTo = event.Start, event.End
			p.Explanation, p.CarveExplanation = "MANUAL_SPLIT", "MANUAL_SPLIT"
			break
		}
	}
	return err
}

func (e *editor) fillTrip(ctx context.Context, a *activity, edit *generation.Edit) error {
	edit.Kind = generation.ForceTrip
	if a.StartPlace == nil || a.EndPlace == nil {
		return invalid("Choose both trip endpoints")
	}
	start, end := a.StartPlace.place(), a.EndPlace.place()
	for _, place := range []*Place{&start, &end} {
		if err := e.resolvePlace(ctx, place, false); err != nil {
			return err
		}
	}
	if start.Latitude == nil || end.Latitude == nil {
		return invalid("Choose both trip endpoints")
	}
	p := &edit.Payload
	p.SetStartPlace(start)
	p.SetEndPlace(end)
	p.MovementType = generation.Unknown
	if a.MovementType != nil {
		p.MovementType = generation.TripType(*a.MovementType)
	}
	p.Waypoints = slices.Concat([]generation.Waypoint{{Latitude: start.Latitude, Longitude: start.Longitude}}, a.Waypoints,
		[]generation.Waypoint{{Latitude: end.Latitude, Longitude: end.Longitude}})
	route := generation.Route(p.Waypoints)
	if err := route.Validate(); err != nil {
		return err
	}
	p.DistanceMeters = new(int64(route.Distance() + 0.5))
	return nil
}
