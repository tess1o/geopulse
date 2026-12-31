package mapmatch_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const path = "/map-matching-jobs"

type location struct {
	Lat, Lon, Accuracy float64
	Time               int64
	Type               string
}

type traced struct {
	Shape                                         []location
	Costing, Shape_match, Format, Directions_type string
	Begin_time                                    int64
	Use_timestamps                                bool
}

// roads is a Valhalla server where every road is where the points are, unless answer says something else.
type roads struct {
	url string

	mu     sync.Mutex
	asked  []traced
	answer func(traced) (status int, body any)
}

func (r *roads) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	status, body := 200, any(M{})
	if q.URL.Path == "/trace_route" {
		var t traced
		if err := json.UnmarshalRead(q.Body, &t, json.MatchCaseInsensitiveNames(true)); err != nil {
			panic(err)
		}
		r.asked = append(r.asked, t)
		body = M{"type": "Feature", "geometry": M{"coordinates": along(t.Shape)}}
		if r.answer != nil {
			status, body = r.answer(t)
		}
	} else if r.answer != nil {
		status, body = r.answer(traced{})
	}
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, body)
}

func along(shape []location) (coordinates [][]float64) {
	for _, l := range shape {
		coordinates = append(coordinates, []float64{l.Lon, l.Lat})
	}
	return coordinates
}

func (r *roads) say(status int, body any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answer = func(traced) (int, any) { return status, body }
}

func (r *roads) repair() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answer = nil
}

func (r *roads) calls() []traced {
	r.mu.Lock()
	defer r.mu.Unlock()
	asked := r.asked
	r.asked = nil
	return asked
}

// busy lets the worker wait for the answer about a trip until release is called, so that it does not touch what a request leaves behind.
func (f *fixture) busy(trip int64) (release func()) {
	f.t.Helper()
	asked, released := make(chan struct{}), make(chan struct{})
	once := sync.OnceFunc(func() { close(asked) })
	f.mu.Lock()
	f.answer = func(traced) (int, any) {
		once()
		<-released
		return 503, "down"
	}
	f.mu.Unlock()
	f.resolve(trip)
	if err := f.b.Matches.Check(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		close(released)
		f.t.Fatal("the worker does not ask for the trip")
	}
	return func() { close(released) }
}

type fixture struct {
	t *testing.T
	b *testkit.Backend
	u *testkit.User
	*roads
	adminUser *testkit.User
}

func start(t *testing.T) *fixture {
	t.Parallel()
	b := testkit.Start(t)
	f := &fixture{t, b, b.User("owner"), &roads{}, b.User("admin")}
	b.Exec(`UPDATE users SET role = 'ADMIN' WHERE id = $1`, f.adminUser.ID)
	server := httptest.NewServer(f.roads)
	t.Cleanup(server.Close)
	f.url = server.URL
	f.set("enabled", "true")
	f.set("valhalla.base-url", server.URL+"/")
	f.wants(f.u)
	return f
}

func (f *fixture) set(key, value string) { f.t.Helper(); f.b.Set("map-matching."+key, value) }

func (f *fixture) wants(u *testkit.User) {
	f.b.Exec(`UPDATE users SET timeline_display_preferences = '{"mapMatchingEnabled": true}' WHERE id = $1`, u.ID)
}

// trip has a point every two minutes, with 500 m between them.
func (f *fixture) trip(u *testkit.User, start time.Time, minutes int, movement string) int64 {
	f.b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, source_type, created_at)
		SELECT $1, 'phone', st_setsrid(st_makepoint(30, 50 + n * 0.0045), 4326), $2::timestamptz + n * interval '2 minutes', 5, 'OWNTRACKS', now() FROM generate_series(0, $3::int / 2) n
		ON CONFLICT DO NOTHING`, u.ID, start, minutes)
	return f.tripAgain(u, start, minutes, movement)
}

// tripAgain is what a rebuild of the timeline makes of the same points.
func (f *fixture) tripAgain(u *testkit.User, start time.Time, minutes int, movement string) int64 {
	return testkit.Value[int64](f.b, `INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2, $3, 1000, $4, st_setsrid(st_makepoint(30, 50), 4326), st_setsrid(st_makepoint(30, 51), 4326), now(), now()) RETURNING id`, u.ID, start, minutes*60, movement)
}

type resolution struct {
	TripID, TargetID     int64
	Status, Source       string
	Error                *struct{ Key, Fallback string }
	RetryAt, CompletedAt *time.Time
	PollAfterMs          int
	Segments             [][]struct{ Longitude, Latitude float64 }
}

func (r resolution) why() string {
	if r.Error == nil {
		return r.Status
	}
	return r.Status + " " + r.Error.Key + ": " + r.Error.Fallback
}

func (f *fixture) resolve(trips ...int64) []resolution {
	f.t.Helper()
	r := testkit.JSON[struct {
		Enabled  bool
		Provider string
		Trips    []resolution
	}](f.u.Post(path, M{"tripIds": trips}).Want(200))
	if !r.Enabled || r.Provider != "valhalla" || len(r.Trips) != len(trips) {
		f.t.Fatalf("got %+v", r)
	}
	return r.Trips
}

// work wakes the worker and waits for its end.
func (f *fixture) work() M {
	f.t.Helper()
	before := f.state()["diagnostics"].(M)["lastWorkerCycleCompletedAt"]
	if err := f.b.Matches.Check(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	var state M
	f.b.Eventually("the worker has ended", func() bool {
		state = f.state()
		return !state["worker"].(M)["running"].(bool) && state["diagnostics"].(M)["lastWorkerCycleCompletedAt"] != before
	})
	return state
}

func (f *fixture) state() M {
	f.t.Helper()
	return testkit.JSON[M](f.adminUser.Get("/admin/settings/map-matching/status").Want(200))
}

func (f *fixture) statuses() string {
	return testkit.Value[string](f.b, `SELECT coalesce(string_agg(status || ' ' || source || ' ' || attempts, ', ' ORDER BY id), '') FROM timeline_trip_path_matches`)
}

func day(ago int) time.Time { return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -ago) }

func TestATripIsQueuedMatchedAndKept(t *testing.T) {
	f := start(t)
	id := f.trip(f.u, day(3), 20, "CAR")
	first := f.resolve(id)[0]
	if first.Status != "QUEUED" || first.TargetID == 0 || first.TripID != id {
		t.Errorf("got %+v", first)
	}
	if waiting := f.resolve(id)[0]; waiting.Status != "QUEUED" || waiting.Source != "ON_DEMAND" || waiting.RetryAt == nil || waiting.PollAfterMs != 5000 {
		t.Errorf("got %+v", waiting)
	}
	f.work()
	calls := f.calls()
	if len(calls) != 1 || len(calls[0].Shape) != 11 {
		t.Fatalf("asked %+v", calls)
	}
	q := calls[0]
	if q.Costing != "auto" || q.Shape_match != "map_snap" || q.Format != "geojson" || q.Directions_type != "none" || !q.Use_timestamps || q.Begin_time != day(3).Unix() ||
		q.Shape[0] != (location{50, 30, 5, day(3).Unix(), "break"}) || q.Shape[1].Type != "through" || q.Shape[10].Type != "break" {
		t.Errorf("asked %+v", q)
	}
	done := testkit.JSON[[]resolution](f.u.Post(path+"/searches", M{"targetIds": []any{first.TargetID, nil, first.TargetID, 999999}}).Want(200))
	if len(done) != 1 || done[0].Status != "COMPLETED" || done[0].CompletedAt == nil || done[0].PollAfterMs != 0 || len(done[0].Segments) != 1 || len(done[0].Segments[0]) != 11 || done[0].Segments[0][0].Longitude != 30 {
		t.Errorf("got %+v", done)
	}

	// The timeline is rebuilt: another trip with the same points.
	f.b.Exec(`DELETE FROM timeline_trips WHERE id = $1`, id)
	again := f.resolve(f.tripAgain(f.u, day(3), 20, "MOTORCYCLE"))[0]
	if again.Status != "COMPLETED" || again.TargetID != first.TargetID || again.TripID == id {
		t.Errorf("got %+v", again)
	}
	if other := f.resolve(f.tripAgain(f.u, day(3), 20, "WALK"))[0]; other.Status != "QUEUED" || other.TargetID == first.TargetID {
		t.Errorf("another movement type needs another way: %+v", other)
	}
	f.set("max-input-points", "50")
	if other := f.resolve(again.TripID)[0]; other.Status != "QUEUED" {
		t.Errorf("another setting needs another way: %+v", other)
	}
}

func TestTripsWithoutRoads(t *testing.T) {
	f := start(t)
	train, short, long := f.trip(f.u, day(3), 20, "TRAIN"), f.trip(f.u, day(4), 1, "CAR"), f.trip(f.u, day(6), 60*24+1, "CAR")
	drawn := f.trip(f.u, day(7), 20, "CAR")
	f.b.Exec(`UPDATE timeline_trips SET manual_route = '[]' WHERE id = $1`, drawn)
	var got []string
	for _, r := range f.resolve(train, short, long, drawn) {
		got = append(got, r.why())
	}
	want := []string{
		"SKIPPED mapMatching.skipped.unsupportedMovementType: Movement type is not supported by road/path map matching",
		"SKIPPED mapMatching.skipped.insufficientPoints: Trip has fewer than two eligible GPS points",
		"SKIPPED mapMatching.skipped.durationLimit: Trip exceeds configured map-matching duration limit",
		"UNAVAILABLE",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %s", strings.Join(got, "\n"))
	}
	f.set("valhalla.base-url", "")
	if r := f.resolve(train)[0]; r.why() != "UNAVAILABLE mapMatching.unavailable.providerNotConfigured: Valhalla is not configured" {
		t.Errorf("got %s", r.why())
	}
	if s := f.statuses(); s != "" {
		t.Errorf("queued %s", s)
	}
}

func TestPointsThatAreNotAccurateDoNotCount(t *testing.T) {
	f := start(t)
	id := f.trip(f.u, day(3), 20, "CAR")
	f.b.Exec(`UPDATE gps_points SET accuracy = 5000 WHERE extract(minute FROM timestamp) IN (4, 6)`)
	f.b.Exec(`UPDATE gps_points SET accuracy = NULL WHERE extract(minute FROM timestamp) = 8`)
	f.resolve(id)
	f.work()
	if calls := f.calls(); len(calls) != 1 || len(calls[0].Shape) != 9 {
		t.Errorf("asked %+v", calls)
	}
}

func TestWhoGetsRoads(t *testing.T) {
	f := start(t)
	other := f.b.User("other")
	id := f.trip(f.u, day(3), 20, "CAR")
	disabled := func(u *testkit.User) {
		t.Helper()
		if r := testkit.JSON[M](u.Post(path, M{"tripIds": []int64{id}}).Want(200)); r["enabled"] != false || len(r["trips"].([]any)) != 0 {
			t.Errorf("got %v", r)
		}
	}
	disabled(other)
	f.wants(other)
	if r := testkit.JSON[M](other.Post(path, M{"tripIds": []int64{id}}).Want(200)); r["enabled"] != true || len(r["trips"].([]any)) != 0 {
		t.Errorf("the trip of somebody else: %v", r)
	}
	target := f.resolve(id)[0].TargetID
	if r := testkit.JSON[[]M](other.Post(path+"/searches", M{"targetIds": []int64{target}}).Want(200)); len(r) != 0 {
		t.Errorf("the way of somebody else: %v", r)
	}
	f.set("enabled", "false")
	disabled(f.u)

	many := make([]int64, 101)
	for i := range many {
		many[i] = int64(i)
	}
	f.u.Post(path, M{"tripIds": many}).Want(200) // switched off
	f.u.Post(path+"/searches", M{"targetIds": many}).WantProblem(400, "INVALID_MAP_MATCHING_REQUEST")
	f.set("enabled", "true")
	f.u.Post(path, M{"tripIds": many}).WantProblem(400, "INVALID_MAP_MATCHING_REQUEST")
	f.u.Post(path, M{}).Want(200)
	f.u.Post(path+"/searches", M{}).Want(200)
	f.b.Anonymous().Post(path, M{}).Want(401)
	reader := f.u.WithAPIToken("read")
	reader.Post(path+"/searches", M{}).Want(200)
	reader.Post(path, M{}).Want(403)
}

func TestFailures(t *testing.T) {
	f := start(t)
	id := f.trip(f.u, day(3), 20, "CAR")
	f.say(503, "overloaded")
	f.resolve(id)
	state := f.work()
	r := f.resolve(id)[0]
	if r.Status != "QUEUED" || r.Error == nil || r.Error.Key != "mapMatching.error.failed" || !strings.Contains(r.Error.Fallback, "503") || !strings.Contains(r.Error.Fallback, "overloaded") {
		t.Errorf("got %+v", r)
	}
	if wait := time.Until(*r.RetryAt); wait < 4*time.Minute || wait > 5*time.Minute || r.PollAfterMs != 60_000 {
		t.Errorf("again in %v, asked again after %d ms", wait, r.PollAfterMs)
	}
	if state["worker"].(M)["phase"] != "IDLE" {
		t.Errorf("a failure of one trip does not stop the rest: %v", state["worker"])
	}
	now := func() { f.b.Exec(`UPDATE timeline_trip_path_matches SET next_attempt_at = now()`) }
	health := func() string {
		return testkit.Value[string](f.b, `SELECT status || ' ' || coalesce(last_error_code, '') FROM external_integration_health WHERE integration_type = 'MAP_MATCHING'`)
	}
	if got := health(); got != "PROVIDER_UNAVAILABLE HTTP_503" {
		t.Errorf("got %s", got)
	}
	for range 2 {
		now()
		f.work()
	}
	if r := f.resolve(id)[0]; r.Status != "FAILED" || r.CompletedAt == nil || r.PollAfterMs != 0 || r.RetryAt != nil {
		t.Errorf("after three attempts: %+v", r)
	}

	walk := f.tripAgain(f.u, day(3), 20, "WALK")
	f.repair()
	f.resolve(f.trip(f.u, day(4), 20, "CAR"))
	f.work()
	if got := health(); !strings.HasPrefix(got, "HEALTHY") {
		t.Errorf("got %s", got)
	}
	f.say(400, M{"error_code": 171, "error": "No suitable edges near location"})
	f.resolve(walk)
	f.work()
	if r := f.resolve(walk)[0]; r.Status != "FAILED" || !strings.Contains(r.Error.Fallback, "No suitable edges") {
		t.Errorf("there is no way, so trying again does not help: %+v", r)
	}
	if got := health(); !strings.HasPrefix(got, "HEALTHY") {
		t.Errorf("one trip says nothing about the server: %s", got)
	}
}

// Only what may be over in a while is tried again.
func TestWhichFailuresAreTriedAgain(t *testing.T) {
	f := start(t)
	id := f.trip(f.u, day(3), 20, "CAR")
	try := func(what, want string) {
		t.Helper()
		f.b.Exec(`DELETE FROM timeline_trip_path_matches`)
		f.resolve(id)
		f.work()
		if got := testkit.Value[string](f.b, `SELECT concat_ws(' ', status, completed_at IS NULL) FROM timeline_trip_path_matches`); got != want {
			t.Errorf("%s: got %s, want %s", what, got, want)
		}
	}
	for status, want := range map[int]string{400: "FAILED f", 404: "FAILED f", 408: "PENDING t", 429: "PENDING t", 500: "PENDING t"} {
		f.say(status, M{"error_code": 443, "error": "x"})
		try(fmt.Sprint(status), want)
	}
	f.set("valhalla.base-url", "http://127.0.0.1:1")
	try("no server", "PENDING t")
}

func TestAWayThatIsNotLikeTheTripIsNotShown(t *testing.T) {
	f := start(t)
	id := f.trip(f.u, day(3), 20, "CAR")
	way := func(from, to float64) M {
		return M{"trip": M{"legs": []M{{"shape": polyline([][2]float64{{from, 30}, {to, 30}})}}}}
	}
	try := func(answer any, want string) {
		t.Helper()
		f.b.Exec(`DELETE FROM timeline_trip_path_matches`)
		f.say(200, answer)
		f.resolve(id)
		f.work()
		if r := f.resolve(id)[0]; r.why() != want {
			t.Errorf("got %s, want %s", r.why(), want)
		}
	}
	const partial = "SKIPPED mapMatching.error.failed: Valhalla matched only a disconnected or partial route; retaining raw GPS path"
	try(M{}, "SKIPPED mapMatching.error.failed: Valhalla returned fewer than two matched points")
	try(way(50, 50.001), partial) // 100 of 5,000 m
	try(way(50, 50.045), "COMPLETED")
	connected := way(50, 50.02)
	connected["alternates"] = []M{way(50.0205, 50.045)}
	try(connected, "COMPLETED")
	if ways := f.resolve(id)[0].Segments; len(ways) != 2 || ways[1][0].Latitude != 50.0205 {
		t.Errorf("got %v", ways)
	}
	torn := way(50, 50.02)
	torn["alternates"] = []M{way(50.03, 50.045)}
	try(torn, partial)
}

// polyline writes positions as Valhalla does.
func polyline(positions [][2]float64) string {
	var text strings.Builder
	write := func(v int) {
		v <<= 1
		if v < 0 {
			v = ^v
		}
		for ; v >= 0x20; v >>= 5 {
			text.WriteByte(byte(v&0x1f|0x20) + 63)
		}
		text.WriteByte(byte(v) + 63)
	}
	var lat, lon int
	for _, p := range positions {
		north, east := int(p[0]*1e6+.5), int(p[1]*1e6+.5)
		write(north - lat)
		write(east - lon)
		lat, lon = north, east
	}
	return text.String()
}

func TestTheTripsOfAnImportAreMatchedWhileTheUserIsMoving(t *testing.T) {
	f := start(t)
	f.set("automatic.enabled", "true")
	imported := []int64{f.trip(f.u, day(70), 20, "CAR"), f.trip(f.u, day(69), 20, "CAR"), f.trip(f.u, day(68), 20, "CAR")}
	changed := func(from, to time.Time) {
		t.Helper()
		if err := f.b.Matches.TimelineChanged(t.Context(), f.u.ID, from, to); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	live := f.trip(f.u, now.Add(-10*time.Minute), 8, "CAR")
	changed(day(70), now)
	changed(now.Add(-10*time.Minute), now)
	state := f.work()
	matched := func(id int64) bool {
		return testkit.Value[bool](f.b, `SELECT EXISTS (SELECT 1 FROM timeline_trip_path_matches WHERE trip_id = $1 AND status = 'MATCHED' AND source = 'AUTOMATIC')`, id)
	}
	for _, id := range imported {
		if !matched(id) {
			t.Errorf("trip %d of the import is not matched", id)
		}
	}
	if testkit.Value[int](f.b, `SELECT count(*) FROM timeline_trip_path_matches WHERE trip_id = $1`, live) != 0 {
		t.Error("the trip that has just ended may still change")
	}
	d := state["diagnostics"].(M)
	next, err := time.Parse(time.RFC3339, d["nextReconciliationEligibleAt"].(string))
	if want := now.Add(13 * time.Minute); err != nil || !next.Equal(want) || d["pendingReconciliations"] != 1.0 {
		t.Errorf("the rest is looked at at %v, want %v: %v", next, want, d)
	}
	f.b.Exec(`UPDATE timeline_trips SET timestamp = timestamp - interval '15 minutes' WHERE id = $1`, live)
	f.b.Exec(`UPDATE gps_points SET timestamp = timestamp - interval '15 minutes' WHERE timestamp > now() - interval '1 hour'`)
	changed(now.Add(-time.Hour), now)
	if f.work(); !matched(live) {
		t.Error("the trip has not changed for a while")
	}
}

func TestTripsOfTheTimelineAreMatchedWhenItIsRebuilt(t *testing.T) {
	f := start(t)
	f.set("automatic.enabled", "true")
	from, to := testkit.Place{Lat: 50.45, Lon: 30.52}, testkit.Place{Lat: 50.55, Lon: 30.62}
	begin := day(3).Add(8 * time.Hour)
	f.u.Record(new(testkit.Track).Stay(from, begin, begin.Add(time.Hour)).Drive(from, to, begin.Add(61*time.Minute), begin.Add(90*time.Minute)).Stay(to, begin.Add(91*time.Minute), begin.Add(3*time.Hour)))
	f.u.Rebuild()
	f.b.Eventually("the trip is matched", func() bool { return f.statuses() == "MATCHED AUTOMATIC 1" })

	f.set("automatic.enabled", "false")
	f.b.Exec(`DELETE FROM timeline_trip_path_matches; DELETE FROM map_matching_reconciliations`)
	f.u.Rebuild()
	f.work()
	if s := f.statuses(); s != "" {
		t.Errorf("switched off, but %s", s)
	}
}

func TestAPeriodAddedWhileAnotherIsLookedThrough(t *testing.T) {
	f := start(t)
	f.set("automatic.enabled", "true")
	old, recent := f.trip(f.u, day(70), 20, "CAR"), f.trip(f.u, day(2), 20, "CAR")
	// The worker has claimed the period, and asks for the roads of the recent trip, when an import adds the other one.
	added := false
	f.answer = func(q traced) (int, any) {
		if !added {
			added = true
			if err := f.b.Matches.TimelineChanged(t.Context(), f.u.ID, day(70), day(0)); err != nil {
				t.Error(err)
			}
		}
		return 200, M{"geometry": M{"coordinates": along(q.Shape)}}
	}
	if err := f.b.Matches.TimelineChanged(t.Context(), f.u.ID, day(3), day(1)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{recent, old} {
		f.b.Eventually("both trips are matched", func() bool {
			return testkit.Value[bool](f.b, `SELECT EXISTS (SELECT 1 FROM timeline_trip_path_matches WHERE trip_id = $1 AND status = 'MATCHED')`, id)
		})
	}
}

func TestHistory(t *testing.T) {
	f := start(t)
	other := f.b.User("other")
	for i := range 60 {
		f.trip(f.u, day(100-i), 4, "CAR")
	}
	f.trip(other, day(30), 20, "TRAIN")
	f.set("backfill.enabled", "true")
	if err := f.b.Matches.SettingChanged(t.Context(), "map-matching.max-attempts"); err != nil {
		t.Fatal(err)
	}
	if state := f.work(); state["backfill"].(M)["totalUsers"] != 0.0 {
		t.Errorf("only switching it on starts the history: %v", state)
	}
	if err := f.b.Matches.SettingChanged(t.Context(), "map-matching.backfill.enabled"); err != nil {
		t.Fatal(err)
	}
	state := f.work()
	if got := fmt.Sprint(state["backfill"], state["queue"], state["diagnostics"].(M)["targetsByStatus"], state["diagnostics"].(M)["targetsBySource"], state["diagnostics"].(M)["pendingReconciliationsBySource"]); got !=
		"map[completedUsers:2 enabled:true percent:100 remainingTrips:0 remainingUsers:0 scannedTrips:61 totalTrips:61 totalUsers:2] map[oldestQueuedAt:<nil> processing:0 queued:0] map[MATCHED:60] map[HISTORICAL:60] map[]" {
		t.Errorf("got %s", got)
	}
	f.set("automatic.enabled", "true") // the history is over, but a trip of that time is found all the same
	late := f.trip(f.u, day(90).Add(12*time.Hour), 20, "CAR")
	if err := f.b.Matches.TimelineChanged(t.Context(), f.u.ID, day(90), day(1)); err != nil {
		t.Fatal(err)
	}
	f.b.Eventually("the late trip is matched", func() bool {
		return testkit.Value[bool](f.b, `SELECT EXISTS (SELECT 1 FROM timeline_trip_path_matches WHERE trip_id = $1 AND status = 'MATCHED' AND source = 'AUTOMATIC')`, late)
	})
	if w := state["worker"].(M); w["phase"] != "IDLE" || w["lastError"] != nil || w["trigger"] == nil || w["startedAt"] == nil || w["lastActivityAt"] == nil {
		t.Errorf("got %v", w)
	}
}

func TestAPeriodWithoutTripsEnds(t *testing.T) {
	f := start(t)
	f.set("automatic.enabled", "true")
	if err := f.b.Matches.TimelineChanged(t.Context(), f.u.ID, day(5), day(4)); err != nil {
		t.Fatal(err)
	}
	f.b.Eventually("the period is done", func() bool {
		return testkit.Value[int](f.b, `SELECT count(*) FROM map_matching_reconciliations WHERE completed_at IS NOT NULL AND total_trips = 0`) == 1
	})
	f.trip(f.u, day(5), 20, "CAR")
	if err := f.b.Matches.TimelineChanged(t.Context(), f.u.ID, day(5), day(4)); err != nil {
		t.Fatal(err)
	}
	f.b.Eventually("the trip that came later is matched", func() bool { return f.statuses() == "MATCHED AUTOMATIC 1" })
}

// Trips that are deleted while the history is looked through do not leave it unfinished.
func TestHistoryWithTripsThatAreGone(t *testing.T) {
	f := start(t)
	f.set("backfill.enabled", "true")
	f.trip(f.u, day(100), 20, "CAR")
	f.b.Exec(`INSERT INTO map_matching_reconciliations (user_id, source, range_start, range_end, cursor_at, cursor_trip_id, eligible_at, total_trips, scanned_trips)
		VALUES ($1, 'HISTORICAL', $2, $3, $4, 0, now(), 1616, 1565)`, f.u.ID, day(120), day(10), day(50))
	if b := f.work()["backfill"].(M); b["remainingTrips"] != 0.0 || b["percent"] != 100.0 || b["completedUsers"] != 1.0 {
		t.Errorf("got %v", b)
	}
}

func TestTheWorkOfAServerThatWasStoppedIsDoneAgain(t *testing.T) {
	f := start(t)
	f.resolve(f.trip(f.u, day(3), 20, "CAR"))
	f.b.Exec(`UPDATE timeline_trip_path_matches SET status = 'PROCESSING', attempts = 1, locked_at = now() - interval '14 minutes'`)
	f.work()
	if s := f.statuses(); s != "PROCESSING ON_DEMAND 1" {
		t.Errorf("it may still be at work: %s", s)
	}
	f.b.Exec(`UPDATE timeline_trip_path_matches SET locked_at = now() - interval '16 minutes'`)
	f.work()
	if s := f.statuses(); s != "MATCHED ON_DEMAND 2" {
		t.Errorf("got %s", s)
	}
}

func (f *fixture) store(status string, trip any, ago time.Duration) {
	f.b.Exec(`INSERT INTO timeline_trip_path_matches (trip_id, user_id, provider, profile, config_hash, input_hash, status, attempts, next_attempt_at, completed_at, matched_segments_json, source, priority, created_at, updated_at)
		VALUES ($1, $2, 'valhalla', 'auto', 'config', gen_random_uuid()::text, $3, 3, now(), $4, '[]', 'HISTORICAL', 10, $4, $4)`, trip, f.u.ID, status, time.Now().Add(-ago))
}

func TestOldResultsAreDeleted(t *testing.T) {
	f := start(t)
	const day = 24 * time.Hour
	trip := f.trip(f.u, time.Now().Add(-200*day), 20, "CAR")
	f.store("MATCHED", nil, 31*day)
	f.store("PENDING", nil, 2*time.Hour)
	f.store("FAILED", nil, 29*day)
	f.store("PENDING", nil, 30*time.Minute)
	f.store("MATCHED", trip, 400*day)
	f.b.Exec(`INSERT INTO map_matching_reconciliations (user_id, source, range_start, range_end, cursor_at, cursor_trip_id, eligible_at) VALUES ($1, 'AUTOMATIC', now(), now(), now(), 0, now())`, f.u.ID)
	left := func(want int) {
		t.Helper()
		if err := f.b.Matches.DeleteOld(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := testkit.Value[int](f.b, `SELECT count(*) FROM timeline_trip_path_matches`); n != want {
			t.Errorf("%d are left, want %d", n, want)
		}
	}
	left(5) // the trips of the user are still looked through, and may need them
	f.b.Exec(`UPDATE map_matching_reconciliations SET completed_at = now()`)
	left(3)
}

func TestAnAdministratorStartsEverythingAgain(t *testing.T) {
	f := start(t)
	admin := f.adminUser
	const rebuilds = "/admin/settings/map-matching/rebuilds"
	admin.Post(rebuilds, nil).WantProblem(400, "MAP_MATCHING_BACKFILL_DISABLED")
	f.set("enabled", "false")
	admin.Post(rebuilds, nil).WantProblem(400, "MAP_MATCHING_DISABLED")
	f.set("enabled", "true")
	f.set("backfill.enabled", "true")
	f.set("valhalla.base-url", "")
	admin.Post(rebuilds, nil).WantProblem(400, "MAP_MATCHING_PROVIDER_NOT_CONFIGURED")
	f.set("valhalla.base-url", f.url)
	admin.Post(rebuilds+"?mode=some", nil).WantProblem(400, "MAP_MATCHING_MODE_INVALID")
	f.u.Post(rebuilds, nil).Want(403)

	trip := f.trip(f.u, day(3), 20, "CAR")
	defer f.busy(trip)()
	fill := func() {
		f.b.Exec(`DELETE FROM timeline_trip_path_matches`)
		for _, status := range []string{"MATCHED", "FAILED", "SKIPPED", "PENDING"} {
			f.store(status, trip, time.Hour)
		}
		f.store("FAILED", nil, time.Hour)
		f.store("MATCHED", nil, time.Hour)
		f.b.Exec(`UPDATE timeline_trip_path_matches SET next_attempt_at = now() + interval '1 hour' WHERE status = 'PENDING'`)
	}
	fill()
	f.b.Exec(`UPDATE timeline_trip_path_matches SET last_error = 'old'`)
	admin.Post(rebuilds, nil).Want(200)
	const rows = `SELECT string_agg(concat_ws(' ', status, attempts, last_error, completed_at IS NULL, matched_segments_json IS NULL, next_attempt_at <= now()), ', ' ORDER BY id) FROM timeline_trip_path_matches`
	if got, want := testkit.Value[string](f.b, rows), "MATCHED 3 old f f t, PENDING 0 t t t, PENDING 0 t t t, PENDING 3 old f f f, MATCHED 3 old f f t"; got != want { // what waits already, waits on
		t.Errorf("got  %s\nwant %s", got, want)
	}
	f.b.Exec(`DELETE FROM audit_log`)
	for mode, want := range map[string]string{"": "map[affectedTargets:2 mode:UNSUCCESSFUL purgedDetachedTargets:1 queuedUsers:1]", "?mode=%20all": "map[affectedTargets:6 mode:ALL purgedDetachedTargets:0 queuedUsers:1]"} {
		fill()
		if got := fmt.Sprint(testkit.JSON[M](admin.Post(rebuilds+mode, nil).Want(200))); got != want {
			t.Errorf("%s: got %s", mode, got)
		}
	}
	if got := testkit.Value[string](f.b, `SELECT string_agg(action_type || ' ' || target_id || ' ' || (details->>'affectedTargets'), ', ' ORDER BY action_type) FROM audit_log WHERE action_type LIKE 'MAP%'`); got !=
		"MAP_MATCHING_CACHE_CLEARED map-matching.cache 6, MAP_MATCHING_HISTORICAL_REBUILD map-matching.historical-rebuild 2" {
		t.Errorf("logged %s", got)
	}
}

func TestTestingTheServer(t *testing.T) {
	f := start(t)
	const tests = "/admin/settings/map-matching/valhalla/connection-tests"
	want := func(want string) {
		t.Helper()
		if got := fmt.Sprint(testkit.JSON[M](f.adminUser.Post(tests, nil).Want(200))); got != strings.ReplaceAll(want, "ADDRESS", f.url+"/status") {
			t.Errorf("got %s", got)
		}
	}
	want("map[provider:valhalla statusCode:200 success:true url:ADDRESS]")
	f.set("enabled", "false")
	f.say(502, "bad gateway")
	want(`map[detail:"bad gateway" provider:valhalla statusCode:502 success:false url:ADDRESS]`)
	f.set("valhalla.base-url", "")
	want("map[detail:Valhalla base URL is not configured provider:valhalla statusCode:0 success:false]")
	f.u.Post(tests, nil).Want(403)
}
