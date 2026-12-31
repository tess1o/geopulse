package generation

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// detectorOptions are the usual ones of a new user, without the correction of gaps.
func detectorOptions() *timelineconfig.Config {
	return &timelineconfig.Config{StaypointRadiusMeters: 50, StaypointMinDurationMinutes: 7, StaypointVelocityThreshold: 7.2, TripArrivalMinPoints: 3,
		TripArrivalDetectionMinDurationSeconds: 90, TripSustainedStopMinDurationSeconds: 60, DataGapThresholdSeconds: 3600, DataGapMinDurationSeconds: 60}
}

// seen is a point at a time like 09:30:15. Hours from 24 on are on the next days.
func seen(clock string, lat, lon, metersPerSecond float64) Point {
	var h, m, s int
	if n, _ := fmt.Sscanf(clock, "%d:%d:%d", &h, &m, &s); n < 2 {
		panic(clock)
	}
	return Point{Time: Micros(h*3600+m*60+s) * second, Lat: lat, Lon: lon, Speed: metersPerSecond, Accuracy: 10}
}

func clockOf(m Micros) string {
	return fmt.Sprintf("%02d:%02d:%02d", m/hour, m%hour/minute, m%minute/second)
}

// told writes events as "trip 09:00:00-10:00:00, stay 10:00:00-10:45:00".
func told(events []*Event) string {
	var parts []string
	for _, e := range events {
		parts = append(parts, fmt.Sprintf("%s %s-%s", map[Kind]string{Stay: "stay", Trip: "trip", Gap: "gap"}[e.Kind], clockOf(e.Start), clockOf(e.End)))
	}
	return strings.Join(parts, ", ")
}

func eventsOf(cfg *timelineconfig.Config, points ...Point) []*Event {
	d := NewDetector(cfg, nil)
	for _, p := range points {
		d.Add(p)
	}
	return d.Finish()
}

func hasNote(e *Event, code string) bool {
	return slices.ContainsFunc(e.Explanation.Notes, func(r Reason) bool { return r.Code == code })
}

func TestInaccuratePoints(t *testing.T) {
	stay := []Point{seen("08:00", 40, -73, 0), seen("08:05", 40, -73, 0), seen("08:10", 40, -73, 0)}
	jump := seen("08:07", 41, -73, 0)
	jump.Accuracy = 80
	points := []Point{stay[0], stay[1], jump, stay[2]}
	const whole = "stay 08:00:00-08:10:00"
	for name, c := range map[string]struct {
		filter bool
		limit  float64
		whole  bool
	}{"left out": {true, 50, true}, "the filter is off": {false, 50, false}, "there is no limit": {true, 0, false}, "accurate enough": {true, 80, false}} {
		cfg := detectorOptions()
		cfg.UseVelocityAccuracy, cfg.StaypointMaxAccuracyThreshold = c.filter, c.limit
		if got := told(eventsOf(cfg, points...)); (got == whole) != c.whole {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestArrivals(t *testing.T) {
	const north, east = 0.01, 0.01
	way := func(clock string, step int, speed float64) Point {
		return seen(clock, 40.7589+float64(step)*north, -73.9851+float64(step)*east, speed)
	}
	for name, c := range map[string]struct {
		points []Point
		least  int // points of an arrival
		want   string
	}{
		"a stay begins with the first point of the stop": {[]Point{way("09:00", 0, 15), way("09:30", 1, 15), way("10:00", 2, 0), way("10:15", 2, 0), way("10:30", 2, 0), way("10:45", 2, 0)}, 3,
			"trip 09:00:00-10:00:00, stay 10:00:00-10:45:00"},
		"a trip ends there": {[]Point{way("10:00", 0, 15), way("10:03", 1, 14), way("10:06", 2, 10), way("10:09", 3, 0), way("10:12", 3, 0), way("10:15", 3, 0)}, 3,
			"trip 10:00:00-10:09:00, stay 10:09:00-10:15:00"},
		"the next point is far away again": {[]Point{way("09:50", 0, 15), way("09:55", 1, 15), way("10:00", 2, 0), way("10:05", 2, 0), way("10:10", 2, 0), way("10:15", 3, 15), way("10:20", 4, 15)}, 3,
			"trip 09:50:00-10:00:00, stay 10:00:00-10:10:00, trip 10:15:00-10:20:00"},
		"two points are enough": {[]Point{way("09:00", 0, 15), way("09:15", 1, 15), way("09:30", 2, 15), way("09:45", 3, 15), way("10:00", 4, 0), way("10:05", 4, 0)}, 2,
			"trip 09:00:00-10:00:00, stay 10:00:00-10:05:00"},
		"two points are too few": {[]Point{way("09:00", 0, 15), way("09:15", 1, 15), way("09:30", 2, 15), way("09:45", 3, 15), way("10:00", 4, 0), way("10:05", 4, 0)}, 3,
			"trip 09:00:00-10:05:00"},
		"many points in a short time": {[]Point{way("10:00:00", 0, 15), way("10:00:30", 1, 15), way("10:01:00", 2, 0), way("10:01:30", 2, 0), way("10:02:00", 2, 0)}, 3,
			"trip 10:00:00-10:01:00, stay 10:01:00-10:02:00"},
		"one slow point is no arrival": {[]Point{way("10:00:00", 0, 15), way("10:00:30", 1, 0)}, 2, "trip 10:00:00-10:00:30"},
	} {
		cfg := detectorOptions()
		cfg.TripArrivalMinPoints = c.least
		events := eventsOf(cfg, c.points...)
		if got := told(events); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, c.want)
		}
		if name == "the next point is far away again" {
			why := events[1].Explanation
			if why.Start.Code != "ARRIVAL" || why.End.Code != "MOVED_AWAY" || !hasNote(events[1], "CONFIRMED") || hasNote(events[1], "SHORT_STOP") {
				t.Errorf("explanation = %+v", why)
			}
		}
	}
}

// A real walk through London in July 2026, slower than what counts as a stop.
var slowWalk = []Point{seen("09:06:46", 51.507896, -0.124848, 0), seen("09:08:16", 51.508400, -0.125831, 1.1111), seen("09:11:16", 51.506935, -0.126984, 1.1111),
	seen("09:14:16", 51.506136, -0.128112, 0.5556), seen("09:17:16", 51.506761, -0.130511, 0.8333), seen("09:20:16", 51.506368, -0.131889, 0.8333),
	seen("09:23:16", 51.505500, -0.133473, 0.8333), seen("09:26:16", 51.506474, -0.135303, 0.8333), seen("09:29:16", 51.507252, -0.136742, 0.8333),
	seen("09:32:16", 51.508312, -0.138641, 0.8333), seen("09:35:16", 51.508410, -0.138715, 0), seen("09:36:46", 51.508586, -0.138666, 0),
	seen("09:39:46", 51.508581, -0.138688, 0), seen("09:42:46", 51.508586, -0.138684, 0), seen("09:45:46", 51.508580, -0.138679, 0)}

func TestSlowWalkEndsWhereTheUserStopped(t *testing.T) {
	got := told(eventsOf(detectorOptions(), slowWalk...))
	if !strings.HasSuffix(got, ", stay 09:35:16-09:45:46") || !strings.HasPrefix(got, "trip 09:06:46-") {
		t.Errorf("got %s", got)
	}
}

// Somebody rides a bicycle to a car and waits there for a minute.
func TestShortStopDividesTheWay(t *testing.T) {
	got := told(eventsOf(detectorOptions(), seen("06:36:51", 38.8768, -3.2420, 0), seen("06:37:51", 38.8790, -3.2405, 5), seen("06:39:51", 38.8840, -3.2365, 6),
		seen("06:42:51", 38.8910, -3.2265, 6.5), seen("06:46:06", 38.89745, -3.22198, 1), seen("06:46:36", 38.89746, -3.22199, 0.5), seen("06:47:06", 38.89747, -3.22200, 0.2),
		seen("06:48:00", 38.8995, -3.2225, 14), seen("06:51:00", 38.9100, -3.2000, 18), seen("06:55:00", 38.9300, -3.2070, 16)))
	if want := "trip 06:36:51-06:46:06, trip 06:46:06-06:55:00"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestShoreWithAPointOnTheOtherSide(t *testing.T) {
	cfg := detectorOptions()
	cfg.StaypointMinDurationMinutes, cfg.BoatEnabled, cfg.BoatMinContinuousWaterDistanceMeters = 10, true, 300
	points := []Point{seen("18:17:41", 51.529005, -0.146916, 2), seen("18:19:11", 51.527381, -0.146174, 6), seen("18:21:43", 51.524925, -0.144221, 9),
		seen("18:24:43", 51.521541, -0.141088, 9), seen("18:28:11", 51.517881, -0.137933, 10), seen("18:31:11", 51.514735, -0.133490, 6),
		seen("18:32:41", 51.514557, -0.133230, 0), seen("18:34:11", 51.514158, -0.133362, 8), seen("18:35:41", 51.513263, -0.133420, 1),
		seen("18:38:41", 51.512932, -0.131701, 4), seen("18:41:41", 51.512799, -0.128577, 5), seen("18:44:41", 51.512350, -0.125131, 4)}
	for i := range points {
		points[i].Surface = onLand
		if i < 6 || i == 7 {
			points[i].Surface = onWater
		}
	}
	if got, want := told(eventsOf(cfg, points...)), "trip 18:17:41-18:31:11, trip 18:31:11-18:44:41"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Trackers often send nothing during a stop, and report the speed of the drive before and after it.
func TestStopBetweenTwoPoints(t *testing.T) {
	day := func(north float64, minutes int, speed float64) []Point {
		later := func(more int) string { return fmt.Sprintf("09:%02d", 16+minutes+more) }
		return []Point{seen("09:00", 40.70, -74, 0), seen("09:05", 40.70, -74, 0), seen("09:12", 40.70, -74, 0), seen("09:13", 40.71, -74, 15), seen("09:14", 40.72, -74, 15),
			seen("09:15", 40.73, -74, 15), seen("09:16", 40.74, -74, speed), seen(later(0), 40.74+north, -74, speed), seen(later(1), 40.76, -74, 15), seen(later(2), 40.77, -74, 15)}
	}
	for name, c := range map[string]struct {
		points []Point
		radius int
		code   string // how the stay at 09:16 begins, or "" when there is none
	}{
		"with the speed of the drive": {day(0.0002, 20, 15), 100, "SPARSE_STOP"},
		"with slow points":            {day(0.0002, 20, 0), 100, "ARRIVAL"},
		"too fast for a stop":         {day(0.0072, 10, 15), 900, ""},
		"too short for a stay":        {day(0.0002, 5, 15), 100, ""},
	} {
		cfg := detectorOptions()
		cfg.StaypointRadiusMeters = c.radius
		events := eventsOf(cfg, c.points...)
		i := slices.IndexFunc(events, func(e *Event) bool { return e.Kind == Stay && clockOf(e.Start) == "09:16:00" })
		if c.code == "" || i < 0 {
			if (i < 0) != (c.code == "") {
				t.Errorf("%s: %s", name, told(events))
			}
			continue
		}
		stop := events[i]
		if stop.Explanation.Start.Code != c.code || clockOf(stop.End) != "09:36:00" || !hasNote(stop, "CONFIRMED") || stop.Explanation.End.Code != "MOVED_AWAY" {
			t.Errorf("%s: until %s, %+v", name, clockOf(stop.End), stop.Explanation)
		}
		if text := fmt.Sprint(stop.Explanation.Start); !strings.Contains(text, "1200") {
			t.Errorf("%s: it does not tell how long: %s", name, text)
		}
	}
}

func TestFindStop(t *testing.T) {
	drive := []Point{seen("10:00", 40.7120, -74.0100, 9), seen("10:10", 40.7130, -74.0080, 11), seen("10:20", 40.7140, -74.0060, 10)}
	stop := func(speed float64, clocks ...string) (points []Point) {
		for i, c := range clocks {
			points = append(points, seen(c, 40.71480+float64(i)*0.00001, -74.00580, speed))
		}
		return points
	}
	slowly := func(clocks ...string) (points []Point) { // about 78 m from one to the next
		for i, c := range clocks {
			points = append(points, seen(c, 40.7140+float64(i)*0.0007, -74.0060, 1))
		}
		return points
	}
	var every5s []string
	for s := range 14 {
		every5s = append(every5s, fmt.Sprintf("10:%02d:%02d", 30+s*5/60, s*5%60))
	}
	for name, c := range map[string]struct {
		points []Point
		change func(*timelineconfig.Config)
		at     int // -1: no stop
	}{
		"slow and long enough":             {slices.Concat(drive, stop(0.5, "10:30:00", "10:31:00", "10:31:40")), nil, 3},
		"too short":                        {slices.Concat(drive, stop(0.5, "10:30:00", "10:30:20", "10:30:40")), nil, -1},
		"many points":                      {slices.Concat(drive, stop(0.5, every5s...)), nil, 3},
		"slow, but not in one place":       {slices.Concat(drive[:2], slowly("10:22:00", "10:22:30", "10:23:00", "10:23:30")), nil, 3},
		"slow, but only for a short time":  {slices.Concat(drive[:2], slowly("10:22:00", "10:22:20", "10:22:40")), nil, -1},
		"too few points":                   {slices.Concat(drive[:1], stop(0.5, "10:30", "10:33")), nil, -1},
		"two points, when that is enough":  {slices.Concat(drive[:1], stop(0.5, "10:15", "10:30")), func(c *timelineconfig.Config) { c.TripArrivalMinPoints = 2 }, 1},
		"at the end of a slow walk":        {slowWalk[:13], func(c *timelineconfig.Config) { c.StaypointRadiusMeters = 50 }, 10},
		"faster than the limit, in km/h":   {slices.Concat(drive, stop(3, "10:30:00", "10:31:00", "10:31:40")), func(c *timelineconfig.Config) { c.StaypointVelocityThreshold = 9 }, -1},
		"below the limit of 9 km/h":        {slices.Concat(drive, stop(2.5, "10:30:00", "10:31:00", "10:31:40")), func(c *timelineconfig.Config) { c.StaypointVelocityThreshold = 9 }, 3},
		"the last point is moving already": {slices.Concat(drive, stop(0.5, "10:30:00", "10:31:00", "10:31:40"), drive[:1]), nil, -1},
	} {
		cfg := detectorOptions()
		cfg.StaypointRadiusMeters = 80
		if c.change != nil {
			c.change(cfg)
		}
		d := NewDetector(cfg, nil)
		d.points = c.points
		if at, stopped := d.findStop(); stopped != (c.at >= 0) || stopped && at != c.at {
			t.Errorf("%s: %d %v, want %d", name, at, stopped, c.at)
		}
	}
}

func TestSparseStop(t *testing.T) {
	for name, c := range map[string]struct {
		a, b   Point
		radius int
		want   bool
	}{
		"after the time of a stay": {seen("09:34:47", 40.71480, -74.00580, 6.4), seen("09:50:06", 40.71500, -74.00600, 8.9), 80, true},
		"before":                   {seen("09:00:00", 40.71480, -74.00580, 6), seen("09:06:59", 40.71480, -74.00580, 6), 80, false},
		"110 m away":               {seen("09:00:00", 40.71480, -74.00580, 6), seen("10:00:00", 40.71580, -74.00580, 6), 80, false},
		"at 4.7 km/h":              {seen("09:00:00", 40.71480, -74.00580, 6), seen("09:10:00", 40.72180, -74.00580, 6), 900, false},
	} {
		cfg := detectorOptions()
		cfg.StaypointRadiusMeters = c.radius
		d := NewDetector(cfg, nil)
		if reason, stopped := d.sparseStop(&c.a, &c.b); stopped != c.want {
			t.Errorf("%s: %v %v", name, stopped, reason)
		}
	}
}

// What a time without points becomes depends on what was going on before it.
func TestLongTimesWithoutPoints(t *testing.T) {
	const lat, lon = 40.7128, -74.0060
	excursion := []Point{seen("20:00:00", 40.71375, lon, 0), seen("20:00:30", 40.71335, lon, 0), seen("20:01:00", 40.71300, lon, 0), seen("20:01:30", 40.71292, lon, 0)}
	home := []Point{seen("17:35", 40.7120, -74.0100, 10), seen("17:40", 40.7130, -74.0080, 12), seen("17:50", 40.7145, -74.0060, 11), seen("17:57:06", 40.71510, -74.00580, 0.7),
		seen("17:57:26", 40.71500, -74.00576, 0.5), seen("17:57:46", 40.71492, -74.00574, 0.6), seen("17:57:57", 40.71486, -74.00572, 0.4)}
	ferry := []Point{seen("05:59:58", 51.8582276, 1.1342692, 6), seen("08:07:50", 51.8593500, 1.1451401, 0.4), seen("14:25:22", 51.8585587, 1.1383040, 0.5)}
	off := func(c *timelineconfig.Config) { c.GapStayInferenceEnabled = false }
	radius := func(m int) func(*timelineconfig.Config) {
		return func(c *timelineconfig.Config) { c.StaypointRadiusMeters = m }
	}
	hours := func(h int) func(*timelineconfig.Config) {
		return func(c *timelineconfig.Config) { c.GapStayInferenceMaxGapHours = h }
	}
	home1, night := seen("20:00", lat, lon, 0), seen("32:00", lat, lon, 0)
	for name, c := range map[string]struct {
		mode   mode
		before []Point
		next   Point
		change func(*timelineconfig.Config)
		want   string // the events that are finished, and what goes on from when
	}{
		"a short time":                      {possibleStay, []Point{seen("10:00", lat, lon, 0)}, seen("10:05", lat, lon, 0), nil, "a stay since 10:00:00"},
		"nothing is assumed":                {possibleStay, []Point{seen("10:00", lat, lon, 0)}, seen("14:00", lat, lon, 0), off, "stay 10:00:00-10:00:00, gap 10:00:00-14:00:00, nothing"},
		"a night at one place":              {possibleStay, []Point{home1}, night, nil, "a stay since 20:00:00"},
		"a night after a longer stay":       {confirmedStay, []Point{seen("18:00", lat, lon, 0), seen("18:10", lat, lon, 0)}, seen("32:00", 40.7129, -74.0061, 0), nil, "a stay since 18:00:00"},
		"in another city":                   {possibleStay, []Point{home1}, seen("32:00", 34.0522, -118.2437, 0), nil, "stay 20:00:00-20:00:00, gap 20:00:00-32:00:00, nothing"},
		"a little too far away":             {possibleStay, []Point{home1}, seen("32:00", 40.7133, lon, 0), nil, "stay 20:00:00-20:00:00, gap 20:00:00-32:00:00, nothing"},
		"two days":                          {possibleStay, []Point{seen("10:00", lat, lon, 0)}, seen("58:00", lat, lon, 0), hours(12), "stay 10:00:00-10:00:00, gap 10:00:00-58:00:00, nothing"},
		"as long as allowed":                {possibleStay, []Point{home1}, night, hours(24), "a stay since 20:00:00"},
		"before anything is known":          {nothing, []Point{home1}, night, nil, "gap 20:00:00-32:00:00, nothing"},
		"during a trip":                     {inTrip, []Point{home1}, night, nil, "trip 20:00:00-20:00:00, gap 20:00:00-32:00:00, nothing"},
		"a short walk around the place":     {inTrip, excursion, seen("32:00", 40.71284, lon, 0), radius(80), "a stay since 20:00:30"},
		"a long walk around the place":      {inTrip, []Point{seen("20:00", 40.71310, lon, 0), seen("20:45", 40.71292, lon, 0)}, seen("32:00", 40.71284, lon, 0), radius(80), "trip 20:00:00-20:45:00, gap 20:45:00-32:00:00, nothing"},
		"arrived just before":               {inTrip, home, seen("34:03:03", 40.71482, -74.00570, 0), radius(80), "trip 17:35:00-17:50:00, a stay since 17:57:06"},
		"arrived, but moving afterwards":    {inTrip, home[3:], seen("34:03:03", 40.71482, -74.00570, 6), func(c *timelineconfig.Config) { c.StaypointRadiusMeters, c.GapStays.ExcursionRadius = 80, 0 }, "trip 17:57:06-17:57:57, gap 17:57:57-34:03:03, nothing"},
		"not far, for hours":                {inTrip, ferry[:2], ferry[2], nil, "trip 05:59:58-08:07:50, stay 08:07:50-14:25:22, nothing"},
		"not far, but a gap must be longer": {inTrip, ferry[:2], ferry[2], func(c *timelineconfig.Config) { c.DataGapThresholdSeconds = 28800 }, "a trip since 05:59:58"},
		"not far, for one hour":             {inTrip, []Point{seen("10:00", lat, -74.0060, 8), seen("10:45", lat, -73.9985, 8)}, seen("11:55", lat, -73.9910, 8), nil, "trip 10:00:00-10:45:00, gap 10:45:00-11:55:00, nothing"},
		"not far, after a stay":             {possibleStay, []Point{seen("08:00", lat, lon, 0)}, seen("14:30", 40.7180, lon, 0), nil, "stay 08:00:00-08:00:00, gap 08:00:00-14:30:00, nothing"},
		"far away, during a trip":           {inTrip, []Point{seen("08:00", lat, lon, 0.4), seen("08:10", 40.7130, lon, 0.4)}, seen("14:30", 40.8120, lon, 0.4), nil, "trip 08:00:00-08:10:00, gap 08:10:00-14:30:00, nothing"},
	} {
		cfg := detectorOptions()
		cfg.GapStayInferenceEnabled = true
		cfg.GapStays = gapOptions().GapStays
		if c.change != nil {
			c.change(cfg)
		}
		d := NewDetector(cfg, nil)
		d.begin(c.mode, reason("FIRST_POINT"), c.before...)
		d.last, d.hasLast = c.before[len(c.before)-1], true
		d.checkGap(&c.next)
		got := told(d.events)
		if got != "" {
			got += ", "
		}
		switch d.mode {
		case nothing:
			got += "nothing"
		case inTrip:
			got += "a trip since " + clockOf(d.points[0].Time)
		default:
			got += "a stay since " + clockOf(d.points[0].Time)
		}
		if got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, c.want)
		}
	}
}

// lShape has a corner in the north east that is not part of it.
func lShape() Area {
	return Area{ID: 1, Ring: geo.NewRing([]float64{30, 30.03, 30.03, 30.01, 30.01, 30, 30}, []float64{50, 50, 50.01, 50.01, 50.03, 50.03, 50}), From: math.MinInt64, Till: math.MaxInt64}
}

func TestAreaWithAMissingCorner(t *testing.T) {
	area := lShape()
	for _, c := range []struct {
		lat, lon float64
		want     bool
	}{{50.02, 30.005, true}, {50.02, 30.02, false}, {50.02, 30.01, true}, {50, 30, true}} {
		if got := area.Ring.Covers(c.lat, c.lon); got != c.want {
			t.Errorf("%v %v: %v", c.lat, c.lon, got)
		}
	}

	d := NewDetector(detectorOptions(), []Area{area})
	d.Add(seen("08:00", 50.005, 30.025, 0))
	d.Add(seen("08:10", 50.025, 30.005, 0))
	events := d.Finish()
	// The middle of the two is in the missing corner
	if told(events) != "stay 08:00:00-08:10:00" || events[0].Lat != 50.005 || events[0].Lon != 30.025 || !hasNote(events[0], "FAVORITE_AREA") {
		t.Errorf("got %s at %v %v, %+v", told(events), events[0].Lat, events[0].Lon, events[0].Explanation)
	}
}

func TestStayIsInTheMiddleOfItsPoints(t *testing.T) {
	points := []Point{seen("08:00", 40.7589, -73.9851, 1), seen("08:05", 40.7590, -73.9850, 1), seen("08:10", 40.7588, -73.9852, 1), seen("08:15", 40.7587, -73.9853, 1)}
	points[3].Accuracy = 90 // counts as well: the filter comes before
	cfg := detectorOptions()
	cfg.StaypointRadiusMeters = 100
	events := eventsOf(cfg, points...)
	if told(events) != "stay 08:00:00-08:15:00" || math.Abs(events[0].Lat-40.75885) > 1e-7 || math.Abs(events[0].Lon+73.98515) > 1e-7 || hasNote(events[0], "FAVORITE_AREA") {
		t.Errorf("got %s at %v %v", told(events), events[0].Lat, events[0].Lon)
	}
	if events := eventsOf(cfg); len(events) != 0 {
		t.Errorf("without points: %s", told(events))
	}
}
