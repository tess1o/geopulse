package generation

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// after applies edits of the time from 0 to 60 and returns the timeline, and which of them had no effect.
func after(t *testing.T, events []*Event, edits ...*Edit) (string, []int64) {
	t.Helper()
	folded, err := applyEdits(events, edits, func(*Event, Micros, Micros) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	var unapplied []int64
	for _, e := range folded.Unapplied {
		unapplied = append(unapplied, e.ID)
	}
	return draw(folded.Events), unapplied
}

func corrected(kind EditKind) *Edit {
	return edit(1, kind, 0, 60, map[EditKind]Payload{
		SetMovementType: {MovementType: Train},
		SetPlace:        {PlaceRef: PlaceRef{LocationName: new("New")}},
		ForceStay:       {PlaceRef: PlaceRef{LocationName: new("New"), Latitude: new(0.0), Longitude: new(0.0)}},
		SetVisitName:    {VisitName: new("Label")},
		SetTimes:        {Start: at(5), End: at(55)},
		SetRoute:        {Waypoints: []Waypoint{waypoint(0, 0), waypoint(0, 0.5), waypoint(0, 1)}},
		SplitStay:       {SplitAt: at(30), RightLocationName: new("New")},
		Merge:           {Direction: "NEXT"},
		RemoveEvent:     {Resolution: "GAP"},
		ForceTrip:       {MovementType: Train, StartLatitude: new(0.0), StartLongitude: new(0.0), EndLatitude: new(0.0), EndLongitude: new(1.0)},
	}[kind])
}

func TestDetailsFollowAnEventThatHasMoved(t *testing.T) {
	for _, shift := range []int{-60, -59, -40, -30, -29, -10, 10, 29, 30, 40, 59, 60} {
		for kind, c := range map[EditKind]struct {
			event          *Event
			before, change string
		}{
			SetMovementType: {trip(shift, shift+60, Car), "CAR", "TRAIN!"},
			SetPlace:        {stay(shift, shift+60, "Old"), "Old", "New"},
			SetVisitName:    {stay(shift, shift+60, "Old"), "Old", "Old (Label)"},
		} {
			got, unapplied := after(t, []*Event{c.event}, corrected(kind))
			want, matches := c.before, shift > -60 && shift < 60
			if matches {
				want = c.change
			}
			if !strings.HasSuffix(got, " "+want) || !strings.Contains(got, fmt.Sprintf(" %d-%d ", shift, shift+60)) || (len(unapplied) == 0) != matches {
				t.Errorf("%s after %d minutes: %s, without effect %v", kind, shift, got, unapplied)
			}
		}
	}
}

func TestWhichEventAnEditIsFor(t *testing.T) {
	stays := func(times ...int) (events []*Event) {
		for i := 0; i < len(times); i += 2 {
			events = append(events, stay(times[i], times[i+1], "S"))
		}
		return events
	}
	label := corrected(SetVisitName)
	for want, events := range map[string][]*Event{
		"stay 0-30 S (Label), stay 30-60 S": stays(0, 30, 30, 60), // the one with the beginning
		"stay 0-120 S (Label)":              stays(0, 120),
		"stay 40-100 S (Label)":             stays(40, 100),
		"stay 15-46 S (Label)":              stays(15, 46),
		"stay -59-60 S (Label)":             stays(-59, 60),
		"stay 5-10 S, stay 20-60 S (Label)": stays(5, 10, 20, 60), // else the one that shares the most time
		"stay 60-120 S":                     stays(60, 120),
	} {
		if got, _ := after(t, events, label); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}

	for _, kind := range []EditKind{SetMovementType, SetPlace, SetVisitName, SetTimes, SplitStay, Merge, RemoveEvent, SetRoute} {
		if got, unapplied := after(t, stays(120, 180), corrected(kind)); got != "stay 120-180 S" || !slices.Equal(unapplied, []int64{1}) {
			t.Errorf("%s without its event: %s, without effect %v", kind, got, unapplied)
		}
	}
	for kind, want := range map[EditKind]string{
		SetTimes:    "stay -60-0 S, stay 5-55 S, stay 60-180 S",
		SplitStay:   "stay -60-0 S, stay 0-30 S, stay 30-60 New, stay 60-180 S",
		Merge:       "stay -60-0 S, stay 0-180 S",
		RemoveEvent: "stay -60-0 S, gap 0-60, stay 60-180 S",
	} {
		got, unapplied := after(t, stays(-60, 0, 0, 60, 60, 180), corrected(kind))
		if kind == SetTimes { // the neighbors reach up to the new times
			want = "stay -60-5 S, stay 5-55 S, stay 55-180 S"
		}
		if got != want || len(unapplied) > 0 {
			t.Errorf("%s: got %s, want %s", kind, got, want)
		}
	}
	// What is inserted needs no event
	for kind, want := range map[EditKind]string{ForceStay: "stay 0-60 New, stay 60-70 S", ForceTrip: "trip 0-60 TRAIN!, stay 60-70 S"} {
		if got, unapplied := after(t, stays(10, 70), corrected(kind)); got != want || len(unapplied) > 0 {
			t.Errorf("%s: got %s, want %s", kind, got, want)
		}
	}
	// An edit of a stay is not for a trip that a rebuild has found instead
	for _, kind := range []EditKind{SetTimes, Merge, RemoveEvent} {
		e := corrected(kind)
		e.BeforeValues = &BeforeValues{Type: "STAY"}
		if got, unapplied := after(t, []*Event{trip(0, 60, Car), trip(60, 120, Car)}, e); got != "trip 0-60 CAR, trip 60-120 CAR" || len(unapplied) != 1 {
			t.Errorf("%s of a stay: %s", kind, got)
		}
	}
}

func TestEditsThatDoNotFitChangeNothing(t *testing.T) {
	name := func(id int64) *Edit { return edit(id, SetVisitName, 0, 60, Payload{VisitName: new("Still works")}) }
	far := stay(25, 40, "B")
	far.Lat, far.Lon = 20, 20
	for what, c := range map[string]struct {
		events []*Event
		edits  []*Edit
		want   string
	}{
		"a split before the stay":    {[]*Event{stay(10, 70, "S")}, []*Edit{edit(1, SplitStay, 0, 60, Payload{SplitAt: at(5)}), name(2)}, "stay 10-70 S (Still works)"},
		"times beyond the neighbor":  {[]*Event{stay(-60, 0, "A"), stay(0, 60, "B"), stay(60, 120, "C")}, []*Edit{edit(1, SetTimes, 0, 60, Payload{Start: at(10), End: at(130)})}, "stay -60-0 A, stay 0-60 B, stay 60-120 C"},
		"longer before, without one": {[]*Event{stay(0, 60, "A")}, []*Edit{edit(1, RemoveEvent, 0, 60, Payload{Resolution: "EXTEND_PREVIOUS"})}, "stay 0-60 A"},
		"longer after, without one":  {[]*Event{stay(0, 60, "A")}, []*Edit{edit(1, RemoveEvent, 0, 60, Payload{Resolution: "EXTEND_NEXT"})}, "stay 0-60 A"},
		"join both sides, without":   {[]*Event{stay(0, 60, "A")}, []*Edit{edit(1, RemoveEvent, 0, 60, Payload{Resolution: "MERGE"})}, "stay 0-60 A"},
		"merge over two trips":       {[]*Event{stay(0, 10, "A"), trip(10, 15, Walk), trip(15, 25, Car), stay(25, 40, "A")}, []*Edit{edit(1, Merge, 0, 10, Payload{Direction: "NEXT"})}, "stay 0-10 A, trip 10-15 WALK, trip 15-25 CAR, stay 25-40 A"},
		"merge with a distant place": {[]*Event{stay(0, 15, "A"), trip(15, 25, Walk), far}, []*Edit{edit(1, Merge, 0, 15, Payload{Direction: "NEXT"})}, "stay 0-15 A, trip 15-25 WALK, stay 25-40 B"},
		"a moment that is in a stay": {[]*Event{stay(0, 60, "A")}, []*Edit{edit(1, SetMovementType, 0, 0, Payload{MovementType: Walk})}, "stay 0-60 A"},
		"a moment before a trip":     {[]*Event{trip(1, 1, Unknown)}, []*Edit{edit(1, SetMovementType, 0, 0, Payload{MovementType: Walk})}, "trip 1-1 UNKNOWN"},
	} {
		if got, unapplied := after(t, c.events, c.edits...); got != c.want || !slices.Equal(unapplied, []int64{1}) {
			t.Errorf("%s: got %s, without effect %v; want %s", what, got, unapplied, c.want)
		}
	}
	if got, _ := after(t, []*Event{trip(0, 1, Unknown)}, edit(1, SetMovementType, 0, 0, Payload{MovementType: Walk})); got != "trip 0-1 WALK!" {
		t.Errorf("a moment at the beginning of a trip: %s", got)
	}
}

// A connection between two stays takes no time. The stays may be loaded before it.
func TestConnectionThatTakesNoTime(t *testing.T) {
	events := func() []*Event { return []*Event{stay(-60, 0, "Home"), stay(0, 60, "Shop"), trip(0, 0, Unknown)} }
	walk := edit(1, SetMovementType, 0, 0, Payload{MovementType: Walk})
	for want, edits := range map[string][]*Edit{
		"stay -60-0 Home, trip 0-0 WALK!, stay 0-60 Shop":   {walk},
		"stay -60-0 Home, stay 0-60 Shop":                   {walk, edit(2, RemoveEvent, 0, 0, Payload{Resolution: "DISMISS"})},
		"stay -60--2 Home, trip -2-2 WALK!, stay 2-60 Shop": {walk, edit(3, SetTimes, 0, 0, Payload{Start: at(-2), End: at(2)})},
	} {
		if got, _ := after(t, events(), edits...); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	// What is inserted takes the one at its beginning, not the one at its end
	fill := edit(1, ForceStay, 0, 1, Payload{PlaceRef: PlaceRef{LocationName: new("Visit")}})
	if got, _ := after(t, []*Event{trip(0, 0, Unknown), trip(1, 1, Unknown)}, fill); got != "stay 0-1 Visit, trip 1-1 UNKNOWN" {
		t.Errorf("got %s", got)
	}
}

func TestFillsInFills(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 100 {
		from, to := 1+r.Intn(20), 40+r.Intn(19)
		place := func(name string) Payload { return Payload{PlaceRef: PlaceRef{LocationName: &name}} }
		outer, inner := edit(1, ForceStay, 0, 60, place("Outer")), edit(2, ForceStay, from, to, place("Inner"))
		folded, err := applyEdits([]*Event{stay(0, 60, "Found")}, []*Edit{outer, inner}, nil)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("stay 0-%d Outer, stay %d-%d Inner, stay %d-60 Outer", from, from, to, to)
		if draw(folded.Events) != want || len(folded.Applied) != 2 || len(folded.Applied[0].Events) != 2 || len(folded.Applied[1].Events) != 1 {
			t.Fatalf("got %s, want %s", draw(folded.Events), want)
		}
		if got, _ := after(t, []*Event{stay(0, 60, "Found")}, inner); got != strings.ReplaceAll(want, "Outer", "Found") {
			t.Errorf("without the outer one: %s", got)
		}
	}

	fill := edit(1, ForceStay, 0, 60, Payload{PlaceRef: PlaceRef{LocationName: new("Visit")}})
	got, unapplied := after(t, nil, fill, edit(2, RemoveEvent, 0, 60, Payload{Resolution: "GAP"}))
	if got != "gap 0-60" || !slices.Equal(unapplied, []int64{1}) {
		t.Errorf("a fill that was removed: %s, without effect %v", got, unapplied)
	}
}

func TestPlacesOfEdits(t *testing.T) {
	office := func() *Event {
		e := stay(0, 40, "Office")
		e.Place.FavoriteID, e.Place.GeocodingID = 5, 7
		return e
	}
	folded, err := applyEdits([]*Event{office()}, []*Edit{edit(1, SetPlace, 0, 40, Payload{PlaceRef: PlaceRef{new("Cafe"), new(1.5), new(2.5), nil, new(int64(9))}})}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e := folded.Events[0]; e.Place != (Place{Name: "Cafe", GeocodingID: 9}) || e.Lat != 1.5 || e.Lon != 2.5 {
		t.Errorf("another place: %+v", e)
	}
	folded, err = applyEdits([]*Event{office()}, []*Edit{edit(1, SplitStay, 0, 40, Payload{SplitAt: at(15), RightLocationName: new("Gym"), RightLatitude: new(2.0), RightLongitude: new(3.0), RightFavoriteID: new(int64(8))})}, nil)
	if err != nil {
		t.Fatal(err)
	}
	left, right := folded.Events[0], folded.Events[1]
	if left.Place != (Place{Name: "Office", FavoriteID: 5, GeocodingID: 7}) || right.Place != (Place{Name: "Gym", FavoriteID: 8}) || right.Lat != 2 || right.Lon != 3 {
		t.Errorf("a split: %+v and %+v", left, right)
	}
	folded, err = applyEdits(nil, []*Edit{edit(1, ForceStay, 0, 3, Payload{Reconstruction: true})}, nil)
	if err != nil || draw(folded.Events) != "stay 0-3 Unknown location" || folded.Events[0].Explanation.Start.Code != "MANUAL_RECONSTRUCTION" {
		t.Errorf("without any event: %s (%v)", draw(folded.Events), err)
	}
}

func TestTypesThatWereChosenStay(t *testing.T) {
	chosen := func(from, to int) *Event {
		e := trip(from, to, Walk)
		e.changeManual().Type = true
		return e
	}
	if got, _ := after(t, []*Event{chosen(0, 60)}, edit(1, ForceStay, 20, 40, Payload{PlaceRef: PlaceRef{LocationName: new("Cafe")}})); got != "trip 0-20 WALK!, stay 20-40 Cafe, trip 40-60 WALK!" {
		t.Errorf("a stop: %s", got)
	}
	if got, _ := after(t, []*Event{trip(0, 20, Walk), chosen(20, 40)}, edit(1, Merge, 0, 20, Payload{Direction: "NEXT"})); got != "trip 0-40 WALK!" {
		t.Errorf("a merge: %s", got)
	}
}

func TestRoutes(t *testing.T) {
	for name, route := range map[string]Route{
		"the same point twice": {waypoint(49.8, 24), waypoint(49.8, 24), waypoint(49.8, 24.12)},
		"the 180th meridian":   {waypoint(0, 179), waypoint(0, -179)},
		"no distance":          {waypoint(49.8, 24), waypoint(49.8, 24)},
	} {
		left, middle, right := route.slice(0, 0.25), route.slice(0.25, 0.75), route.slice(0.75, 1)
		if sum := left.Distance() + middle.Distance() + right.Distance(); math.Abs(sum-route.Distance()) > 0.05 {
			t.Errorf("%s: %v m instead of %v", name, sum, route.Distance())
		}
		same := func(a, b Waypoint) bool { return *a.Latitude == *b.Latitude && *a.Longitude == *b.Longitude }
		if len(left) < 2 || len(right) < 2 || !same(left[len(left)-1], middle[0]) || !same(middle[len(middle)-1], right[0]) {
			t.Errorf("%s: the parts do not meet", name)
		}
	}

	folded, err := applyEdits([]*Event{trip(0, 60, Car)}, []*Edit{corrected(SetRoute), edit(2, SetTimes, 0, 60, Payload{Start: at(10), End: at(50)})}, nil)
	if err != nil || draw(folded.Events) != "trip 10-50 CAR" || len(folded.Events[0].route()) != 3 || math.Abs(folded.Events[0].Distance-111_195) > 1 {
		t.Errorf("other times: %s, %+v (%v)", draw(folded.Events), folded.Events[0], err)
	}

	origin, nan, inf := waypoint(0, 0), math.NaN(), math.Inf(1)
	for _, wrong := range []Waypoint{{}, {Latitude: new(0.0)}, {Longitude: new(0.0)}, waypoint(91, 0), waypoint(-91, 0), waypoint(0, 181), waypoint(0, -181), waypoint(nan, 0), waypoint(0, nan), waypoint(inf, 0), waypoint(0, -inf)} {
		if (Route{origin, wrong}).Validate() == nil {
			t.Errorf("%+v is accepted", wrong)
		}
	}
	for n, ok := range map[int]bool{0: false, 1: false, 2: true, 1000: true, 1001: false} {
		if err := Route(slices.Repeat([]Waypoint{origin}, n)).Validate(); (err == nil) != ok {
			t.Errorf("%d points: %v", n, err)
		}
	}
	if err := (Route{waypoint(-90, -180), waypoint(90, 180)}).Validate(); err != nil {
		t.Error(err)
	}
}

// A gap that was there is filled, and no other is made before it.
func TestFillOfAGapMakesNoOther(t *testing.T) {
	for _, kind := range []EditKind{ForceStay, ForceTrip} {
		fill := corrected(kind)
		events := []*Event{stay(-2000, -2, "Home"), gap(0, 60), stay(60, 120, "Home")}
		got, _ := after(t, coverInsertions(events, []*Edit{fill}, at(120)), fill)
		if strings.Contains(got, "gap") || strings.Count(got, ",") != 2 || !strings.HasPrefix(got, "stay -2000--2 Home, ") {
			t.Errorf("%s: %s", kind, got)
		}
	}
}
