package generation

import (
	"cmp"
	"slices"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
)

// pointSource reads the points of a period again. The detector drops them once an event is finished.
type pointSource func(from, to Micros) ([]Point, error)

// tripJoiner decides what the trip segments between two stays become.
type tripJoiner struct {
	options
	points pointSource
	// join turns the segments into one or more trips.
	join func(j *tripJoiner, segments []*Event) ([]*Event, error)
	// valid drops trips that are too short to show, unless they are needed to connect stays.
	valid func(j *tripJoiner, trips []*Event) []*Event
}

// newTripJoiner selects the user's algorithm: "single" makes one trip between two stays, "multiple" keeps a change of
// transport, such as walking to a train.
func newTripJoiner(o options, points pointSource) *tripJoiner {
	if o.TripDetectionAlgorithm == "multiple" {
		return &tripJoiner{o, points, (*tripJoiner).byTransport, (*tripJoiner).validLegs}
	}
	return &tripJoiner{o, points, func(j *tripJoiner, segments []*Event) ([]*Event, error) {
		trip, err := j.merge(segments)
		return []*Event{trip}, err
	}, (*tripJoiner).validTrips}
}

func (j *tripJoiner) process(events []*Event) ([]*Event, error) {
	result := make([]*Event, 0, len(events))
	var stay *Event // the latest one
	gapSinceStay := false
	for i := 0; i < len(events); i++ {
		if events[i].Kind == Trip {
			end := i + 1
			for end < len(events) && events[end].Kind == Trip {
				end++
			}
			trips, err := j.join(j, events[i:end])
			if err != nil {
				return nil, err
			}
			valid := j.valid(j, trips)
			// A short trip still connects two stays, or a stay and what follows.
			connects := stay != nil && (end == len(events) || events[end].Kind == Stay) || end < len(events) && events[end].Kind == Gap
			if len(valid) == 0 && connects {
				valid = []*Event{slices.MaxFunc(trips, func(a, b *Event) int { return cmp.Compare(a.Distance, b.Distance) })}
			}
			result = append(result, valid...)
			i = end - 1
			continue
		}
		if events[i].Kind == Gap {
			gapSinceStay = true
			result = append(result, events[i])
			continue
		}
		afterTrip := i > 0 && events[i-1].Kind == Trip
		if stay != nil && !afterTrip && !gapSinceStay && !stay.Place.same(events[i].Place) && events[i].Start >= stay.End {
			result = append(result, j.connect(stay, events[i]))
		}
		stay, gapSinceStay = events[i], false
		result = append(result, events[i])
	}
	return result, nil
}

// connect adds a trip between two stays at different places that follow each other directly.
func (j *tripJoiner) connect(from, to *Event) *Event {
	trip := &Event{Kind: Trip, Start: from.End, End: to.Start, Lat: from.Lat, Lon: from.Lon, EndLat: to.Lat, EndLon: to.Lon,
		Distance: geo.Distance(from.Lat, from.Lon, to.Lat, to.Lon), Type: Unknown}
	if trip.duration() > 0 && trip.Distance > 0 {
		trip.Type = j.classify(trip)
	}
	trip.Explanation.Start = reason("CONTINUITY", param{"distanceMeters", rounded(trip.Distance)})
	return trip
}

func (j *tripJoiner) farEnough(trip *Event) bool { return trip.Distance >= j.radius }

func (j *tripJoiner) validTrips(trips []*Event) []*Event {
	return keep(trips, func(t *Event) bool { return j.farEnough(t) && t.duration()/minute >= j.minStay/minute })
}

// validLegs also keeps short legs when the transport changed.
func (j *tripJoiner) validLegs(trips []*Event) []*Event {
	if len(trips) > 1 && transportChanged(trips) {
		return keep(trips, j.farEnough)
	}
	return j.validTrips(trips)
}

func keep(events []*Event, wanted func(*Event) bool) []*Event {
	var result []*Event
	for _, e := range events {
		if wanted(e) {
			result = append(result, e)
		}
	}
	return result
}

// merge makes one trip from segments, with statistics of all points between the first and the last.
func (j *tripJoiner) merge(segments []*Event) (*Event, error) {
	first, last := segments[0], segments[len(segments)-1]
	if len(segments) == 1 {
		return first, nil
	}
	trip := &Event{Kind: Trip, Start: first.Start, End: last.End, Lat: first.Lat, Lon: first.Lon, EndLat: last.EndLat, EndLon: last.EndLon,
		Explanation: joined(segments)}
	trip.Explanation.Notes = append(trip.Explanation.Notes, reason("JOINED_SEGMENTS", param{"segments", float64(len(segments))}))
	recorded := true
	for i := range segments {
		trip.Distance += segments[i].Distance
		recorded = recorded && segments[i].Speed.Known
	}
	if recorded { // else a part was assumed, and the points say nothing about the whole
		points, err := j.points(trip.Start, trip.End)
		if err != nil {
			return trip, err
		}
		trip.Speed, trip.Altitude, trip.Water = speedStats(points), j.altitudeStats(points), j.waterStats(points)
	}
	trip.Type = j.classify(trip)
	return trip, nil
}

// byTransport joins neighboring segments with the same transport, and all of them unless the change was a real one.
func (j *tripJoiner) byTransport(segments []*Event) ([]*Event, error) {
	if len(segments) == 1 {
		return segments, nil
	}
	var legs []*Event
	for start := 0; start < len(segments); {
		end := start + 1
		for end < len(segments) && segments[end].Type == segments[start].Type {
			end++
		}
		leg, err := j.merge(segments[start:end])
		if err != nil {
			return nil, err
		}
		legs = append(legs, leg)
		start = end
	}
	if len(legs) == 1 || transportChanged(legs) {
		return legs, nil
	}
	trip, err := j.merge(legs)
	return []*Event{trip}, err
}

// transportChanged tells whether at least two kinds of transport make up a relevant part of the distance or the time.
func transportChanged(trips []*Event) bool {
	type share struct{ distance, time float64 }
	shares := map[TripType]share{}
	var total share
	for _, t := range trips {
		if t.Type != Unknown {
			s := shares[t.Type]
			s.distance += t.Distance
			s.time += seconds(t.duration())
			shares[t.Type] = s
			total.distance += t.Distance
			total.time += seconds(t.duration())
		}
	}
	relevant := 0
	for _, s := range shares {
		if s.distance > 0 && s.distance/total.distance >= 0.15 || s.time > 0 && s.time/total.time >= 0.15 {
			relevant++
		}
	}
	return relevant >= 2
}
