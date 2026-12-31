package generation

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// Config returns the settings the timeline is built with.
func (t *Session) Config() *timelineconfig.Config { return t.o.Config }

// Edits returns all edits of the user, in the order they are applied.
func (t *Session) Edits(ctx context.Context) ([]*Edit, error) {
	return loadEdits(ctx, t.Tx, `true`, pg.Args{"user": t.UserID})
}

// ActiveEdits returns the active edits that may change something in a period.
func (t *Session) ActiveEdits(ctx context.Context, from, to Micros) ([]*Edit, error) {
	return loadEdits(ctx, t.Tx, `e.status = 'ACTIVE' AND e.affected_from < @to AND e.affected_to > @from`,
		pg.Args{"user": t.UserID, "from": from.Time(), "to": to.Time()})
}

// applyActive applies the active edits to a rebuilt period.
func (t *Session) applyActive(ctx context.Context, events []*Event, from, to Micros) (*Folded, error) {
	edits, err := t.ActiveEdits(ctx, from, to)
	if err != nil {
		return nil, err
	}
	// An event that was inserted before the period is still stored, and must not be there twice.
	edits = slices.DeleteFunc(edits, func(e *Edit) bool { return e.Kind.Inserts() && e.AnchorStart < from })
	return t.Fold(ctx, coverInsertions(events, edits, to), edits)
}

// coverInsertions adds data gaps between the events and what the user inserted before or after all of them.
func coverInsertions(events []*Event, edits []*Edit, to Micros) []*Event {
	first, last := Micros(math.MaxInt64), Micros(math.MinInt64)
	for _, e := range edits {
		if e.Kind.Inserts() {
			first, last = min(first, e.AnchorStart), max(last, e.AnchorEnd)
		}
	}
	if first > last {
		return events
	}
	start, end := to, Micros(math.MaxInt64)
	if len(events) > 0 {
		start, end = events[0].Start, events[0].End
		for _, e := range events {
			start, end = min(start, e.Start), max(end, e.End)
		}
	}
	if (start - first).Seconds() > 0 {
		events = append(events, &Event{Kind: Gap, Start: first, End: start})
	}
	if end < last && (last-end).Seconds() > 0 {
		events = append(events, &Event{Kind: Gap, Start: end, End: last})
	}
	return events
}

// Fold applies edits to events, which it changes.
func (t *Session) Fold(ctx context.Context, events []*Event, edits []*Edit) (*Folded, error) {
	for _, e := range edits {
		if err := t.updatePlace(ctx, e); err != nil {
			return nil, err
		}
	}
	return applyEdits(events, edits, func(trip *Event, from, to Micros) error { return t.recalculate(ctx, trip, from, to) })
}

// updatePlace sets the current name of the place an edit refers to. When the place was deleted, a stay that was
// inserted there gets the place that is at its coordinate now.
func (t *Session) updatePlace(ctx context.Context, e *Edit) error {
	if e.ID == 0 || e.Kind != ForceStay && e.Kind != SetPlace {
		return nil // a new edit was made with the current place
	}
	p := &e.Payload
	hadReference := p.FavoriteID != nil || p.GeocodingID != nil
	p.FavoriteID, p.GeocodingID = e.PlaceFavoriteID, e.PlaceGeocodingID
	switch {
	case p.LocationNameCustom && (e.Kind == ForceStay || value(p.LocationName, "") != ""):
	case e.PlaceFavoriteID != nil:
		p.LocationName = e.FavoriteName
	case e.PlaceGeocodingID != nil:
		p.LocationName = e.GeocodingName
	default:
		if p.LocationName == nil {
			p.LocationName = e.PlaceName
		}
		lat, lon := p.Latitude, p.Longitude
		if lat == nil {
			lat = e.PlaceLatitude
		}
		if lon == nil {
			lon = e.PlaceLongitude
		}
		if e.Kind == ForceStay && hadReference && lat != nil && lon != nil {
			place, err := t.PlaceAt(ctx, *lat, *lon, e.AnchorStart)
			if err != nil {
				return err
			}
			p.FavoriteID, p.GeocodingID, p.LocationName = reference(place.FavoriteID), reference(place.GeocodingID), &place.Name
		}
	}
	return nil
}

func reference(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// namesPlace tells whether the user entered what the stay is called.
func (e *Edit) namesPlace() bool {
	switch e.Kind {
	case SetPlace:
		return e.PlaceName != nil
	case ForceStay:
		return e.PlaceName != nil || e.Payload.LocationName != nil
	case SplitStay:
		return e.Payload.RightLocationName != nil
	}
	return false
}

// PlaceAt returns the place a stay at a coordinate gets.
func (t *Session) PlaceAt(ctx context.Context, lat, lon float64, at Micros) (Place, error) {
	stay := &Event{Kind: Stay, Start: at, End: at, Lat: lat, Lon: lon}
	err := t.namePlaces(ctx, []*Event{stay})
	return stay.Place, err
}

// recalculate measures a trip along the points recorded between its new start and end. Its first and last point are
// where the user was at that moment, between two recorded points.
func (t *Session) recalculate(ctx context.Context, trip *Event, from, to Micros) error {
	recorded, err := t.pointsBetween(ctx, from, to)
	if err != nil {
		return err
	}
	outside := func(p Point) bool { return p.Time < trip.Start || p.Time > trip.End }
	water := t.o.waterStats(slices.DeleteFunc(slices.Clone(recorded), outside))
	recorded = slices.DeleteFunc(recorded, func(p Point) bool { return !t.o.accurate(&p) })
	switch len(recorded) {
	case 0: // the trip was only assumed
		recorded = []Point{{Time: from, Lat: trip.Lat, Lon: trip.Lon}, {Time: to, Lat: trip.EndLat, Lon: trip.EndLon}}
	case 1: // a trip of one point, next to a data gap
		recorded = append(recorded, recorded[0])
	}
	points := []Point{pointAt(recorded, trip.Start)}
	for _, p := range recorded {
		if p.Time > trip.Start && p.Time < trip.End {
			points = append(points, p)
		}
	}
	points = append(points, pointAt(recorded, trip.End))
	measured := t.o.newTrip(points, trip.Explanation)
	trip.Lat, trip.Lon, trip.EndLat, trip.EndLon = measured.Lat, measured.Lon, measured.EndLat, measured.EndLon
	trip.Distance, trip.Speed, trip.Altitude = measured.Distance, measured.Speed, measured.Altitude
	trip.Water = water
	return nil
}

func pointAt(points []Point, at Micros) Point {
	left := points[0]
	for _, right := range points {
		if right.Time < at {
			left = right
			continue
		}
		if right.Time == at || left.Time >= at {
			right.Time = at
			return right
		}
		// Between the two, in milliseconds
		f := float64((at-left.Time)/1000) / float64((right.Time-left.Time)/1000)
		between := func(a, b float64) float64 { return a + f*(b-a) }
		p := Point{Time: at, Lat: between(left.Lat, right.Lat), Speed: between(left.Speed, right.Speed), Accuracy: max(left.Accuracy, right.Accuracy),
			Lon: math.Remainder(left.Lon+f*math.Remainder(right.Lon-left.Lon, 360), 360)}
		if left.Altitude.Valid && right.Altitude.Valid {
			p.Altitude.V, p.Altitude.Valid = between(left.Altitude.V, right.Altitude.V), true
		}
		return p
	}
	left.Time = at
	return left
}

// Detect returns what a rebuild for a change at from would find, starting at the moment restart, before edits. It reads
// points up to until; Forever means to the last one and includes the current data gap.
func (t *Session) Detect(ctx context.Context, from, until Micros) (events []*Event, restart Micros, err error) {
	start, err := t.findRestart(ctx, from, true)
	if err != nil {
		return nil, 0, err
	}
	d, err := t.detect(ctx, start, until)
	if err != nil {
		return nil, 0, err
	}
	events = d.events
	if until == Forever {
		events, _, err = t.appendCurrentGap(ctx, events)
	}
	return events, start.from, err
}

// Forever is after everything.
const (
	Forever   = endOfTime
	endOfTime = Micros(250_000_000_000 * second) // still a valid date in PostgreSQL
)

// Pending returns the requested rebuild if it may change something before the given moment.
func (t *Session) Pending(ctx context.Context, before Micros) (from Micros, revision int64, ok bool, err error) {
	pending, err := pendingRequest(ctx, t.Tx, t.UserID)
	if err != nil || pending == nil {
		return 0, 0, false, err
	}
	start, err := t.findRestart(ctx, pending.RebuildFrom, true)
	return pending.RebuildFrom, pending.Revision, start.from < before, err
}

// ReviewEnd is how far points must be read to know the timeline up to a moment: to the end of the second stay after it
// that no edit touches. Without two such stays it is Forever.
func (t *Session) ReviewEnd(ctx context.Context, from, to Micros) (Micros, error) {
	edits, err := t.ActiveEdits(ctx, from, to)
	if err != nil {
		return 0, err
	}
	for _, e := range edits {
		to = max(to, e.AffectedTo)
	}
	stays, err := t.untouchedStaysFrom(ctx, to)
	if err != nil || len(stays) < 2 {
		return Forever, err
	}
	return stays[1].End, nil
}

// LastPoint is the time of the latest recorded point, or nil.
func (t *Session) LastPoint(ctx context.Context) (last *time.Time, err error) {
	return lastPoint(ctx, t.Tx, t.UserID)
}
