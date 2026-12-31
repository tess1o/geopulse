package generation

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
)

// photoSpacing is the longest pause between two points of the same photo stay.
const photoSpacing = 5 * minute

// gapBefore is a long time without points before the current point.
type gapBefore struct {
	*Detector
	point    *Point
	duration Micros
	distance float64 // between the points around the gap
}

// gapRules are tried in order. The first that applies adds its events and returns true.
var gapRules = []func(*gapBefore) bool{
	(*gapBefore).continueStay,
	(*gapBefore).inferStayFarther,
	(*gapBefore).inferStayNear,
	(*gapBefore).inferTrip,
	(*gapBefore).leaveGap,
}

func (d *Detector) checkGap(p *Point) {
	pause := p.Time - d.last.Time
	betweenPhotos := d.last.Photo && p.Photo && pause > photoSpacing
	if !d.isGap(pause) && !betweenPhotos {
		return
	}
	g := &gapBefore{d, p, pause, d.last.distance(p)}
	for _, rule := range gapRules {
		if rule(g) {
			return
		}
	}
}

func (g *gapBefore) dataGap() Reason {
	return reason("DATA_GAP", param{"gapSeconds", seconds(g.duration)})
}

// speed is what the distance over the gap means in km/h.
func (g *gapBefore) speed() float64 { return g.distance / 1000 / (seconds(g.duration) / 3600) }

// leaveGap shows the time as a data gap.
func (g *gapBefore) leaveGap() bool {
	g.finishBeforeGap()
	g.events = append(g.events, &Event{Kind: Gap, Start: g.last.Time, End: g.point.Time, Explanation: Explanation{
		Start: reason("NO_POINTS", param{"gapSeconds", seconds(g.duration)}, param{"thresholdSeconds", float64(g.DataGapThresholdSeconds)})}})
	g.reset()
	return true
}

// finishBeforeGap ends the current event. A trip ends at the last point even if it has only that one.
func (g *gapBefore) finishBeforeGap() {
	if g.mode == inTrip && len(g.points) > 0 {
		g.finishTrip(append(g.points, g.last), g.dataGap())
		return
	}
	g.finishCurrent(g.dataGap())
}

// continueStay assumes the user did not leave when the points before and after the gap are at the same place.
func (g *gapBefore) continueStay() bool {
	if !g.GapStayInferenceEnabled || len(g.points) == 0 ||
		g.GapStayInferenceMaxGapHours > 0 && int(g.duration/hour) > g.GapStayInferenceMaxGapHours {
		return false
	}
	switch g.mode {
	case nothing:
		return false
	case possibleStay, confirmedStay:
		if lat, lon := g.center.Center(); geo.Distance(lat, lon, g.point.Lat, g.point.Lon) > g.radius {
			return false
		}
	case inTrip:
		if !g.wasLocalExcursion() && !g.arrivedBeforeGap() {
			return false
		}
	}
	g.why.Notes = append(g.why.Notes, reason("CONTINUED_OVER_GAP", param{"gapSeconds", seconds(g.duration)}))
	return true
}

// wasLocalExcursion turns a short trip around one place into a stay.
func (g *gapBefore) wasLocalExcursion() bool {
	points := g.points
	if len(points) < 2 || g.lasted() > micros(g.GapStays.ExcursionTime) {
		return false
	}
	last := points[len(points)-1]
	if last.distance(g.point) > g.radius {
		return false
	}
	var near []Point
	for i := range points {
		distance := points[i].distance(&last)
		if distance > g.radius*g.GapStays.ExcursionRadius {
			return false
		}
		if distance <= g.radius {
			near = append(near, points[i])
		}
	}
	g.replacePoints(confirmedStay, near)
	return true
}

// arrivedBeforeGap ends the trip where its last points show a stop.
func (g *gapBefore) arrivedBeforeGap() bool {
	points := g.points
	last := &points[len(points)-1]
	if last.Speed > g.stopSpeed || g.point.Speed > g.stopSpeed || last.distance(g.point) > g.radius {
		return false
	}
	at := len(points) - 1
	for at > 0 && points[at-1].distance(last) <= g.radius && points[at-1].Speed <= g.stopSpeed {
		at--
	}
	needed := min(max(Micros(g.TripArrivalDetectionMinDurationSeconds)*second/2, 30*second), 60*second)
	if len(points)-at < g.TripArrivalMinPoints || last.Time-points[at].Time < needed {
		return false
	}
	if at == 0 {
		g.replacePoints(confirmedStay, append([]Point(nil), points...))
		return true
	}
	stopped := reason("STOPPED_BEFORE_GAP")
	g.finishTrip(points[:at], stopped)
	g.begin(confirmedStay, stopped, points[at:]...)
	return true
}

// inferStayFarther assumes a stay between two points that are apart, but not far enough for the time in between.
func (g *gapBefore) inferStayFarther() bool {
	limits := &g.GapStays
	if !g.canInferStay(2, limits.SparseTime, limits.SparseMaxSpeed) || g.distance < limits.SparseMinDistance || g.distance > limits.SparseMaxDistance {
		return false
	}
	return g.inferStay()
}

// inferStayNear assumes a stay when the user was hardly moving before and after the gap at the same place.
func (g *gapBefore) inferStayNear() bool {
	limits := &g.GapStays
	if !limits.Stationary || !g.canInferStay(g.TripArrivalMinPoints, limits.StationaryTime, limits.StationaryMaxSpeed) || g.distance > min(limits.StationaryMaxDistance, g.radius) ||
		g.last.Speed > g.stopSpeed || g.point.Speed > g.stopSpeed {
		return false
	}
	return g.inferStay()
}

func (g *gapBefore) canInferStay(minPoints int, atLeast time.Duration, maxSpeed float64) bool {
	return g.GapStayInferenceEnabled && g.mode == inTrip && len(g.points) >= minPoints &&
		g.duration >= max(g.gapAfter, micros(atLeast)) && g.speed() <= maxSpeed
}

func (g *gapBefore) inferStay() bool {
	g.finishTrip(g.points, g.dataGap())
	g.events = append(g.events, &Event{Kind: Stay, Start: g.last.Time, End: g.point.Time,
		Lat: (g.last.Lat + g.point.Lat) / 2, Lon: geo.MiddleLongitude(g.last.Lon, g.point.Lon),
		Explanation: Explanation{Start: g.inferred("INFERRED_DURING_GAP")}})
	g.reset()
	return true
}

func (g *gapBefore) inferred(code string) Reason {
	return reason(code, param{"gapSeconds", seconds(g.duration)}, param{"distanceMeters", rounded(g.distance)})
}

// inferTrip assumes a trip, such as a flight, when the next point is far away.
func (g *gapBefore) inferTrip() bool {
	hours := int(g.duration / hour)
	if !g.GapTripInferenceEnabled || g.distance < float64(g.GapTripInferenceMinDistanceMeters) ||
		g.GapTripInferenceMinGapHours > 0 && hours < g.GapTripInferenceMinGapHours ||
		g.GapTripInferenceMaxGapHours > 0 && hours > g.GapTripInferenceMaxGapHours {
		return false
	}
	g.finishBeforeGap()
	trip := &Event{Kind: Trip, Start: g.last.Time, End: g.point.Time, Lat: g.last.Lat, Lon: g.last.Lon,
		EndLat: g.point.Lat, EndLon: g.point.Lon, Distance: g.distance,
		Explanation: Explanation{Start: g.inferred("INFERRED_TRIP_DURING_GAP")}}
	trip.Type = g.classify(trip)
	g.events = append(g.events, trip)
	g.reset()
	return true
}
