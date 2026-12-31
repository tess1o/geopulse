package trip_test

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type stop struct {
	ID                               int64
	Title, Priority                  string
	PlannedDay, TravelMode           *string
	OrderIndex                       int
	IsVisited                        bool
	VisitConfidence                  *float64
	VisitSource, ManualOverrideState *string
	VisitedAt                        *time.Time
	Latitude, Longitude              *float64
}

func addStop(u *testkit.User, t trip, body M) stop {
	return testkit.JSON[stop](u.Post(t.path()+"/plan-items", body).Want(201))
}

func (s stop) in(t trip) string { return fmt.Sprintf("%s/plan-items/%d", t.path(), s.ID) }

// plan writes the stops as "Title day order, ...".
func plan(u *testkit.User, t trip) string {
	return draw(testkit.JSON[[]stop](u.Get(t.path() + "/plan-items").Want(200)))
}

func draw(stops []stop) string {
	var parts []string
	for _, s := range stops {
		day := "-"
		if s.PlannedDay != nil {
			day = (*s.PlannedDay)[8:]
		}
		parts = append(parts, fmt.Sprint(s.Title, " ", day, " ", s.OrderIndex))
	}
	return strings.Join(parts, ", ")
}

func text(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}

func february(t *testing.T) (*testkit.Backend, *testkit.User, trip) {
	b := testkit.Start(t)
	anna := b.User("anna")
	return b, anna, create(anna, dated("February", "2026-02-01", "2026-02-03"))
}

func TestOrderOfStops(t *testing.T) {
	t.Parallel()
	_, anna, tr := february(t)
	first := addStop(anna, tr, M{"title": "  Day 2  ", "plannedDay": "2026-02-02", "orderIndex": 7, "priority": "MUST"})
	if first.Title != "Day 2" || first.Priority != "MUST" || first.IsVisited {
		t.Errorf("got %+v", first)
	}
	// Added after the highest number, not after as many as there are
	if last := addStop(anna, tr, M{"title": "Any day"}); last.OrderIndex != 8 || last.Priority != "OPTIONAL" {
		t.Errorf("got %+v", last)
	}
	early := addStop(anna, tr, M{"title": "Day 1", "plannedDay": "2026-02-01T10:00:00Z", "orderIndex": 9})
	if got := plan(anna, tr); got != "Day 1 01 9, Day 2 02 7, Any day - 8" {
		t.Errorf("got %s", got)
	}
	// On another day it is the last one, unless something else is asked for
	if moved := testkit.JSON[stop](anna.Put(early.in(tr), M{"title": "Day 1", "plannedDay": "2026-02-02"}).Want(200)); moved.OrderIndex != 10 {
		t.Errorf("moved to %d", moved.OrderIndex)
	}
	if kept := testkit.JSON[stop](anna.Put(early.in(tr), M{"title": "Day 1", "plannedDay": "2026-02-02", "travelMode": "WALK"}).Want(200)); kept.OrderIndex != 10 || text(kept.TravelMode) != "WALK" {
		t.Errorf("changed to %+v", kept)
	}
	if got := testkit.JSON[stop](anna.Put(first.in(tr), M{"title": "Day 2", "plannedDay": "2026-02-02"}).Want(200)); got.Priority != "MUST" {
		t.Errorf("the priority is %s", got.Priority)
	}
	anna.Delete(early.in(tr)).Want(204)
	anna.Delete(early.in(tr)).WantProblem(404, "TRIP_PLAN_ITEM_NOT_FOUND")
	anna.Put(early.in(tr), M{"title": "x"}).WantProblem(404, "TRIP_PLAN_ITEM_NOT_FOUND")
	other := create(anna, M{"name": "Other"})
	anna.Put(first.in(other), M{"title": "x"}).WantProblem(404, "TRIP_PLAN_ITEM_NOT_FOUND")
}

func TestReorderStops(t *testing.T) {
	t.Parallel()
	_, anna, tr := february(t)
	a, b, c := addStop(anna, tr, M{"title": "A", "plannedDay": "2026-02-01"}), addStop(anna, tr, M{"title": "B", "plannedDay": "2026-02-01"}), addStop(anna, tr, M{"title": "C"})
	elsewhere := addStop(anna, create(anna, M{"name": "Other"}), M{"title": "D"})
	order := func(items ...M) *testkit.Response { return anna.Put(tr.path()+"/plan-items/order", M{"items": items}) }
	on := func(s stop, day any) M { return M{"id": s.ID, "plannedDay": day} }
	got := draw(testkit.JSON[[]stop](order(on(c, "2026-02-01"), on(a, "2026-02-01"), on(b, "2026-02-02")).Want(200)))
	if got != "C 01 0, A 01 1, B 02 2" || plan(anna, tr) != got {
		t.Errorf("got %s", got)
	}
	for name, items := range map[string][]M{
		"one is missing":   {on(a, nil), on(b, nil)},
		"one is there two": {on(a, nil), on(b, nil), on(c, nil), on(a, nil)},
		"one of elsewhere": {on(a, nil), on(b, nil), on(elsewhere, nil)},
		"nothing":          {},
	} {
		if r := order(items...); r.Status != 400 || !strings.Contains(string(r.Body), "INVALID_TRIP_PLAN_ITEM") {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	if plan(anna, tr) != got {
		t.Errorf("a refused order has changed the plan: %s", plan(anna, tr))
	}
}

func TestDecisionsAboutVisits(t *testing.T) {
	t.Parallel()
	b, anna, tr := february(t)
	s := addStop(anna, tr, M{"title": "Museum"})
	b.Exec(`UPDATE trip_plan_items SET visit_confidence = 0.4 WHERE id = $1`, s.ID)
	decide := func(body M) stop { return testkit.JSON[stop](anna.Put(s.in(tr)+"/visit-override", body).Want(200)) }
	at := time.Date(2026, 2, 1, 11, 15, 0, 0, time.UTC)
	if got := decide(M{"action": "confirm_visited", "visitedAt": at}); !got.IsVisited || text(got.VisitSource) != "MANUAL" || text(got.ManualOverrideState) != "CONFIRMED" || !got.VisitedAt.Equal(at) || *got.VisitConfidence != 0.4 {
		t.Errorf("confirmed: %+v", got)
	}
	// Other changes do not touch the decision
	if got := testkit.JSON[stop](anna.Put(s.in(tr), M{"title": "Big museum", "latitude": 40.7, "longitude": -73.9}).Want(200)); !got.IsVisited || text(got.ManualOverrideState) != "CONFIRMED" || !got.VisitedAt.Equal(at) {
		t.Errorf("renamed: %+v", got)
	}
	if got := decide(M{"action": "REJECT_VISIT", "visitedAt": at}); got.IsVisited || text(got.VisitSource) != "MANUAL" || text(got.ManualOverrideState) != "REJECTED" || got.VisitedAt != nil || got.VisitConfidence != nil {
		t.Errorf("rejected: %+v", got)
	}
	if got := decide(M{"action": "RESET_TO_AUTO"}); got.IsVisited || got.VisitSource != nil || got.ManualOverrideState != nil {
		t.Errorf("reset: %+v", got)
	}
	if got := decide(M{"action": "CONFIRM_VISITED"}); time.Since(*got.VisitedAt) > time.Minute {
		t.Errorf("confirmed without a time: %v", got.VisitedAt)
	}
	anna.Put(s.in(tr)+"/visit-override", M{"action": "MAYBE"}).WantProblem(400, "INVALID_TRIP_PLAN_ITEM")
}

// roads is a Valhalla server. A way on foot has a corner, and over water there is none.
type roads struct {
	*httptest.Server
	mu       sync.Mutex
	costings []string
	broken   bool
}

func startRoads(t *testing.T) *roads {
	r := &roads{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var request struct {
			Costing   string `json:"costing"`
			Locations []struct{ Lat, Lon float64 }
		}
		json.UnmarshalRead(q.Body, &request)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.costings = append(r.costings, request.Costing)
		switch {
		case r.broken:
			w.WriteHeader(503)
		case request.Costing != "pedestrian":
			w.WriteHeader(400)
		default: // 50.4501,30.5234 - 50.4520,30.5250 - 50.4547,30.5238
			json.MarshalWrite(w, M{"trip": M{"legs": []M{{"shape": shape(50.4501, 30.5234, 50.4520, 30.5250, 50.4547, 30.5238), "summary": M{"length": 0.62, "time": 480}}}}})
		}
	}))
	t.Cleanup(r.Close)
	return r
}

// calls are the costings of the requests since the last time.
func (r *roads) calls() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := strings.Join(r.costings, " ")
	r.costings = nil
	return calls
}

func shape(coordinates ...float64) string {
	var out strings.Builder
	last := [2]int64{}
	for i, c := range coordinates {
		value := int64(math.Round(c * 1e6))
		bits := (value - last[i%2]) << 1
		if bits < 0 {
			bits = ^bits
		}
		last[i%2] = value
		for ; bits >= 0x20; bits >>= 5 {
			out.WriteByte(byte(0x20|bits&0x1f) + 63)
		}
		out.WriteByte(byte(bits) + 63)
	}
	return out.String()
}

func TestRouteThroughTheStops(t *testing.T) {
	t.Parallel()
	b, anna, tr := february(t)
	for _, s := range []M{
		{"title": "Hotel", "latitude": 50.4501, "longitude": 30.5234},
		{"title": "Somewhere"}, // no gap in the line
		{"title": "Square", "latitude": 50.4547, "longitude": 30.5238},                         // half a kilometer: on foot
		{"title": "Lviv", "latitude": 49.8397, "longitude": 24.0297},                           // by car, but there is no way
		{"title": "Park", "latitude": 49.8400, "longitude": 24.0300, "travelMode": "STRAIGHT"}, // as the user wants
		{"title": "New York", "latitude": 40.7, "longitude": -73.9},                            // nobody drives there
		{"title": "Harbor", "latitude": 40.701, "longitude": -73.9, "travelMode": "BICYCLE"},   // no way
	} {
		addStop(anna, tr, s)
	}
	type leg struct {
		RequestedMode   *string
		ResolvedMode    string
		Routed          bool
		Coordinates     [][2]float64
		DistanceMeters  float64
		DurationSeconds *float64
	}
	route := func() (available bool, legs []leg) {
		t.Helper()
		got := testkit.JSON[struct {
			RoutingAvailable bool
			Legs             []leg
		}](anna.Get(tr.path() + "/plan-items/route").Want(200))
		return got.RoutingAvailable, got.Legs
	}
	modes := func(legs []leg) string {
		var modes []string
		for _, l := range legs {
			mode := l.ResolvedMode
			if l.Routed {
				mode += "!"
			}
			modes = append(modes, mode)
		}
		return strings.Join(modes, " ")
	}
	if available, legs := route(); available || modes(legs) != "WALK DRIVE STRAIGHT STRAIGHT BICYCLE" || len(legs[0].Coordinates) != 2 || legs[0].DistanceMeters < 400 || legs[0].DistanceMeters > 600 || legs[0].DurationSeconds != nil {
		t.Errorf("without a server: %v %+v", available, legs)
	}
	server := startRoads(t)
	b.Set("map-matching.enabled", "true")
	b.Set("map-matching.valhalla.base-url", server.URL+"/")
	server.broken = true
	if available, legs := route(); !available || modes(legs) != "STRAIGHT STRAIGHT STRAIGHT STRAIGHT STRAIGHT" {
		t.Errorf("the server fails: %v %+v", available, legs)
	}
	server.broken = false
	server.calls()
	_, legs := route()
	if modes(legs) != "WALK! STRAIGHT STRAIGHT STRAIGHT STRAIGHT" || len(legs[0].Coordinates) != 3 || legs[0].DistanceMeters != 620 || *legs[0].DurationSeconds != 480 || legs[1].RequestedMode != nil || text(legs[2].RequestedMode) != "STRAIGHT" {
		t.Errorf("with a server: %+v", legs)
	}
	if calls := strings.Fields(server.calls()); len(calls) != 3 {
		t.Errorf("asked for %v", calls)
	}
	if _, again := route(); modes(again) != modes(legs) || server.calls() != "" {
		t.Error("a route that is known was asked for again")
	}
}

type suggestion struct {
	PlanItemTitle, Decision string
	MatchedStayID           *int64
	Confidence              *float64
	Applied                 bool
	Reason                  *string
}

func suggestions(u *testkit.User, t trip) (all []suggestion) {
	return testkit.JSON[[]suggestion](u.Get(t.path() + "/visit-suggestions").Want(200))
}

func stayAt(b *testkit.Backend, u *testkit.User, name string, lat, lon float64, start string, seconds int) int64 {
	return testkit.Value[int64](b, `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, st_setsrid(st_makepoint($4, $5), 4326), $6, now(), now()) RETURNING id`, u.ID, start, seconds, lon, lat, name)
}

func TestVisitsAreFound(t *testing.T) {
	t.Parallel()
	b, anna, tr := february(t)
	named := stayAt(b, anna, "Kyïv, Center", 50.45018, 30.52346, "2026-02-01 10:00Z", 1200)
	stayAt(b, anna, "Before the trip", 51, 31, "2026-01-20 10:00Z", 7200)
	stayAt(b, b.User("ben"), "Of somebody else", 51, 31, "2026-02-01 10:00Z", 7200)
	stayAt(b, anna, "Short", 52, 32, "2026-02-01 14:00Z", 60)
	long := stayAt(b, anna, "Long", 52.0008, 32, "2026-02-02 14:00Z", 1800)

	if s := addStop(anna, tr, M{"title": "KYIV center", "latitude": 50.4501, "longitude": 30.5234}); !s.IsVisited || text(s.VisitSource) != "AUTO" || *s.VisitConfidence < 0.99 || !s.VisitedAt.Equal(time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("a stay with the same name: %+v", s)
	}
	for _, s := range []M{{"title": "Nothing there", "latitude": 51, "longitude": 31}, {"title": "Without a position"}, {"title": "Maybe", "latitude": 52, "longitude": 32}} {
		if got := addStop(anna, tr, s); got.IsVisited {
			t.Errorf("visited: %+v", got)
		}
	}
	rejected := addStop(anna, tr, M{"title": "Kyiv Center", "latitude": 50.4501, "longitude": 30.5234})
	anna.Put(rejected.in(tr)+"/visit-override", M{"action": "REJECT_VISIT"}).Want(200)
	if got := testkit.JSON[stop](anna.Put(rejected.in(tr), M{"title": "Kyiv Center", "latitude": 50.4502, "longitude": 30.5234}).Want(200)); got.IsVisited {
		t.Error("the decision of the user was overruled")
	}
	got := suggestions(anna, tr)
	var decisions []string
	for _, s := range got {
		decisions = append(decisions, fmt.Sprint(s.PlanItemTitle, ": ", s.Decision, " ", s.Applied))
	}
	if d := strings.Join(decisions, ", "); d != "KYIV center: AUTO_MATCHED true, Nothing there: NO_MATCH false, Without a position: NO_COORDINATES false, Maybe: SUGGESTED false, Kyiv Center: MANUAL_OVERRIDE false" {
		t.Fatalf("got %s", d)
	}
	if *got[0].MatchedStayID != named || *got[3].MatchedStayID != long || text(got[1].Reason) != "No matching stay found" {
		t.Errorf("got %+v", got)
	}

	ideas := create(anna, M{"name": "Ideas"})
	addStop(anna, ideas, M{"title": "Kyiv Center", "latitude": 50.4501, "longitude": 30.5234})
	if got := suggestions(anna, ideas); len(got) != 1 || got[0].Decision != "NO_MATCH" || text(got[0].Reason) != "Trip has no scheduled date range" {
		t.Errorf("without dates: %+v", got)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM trip_place_visit_match WHERE trip_id = $1`, ideas.ID); n != 0 {
		t.Errorf("%d matches are stored", n)
	}
	anna.Get("/trips/999999/visit-suggestions").WantProblem(404, "TRIP_NOT_FOUND")
}

// Visits do not wait for the next rebuild when the plan or the dates change, and are found again after each rebuild, which makes new stays.
func TestVisitsFollowPlanAndTimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	at := func(clock string) time.Time {
		at, err := time.Parse(time.RFC3339, "2026-09-09T"+clock+":00Z")
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	home, office := testkit.Place{Lat: 49.842, Lon: 24.031}, testkit.Place{Lat: 49.835, Lon: 24.075}
	during := func(day string) M {
		return M{"name": "Work", "startTime": day + "T05:00:00Z", "endTime": day + "T13:00:00Z"}
	}
	place := func(p testkit.Place) M { return M{"title": "Office", "latitude": p.Lat, "longitude": p.Lon} }

	early := create(anna, during("2026-09-09"))
	before := addStop(anna, early, place(office)) // planned before there is a timeline
	if before.IsVisited {
		t.Error("visited without a timeline")
	}
	anna.Record(new(testkit.Track).StayEvery(5*time.Minute, home, at("06:00"), at("08:00")).Drive(home, office, at("08:01"), at("08:20")).StayEvery(10*time.Minute, office, at("08:21"), at("12:00")))
	if !anna.Update() {
		t.Fatal("nothing was rebuilt")
	}
	visited := func(when string, tr trip) {
		t.Helper()
		s := testkit.JSON[[]stop](anna.Get(tr.path() + "/plan-items").Want(200))[0]
		if !s.IsVisited || s.VisitedAt.Before(at("08:19")) || s.VisitedAt.After(at("08:22")) {
			t.Errorf("%s: %+v", when, s)
		}
		if m := suggestions(anna, tr)[0]; m.MatchedStayID == nil || testkit.Value[string](b, `SELECT coalesce(max(user_id::text), '') FROM timeline_stays WHERE id = $1`, *m.MatchedStayID) != anna.ID.String() {
			t.Errorf("%s: the stay is not there: %+v", when, m)
		}
	}
	visited("after the timeline was made", early)
	anna.Rebuild()
	visited("after another rebuild", early)

	moved := create(anna, during("2026-09-09"))
	s := addStop(anna, moved, place(testkit.Place{Lat: 49.9, Lon: 24.2}))
	if s.IsVisited {
		t.Error("visited where nobody was")
	}
	anna.Put(s.in(moved), place(office)).Want(200)
	visited("after the stop was moved", moved)

	later := create(anna, during("2026-09-01"))
	if addStop(anna, later, place(office)).IsVisited {
		t.Error("visited on another day")
	}
	anna.Put(later.path(), during("2026-09-09")).Want(200)
	visited("after the dates were changed", later)
}

func TestVisitsAreNotMatchedAfterARebuildWhenThatIsSwitchedOff(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_TRIP_VISIT_MATCHING_AUTO_APPLY_ON_REGENERATION": "false"})
	anna := b.User("anna")
	home, day := testkit.Place{Lat: 49.842, Lon: 24.031}, time.Date(2026, 9, 9, 6, 0, 0, 0, time.UTC)
	tr := create(anna, dated("Trip", "2026-09-09", "2026-09-10"))
	addStop(anna, tr, M{"title": "Home", "latitude": home.Lat, "longitude": home.Lon})
	anna.Record(new(testkit.Track).Stay(home, day, day.Add(3*time.Hour)))
	anna.Update()
	if len(anna.Stays()) == 0 || testkit.JSON[[]stop](anna.Get(tr.path() + "/plan-items").Want(200))[0].IsVisited {
		t.Error("the visit was found")
	}
}
