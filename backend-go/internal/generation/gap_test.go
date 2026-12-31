package generation

import (
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func gapOptions() *timelineconfig.Config {
	return &timelineconfig.Config{GapStayInferenceEnabled: true, GapStayInferenceMaxGapHours: 24, DataGapThresholdSeconds: 10800, DataGapMinDurationSeconds: 1800,
		StaypointRadiusMeters: 100, StaypointMinDurationMinutes: 7, StaypointVelocityThreshold: 12.6, TripArrivalMinPoints: 2, TripArrivalDetectionMinDurationSeconds: 90,
		TripSustainedStopMinDurationSeconds: 60,
		GapStays: config.GapStays{ExcursionTime: 30 * time.Minute, ExcursionRadius: 2, SparseTime: 3 * time.Hour, SparseMinDistance: 150, SparseMaxDistance: 800, SparseMaxSpeed: 1,
			Stationary: true, StationaryTime: 3 * time.Hour, StationaryMaxDistance: 100, StationaryMaxSpeed: 1}}
}

type fix struct {
	at         string
	lat, lon   float64
	metersPerS float64
}

func detect(t *testing.T, cfg *timelineconfig.Config, fixes ...fix) string {
	t.Helper()
	d := NewDetector(cfg, nil)
	var begin Micros
	for i, f := range fixes {
		at, err := time.Parse(time.TimeOnly, f.at)
		if err != nil {
			t.Fatal(err)
		}
		p := Point{Time: Micros(at.UnixMicro()), Lat: f.lat, Lon: f.lon, Speed: f.metersPerS, Accuracy: 10}
		if i == 0 {
			begin = p.Time
		}
		d.Add(p)
	}
	events := d.Finish()
	for _, e := range events { // for draw, which counts minutes from its own beginning
		e.Start, e.End = e.Start-begin+at(0), e.End-begin+at(0)
	}
	return draw(events)
}

func TestStayBetweenTwoSlowPointsHoursApart(t *testing.T) {
	arrival := []fix{{"10:14:34", 42.1935374, 35.5638919, 41.76}, {"10:27:47", 42.1977320, 35.5796580, 5.70}, {"10:27:53", 42.1978710, 35.5797640, 1.10}, {"10:27:59", 42.1978710, 35.5798030, 0.70}}
	// Without a second slow point, so that the stop is not found in another way
	arrival[2].metersPerS = 4
	back := fix{"16:53:52", 42.1978200, 35.5797800, 0}
	away := fix{"16:53:52", 42.2038710, 35.5798030, 0} // 667 m
	const stay, gap = "trip 0-13 UNKNOWN, stay 13-399, stay 399-399", "trip 0-13 UNKNOWN, gap 13-399, stay 399-399"
	for name, c := range map[string]struct {
		last   fix
		change func(*timelineconfig.Config)
		want   string
	}{
		"at the same place":            {back, func(*timelineconfig.Config) {}, stay},
		"the rule is off":              {back, func(c *timelineconfig.Config) { c.GapStays.Stationary = false }, gap},
		"all rules are off":            {back, func(c *timelineconfig.Config) { c.GapStayInferenceEnabled = false }, gap},
		"for a shorter time":           {back, func(c *timelineconfig.Config) { c.GapStays.StationaryTime = 7 * time.Hour }, gap},
		"too far away":                 {away, func(c *timelineconfig.Config) { c.GapStays.SparseMaxDistance = 600 }, gap},
		"far, but with little speed":   {away, func(*timelineconfig.Config) {}, stay},
		"far, and too fast for a stay": {away, func(c *timelineconfig.Config) { c.GapStays.SparseMaxSpeed = 0.05 }, gap},
		"far, for a shorter time":      {away, func(c *timelineconfig.Config) { c.GapStays.SparseTime = 7 * time.Hour }, gap},
		"farther than wanted":          {away, func(c *timelineconfig.Config) { c.GapStays.SparseMinDistance = 700 }, gap},
		"away, but still slow":         {fix{"16:53:52", 42.1978200, 35.5797800, 4}, func(*timelineconfig.Config) {}, gap},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := gapOptions()
			cfg.GapStays.ExcursionRadius = 0.1 // the way to the place is no walk around it
			c.change(cfg)
			if got := detect(t, cfg, append(arrival, c.last)...); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// Somebody leaves for a moment, and then the phone is silent for hours.
func TestShortWalkBeforeAGap(t *testing.T) {
	walk := []fix{{"10:00:00", 42.2, 35.5, 4}, {"10:04:00", 42.2015, 35.5, 4}, {"10:12:00", 42.2, 35.5, 4}, {"15:00:00", 42.2, 35.5, 4}}
	for name, c := range map[string]struct {
		time   time.Duration
		radius float64
		want   string
	}{
		"belongs to the stay": {30 * time.Minute, 2, "stay 0-300"},
		"took too long":       {10 * time.Minute, 2, "trip 0-12 UNKNOWN, gap 12-300, stay 300-300"},
		"went too far":        {30 * time.Minute, 1.5, "trip 0-12 UNKNOWN, gap 12-300, stay 300-300"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := gapOptions()
			cfg.GapStays.ExcursionTime, cfg.GapStays.ExcursionRadius = c.time, c.radius
			if got := detect(t, cfg, walk...); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
