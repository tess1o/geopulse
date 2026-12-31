package generation

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func at(m int) Micros { return 1_700_000_000*second + Micros(m)*minute }

func stay(from, to int, name string) *Event {
	return &Event{Kind: Stay, Start: at(from), End: at(to), Lat: 1, Lon: 1, Place: Place{Name: name}}
}

func trip(from, to int, t TripType) *Event {
	return &Event{Kind: Trip, Start: at(from), End: at(to), Lat: 1, Lon: 1, EndLat: 2, EndLon: 2, Type: t}
}

func gap(from, to int) *Event { return &Event{Kind: Gap, Start: at(from), End: at(to)} }

func edit(seq int64, kind EditKind, from, to int, p Payload) *Edit {
	return &Edit{ID: seq, Seq: seq, Kind: kind, AnchorStart: at(from), AnchorEnd: at(to), Payload: p}
}

func onTopOf(e *Edit, seq ...int64) *Edit {
	e.BeforeValues = &BeforeValues{PrerequisiteSequences: seq}
	return e
}

// draw writes events as "stay 0-20 Home, trip 20-30 CAR".
func draw(events []*Event) string {
	var parts []string
	for _, e := range events {
		label := map[Kind]string{Stay: e.Place.Name, Trip: string(e.Type), Gap: ""}[e.Kind]
		if e.VisitName() != "" {
			label += " (" + e.VisitName() + ")"
		}
		if e.manualType() {
			label += "!"
		}
		parts = append(parts, strings.TrimSpace(fmt.Sprintf("%s %d-%d %s", map[Kind]string{Stay: "stay", Trip: "trip", Gap: "gap"}[e.Kind],
			(e.Start-at(0))/minute, (e.End-at(0))/minute, label)))
	}
	return strings.Join(parts, ", ")
}

func TestApplyEdits(t *testing.T) {
	name := func(s string) PlaceRef { return PlaceRef{LocationName: &s} }
	day := func() []*Event {
		return []*Event{stay(0, 20, "Home"), trip(20, 30, Car), stay(30, 60, "Work"), trip(60, 70, Car), stay(70, 90, "Home")}
	}
	short := func() []*Event { return []*Event{stay(0, 20, "Home"), trip(20, 20, Unknown), stay(20, 40, "Work")} }
	tests := []struct {
		name      string
		events    []*Event
		edits     []*Edit
		want      string
		unapplied []int64
	}{
		{"transport", day(), []*Edit{edit(1, SetMovementType, 20, 30, Payload{MovementType: Train})},
			"stay 0-20 Home, trip 20-30 TRAIN!, stay 30-60 Work, trip 60-70 CAR, stay 70-90 Home", nil},
		{"transport of a trip without duration", short(), []*Edit{edit(1, SetMovementType, 20, 20, Payload{MovementType: Walk})},
			"stay 0-20 Home, trip 20-20 WALK!, stay 20-40 Work", nil},
		{"place and label", day()[:1], []*Edit{edit(1, SetPlace, 0, 20, Payload{PlaceRef: name("Cafe")}), edit(2, SetVisitName, 0, 20, Payload{VisitName: new("Lunch")})},
			"stay 0-20 Cafe (Lunch)", nil},
		{"an event that a rebuild moved", []*Event{trip(23, 33, Car)}, []*Edit{edit(1, SetMovementType, 20, 30, Payload{MovementType: Walk})},
			"trip 23-33 WALK!", nil},
		{"nothing at that time", []*Event{stay(0, 10, "Home")}, []*Edit{edit(1, SetVisitName, 30, 40, Payload{VisitName: new("Gone")})},
			"stay 0-10 Home", []int64{1}},
		{"a stop during a trip", []*Event{trip(0, 60, Car)}, []*Edit{edit(1, ForceStay, 20, 40, Payload{PlaceRef: name("Cafe")})},
			"trip 0-20 CAR, stay 20-40 Cafe, trip 40-60 CAR", nil},
		{"edits apply in the order they were made", []*Event{trip(0, 60, Car)},
			[]*Edit{edit(2, SetVisitName, 20, 40, Payload{VisitName: new("Lunch")}), edit(1, ForceStay, 20, 40, Payload{PlaceRef: name("Cafe")})},
			"trip 0-20 CAR, stay 20-40 Cafe (Lunch), trip 40-60 CAR", nil},
		{"a trip over a gap", []*Event{gap(10, 30)}, []*Edit{edit(1, ForceTrip, 10, 30, Payload{MovementType: Flight})}, "trip 10-30 FLIGHT!", nil},
		{"new times trim the neighbors", day(), []*Edit{edit(1, SetTimes, 30, 60, Payload{Start: at(25), End: at(65)})},
			"stay 0-20 Home, trip 20-25 CAR, stay 25-65 Work, trip 65-70 CAR, stay 70-90 Home", nil},
		{"new times cannot swallow a neighbor", day(), []*Edit{edit(1, SetTimes, 30, 60, Payload{Start: at(10), End: at(65)})}, draw(day()), []int64{1}},
		{"merge over a wrong trip", []*Event{stay(0, 15, "A"), trip(15, 20, Walk), stay(20, 40, "A")}, []*Edit{edit(1, Merge, 0, 15, Payload{Direction: "NEXT"})},
			"stay 0-40 A", nil},
		{"merge of different transport", []*Event{trip(0, 15, Walk), trip(15, 40, Car)}, []*Edit{edit(1, Merge, 0, 15, Payload{Direction: "NEXT"})},
			"trip 0-15 WALK, trip 15-40 CAR", []int64{1}},
		{"remove, leaving a gap", day()[:3], []*Edit{edit(1, RemoveEvent, 20, 30, Payload{Resolution: "GAP"})}, "stay 0-20 Home, gap 20-30, stay 30-60 Work", nil},
		{"remove, for the event before", day()[:3], []*Edit{edit(1, RemoveEvent, 20, 30, Payload{Resolution: "EXTEND_PREVIOUS"})}, "stay 0-30 Home, stay 30-60 Work", nil},
		{"remove, for the event after", day()[:3], []*Edit{edit(1, RemoveEvent, 20, 30, Payload{Resolution: "EXTEND_NEXT"})}, "stay 0-20 Home, stay 20-60 Work", nil},
		{"remove, joining both sides", day()[1:4], []*Edit{edit(1, RemoveEvent, 30, 60, Payload{Resolution: "MERGE"})}, "trip 20-70 CAR", nil},
		{"dismiss a trip without duration", short(), []*Edit{edit(1, RemoveEvent, 20, 20, Payload{Resolution: "DISMISS"})}, "stay 0-20 Home, stay 20-40 Work", nil},
		{"an old split", day()[:1], []*Edit{edit(1, SplitStay, 0, 20, Payload{SplitAt: at(5), RightLocationName: new("Gym")})}, "stay 0-5 Home, stay 5-20 Gym", nil},
		{"without the edit it was made on", day(),
			[]*Edit{edit(1, Merge, 200, 210, Payload{Direction: "NEXT"}), onTopOf(edit(2, SetTimes, 30, 60, Payload{Start: at(31), End: at(59)}), 1)}, draw(day()), []int64{1, 2}},
		{"an inserted event that a later one covers has no effect", []*Event{gap(0, 60)},
			[]*Edit{edit(1, ForceStay, 20, 30, Payload{PlaceRef: name("Shop")}), edit(2, ForceStay, 10, 40, Payload{PlaceRef: name("Park")})},
			"gap 0-10, stay 10-40 Park, gap 40-60", []int64{1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			folded, err := applyEdits(test.events, test.edits, func(*Event, Micros, Micros) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			if got := draw(folded.Events); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
			var unapplied []int64
			for _, e := range folded.Unapplied {
				unapplied = append(unapplied, e.ID)
			}
			slices.Sort(unapplied)
			if !slices.Equal(unapplied, test.unapplied) {
				t.Errorf("unapplied %v, want %v", unapplied, test.unapplied)
			}
		})
	}
}

func TestEffects(t *testing.T) {
	folded, err := applyEdits([]*Event{trip(0, 60, Car)}, []*Edit{
		edit(1, ForceStay, 20, 40, Payload{}), edit(2, ForceStay, 25, 30, Payload{}), edit(3, SetMovementType, 0, 20, Payload{MovementType: Walk}),
	}, func(*Event, Micros, Micros) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"stay 20-25 Unknown location, stay 30-40 Unknown location, trip 0-20 WALK!, trip 40-60 CAR", // also the legs it made
		"stay 25-30 Unknown location", // what is left of the first stay still belongs to the first edit
		"trip 0-20 WALK!",
	}
	for i, effect := range folded.Applied {
		if got := draw(effect.Events); got != want[i] {
			t.Errorf("edit %d: got %s, want %s", effect.Edit.ID, got, want[i])
		}
	}
}

// A trip is measured again over the time it had and has, so that points on both sides of a new end are known.
func TestChangedTripsAreMeasuredAgain(t *testing.T) {
	var measured []string
	_, err := applyEdits([]*Event{stay(0, 20, "Home"), trip(20, 40, Car)}, []*Edit{edit(1, SetTimes, 0, 20, Payload{Start: at(0), End: at(25)})},
		func(e *Event, from, to Micros) error {
			measured = append(measured, fmt.Sprintf("%s with %d-%d", draw([]*Event{e}), (from-at(0))/minute, (to-at(0))/minute))
			return nil
		})
	if want := []string{"trip 25-40 CAR with 20-40"}; err != nil || !slices.Equal(measured, want) {
		t.Errorf("measured %v, want %v (%v)", measured, want, err)
	}
}

func TestDrawnRouteIsCutInProportion(t *testing.T) {
	route := []Waypoint{waypoint(0, 0), waypoint(0, 1)}
	events := []*Event{trip(0, 100, Car)}
	folded, err := applyEdits(events, []*Edit{edit(1, SetRoute, 0, 100, Payload{Waypoints: route}), edit(2, ForceStay, 25, 50, Payload{})}, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, last := folded.Events[0], folded.Events[2]
	for _, check := range []struct{ got, want float64 }{{first.EndLon, 0.25}, {last.Lon, 0.5}, {last.EndLon, 1}, {last.Distance / first.Distance, 2}} {
		if d := check.got - check.want; d > 1e-9 || d < -1e-9 {
			t.Errorf("got %v, want %v", check.got, check.want)
		}
	}
}

func TestStoredTimes(t *testing.T) {
	const want = Micros(1735885202_250000)
	for _, text := range []string{`1735885202.250000000`, `"2025-01-03T06:20:02.25Z"`} {
		var got Micros
		if err := json.Unmarshal([]byte(text), &got); err != nil || got != want {
			t.Errorf("%s: got %d, %v", text, got, err)
		}
	}
	if text, _ := json.Marshal(want); string(text) != `"2025-01-03T06:20:02.25Z"` {
		t.Errorf("written as %s", text)
	}
}

func TestPointBetweenTwoPoints(t *testing.T) {
	points := []Point{{Time: at(0), Lat: 10, Lon: 179, Speed: 2, Accuracy: 5}, {Time: at(10), Lat: 20, Lon: -179, Speed: 4, Accuracy: 9}}
	if p := pointAt(points, at(5)); p.Lat != 15 || p.Lon != 180 && p.Lon != -180 || p.Speed != 3 || p.Accuracy != 9 {
		t.Errorf("half way: %+v", p)
	}
	if p := pointAt(points, at(20)); p.Lat != 20 || p.Time != at(20) {
		t.Errorf("after the last point: %+v", p)
	}
}
