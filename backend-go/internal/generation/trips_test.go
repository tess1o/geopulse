package generation

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func joinerOptions(algorithm string) *timelineconfig.Config {
	return &timelineconfig.Config{TripDetectionAlgorithm: algorithm, StaypointRadiusMeters: 100, StaypointMinDurationMinutes: 1, WalkingMaxAvgSpeed: 5, WalkingMaxMaxSpeed: 8,
		CarEnabled: true, CarMinAvgSpeed: 10, CarMinMaxSpeed: 15, ShortDistanceKm: 1}
}

// long is a trip with a distance.
func long(e *Event, meters float64) *Event {
	e.Distance = meters
	return e
}

func TestTripsBetweenStays(t *testing.T) {
	office := func(from, to int) *Event {
		e := stay(from, to, "Office")
		e.Lat, e.Lon = 1.1, 1.2
		return e
	}
	both := []string{"single", "multiple"}
	multiple := both[1:]
	for name, c := range map[string]struct {
		algorithms []string
		events     []*Event
		minStay    int // minutes
		want       string
	}{
		"a gap divides trips":                   {both, []*Event{long(trip(0, 10, Unknown), 1000), gap(10, 60), long(trip(60, 75, Unknown), 1500)}, 1, "trip 0-10 UNKNOWN, gap 10-60, trip 60-75 UNKNOWN"},
		"two stays at one place":                {both, []*Event{stay(0, 30, "Home"), stay(30, 75, "Home")}, 1, "stay 0-30 Home, stay 30-75 Home"},
		"two stays at different places":         {both, []*Event{stay(0, 30, "Home"), office(45, 90)}, 1, "stay 0-30 Home, trip 30-45 CAR, stay 45-90 Office"},
		"a trip before the first stay":          {both, []*Event{long(trip(0, 60, Unknown), 12000), stay(110, 122, "First")}, 1, "trip 0-60 UNKNOWN, stay 110-122 First"},
		"two trips before the first stay":       {multiple, []*Event{long(trip(0, 30, Walk), 6000), long(trip(30, 65, Car), 12000), stay(110, 122, "First")}, 1, "trip 0-30 WALK, trip 30-65 CAR, stay 110-122 First"},
		"from a boat on foot":                   {multiple, []*Event{stay(0, 10, "Dock"), long(trip(19, 28, Boat), 1478), long(trip(31, 45, Walk), 851), stay(50, 60, "City")}, 1, "stay 0-10 Dock, trip 19-28 BOAT, trip 31-45 WALK, stay 50-60 City"},
		"on foot to a boat":                     {multiple, []*Event{stay(0, 5, "City"), long(trip(5, 13, Walk), 700), long(trip(13, 31, Boat), 2200), stay(35, 45, "Dock")}, 1, "stay 0-5 City, trip 5-13 WALK, trip 13-31 BOAT, stay 35-45 Dock"},
		"a moment on a boat":                    {multiple, []*Event{stay(0, 5, "Park"), long(trip(5, 15, Walk), 800), long(trip(15, 16, Boat), 40), long(trip(16, 26, Walk), 820), stay(30, 40, "Center")}, 1, "stay 0-5 Park, trip 5-26 WALK, stay 30-40 Center"},
		"on foot to a car":                      {multiple, []*Event{stay(0, 10, "Home"), long(trip(10, 22, Walk), 900), long(trip(22, 42, Car), 8000), stay(60, 70, "Office")}, 1, "stay 0-10 Home, trip 10-22 WALK, trip 22-42 CAR, stay 60-70 Office"},
		"by bicycle to a car":                   {multiple, []*Event{stay(0, 5, "Start"), long(trip(7, 16, Bicycle), 3361), long(trip(20, 30, Car), 7883), stay(35, 45, "End")}, 1, "stay 0-5 Start, trip 7-16 BICYCLE, trip 20-30 CAR, stay 35-45 End"},
		"a stop in the traffic":                 {multiple, []*Event{stay(0, 5, "Start"), long(trip(6, 14, Car), 5000), long(trip(17, 27, Car), 7000), stay(35, 45, "End")}, 1, "stay 0-5 Start, trip 6-27 CAR, stay 35-45 End"},
		"a short leg at the end":                {multiple, []*Event{long(trip(0, 9, Bicycle), 3455.6), long(trip(9, 60, Car), 8803.5)}, 10, "trip 0-9 BICYCLE, trip 9-60 CAR"},
		"a short trip before a gap":             {both, []*Event{stay(0, 5, "Start"), long(trip(6, 9, Unknown), 1900), gap(9, 395)}, 7, "stay 0-5 Start, trip 6-9 UNKNOWN, gap 9-395"},
		"a gap on the way home (issue #627)":    {both, []*Event{office(0, 10), long(trip(340, 351, Car), 6610), gap(351, 764), stay(764, 774, "Home")}, 1, "stay 0-10 Office, trip 340-351 CAR, gap 351-764, stay 764-774 Home"},
		"a gap between stays":                   {both, []*Event{office(0, 10), gap(10, 764), stay(764, 774, "Home")}, 1, "stay 0-10 Office, gap 10-764, stay 764-774 Home"},
		"change of transport, one trip desired": {both[:1], []*Event{stay(0, 10, "Home"), long(trip(10, 22, Walk), 900), long(trip(22, 42, Car), 8000), stay(60, 70, "Office")}, 1, "stay 0-10 Home, trip 10-42 CAR, stay 60-70 Office"},
	} {
		for _, algorithm := range c.algorithms {
			cfg := joinerOptions(algorithm)
			cfg.StaypointMinDurationMinutes = c.minStay
			var events []*Event
			for _, e := range c.events {
				events = append(events, e.copy())
			}
			got, err := newTripJoiner(newOptions(cfg), nil).process(events)
			if err != nil || draw(got) != c.want {
				t.Errorf("%s, %s:\ngot  %s\nwant %s (%v)", name, algorithm, draw(got), c.want, err)
			}
		}
	}
}

// Joined trips are measured again with all their points, so nothing that was known about them is lost.
func TestJoinedTripsKeepWhatWasMeasured(t *testing.T) {
	cfg := boatOptions().Config
	cfg.TripDetectionAlgorithm, cfg.StaypointMinDurationMinutes = "multiple", 1
	cfg.BoatMinWaterDistanceMeters, cfg.BoatMinContinuousWaterDistanceMeters = 500, 500
	reads := 0
	points := func(from, to Micros) (points []Point, err error) {
		reads++
		for i := range 4 {
			if p := (Point{Time: at(15 + 8*i), Lon: 30 + 0.01*float64(i), Speed: 2, Accuracy: 5, Surface: onWater}); p.Time >= from && p.Time <= to {
				points = append(points, p)
			}
		}
		return points, nil
	}
	part := func(from, to int) *Event {
		e := long(trip(from, to, Boat), 1200)
		e.Speed = SpeedStats{Known: true, Avg: 2, Max: 3, Variance: 0.1}
		return e
	}
	got, err := newTripJoiner(newOptions(cfg), points).process([]*Event{stay(0, 10, "Dock"), part(15, 27), part(27, 39), stay(45, 55, "Harbor")})
	if want := "stay 0-10 Dock, trip 15-39 BOAT, stay 45-55 Harbor"; err != nil || draw(got) != want || reads != 1 || got[1].Water == nil {
		t.Errorf("got %s after reading %d times: %v", draw(got), reads, err)
	}
}

func favoriteStay(from, to int, id int64, lat, lon float64) *Event {
	e := stay(from, to, fmt.Sprint(id))
	e.Lat, e.Lon, e.Place.FavoriteID = lat, lon, id
	return e
}

func TestTripsMeetTheFavoritesTheyConnect(t *testing.T) {
	boat, walk := trip(20, 30, Boat), trip(30, 45, Walk)
	snapTrips([]*Event{favoriteStay(0, 15, 1, 51.53, -0.148), boat, walk, favoriteStay(50, 65, 2, 51.512, -0.124)})
	if boat.Lat != 51.53 || boat.Lon != -0.148 || boat.EndLat != 2 || walk.Lat != 1 || walk.EndLat != 51.512 || walk.EndLon != -0.124 {
		t.Errorf("boat %+v\nwalk %+v", boat, walk)
	}
}

// snapSlowly looks at all pairs. It is what snapTrips must do faster.
func snapSlowly(events []*Event) {
	stays := keep(events, func(e *Event) bool { return e.Kind == Stay })
	trips := keep(events, func(e *Event) bool { return e.Kind == Trip })
	nearest := func(gap func(*Event) Micros) (found *Event) {
		var least int64
		for _, s := range stays {
			if g := gap(s); g >= 0 && (found == nil || g.Seconds() < least) {
				found, least = s, g.Seconds()
			}
		}
		return found
	}
	other := func(from, to Micros, except *Event) bool {
		return to > from && slices.ContainsFunc(trips, func(t *Event) bool { return t != except && t.Start < to && t.End > from })
	}
	for _, t := range trips {
		if t.route() != nil {
			continue
		}
		if s := nearest(func(s *Event) Micros { return t.Start - s.End }); s != nil && s.Place.FavoriteID != 0 && !other(s.End, t.Start, t) {
			t.Lat, t.Lon = s.Lat, s.Lon
		}
		// Java rounds the time after a trip up, because it is the negative one
		if s := nearest(func(s *Event) Micros {
			if s.Start < t.End {
				return -1
			}
			return s.Start - t.End + second - 1
		}); s != nil && s.Place.FavoriteID != 0 && !other(t.End, s.Start, t) {
			t.EndLat, t.EndLon = s.Lat, s.Lon
		}
	}
}

func TestSnappingLikeWithAllPairs(t *testing.T) {
	ends := func(events []*Event) (all []string) {
		for _, e := range events {
			if e.Kind == Trip {
				all = append(all, fmt.Sprint(e.Lat, e.Lon, e.EndLat, e.EndLon))
			}
		}
		return all
	}
	for seed := range int64(300) {
		r := rand.New(rand.NewSource(seed))
		var events []*Event
		for range 2 + r.Intn(25) { // they overlap, touch and leave gaps
			start := at(0) + Micros(r.Intn(4*3600))*second + Micros(r.Intn(3))*400_000
			length := Micros(0)
			if r.Intn(4) > 0 {
				length = Micros(1+r.Intn(3600)) * second
			}
			e := &Event{Kind: Stay, Start: start, End: start + length, Lat: r.Float64(), Lon: r.Float64()}
			if r.Intn(2) == 0 {
				e.Place.FavoriteID = int64(r.Intn(4))
			} else {
				e.Kind, e.EndLat, e.EndLon = Trip, r.Float64(), r.Float64()
				if r.Intn(8) == 0 {
					e.setRoute(Route{waypoint(r.Float64(), 0), waypoint(0, 1)})
				}
			}
			events = append(events, e)
		}
		slices.SortStableFunc(events, byTime) // as they are when trips are snapped
		slow := make([]*Event, len(events))
		for i, e := range events {
			slow[i] = e.copy()
		}
		snapSlowly(slow)
		snapTrips(events)
		if got, want := ends(events), ends(slow); !slices.Equal(got, want) {
			t.Fatalf("seed %d:\ngot  %v\nwant %v", seed, got, want)
		}
	}
}

// years is a timeline of a stay and a trip every two hours.
func years(days int) (events []*Event) {
	for i := range days {
		home := stay(i*120, i*120+90, "Home")
		home.Place.FavoriteID = int64(i % 2)
		events = append(events, home, trip(i*120+90, i*120+120, Car))
	}
	return events
}

// Neither snapping nor corrections may take a time that grows with the square of the number of events.
func TestLongTimelines(t *testing.T) {
	const days, corrections = 20_000, 1000
	begin := time.Now()
	snapTrips(years(days))
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("snapping took %v", took)
	}

	var edits []*Edit
	for i := range corrections {
		start := i * days / corrections * 120
		switch id := int64(i + 1); i % 3 {
		case 0:
			edits = append(edits, edit(id, SetVisitName, start, start+90, Payload{VisitName: new("Visit")}))
		case 1:
			edits = append(edits, edit(id, SetMovementType, start+90, start+120, Payload{MovementType: Walk}))
		default:
			edits = append(edits, edit(id, ForceStay, start+100, start+110, Payload{PlaceRef: PlaceRef{LocationName: new("Bakery")}}))
		}
	}
	begin = time.Now()
	folded, err := applyEdits(years(days), edits, func(*Event, Micros, Micros) error { return nil })
	if err != nil || len(folded.Unapplied) != 0 || len(folded.Applied) != corrections || len(folded.Events) != 2*days+2*(corrections/3) {
		t.Errorf("%d events, %d corrections apply and %d do not (%v)", len(folded.Events), len(folded.Applied), len(folded.Unapplied), err)
	}
	if took := time.Since(begin); took > 20*time.Second {
		t.Errorf("the corrections took %v", took)
	}
}
