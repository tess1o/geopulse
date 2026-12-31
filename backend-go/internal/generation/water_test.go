package generation

import (
	"math"
	"math/rand"
	"slices"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func boatOptions() options {
	return newOptions(&timelineconfig.Config{UseVelocityAccuracy: true, StaypointMaxAccuracyThreshold: 60, BoatEnabled: true, BoatMinWaterRatio: 0.6,
		BoatMinWaterDistanceMeters: 2000, BoatMinContinuousWaterDistanceMeters: 1000, BoatMaxPlausibleSpeed: 120, CarEnabled: true, CarMinAvgSpeed: 10, CarMinMaxSpeed: 15,
		WalkingMaxAvgSpeed: 6, WalkingMaxMaxSpeed: 8, ShortDistanceKm: 1, BicycleEnabled: true, BicycleMinAvgSpeed: 8, BicycleMaxAvgSpeed: 25, BicycleMaxMaxSpeed: 35,
		StaypointRadiusMeters: 50, StaypointMinDurationMinutes: 7, StaypointVelocityThreshold: 9, TripArrivalMinPoints: 3, TripArrivalDetectionMinDurationSeconds: 90,
		TripSustainedStopMinDurationSeconds: 60, DataGapThresholdSeconds: 10800, DataGapMinDurationSeconds: 1800})
}

// boatTrip has a point on water every 300 m, and between them network fixes at one place on land with an accuracy of 900 m (issue #631).
func boatTrip(tower surface) (points []Point) {
	at := Micros(0)
	for i := range 20 {
		points = append(points, Point{Time: at, Lat: 40.645, Lon: 15.50 + float64(i)*0.0035, Speed: 14 / 3.6, Accuracy: 4, Surface: onWater},
			Point{Time: at + 40*second, Lat: 40.66181, Lon: 15.51317, Accuracy: 900, Surface: tower})
		at += 75 * second
	}
	return points
}

func typeAt14(o *options, w *WaterStats) TripType {
	return o.classify(&Event{End: 25 * minute, Distance: 5600, Speed: SpeedStats{Known: true, Avg: 14 / 3.6, Max: 14 / 3.6, Variance: 0.5}, Water: w})
}

func TestInaccuratePointsAreNoWaterEvidence(t *testing.T) {
	o := boatOptions()
	for _, tower := range []surface{onLand, unknownSurface} {
		w := o.waterStats(boatTrip(tower))
		if w == nil || w.Ratio != 1 || w.Longest <= 5000 || w.Samples != 19 || typeAt14(&o, w) != Boat {
			t.Errorf("stats = %+v", w)
		}
	}
	only := slices.DeleteFunc(boatTrip(onLand), func(p Point) bool { return p.Accuracy < 100 })
	if w := o.waterStats(only); w != nil {
		t.Errorf("only network fixes: %+v", w)
	}
	o.maxAccuracy = 0
	if w := o.waterStats(boatTrip(onLand)); w == nil || w.Ratio >= 0.6 || typeAt14(&o, w) == Boat {
		t.Errorf("without the filter: %+v", w)
	}
	o.BoatEnabled = false
	if w := o.waterStats(boatTrip(onLand)); w != nil {
		t.Errorf("without boats: %+v", w)
	}
}

func TestStepsAcrossTheShoreCountHalf(t *testing.T) {
	o := boatOptions()
	var points []Point
	at, lon := Micros(0), 15.50
	add := func(s surface, step float64, pause Micros) {
		points = append(points, Point{Time: at, Lat: 40.645, Lon: lon, Speed: 14 / 3.6, Accuracy: 4, Surface: s})
		lon, at = lon+step, at+pause
	}
	for i := range 9 {
		step := 0.0059 // 500 m
		if i == 8 {
			step = 0.0355
		}
		add(onWater, step, 130*second)
	}
	add(onLand, 0.0355, 600*second) // one point on the shore, with 3 km before and after it
	for range 5 {
		add(onWater, 0.0059, 130*second)
	}
	w := o.waterStats(points)
	if w == nil || w.Ratio <= 0.7 || math.Abs(w.Longest-8*500) > 50 || typeAt14(&o, w) != Boat {
		t.Errorf("stats = %+v", w)
	}

	points = nil
	for i := range 20 { // a road along the coast
		add([]surface{onWater, onLand}[i%2], 0.0035, 30*second)
	}
	if w := o.waterStats(points); w == nil || math.Abs(w.Ratio-0.5) > 1e-4 || w.Longest != 0 || typeAt14(&o, w) == Boat {
		t.Errorf("along the coast: %+v", w)
	}
}

func TestBoatsAreNotTooFast(t *testing.T) {
	o := boatOptions()
	w := &WaterStats{Distance: 50_000, Ratio: 1, Longest: 50_000, Samples: 100}
	for speed, want := range map[float64]TripType{40: Boat, 119: Boat, 130: Car} {
		if got := o.classify(&Event{End: hour, Distance: speed * 1000, Speed: SpeedStats{Known: true, Avg: speed / 3.6, Max: speed / 3.6}, Water: w}); got != want {
			t.Errorf("%v km/h: %s, want %s", speed, got, want)
		}
	}
	if got := o.classify(&Event{End: hour, Distance: 40_000, Water: w}); got != Boat { // without any recorded speed
		t.Errorf("without speeds: %s", got)
	}
}

// slowShore looks at all points again for each question, as the first version of Java did.
func slowShore(f *shoreFinder, points []Point) (int, bool) {
	end := len(points) - 1
	if len(points) < 4 || points[end].Surface == unknownSurface || points[end-1].Surface != points[end].Surface {
		return 0, false
	}
	here := points[end].Surface
	enough := func(s surface, meters float64, from, to int) bool {
		g := shoreFinder{minWater: f.minWater, minLand: f.minLand, surface: s}
		return g.enough(meters, g.time(points, from, to))
	}
	begin := end
	for begin > 0 && points[begin-1].Surface == here {
		begin--
	}
	meters := 0.0
	for i := begin; i < end; i++ {
		meters += points[i].distance(&points[i+1])
	}
	if begin == 0 || !enough(here, meters, begin, end) {
		return 0, false
	}
	other := onLand + onWater - here
	for i := begin - 1; i > 0; {
		if points[i].Surface != other {
			i--
			continue
		}
		from, meters := i, 0.0
		for from > 0 && points[from-1].Surface == other {
			meters += points[from-1].distance(&points[from])
			from--
		}
		if enough(other, meters, from, i) {
			return i, true
		}
		i = max(0, from-1)
	}
	return 0, false
}

func TestShoreFinderIsRightAfterEveryPoint(t *testing.T) {
	o := boatOptions()
	o.BoatMinContinuousWaterDistanceMeters = 300
	found := 0
	for seed := range int64(8) {
		random := rand.New(rand.NewSource(seed))
		f := o.newShoreFinder()
		var points []Point
		at, s := Micros(0), unknownSurface
		for i := range 2000 {
			if i%(int(seed)+17) == 0 {
				s = surface(random.Intn(3))
			}
			if random.Intn(4) != 0 {
				at += 10*second + Micros(random.Intn(1000))*1000
			}
			points = append(points, Point{Time: at, Lat: 50 + float64(i)*.0002, Lon: 30 + math.Sin(float64(i))*.0001, Surface: s})
			wantAt, want := slowShore(f, points)
			if at, ok := f.find(points); ok != want || at != wantAt {
				t.Fatalf("seed %d, point %d: got %d %v, want %d %v", seed, i, at, ok, wantAt, want)
			}
			if want {
				found++
			}
		}
	}
	if found < 100 {
		t.Errorf("only %d shores", found)
	}
}

// trips detects events in a way along a line, one step a minute, and returns the trips.
func trips(o *options, step, speed float64, surfaces ...surface) (trips []*Event) {
	d := NewDetector(o.Config, nil)
	for i, s := range surfaces {
		d.Add(Point{Time: Micros(i) * minute, Lat: 50 + float64(i)*step, Lon: 30, Speed: speed / 3.6, Accuracy: 5, Surface: s})
	}
	return keep(d.Finish(), func(e *Event) bool { return e.Kind == Trip })
}

func TestTripIsDividedAtTheShore(t *testing.T) {
	o := boatOptions()
	o.BoatMinContinuousWaterDistanceMeters, o.BoatMinWaterDistanceMeters = 300, 300
	repeat := func(s surface, n int) []surface { return slices.Repeat([]surface{s}, n) }
	const step, speed = 0.002, 13.3 // 222 m in a minute

	got := trips(&o, step, speed, slices.Concat(repeat(onWater, 8), repeat(onLand, 8))...)
	if len(got) != 2 || got[0].Type != Boat || got[0].End != 7*minute || got[1].Start != 7*minute || got[1].Type == Boat ||
		got[0].Explanation.End != got[1].Explanation.Start || got[1].Explanation.Start != textReason("WATER_TRANSITION", "toWater", false) {
		t.Errorf("from water to land: %+v", got)
	}
	// Points near the shore are now on one side and then on the other
	got = trips(&o, step, speed, slices.Concat(repeat(onWater, 8), repeat(onLand, 1), repeat(onWater, 1), repeat(onLand, 8))...)
	if len(got) != 2 || got[0].Type != Boat {
		t.Errorf("with a point on the other side: %+v", got)
	}
	// A bridge is no boat trip
	if got = trips(&o, step, speed, slices.Concat(repeat(onLand, 8), repeat(onWater, 2), repeat(onLand, 8))...); len(got) != 1 {
		t.Errorf("over a bridge: %d trips", len(got))
	}
	o.BoatEnabled = false
	if got = trips(&o, step, speed, slices.Concat(repeat(onWater, 8), repeat(onLand, 8))...); len(got) != 1 {
		t.Errorf("without boats: %d trips", len(got))
	}
}
