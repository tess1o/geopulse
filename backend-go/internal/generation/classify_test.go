package generation

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func known(v float64) pg.Float { return pg.Float{V: v, Valid: true} }

// The cases are those of the Java backend, some of them from reports of users.
func TestTypesOfTrips(t *testing.T) {
	with := map[string]func(c *timelineconfig.Config){
		"bike": func(c *timelineconfig.Config) {
			c.BicycleEnabled, c.BicycleMinAvgSpeed, c.BicycleMaxAvgSpeed, c.BicycleMaxMaxSpeed = true, 8, 25, 35
		},
		"fast bike": func(c *timelineconfig.Config) {
			c.BicycleEnabled, c.BicycleMinAvgSpeed, c.BicycleMaxAvgSpeed, c.BicycleMaxMaxSpeed = true, 8, 35, 50
		},
		"run": func(c *timelineconfig.Config) {
			c.RunningEnabled, c.RunningMinAvgSpeed, c.RunningMaxAvgSpeed, c.RunningMaxMaxSpeed = true, 7, 14, 18
		},
		"train": func(c *timelineconfig.Config) {
			c.TrainEnabled, c.TrainMinAvgSpeed, c.TrainMaxAvgSpeed, c.TrainMinMaxSpeed, c.TrainMaxMaxSpeed, c.TrainMaxSpeedVariance = true, 30, 150, 80, 180, 15
		},
		"wide train": func(c *timelineconfig.Config) {
			c.TrainEnabled, c.TrainMinAvgSpeed, c.TrainMaxAvgSpeed, c.TrainMinMaxSpeed, c.TrainMaxMaxSpeed, c.TrainMaxSpeedVariance = true, 50, 200, 80, 250, 15
		},
		"flight": func(c *timelineconfig.Config) {
			c.FlightEnabled, c.FlightMinAvgSpeed, c.FlightMinMaxSpeed = true, 400, 500
		},
		"light plane": func(c *timelineconfig.Config) {
			c.FlightEnabled, c.FlightMinAvgSpeed, c.FlightMinMaxSpeed = true, 100, 150
		},
		"from 5 km":   func(c *timelineconfig.Config) { c.FlightMinDistanceKm = 5 },
		"from 50 km":  func(c *timelineconfig.Config) { c.FlightMinDistanceKm = 50 },
		"from 200 km": func(c *timelineconfig.Config) { c.FlightMinDistanceKm = 200 },
		"glider": func(c *timelineconfig.Config) {
			c.FlightEnabled, c.FlightMinAvgSpeed, c.FlightMinMaxSpeed, c.FlightAltitudeMinHeightMeters, c.FlightAltitudeMinVerticalSpeed = true, 350, 500, 300, 1.2
		},
		"altitude":      func(c *timelineconfig.Config) { c.FlightAltitudeDetectionEnabled = true },
		"high altitude": func(c *timelineconfig.Config) { c.FlightAltitudeMinHeightMeters = 2000 },
		"no flight":     func(c *timelineconfig.Config) { c.FlightEnabled = false },
		"boat": func(c *timelineconfig.Config) {
			c.BoatEnabled, c.BoatMinWaterRatio, c.BoatMinWaterDistanceMeters, c.BoatMinContinuousWaterDistanceMeters, c.BoatMaxPlausibleSpeed = true, 0.6, 2000, 1000, 120
		},
		"no car":            func(c *timelineconfig.Config) { c.CarEnabled = false },
		"motorcycle":        func(c *timelineconfig.Config) { c.MotorcycleEnabled = true },
		"bus":               func(c *timelineconfig.Config) { c.PublicTransportationEnabled = true },
		"prefer motorcycle": func(c *timelineconfig.Config) { c.PreferredMotorizedType = "MOTORCYCLE" }, "prefer car": func(c *timelineconfig.Config) { c.PreferredMotorizedType = "CAR" },
		"prefer bus": func(c *timelineconfig.Config) { c.PreferredMotorizedType = "PUBLIC_TRANSPORT" }, "car from 30": func(c *timelineconfig.Config) { c.CarMinAvgSpeed = 30 },
	}
	unknown := math.NaN() // no speeds were recorded
	var (
		glider = &AltitudeStats{Height: known(1400), VerticalSpeed: known(2.2)}
		lake   = &WaterStats{Samples: 20, Distance: 4500, Ratio: 0.9, Longest: 2500}
	)
	for _, c := range []struct {
		name, options              string
		average, highest, variance float64 // km/h
		minutes, meters            float64
		altitude                   *AltitudeStats
		water                      *WaterStats
		want                       TripType
	}{
		{"nothing", "", unknown, 0, 0, 0, 0, nil, nil, Unknown},
		{"car without speeds, 21 km/h", "", unknown, 0, 0, 30, 10_500, nil, nil, Car},
		{"car without speeds, 50 km/h", "", unknown, 0, 0, 60, 50_000, nil, nil, Car},
		{"no car without speeds", "no car", unknown, 0, 0, 30, 10_500, nil, nil, Unknown},
		{"walk without speeds, 3.6 km/h", "", unknown, 0, 0, 10, 600, nil, nil, Walk},
		{"walk without speeds, 3 km/h", "", unknown, 0, 0, 60, 3000, nil, nil, Walk},

		{"no car", "no car", 40, 65, 18, 25, 16_500, nil, nil, Unknown},
		{"only motorcycle", "no car, motorcycle, prefer car", 40, 65, 18, 25, 16_500, nil, nil, Motorcycle},
		{"motorcycle is preferred", "motorcycle, bus, prefer motorcycle", 40, 65, 18, 25, 16_500, nil, nil, Motorcycle},
		{"car is preferred", "motorcycle, bus, prefer car", 40, 65, 18, 25, 16_500, nil, nil, Car},
		{"only bus", "no car, bus, prefer car", 40, 65, 18, 25, 16_500, nil, nil, PublicTransport},
		{"bus is preferred", "motorcycle, bus, prefer bus", 40, 65, 18, 25, 16_500, nil, nil, PublicTransport},
		{"bus is preferred, but off", "no car, motorcycle, prefer bus", 40, 65, 18, 25, 16_500, nil, nil, Motorcycle},

		{"bike, but off", "", 15, 25, 12, 30, 7500, nil, nil, Car},
		{"bike", "bike", 15, 25, 12, 30, 7500, nil, nil, Bicycle},
		{"too fast for a bike", "bike", 28, 33, 8, 20, 9000, nil, nil, Car},
		{"once too fast for a bike", "bike", 22, 38, 10, 15, 5500, nil, nil, Car},
		{"runner, only bike is on", "bike", 12, 14, 5, 20, 4000, nil, nil, Bicycle},
		{"run", "run", 12, 14, 5, 20, 4000, nil, nil, Running},
		{"run, but off", "", 12, 14, 5, 20, 4000, nil, nil, Car},
		{"fast walk", "run", 5.5, 7.5, 3, 15, 1400, nil, nil, Walk},
		{"too fast for a run", "run", 15, 17, 6, 10, 2500, nil, nil, Car},
		{"once too fast for a run", "run", 13, 20, 7, 12, 2600, nil, nil, Car},
		{"bike or run", "bike, run", 12, 14, 5, 20, 4000, nil, nil, Bicycle},
		{"slow run", "bike, run", 7.5, 9, 4, 25, 3100, nil, nil, Running},

		{"train, but off", "", 80, 100, 8, 60, 80_000, nil, nil, Car},
		{"train", "train", 80, 120, 8, 60, 80_000, nil, nil, Train},
		{"highway", "train", 80, 120, 28, 45, 60_000, nil, nil, Car},
		{"only at the station", "train", 15, 25, 5, 10, 2500, nil, nil, Car},
		{"fast train", "train", 150, 175, 10, 120, 300_000, nil, nil, Train},
		{"train without speeds", "wide train, flight", unknown, 0, 0, 150, 250_000, nil, nil, Train},
		{"800 km in 8 hours", "wide train", unknown, 0, 0, 480, 800_000, nil, nil, Train},

		{"flight, but off", "", 450, 850, 200, 120, 900_000, nil, nil, Car},
		{"long flight", "flight", 850, 900, 120, 480, 6_800_000, nil, nil, Flight},
		{"long way to the runway", "flight", 350, 750, 200, 90, 52_500, nil, nil, Flight},
		{"neither fast enough", "flight", 220, 450, 150, 120, 44_000, nil, nil, Car},
		{"short flight", "flight", 420, 650, 180, 45, 31_500, nil, nil, Flight},
		{"light plane", "light plane", 120, 180, 20, 10, 20_000, nil, nil, Flight},
		{"jump of a car", "light plane", 45, 200, 30, 4, 3000, nil, nil, Flight},
		{"jump of a car, flights from 5 km", "light plane, from 5 km", 45, 200, 30, 4, 3000, nil, nil, Car},
		{"flight of 5 km", "light plane, from 5 km", 150, 200, 30, 2, 5000, nil, nil, Flight},
		{"long flight, flights from 50 km", "flight, from 50 km", 850, 900, 120, 480, 6_800_000, nil, nil, Flight},
		{"flight or train", "flight, train", 140, 600, 100, 120, 280_000, nil, nil, Flight},
		{"900 km/h", "flight", 250 * 3.6, 260 * 3.6, 120, 60, 900_000, nil, nil, Flight},
		{"1199 km/h", "flight", 332.5 * 3.6, 333 * 3.6, 50, 60, 1_199_000, nil, nil, Flight},
		{"1201 km/h", "flight", 333.6 * 3.6, 334 * 3.6, 50, 60, 1_201_000, nil, nil, Unknown},
		{"14,238 km/h", "flight", 0.3467 * 3.6, 1.0402 * 3.6, 0.24, 4.5, 1_068_059, nil, nil, Unknown},
		{"1000 km in 20 hours", "flight", unknown, 0, 0, 1200, 1_000_000, nil, nil, Car},
		{"1000 km in 6 hours", "flight", unknown, 0, 0, 366, 1_000_000, nil, nil, Flight},
		{"700 km in 7 hours", "flight", unknown, 0, 0, 400, 700_000, nil, nil, Car},
		{"1800 km in 11 hours", "flight", unknown, 0, 0, 660, 1_800_000, nil, nil, Flight},
		{"380 km in 4 hours", "flight", unknown, 0, 0, 240, 380_000, nil, nil, Car},
		{"450 km in 3 hours", "flight", unknown, 0, 0, 180, 450_000, nil, nil, Flight},

		{"walk with noise", "bike", 3.1667 * 3.6, 8.0556 * 3.6, 12.086, 718.0 / 60, 999, nil, nil, Walk},
		{"car in traffic", "bike", 9.047 * 3.6, 13.611 * 3.6, 11.618, 687.0 / 60, 2282, nil, nil, Car},
		{"bus after changing", "fast bike, car from 30", 21.458650306748435, 71.64, 43.293427678873854, 3010.0 / 60, 8803, nil, nil, Car},
		{"short trip with noise", "fast bike", 10.8, 71.64, 33.89333333333333, 400.0 / 60, 375, nil, nil, Walk},
		{"the speeds can be believed", "bike", 4.2 * 3.6, 6 * 3.6, 8, 10, 2500, nil, nil, Bicycle},
		{"twice the way", "bike", 3.33 * 3.6, 5 * 3.6, 8, 10, 1000, nil, nil, Bicycle},
		{"more than twice the way", "bike", 3.75 * 3.6, 5 * 3.6, 8, 10, 1000, nil, nil, Car},
		{"walk with one jump", "", 0.9841269841269843 * 3.6, 10.833333333333334 * 3.6, 2.93, 2346.0 / 60, 1325, nil, nil, Walk},
		{"five times the average", "", 1 * 3.6, 5 * 3.6, 3, 10, 600, nil, nil, Car},
		{"more than five times the average", "", 1 * 3.6, 5.1 * 3.6, 3, 10, 600, nil, nil, Walk},

		{"all on: walk", "flight, train, bike", 4, 6, 3, 10, 600, nil, nil, Walk},
		{"all on: bike", "flight, train, bike", 15, 22, 8, 30, 7500, nil, nil, Bicycle},
		{"all on: car", "flight, train, bike", 50, 80, 25, 30, 25_000, nil, nil, Car},
		{"all on: train", "flight, train, bike", 100, 130, 10, 60, 100_000, nil, nil, Train},
		{"all on: flight", "flight, train, bike", 500, 850, 150, 120, 1_000_000, nil, nil, Flight},

		{"boat", "boat", 3, 6, 1, 90, 5000, nil, lake, Boat},
		{"boat, but off", "", 3, 6, 1, 90, 5000, nil, lake, Walk},
		{"flight over the sea", "boat, flight", 700, 850, 20, 60, 700_000, nil, &WaterStats{Samples: 20, Distance: 300_000, Ratio: 0.95, Longest: 250_000}, Flight},
		{"bridge", "boat", 40, 70, 20, 20, 13_000, nil, &WaterStats{Samples: 20, Distance: 300, Ratio: 0.08, Longest: 300}, Car},
		{"nobody knows about water", "boat", 3, 6, 1, 90, 5000, nil, nil, Walk},

		{"glider, altitude is off", "glider", 67, 160, 600, 135, 150_000, glider, nil, Car},
		{"glider", "glider, altitude", 67, 160, 600, 135, 150_000, glider, nil, Flight},
		{"glider, flights are off", "glider, altitude, no flight", 67, 160, 600, 135, 150_000, glider, nil, Car},
		{"over a mountain pass", "glider, altitude", 45, 90, 200, 120, 90_000, &AltitudeStats{Height: known(1200), VerticalSpeed: known(0.6)}, nil, Car},
		{"up and down near the ground", "glider, altitude", 67, 160, 600, 135, 150_000, &AltitudeStats{Height: known(40), VerticalSpeed: known(2)}, nil, Car},
		{"altitude is not known", "glider, altitude", 67, 160, 600, 135, 150_000, nil, nil, Car},
		{"glider, flights from 200 km", "glider, altitude, from 200 km", 67, 160, 600, 135, 150_000, glider, nil, Car},
		{"glider, not high enough", "glider, altitude, high altitude", 67, 160, 600, 135, 150_000, glider, nil, Car},
	} {
		cfg := timelineconfig.Config{CarEnabled: true, CarMinAvgSpeed: 10, CarMinMaxSpeed: 15, WalkingMaxAvgSpeed: 6, WalkingMaxMaxSpeed: 8, ShortDistanceKm: 1}
		for option := range strings.SplitSeq(c.options, ", ") {
			if option != "" {
				with[option](&cfg)
			}
		}
		o := newOptions(&cfg)
		trip := &Event{Kind: Trip, Start: hour, End: hour + Micros(c.minutes*float64(minute)), Distance: c.meters}
		if !math.IsNaN(c.average) {
			trip.Speed = SpeedStats{Known: true, Avg: c.average / 3.6, Max: c.highest / 3.6, Variance: c.variance}
		}
		if c.altitude != nil {
			trip.Altitude = *c.altitude
		}
		trip.Water = c.water
		if got := o.classify(trip); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func parse(text string) float64 {
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		panic(err)
	}
	return v
}

func plain(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// stops reads a list like "Home 60, 2000m 10, Park 60": stays and trips with their minutes.
func stops(text string) (events []*Event) {
	at := hour
	for part := range strings.SplitSeq(text, ", ") {
		var e Event
		name, length, _ := strings.Cut(part, " ")
		minutes := parse(length)
		e.Start, e.End = at, at+Micros(minutes*float64(minute))
		if name == "gap" {
			e.Kind = Gap
		} else if meters, ok := strings.CutSuffix(name, "m"); ok {
			e.Kind, e.Distance = Trip, parse(meters)
		} else {
			e.Kind, e.Place = Stay, Place{Name: name, FavoriteID: int64(name[0])}
		}
		at = e.End
		events = append(events, &e)
	}
	return events
}

func TestStaysAtTheSamePlaceAreJoined(t *testing.T) {
	o := newOptions(&timelineconfig.Config{IsMergeEnabled: true, MergeMaxDistanceMeters: 400, MergeMaxTimeGapMinutes: 3})
	for name, c := range map[string][2]string{
		"other places":             {"Home 60, 2000m 10, Park 60, 2000m 10, Work 30", ""},
		"a moment nearby":          {"Home 60, 2000m 10, Park 60, 200m 2, Park 2, 2000m 10, Home 30", "Home 60, 2000m 10, Park 64, 2000m 10, Home 30"},
		"short, but far":           {"Home 60, 2000m 10, Park 60, 500m 2, Park 60, 2000m 10, Home 30", ""},
		"near, but long":           {"Home 60, 2000m 10, Park 60, 200m 4, Park 60, 2000m 10, Home 30", ""},
		"far and long":             {"Home 60, 2000m 10, Park 60, 500m 5, Park 60, 2000m 10, Home 30", ""},
		"a minute and a half":      {"Park 60, 300m 1.5, Park 60", "Park 121.5"},
		"four minutes":             {"Park 60, 300m 4, Park 60", ""},
		"several in a row":         {"Home 60, 2000m 10, Park 30, 100m 2, Park 15, 100m 1, Park 45, 2000m 10, Home 30", "Home 60, 2000m 10, Park 93, 2000m 10, Home 30"},
		"only the first two":       {"Home 60, 2000m 10, Park 30, 100m 2, Park 15, 900m 10, Mall 60, 900m 10, Park 20, 2000m 10, Home 30", "Home 60, 2000m 10, Park 47, 900m 10, Mall 60, 900m 10, Park 20, 2000m 10, Home 30"},
		"several trips in between": {"Park 30, 100m 1, 100m 1, Park 20", "Park 52"},
		"three trips in between":   {"Home 60, 2000m 10, Park 30, 100m 0.5, 50m 0.5, 80m 1, Park 20, 2000m 10, Home 30", "Home 60, 2000m 10, Park 52, 2000m 10, Home 30"},
		"far, but short":           {"Home 60, 2000m 10, Park 60, 2000m 2, Park 2, 2000m 10, Home 30", ""},
		"near, but 20 minutes":     {"Home 60, 2000m 10, Park 60, 200m 20, Park 2, 2000m 10, Home 30", ""},
		"nothing in between":       {"Home 60, 2000m 10, Work 120, 2000m 10, Home 30, Home 45, 2000m 10, Work 60", "Home 60, 2000m 10, Work 120, 2000m 10, Home 75, 2000m 10, Work 60"},
		"a trip without length":    {"Home 117, 73m 0, Home 62", "Home 179"},
		"no data in between":       {"Home 10, gap 240, Home 10", ""},
		"another place in between": {"Park 30, 100m 1, Work 60, 100m 1, Park 30", ""},
		"one stay":                 {"Home 60", ""},
	} {
		want := c[1]
		if want == "" {
			want = c[0]
		}
		var got []string
		for _, e := range o.mergeStays(stops(c[0])) {
			name := e.Place.Name
			if e.Kind == Gap {
				name = "gap"
			} else if e.Kind == Trip {
				name = plain(e.Distance) + "m"
			}
			got = append(got, name+" "+plain(float64(e.duration())/float64(minute)))
		}
		if text := strings.Join(got, ", "); text != want {
			t.Errorf("%s:\n got %s\nwant %s", name, text, want)
		}
	}
	if got := o.mergeStays(nil); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestAltitudeAtTheThresholds(t *testing.T) {
	o := newOptions(&timelineconfig.Config{CarEnabled: true, CarMinAvgSpeed: 10, CarMinMaxSpeed: 15, WalkingMaxAvgSpeed: 6, WalkingMaxMaxSpeed: 8,
		FlightEnabled: true, FlightMinAvgSpeed: 350, FlightMinMaxSpeed: 500, FlightAltitudeDetectionEnabled: true, FlightAltitudeMinHeightMeters: 300, FlightAltitudeMinVerticalSpeed: 1.2})
	for _, height := range []float64{299.99, 300, 300.01} {
		for _, climb := range []float64{1.1999, 1.2, 1.2001} {
			want := Car
			if height >= 300 && climb >= 1.2 {
				want = Flight
			}
			trip := &Event{Kind: Trip, Start: hour, End: hour + 135*minute, Distance: 150_000, Speed: SpeedStats{Known: true, Avg: 67 / 3.6, Max: 160 / 3.6, Variance: 600},
				Altitude: AltitudeStats{Height: known(height), VerticalSpeed: known(climb)}}
			if got := o.classify(trip); got != want {
				t.Errorf("%v m, %v m/s: got %s", height, climb, got)
			}
		}
	}
}

func TestWaterOfShortTrips(t *testing.T) {
	o := boatOptions()
	way := func(pause Micros, surfaces ...surface) (points []Point) {
		for i, s := range surfaces {
			points = append(points, Point{Time: Micros(i) * pause, Lon: float64(i) * 0.01, Accuracy: 5, Surface: s})
		}
		return points
	}
	lake := way(10*minute, onWater, onWater, onWater)
	if w := o.waterStats(lake); w == nil || w.Ratio != 1 {
		t.Errorf("lake: %+v", w)
	}
	rest := lake[2]
	rest.Time += hour // an hour without moving
	lake = append(lake, rest, Point{Time: rest.Time + 10*minute, Lon: 0.03, Accuracy: 5, Surface: onWater})
	if w := o.waterStats(lake); w == nil || w.Ratio != 1 {
		t.Errorf("lake with a rest: %+v", w)
	}
	// Each step crosses the shore, so half of it counts as water, but none is on water from end to end.
	bridge := o.waterStats(way(2*minute, onLand, onWater, onLand))
	if bridge == nil || math.Abs(bridge.Ratio-0.5) > 1e-4 || bridge.Longest != 0 {
		t.Fatalf("bridge: %+v", bridge)
	}
	if got := o.classify(&Event{End: 4 * minute, Distance: 2224, Speed: SpeedStats{Known: true, Avg: 33 / 3.6, Max: 33 / 3.6, Variance: 1}, Water: bridge}); got == Boat {
		t.Error("a boat drives over the bridge")
	}
	if w := o.waterStats(way(2*minute, unknownSurface, unknownSurface)); w != nil {
		t.Errorf("nobody knows about water: %+v", w)
	}
}
