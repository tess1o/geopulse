package generation

import (
	"math"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func travelOptions() options {
	return newOptions(&timelineconfig.Config{CarEnabled: true, CarMinAvgSpeed: 10, CarMinMaxSpeed: 15, WalkingMaxAvgSpeed: 6, WalkingMaxMaxSpeed: 8, ShortDistanceKm: 1})
}

// speeds are points with speeds in km/h, at seconds from the beginning.
func speeds(seconds []int, kmh []float64) (points []Point) {
	for i := range seconds {
		points = append(points, Point{Time: hour + Micros(seconds[i])*second, Speed: kmh[i] / 3.6, Accuracy: 5})
	}
	return points
}

func each(step, end int, kmh func(second int) float64) (points []Point) {
	for t := 0; t <= end; t += step {
		points = append(points, speeds([]int{t}, []float64{kmh(t)})...)
	}
	return points
}

func TestSpeeds(t *testing.T) {
	o := travelOptions()
	for name, c := range map[string]struct {
		points    []Point
		average   float64 // km/h, 0: not checked
		highest   float64
		seconds   Micros
		meters    float64
		transport TripType
	}{
		// The tracker woke up with a few wrong speeds
		"a walk": {speeds([]int{0, 3, 6, 53, 124, 153, 199, 273, 303, 374, 449, 515, 573, 603, 671, 729, 753, 808, 866, 903, 960},
			[]float64{17, 16, 7, 3, 3, 2, 3, 2, 2, 2, 2, 2, 1, 0, 2, 2, 3, 3, 3, 3, 4}), 2.48, 3, 903, 786, Walk},
		"a walk with a jump": {each(1, 300, func(t int) float64 {
			if t >= 100 && t < 105 {
				return 20
			}
			return 5
		}), 0, 5, 0, 0, ""},
		"a drive with few points": {speeds([]int{0, 60, 120, 180, 240, 300, 360, 420, 480}, []float64{0, 30, 45, 50, 20, 0, 35, 40, 10}), 28.13, 45, 480, 3750, Car},
		"a drive with a traffic light": {each(5, 240, func(t int) float64 {
			if t >= 30 && t < 90 || t >= 180 && t < 240 {
				return 35
			}
			return 0
		}), 0, 35, 0, 0, ""},
		"two points":    {speeds([]int{0, 120}, []float64{0, 40}), 0, 40, 0, 0, ""},
		"a few seconds": {speeds([]int{0, 5, 10, 15}, []float64{10, 40, 30, 20}), 0, 40, 0, 0, ""},
	} {
		s := speedStats(c.points)
		if c.average != 0 && math.Abs(s.Avg*3.6-c.average) > 0.01 || math.Abs(s.Max*3.6-c.highest) > 0.01 {
			t.Errorf("%s: average %v, highest %v km/h", name, s.Avg*3.6, s.Max*3.6)
		}
		if c.transport != "" {
			if got := o.classify(&Event{Kind: Trip, End: c.seconds * second, Distance: c.meters, Speed: s}); got != c.transport {
				t.Errorf("%s is %s", name, got)
			}
		}
	}

	same := speeds([]int{0, 0, 0}, []float64{2 * 3.6, 4 * 3.6, 6 * 3.6})
	if s := speedStats(same); math.Abs(s.Avg-4) > 1e-9 || math.Abs(s.Max-6) > 1e-9 || math.Abs(s.Variance-8.0/3) > 1e-9 {
		t.Errorf("without different times: %+v", s)
	}
}

const altitudeInterval = 18 // seconds

func altitudes(values []float64) (points []Point) {
	for i, v := range values {
		points = append(points, Point{Time: hour + Micros(i*altitudeInterval)*second, Lat: 57.5 + float64(i)*0.001, Lon: 16.8, Speed: 20, Accuracy: 5, Altitude: pg.Float{V: v, Valid: !math.IsNaN(v)}})
	}
	return points
}

func noise(i int) float64 { return float64(i*7%13) - 6 }

func series(n int, value func(i int) float64) []float64 {
	values := make([]float64, n)
	for i := range values {
		values[i] = value(i)
	}
	return values
}

// glider is like the flights of issue #621: pulled up, some time between 1300 and 1500 m, and back to the airfield.
func glider() []float64 {
	const field = 235.0
	values := series(7, func(int) float64 { return field })
	altitude := field
	move := func(until, perSecond float64) {
		for perSecond > 0 && altitude < until || perSecond < 0 && altitude > until {
			altitude += perSecond * altitudeInterval
			values = append(values, max(altitude, field))
		}
	}
	move(1500, 3.5)
	for range 6 {
		move(1300, -1)
		move(1500, 2)
	}
	move(field, -2.5)
	return append(values, series(7, func(int) float64 { return field })...)
}

func TestAltitudes(t *testing.T) {
	missing := math.NaN()
	const half = 1500 * 10 / (6 * altitudeInterval)
	unknown := math.Inf(-1)
	for name, c := range map[string]struct {
		values           []float64
		samples          int
		lowest, highest  float64 // the height above the ends; unknown: no evidence
		slowest, fastest float64 // m/s up or down
	}{
		"a glider":                        {glider(), len(glider()), 1000, 1500, 1.5, 10},
		"a drive on flat land":            {series(120, func(i int) float64 { return 80 + noise(i) }), 120, -20, 20, 0, 0.6},
		"a drive up a hill":               {series(120, func(i int) float64 { return 80 + float64(i)*0.25*altitudeInterval + noise(i) }), 120, -600, 0, 0, 1.2},
		"a drive over a pass and back":    {series(2*half+1, func(i int) float64 { return 500 + float64(min(i, 2*half-i))*0.6*altitudeInterval + noise(i) }), 2*half + 1, 300, 1600, 0, 1.2},
		"one wrong value":                 {series(60, func(i int) float64 { return map[bool]float64{true: 2500, false: 80 + noise(i)}[i == 30] }), 60, -20, 20, 0, 0.6},
		"no altitudes":                    {series(60, func(int) float64 { return missing }), 0, unknown, 0, 0, 0},
		"only zeros, which mean no value": {series(60, func(int) float64 { return 0 }), 0, unknown, 0, 0, 0},
		"only every third point":          {series(60, func(i int) float64 { return map[bool]float64{true: 1500, false: missing}[i%3 == 0] }), 20, unknown, 0, 0, 0},
		"too few points":                  {series(5, func(i int) float64 { return 1000 + float64(i)*100 }), 5, unknown, 0, 0, 0},
		"no points":                       {nil, 0, unknown, 0, 0, 0},
	} {
		o := travelOptions()
		s := o.altitudeStats(altitudes(c.values))
		if *s.Samples != c.samples {
			t.Errorf("%s: %d samples, want %d", name, *s.Samples, c.samples)
		}
		if s.Height.Valid != (c.lowest != unknown) || s.VerticalSpeed.Valid != s.Height.Valid {
			t.Errorf("%s: %+v", name, s)
		} else if s.Height.Valid && (s.Height.V < c.lowest || s.Height.V > c.highest || s.VerticalSpeed.V < c.slowest || s.VerticalSpeed.V > c.fastest) {
			t.Errorf("%s: %v m, %v m/s", name, s.Height.V, s.VerticalSpeed.V)
		}
	}
}

// Fixes from the network, far from the track, may have any altitude.
func TestInaccurateAltitudes(t *testing.T) {
	points := altitudes(series(120, func(i int) float64 { return map[bool]float64{true: 80, false: 1500}[i%2 == 0] + noise(i) }))
	for i := range points {
		if i%2 == 1 {
			points[i].Accuracy = 900
		}
	}
	o := travelOptions()
	if s := o.altitudeStats(points); *s.Samples != 120 {
		t.Errorf("without the filter: %d samples", *s.Samples)
	}
	o.maxAccuracy = 60
	if s := o.altitudeStats(points); *s.Samples != 60 || !s.Height.Valid || s.Height.V >= 20 {
		t.Errorf("with the filter: %d samples, %+v", *s.Samples, s)
	}
}

// On foot the speeds a phone records are better than the distance, which gets longer with every wrong point. That is so up to the limits of the user, and as
// long as the distance does not say 20 km/h or more.
func TestSpeedOfAWalk(t *testing.T) {
	for _, c := range []struct {
		average, highest, byDistance float64
		walkAverage, walkHighest     float64
		want                         TripType
	}{
		{4.6, 5.4, 8.08, 6.8, 8, Walk}, {6.8, 8, 9, 6.8, 8, Walk}, {6.8, 8.01, 9, 6.8, 8, Running}, {6.81, 8, 9, 6.8, 8, Running}, {4.6, 5.4, 8.08, 4.5, 8, Running},
		{4.6, 5.4, 8.08, 6.8, 5.3, Running}, {4.6, 5.4, 8.08, 4.6, 5.4, Car}, {4.6, 5.4, 19.999, 6.8, 8, Car}, {4.6, 5.4, 20, 6.8, 8, Car}, {4.6, 5.4, 20.001, 6.8, 8, Car},
		{6.8, 8, 2, 6.8, 8, Walk}, {9, 12, 9, 6.8, 8, Running}, {4.6, 25, 15, 6.8, 8, Car}, {4.6, 5.4, 10, 6.8, 8, Car},
	} {
		o := travelOptions()
		o.WalkingMaxAvgSpeed, o.WalkingMaxMaxSpeed = c.walkAverage, c.walkHighest
		o.RunningEnabled, o.RunningMinAvgSpeed, o.RunningMaxAvgSpeed, o.RunningMaxMaxSpeed = true, 7, 14, 18
		trip := &Event{Kind: Trip, End: hour, Distance: c.byDistance * 1000, Speed: SpeedStats{Known: true, Avg: c.average / 3.6, Max: c.highest / 3.6, Variance: 0.1}}
		if got := o.classify(trip); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	o := travelOptions()
	o.RunningEnabled, o.RunningMinAvgSpeed, o.RunningMaxAvgSpeed, o.RunningMaxMaxSpeed = true, 7, 14, 18
	o.WalkingMaxAvgSpeed = 6.8
	reported := &Event{Kind: Trip, End: 2230 * second, Distance: 5002, Speed: SpeedStats{Known: true, Avg: 1.2788565022421496, Max: 1.5, Variance: 0.1178}}
	if got := o.classify(reported); got != Walk {
		t.Errorf("the walk that was reported is %s", got)
	}
	reported.Speed = SpeedStats{}
	if got := o.classify(reported); got != Running {
		t.Errorf("without speeds it is %s", got)
	}
}
