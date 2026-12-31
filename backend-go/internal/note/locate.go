package note

import (
	"context"
	"time"
	"uuid"
)

type point struct{ Lat, Lon float64 }

// item is a stay or a trip. A stay begins and ends at the same place.
type item struct {
	Kind           anchor
	ID             int64
	Start, End     time.Time
	Name           *string // of the stay
	Distance       *int64  // of the trip, in meters
	StartLat       float64
	StartLon       float64
	EndLat, EndLon float64
}

func (i *item) contains(t time.Time) bool {
	return i.Start.Equal(t) || i.Start.Before(t) && t.Before(i.End)
}

// away is how many whole seconds a moment is before or after the item.
func (i *item) away(t time.Time) time.Duration {
	return max(i.Start.Sub(t), t.Sub(i.End), 0).Truncate(time.Second)
}

// locate finds out where the user was at the time of a note: at a stay, on a trip, or, when nothing is known about that
// time, at the closest end of a stay or trip in the period.
func (s *Service) locate(ctx context.Context, userID uuid.UUID, n *Note, from, to time.Time) error {
	around, err := store{s.db}.around(ctx, userID, n.EventTime, from, to) // stays first
	if err != nil {
		return err
	}
	var closest *item
	for i := range around {
		at := &around[i]
		if at.contains(n.EventTime) {
			n.AnchorType, n.AnchorID = at.Kind, &at.ID
			return s.locateAt(ctx, userID, n, at)
		}
		if closest == nil || at.away(n.EventTime) < closest.away(n.EventTime) {
			closest = at
		}
	}
	if closest != nil {
		place := point{closest.StartLat, closest.StartLon}
		if n.EventTime.After(closest.End) {
			place = point{closest.EndLat, closest.EndLon}
		}
		n.setLocation(place, fromNeighbor)
	}
	return nil
}

// How far in time a recorded point may be from the note to stand for its place.
const maxPointAge = 15 * time.Minute

// locateAt puts a note at a stay, or where the user was on a trip.
func (s *Service) locateAt(ctx context.Context, userID uuid.UUID, n *Note, at *item) error {
	if at.Kind == atStay {
		n.setLocation(point{at.StartLat, at.StartLon}, fromStay)
		return nil
	}
	moment := n.EventTime
	if moment.Before(at.Start) || moment.After(at.End) {
		moment = at.Start
	}
	recorded, err := store{s.db}.pointsAround(ctx, userID, moment, at.Start, at.End)
	if err != nil {
		return err
	}
	var best *recordedPoint
	for i := range recorded { // the earlier one first
		if p := &recorded[i]; best == nil || p.Time.Sub(moment).Abs() < best.Time.Sub(moment).Abs() {
			best = p
		}
	}
	if best != nil && best.Time.Sub(moment).Abs() < maxPointAge+time.Second {
		n.setLocation(point{best.Lat, best.Lon}, fromPoint)
		return nil
	}
	done := float64(moment.Sub(at.Start)) / float64(max(at.End.Sub(at.Start), time.Millisecond))
	n.setLocation(point{at.StartLat + (at.EndLat-at.StartLat)*done, at.StartLon + (at.EndLon-at.StartLon)*done}, fromInterpolated)
	return nil
}
