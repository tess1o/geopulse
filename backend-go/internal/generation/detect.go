package generation

import (
	"math"
	"slices"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// distanceTolerance allows for rounding when a distance is compared with the stay radius, in meters.
const distanceTolerance = 0.5

// maxSparseStopSpeed is the speed in km/h up to which two distant points in time at one place count as a stop.
const maxSparseStopSpeed = 1.0

type mode uint8

const (
	nothing mode = iota
	possibleStay
	confirmedStay
	inTrip
)

// options are the settings of a user in the units the detector works with.
type options struct {
	*timelineconfig.Config
	radius      float64 // meters around the center that belong to a stay
	minStay     Micros
	stopSpeed   float64 // m/s
	gapAfter    Micros
	minGap      Micros
	stopAfter   Micros  // slow for this long means arrived
	maxAccuracy float64 // 0: all points count
}

func newOptions(cfg *timelineconfig.Config) options {
	o := options{
		Config:    cfg,
		radius:    float64(cfg.StaypointRadiusMeters),
		minStay:   Micros(cfg.StaypointMinDurationMinutes) * minute,
		stopSpeed: cfg.StaypointVelocityThreshold / 3.6,
		gapAfter:  Micros(cfg.DataGapThresholdSeconds) * second,
		minGap:    Micros(cfg.DataGapMinDurationSeconds) * second,
		stopAfter: Micros(cfg.TripSustainedStopMinDurationSeconds) * second,
	}
	if limit := cfg.MaxAccuracy(); limit != nil {
		o.maxAccuracy = *limit
	}
	return o
}

func (o *options) accurate(p *Point) bool { return o.maxAccuracy == 0 || p.Accuracy <= o.maxAccuracy }

// isGap tells whether a time without points is long enough to be shown as a data gap.
func (o *options) isGap(d Micros) bool {
	return d.Seconds() > o.gapAfter.Seconds() && d.Seconds() >= o.minGap.Seconds()
}

// stopSpeedKmh is the speed limit of a stop as shown to the user.
func (o *options) stopSpeedKmh() float64 { return rounded(o.stopSpeed*3.6*10) / 10 }

// Area is a favorite area. Moving around inside does not end a stay.
type Area struct {
	ID         int64
	Ring       geo.Ring
	From, Till Micros // the period it is valid; Till is exclusive
}

type place struct{ lat, lon float64 }

// Detector finds stays, trips and data gaps in points that are added in order of time.
type Detector struct {
	options
	areas  []Area // smallest first
	events []*Event

	mode   mode
	points []Point  // of the current event; of a confirmed stay only the first and the last one
	places []place  // of a confirmed stay that began in a favorite area: where all its points are
	center geo.Mean // of points
	why    Explanation
	next   Reason // how the next event starts

	confirmed Reason // the same for every stay, so it is made once

	last    Point // the point before the current one
	hasLast bool

	shore *shoreFinder // of the current trip

	validAreas   []Area // areas valid at validAreasAt
	validAreasAt Micros
}

func NewDetector(cfg *timelineconfig.Config, areas []Area) *Detector {
	return &Detector{options: newOptions(cfg), areas: areas, next: reason("FIRST_POINT"), validAreasAt: math.MinInt64,
		confirmed: reason("CONFIRMED", param{"radiusMeters", float64(cfg.StaypointRadiusMeters)}, param{"minMinutes", float64(cfg.StaypointMinDurationMinutes)})}
}

// ContinueTrip starts with a trip that was already going on at the first point.
func (d *Detector) ContinueTrip(start Reason) {
	d.mode, d.next = inTrip, start
}

func (d *Detector) Add(p Point) {
	if !d.accurate(&p) {
		return
	}
	if !d.hasLast && d.mode == inTrip {
		d.begin(inTrip, d.next, p)
		d.last, d.hasLast = p, true
		return
	}
	if d.hasLast {
		d.checkGap(&p)
	}
	switch d.mode {
	case nothing:
		d.begin(possibleStay, d.next, p)
	case possibleStay, confirmedStay:
		d.addToStay(p)
	case inTrip:
		d.addToTrip(p)
	}
	d.last, d.hasLast = p, true
}

// Finish ends the current event at the last point and returns all events.
func (d *Detector) Finish() []*Event {
	d.finishCurrent(reason("LAST_POINT"))
	return d.events
}

// begin starts an event with the given points, which may be a part of the current ones.
func (d *Detector) begin(m mode, start Reason, points ...Point) {
	d.why = Explanation{Start: start}
	d.replacePoints(m, points)
}

func (d *Detector) replacePoints(m mode, points []Point) {
	if cap(d.points) > 10_000 && len(points) < 1_000 {
		d.points = nil // do not hold on to the memory of one very long event
	}
	if cap(d.places) > 10_000 {
		d.places = nil
	}
	d.mode, d.points, d.places, d.center, d.shore = m, d.points[:0], d.places[:0], geo.Mean{}, nil
	for _, p := range points {
		d.addPoint(p)
	}
	if m == confirmedStay {
		d.condense()
	}
}

func (d *Detector) addPoint(p Point) {
	d.points = append(d.points, p)
	d.center.Add(p.Lat, p.Lon)
}

// condense forgets what a confirmed stay does not need any more. It may last for years, with millions of points.
func (d *Detector) condense() {
	if len(d.points) > 0 && d.areaOf(&d.points[0]) != nil {
		for i := range d.points {
			d.places = append(d.places, place{d.points[i].Lat, d.points[i].Lon})
		}
	}
	if n := len(d.points); n > 2 {
		d.points = append(d.points[:1], d.points[n-1])
	}
}

func (d *Detector) addToConfirmed(p Point) {
	d.center.Add(p.Lat, p.Lon)
	if len(d.places) > 0 {
		d.places = append(d.places, place{p.Lat, p.Lon})
	}
	if len(d.points) < 2 {
		d.points = append(d.points, p)
	} else {
		d.points[1] = p
	}
}

// reset forgets the current event after a data gap.
func (d *Detector) reset() {
	d.replacePoints(nothing, nil)
	d.why, d.next = Explanation{}, reason("AFTER_DATA_GAP")
}

func (d *Detector) addToStay(p Point) {
	lat, lon := d.center.Center()
	distance := geo.Distance(lat, lon, p.Lat, p.Lon)
	if distance <= d.radius+distanceTolerance || d.inAreaOfStay(&p) {
		if d.mode == confirmedStay {
			d.addToConfirmed(p)
			return
		}
		d.addPoint(p)
		if d.lasted() >= d.minStay {
			d.confirmStay()
		}
		return
	}
	if d.mode == possibleStay {
		// Too short for a stay: it was the beginning or a part of a trip.
		short := reason("SHORT_STOP", param{"stopSeconds", seconds(d.lasted())}, param{"minMinutes", float64(d.StaypointMinDurationMinutes)})
		if d.why.Start.Code == "ARRIVAL" {
			d.why.Start = short
		} else {
			d.why.Notes = append(d.why.Notes, short)
		}
		d.mode = inTrip
		d.addPoint(p)
		return
	}
	moved := reason("MOVED_AWAY", param{"distanceMeters", rounded(distance)}, param{"radiusMeters", d.radius})
	d.finishCurrent(moved)
	d.begin(inTrip, Reason{"LEFT_STAY", moved.Params}, p)
}

func (d *Detector) lasted() Micros { return d.points[len(d.points)-1].Time - d.points[0].Time }

func (d *Detector) confirmStay() {
	d.mode = confirmedStay
	d.condense()
	d.why.Notes = append(d.why.Notes, d.confirmed)
}

func (d *Detector) addToTrip(p Point) {
	d.addPoint(p)
	if d.splitAtShore() {
		return
	}
	if at, stopped := d.findStop(); stopped {
		stop := d.points[at:]
		arrival := reason("ARRIVAL", param{"stopSeconds", seconds(stop[len(stop)-1].Time - stop[0].Time)},
			param{"points", float64(len(stop))}, param{"stopSpeedKmh", d.stopSpeedKmh()})
		d.finishTrip(d.points[:at+1], arrival)
		d.begin(possibleStay, arrival, stop...)
		if d.lasted() >= d.minStay {
			d.confirmStay()
		}
		return
	}
	if n := len(d.points); n >= 2 {
		if arrival, stopped := d.sparseStop(&d.points[n-2], &d.points[n-1]); stopped {
			if n > 2 {
				d.finishTrip(d.points[:n-1], arrival)
			}
			d.begin(possibleStay, arrival, d.points[n-2:]...)
			d.confirmStay()
		}
	}
}

// findStop returns the index of the point where the user stopped, once the latest points show that they did.
func (d *Detector) findStop() (at int, stopped bool) {
	points, n := d.points, len(d.points)
	need := d.TripArrivalMinPoints
	if n < need || points[n-1].Speed > d.stopSpeed {
		return 0, false
	}
	// Slow points close together, after moving
	last := &points[n-1]
	at = n - 1
	for at > 0 && points[at-1].Speed <= d.stopSpeed && points[at-1].distance(last) <= d.radius {
		at--
	}
	if at > 0 && n-at >= need &&
		last.Time-points[at].Time >= min(d.stopAfter, Micros(d.TripArrivalDetectionMinDurationSeconds)*second) &&
		slices.ContainsFunc(points[:at], func(p Point) bool { return p.Speed > d.stopSpeed }) {
		return at, true
	}
	// Slow for long enough, even if not in one place
	at = n - need
	for i := at; i < n; i++ {
		if points[i].Speed > d.stopSpeed {
			return 0, false
		}
	}
	return at, last.Time-points[at].Time >= d.stopAfter
}

// sparseStop detects a stop from only two points: the user was at the same place for as long as a stay takes.
func (d *Detector) sparseStop(a, b *Point) (Reason, bool) {
	pause := b.Time - a.Time
	if pause < d.minStay {
		return Reason{}, false
	}
	distance := a.distance(b)
	if distance > d.radius+distanceTolerance || distance/1000/(pause.fraction()/3600) > maxSparseStopSpeed {
		return Reason{}, false
	}
	if a.Speed <= d.stopSpeed && b.Speed <= d.stopSpeed {
		return reason("ARRIVAL", param{"stopSeconds", seconds(pause)}, param{"points", 2}, param{"stopSpeedKmh", d.stopSpeedKmh()}), true
	}
	return reason("SPARSE_STOP", param{"gapSeconds", seconds(pause)}, param{"distanceMeters", rounded(distance)}), true
}

// finishCurrent adds the current event, if there is one.
func (d *Detector) finishCurrent(end Reason) {
	switch {
	case len(d.points) == 0:
	case d.mode == inTrip:
		d.finishTrip(d.points, end)
	case d.mode != nothing:
		d.finishStay(end)
	}
}

func (d *Detector) finishStay(end Reason) {
	first, last := &d.points[0], &d.points[len(d.points)-1]
	lat, lon := d.center.Center()
	if home := d.areaOf(first); home != nil {
		if d.mode != confirmedStay {
			d.condense()
		}
		for _, p := range d.places {
			if geo.Distance(lat, lon, p.lat, p.lon) > d.radius+distanceTolerance && d.areaOf(&Point{Lat: p.lat, Lon: p.lon}) == home {
				d.why.Notes = append(d.why.Notes, reason("FAVORITE_AREA"))
				break
			}
		}
		if !home.Ring.Covers(lat, lon) {
			lat, lon = first.Lat, first.Lon
		}
	}
	d.why.End = end
	d.events = append(d.events, &Event{Kind: Stay, Start: first.Time, End: last.Time, Lat: lat, Lon: lon, Explanation: d.why})
}

// finishTrip adds a trip along points, which are the first points of the current event. One point is not a trip.
func (d *Detector) finishTrip(points []Point, end Reason) {
	if len(points) < 2 {
		return
	}
	d.why.End = end
	d.events = append(d.events, d.newTrip(points, d.why))
}

func (o *options) newTrip(points []Point, why Explanation) *Event {
	first, last := &points[0], &points[len(points)-1]
	trip := &Event{Kind: Trip, Start: first.Time, End: last.Time, Lat: first.Lat, Lon: first.Lon, EndLat: last.Lat, EndLon: last.Lon,
		Speed: speedStats(points), Altitude: o.altitudeStats(points), Water: o.waterStats(points), Explanation: why}
	for i := 1; i < len(points); i++ {
		trip.Distance += points[i-1].distance(&points[i])
	}
	trip.Type = o.classify(trip)
	return trip
}

// inAreaOfStay tells whether p is in the same favorite area as the first point of the stay.
func (d *Detector) inAreaOfStay(p *Point) bool {
	home := d.areaOf(&d.points[0])
	return home != nil && d.areaOf(p) == home
}

// areaOf returns the smallest favorite area around p among those that were valid when the stay began.
func (d *Detector) areaOf(p *Point) *Area {
	if len(d.areas) == 0 {
		return nil
	}
	if at := d.points[0].Time; at != d.validAreasAt {
		d.validAreas, d.validAreasAt = d.validAreas[:0], at
		for _, a := range d.areas {
			if a.From <= at && at < a.Till {
				d.validAreas = append(d.validAreas, a)
			}
		}
	}
	lat, lon := geo.Round(p.Lat), geo.Round(p.Lon)
	for i := range d.validAreas {
		if d.validAreas[i].Ring.Covers(lat, lon) {
			return &d.validAreas[i]
		}
	}
	return nil
}
