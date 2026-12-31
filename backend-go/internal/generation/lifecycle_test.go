package generation_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// A request for a rebuild must never be lost, and never be done again and again.

var noon = on("2026-09-07")

func commute() (home, drive, office *testkit.Track) {
	return new(testkit.Track).Stay(testkit.Home, noon("06:00"), noon("08:00")),
		new(testkit.Track).Drive(testkit.Home, testkit.Office, noon("08:01"), noon("08:20")),
		new(testkit.Track).Stay(testkit.Office, noon("08:21"), noon("12:00"))
}

func requested(b *testkit.Backend, u *testkit.User) *generation.Requested {
	b.T().Helper()
	r, err := generation.PendingRequest(b.T().Context(), b.DB, u.ID)
	if err != nil {
		b.T().Fatal(err)
	}
	return r
}

func TestPointsAskForARebuildFromTheEarliestOn(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	home, drive, office := commute()
	revision := func() int64 {
		return testkit.Value[int64](b, `SELECT revision FROM timeline_rebuild_requests`)
	}
	u.Deliver(office.Messages())
	if r := requested(b, u); !r.From.Equal(noon("08:21")) {
		t.Errorf("from %v", r.From)
	}
	first := revision()
	u.Deliver(home.Messages())
	second := revision()
	if r := requested(b, u); !r.From.Equal(noon("06:00")) || second <= first {
		t.Errorf("from %v, revision %d after %d", r.From, second, first)
	}
	u.Deliver(home.Messages()) // they are there already
	if revision() != second {
		t.Error("duplicates ask for a rebuild")
	}
	u.Deliver(drive.Messages())
	if !u.Update() || requested(b, u) != nil {
		t.Error("the request is not done")
	}
	want(t, b, u, "stay 06:00-08:01 Kyiv, Ukraine, trip 08:02-08:21 CAR, stay 08:21-11:56 Kyiv, Ukraine")
	u.WantAsRebuilt()

	// Without a request only the current gap grows
	state := func() (ids string, end time.Time) {
		return testkit.Value[string](b, `SELECT string_agg(id::text, ' ' ORDER BY id) FROM timeline_stays`), testkit.Value[time.Time](b, `SELECT max(end_time) FROM timeline_data_gaps`)
	}
	ids, end := state()
	timeline := u.Timeline()
	if u.Update() {
		t.Error("something was rebuilt")
	}
	if newIDs, newEnd := state(); newIDs != ids || !newEnd.After(end) || u.Timeline() != timeline {
		t.Errorf("stays %s, then %s; gap until %v, then %v", ids, newIDs, end, newEnd)
	}

	ben := b.User("ben")
	if ben.Update() || ben.Timeline() != "" {
		t.Error("a user without points has a timeline")
	}
}

func TestPointThatArrivesDuringARebuild(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	home, drive, office := commute()
	u.Record(home)
	u.Deliver(append(drive.Messages(), office.Messages()...))
	release := b.Geocoder.Hold()
	defer release()
	done := make(chan error, 1)
	go func() {
		_, err := b.Timelines.Update(t.Context(), u.ID)
		done <- err
	}()
	b.Eventually("the rebuild asks for an address", func() bool { return b.Geocoder.Calls() > 0 })

	// Neither the point nor another run waits for it
	u.Deliver([]testkit.Message{{Lat: testkit.Home.Lat, Lon: testkit.Home.Lon + 0.0001, Time: noon("07:02"), Accuracy: 10}})
	if _, err := b.Timelines.Update(t.Context(), u.ID); !errors.Is(err, generation.ErrBusy) {
		t.Errorf("the second run: %v", err)
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r := requested(b, u); r == nil || !r.From.Equal(noon("07:02")) {
		t.Errorf("requested: %+v", r)
	}
	u.Update()
	u.WantAsRebuilt()
}

func TestRequestsMadeDuringARebuildStay(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	request := func(at string) {
		from := time.Unix(0, 0)
		if at != "" {
			from = noon(at)
		}
		if err := generation.Request(t.Context(), b.DB, u.ID, from); err != nil {
			t.Fatal(err)
		}
	}
	window := func(from, to string) {
		if err := generation.RequestWindow(t.Context(), b.DB, u.ID, micros(from), micros(to)); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(r *generation.Requested, windowOnly bool) {
		t.Helper()
		if err := pg.InTx(t.Context(), b.DB, func(tx pg.DB) error { return r.Finish(t.Context(), tx, u.ID, windowOnly) }); err != nil {
			t.Fatal(err)
		}
	}
	check := func(from, open, until string) *generation.Requested {
		t.Helper()
		r := requested(b, u)
		at := func(p *time.Time) string {
			if p == nil {
				return ""
			}
			return p.UTC().Format("15:04")
		}
		if r == nil || at(&r.From) != from || at(r.OpenFrom) != open || at(r.WindowTo) != until {
			t.Fatalf("requested: %+v, want %s, %s, %s", r, from, open, until)
		}
		return r
	}

	// A complete rebuild
	request("")
	window("06:00", "12:00")
	r := requested(b, u)
	request("11:00")
	request("05:00")
	window("04:00", "06:00")
	window("14:00", "15:00")
	finish(r, false)
	r = check("04:00", "05:00", "15:00")
	request("") // another change of the options needs another complete rebuild
	finish(r, false)
	finish(check("00:00", "00:00", ""), false)
	if requested(b, u) != nil {
		t.Error("something is left")
	}

	// A rebuild of the edited period only
	window("06:00", "08:00")
	request("11:00")
	r = requested(b, u)
	request("12:00")
	window("09:00", "10:00")
	finish(r, true)
	finish(check("09:00", "11:00", "10:00"), true)
	r = check("11:00", "11:00", "")

	// Together with the timeline
	request("13:00")
	failed := errors.New("failed")
	if err := pg.InTx(t.Context(), b.DB, func(tx pg.DB) error {
		if err := r.Finish(t.Context(), tx, u.ID, false); err != nil {
			t.Fatal(err)
		}
		return failed
	}); err != failed {
		t.Fatal(err)
	}
	check("11:00", "11:00", "")
	finish(r, false)
	check("13:00", "13:00", "")
}

func micros(at string) generation.Micros { return generation.Micros(noon(at).UnixMicro()) }

// A tracker that sends points all the time must not make a complete rebuild start from the beginning each time.
func TestCompleteRebuildIsDoneOnceAlthoughPointsKeepComing(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	home, _, _ := commute()
	u.Record(home)
	if err := generation.Request(t.Context(), b.DB, u.ID, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		b.Exec(`DELETE FROM timeline_stays`)
		b.Exec(`DELETE FROM reverse_geocoding_location`)
		release, calls := b.Geocoder.Hold(), b.Geocoder.Calls()
		done := make(chan error, 1)
		go func() {
			_, err := b.Timelines.Update(t.Context(), u.ID)
			done <- err
		}()
		b.Eventually("the rebuild asks for an address", func() bool { return b.Geocoder.Calls() > calls })
		at := noon("12:00").Add(time.Duration(i) * time.Minute)
		u.Deliver([]testkit.Message{{Lat: testkit.Home.Lat, Lon: testkit.Home.Lon, Time: at, Accuracy: 5}})
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if r := requested(b, u); r == nil || !r.From.Equal(at) || r.OpenFrom == nil || !r.OpenFrom.Equal(at) || r.FailedAttempts != 0 {
			t.Fatalf("after run %d: %+v", i, r)
		}
	}
	u.Update()
	u.WantAsRebuilt()
}

func TestFailingRebuildIsPutOffAndTriedAgain(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	home, drive, office := commute()
	u.Record(home)
	u.Update()
	u.Post("/timeline/corrections", testkit.M{"op": "PLACE_STAY", "anchorStart": noon("07:00"), "anchorEnd": noon("08:00"),
		"payload": testkit.M{"locationName": "Correction", "locationNameCustom": true, "latitude": 50.0, "longitude": 24.0}}).Want(200)
	u.WaitForRebuild()

	// Only the rebuild of the drive fails
	b.Exec(`ALTER TABLE timeline_trips ADD CONSTRAINT refuse_all CHECK (false) NOT VALID`)
	u.Deliver(append(drive.Messages(), office.Messages()...))
	for attempt := 1; attempt <= 3; attempt++ {
		if _, err := b.Timelines.Update(t.Context(), u.ID); err == nil || !strings.Contains(err.Error(), "refuse_all") {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if r := requested(b, u); r.FailedAttempts != attempt {
			t.Fatalf("after attempt %d: %+v", attempt, r)
		}
	}
	if text := testkit.Value[string](b, `SELECT last_error FROM timeline_rebuild_requests WHERE last_failed_at > now() - interval '1 minute'`); !strings.Contains(text, "refuse_all") {
		t.Errorf("the error is %q", text)
	}
	b.Exec(`ALTER TABLE timeline_trips DROP CONSTRAINT refuse_all`)
	if !u.Update() { // only the latest stays are kept up to date meanwhile
		t.Error("nothing was rebuilt")
	}
	if r := requested(b, u); r == nil || r.FailedAttempts != 3 {
		t.Errorf("requested: %+v", r)
	}
	b.Exec(`UPDATE timeline_rebuild_requests SET last_failed_at = now() - interval '61 minutes'`)
	u.Update()
	if requested(b, u) != nil {
		t.Error("the request is not done")
	}
	if got := draw(events(b, u)); !strings.Contains(got, "stay 07:00-08:00 Correction") || !strings.Contains(got, "stay 08:21-11:56") {
		t.Errorf("timeline = %s", got)
	}
	u.WantAsRebuilt()
}

func TestRegularJobLeavesUsersWithAJobAlone(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	home, _, office := commute()
	u.Record(home)
	release := b.Geocoder.Hold()
	defer release()
	u.Post("/timeline/jobs", nil).Want(200)
	b.Eventually("the job asks for an address", func() bool { return b.Geocoder.Calls() > 0 })
	u.Deliver(office.Messages())
	if err := b.Jobs.UpdateAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if requested(b, u) == nil {
		t.Error("the regular job has rebuilt the timeline")
	}
	release()
	b.Eventually("the job ends", func() bool { return u.Get("/timeline/jobs/current").Status == 204 })
	if err := b.Jobs.UpdateAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	u.WantAsRebuilt()
}

// Requests from before single changes were noted.
func TestMigrationOfRequests(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	migration, err := os.ReadFile("../migrate/sql/V36.97.0__Track_pending_rebuild_changes.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	for _, sql := range []string{`CREATE SCHEMA before`, `SET LOCAL search_path TO before`,
		`CREATE TABLE timeline_rebuild_requests (user_id uuid PRIMARY KEY, revision bigint, rebuild_from timestamptz, open_from timestamptz, window_to timestamptz)`,
		`INSERT INTO timeline_rebuild_requests VALUES ('00000000-0000-0000-0000-000000000001', 7, '1970-01-01Z', '1970-01-01Z', NULL),
			('00000000-0000-0000-0000-000000000002', 8, '2026-09-07T06:00Z', NULL, '2026-09-07T08:00Z'),
			('00000000-0000-0000-0000-000000000003', 9, '2026-09-07T04:00Z', '2026-09-07T05:00Z', '2026-09-07T06:00Z')`, string(migration)} {
		if _, err := tx.Conn().PgConn().Exec(t.Context(), sql).ReadAll(); err != nil {
			t.Fatal(err)
		}
	}
	var got string
	if err := tx.QueryRow(t.Context(), `SELECT string_agg(concat_ws(' ', revision, 'open', to_char(open_from, 'HH24:MI'), 'window', to_char(window_from, 'HH24:MI'), to_char(window_to, 'HH24:MI')), ', ' ORDER BY revision)
		FROM timeline_rebuild_changes`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "7 open 00:00 window, 8 open window 06:00 08:00, 9 open 05:00 window 04:00 06:00" {
		t.Errorf("changes = %s", got)
	}
	var left int
	if _, err := tx.Exec(t.Context(), `DELETE FROM timeline_rebuild_requests`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM timeline_rebuild_changes`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d changes are left, %v", left, err)
	}
}

// While a job is running, others wait for its end. Several of them become one, which begins with the earliest change.
func TestRebuildsWaitForTheRunningJob(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	home, drive, office := commute()
	u.Record(home)
	u.Record(drive)
	u.Record(office)
	release := b.Geocoder.Hold()
	running := testkit.JSON[struct{ JobID uuid.UUID }](u.Post("/timeline/jobs", nil).Want(200)).JobID
	b.Eventually("the job asks for an address", func() bool { return b.Geocoder.Calls() > 0 })
	for _, from := range []string{"07:30", "07:10", "07:20"} {
		if job, queued := b.Jobs.Rebuild(u.ID, noon(from)); job != running || !queued {
			t.Errorf("from %s: job %v, queued %v", from, job, queued)
		}
	}
	release()
	u.WaitForRebuild()
	var jobs []string
	b.Eventually("both jobs have ended", func() bool {
		jobs = nil
		for _, j := range testkit.JSON[[]struct{ Status string }](u.Get("/timeline/jobs/history").Want(200)) {
			jobs = append(jobs, j.Status)
		}
		return len(jobs) == 2 && !slices.Contains(jobs, "RUNNING") && !slices.Contains(jobs, "QUEUED")
	})
	if !slices.Equal(jobs, []string{"COMPLETED", "COMPLETED"}) {
		t.Errorf("jobs = %v", jobs)
	}
	u.WantAsRebuilt()
}

// Whoever asks why a movement has its type gets the decision with the options as they are now. That changes nothing.
func TestExplanationOfAType(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	id := testkit.Value[int64](b, `INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, avg_gps_speed, max_gps_speed, speed_variance, created_at, last_updated)
		VALUES ($1, '2026-02-01', 2230, 5002, st_makepoint(30, 50), st_makepoint(30.1, 50), 'RUNNING', 1.2788565022421496, 1.5, 0.1178, now(), now()) RETURNING id`, anna.ID)
	path := fmt.Sprintf("/trips/%d/timeline/classification", id)
	got := testkit.JSON[testkit.M](anna.Get(path).Want(200))
	if got["algorithmClassification"] != "WALK" || got["currentClassification"] != "RUNNING" || got["movementTypeSource"] != "AUTO" || len(got["steps"].([]any)) != 8 {
		t.Errorf("got %v", got)
	}
	if kind := testkit.Value[string](b, `SELECT movement_type FROM timeline_trips WHERE id = $1`, id); kind != "RUNNING" {
		t.Errorf("the type is %s now", kind)
	}
	b.User("ben").Get(path).WantProblem(404, "TRIP_NOT_FOUND")
	anna.Get("/trips/999999/timeline/classification").WantProblem(404, "TRIP_NOT_FOUND")
}

// The dashboards show how long each part of a rebuild takes.
func TestStagesOfARebuildAreMeasured(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_PROMETHEUS_ENABLED": "true"})
	u := b.User("anna")
	begin := time.Date(2026, 9, 8, 6, 0, 0, 0, time.UTC)
	home, office := testkit.Place{Lat: 49.8420, Lon: 24.0310}, testkit.Place{Lat: 49.8350, Lon: 24.0750}
	u.Record(new(testkit.Track).Stay(home, begin, begin.Add(2*time.Hour)).Drive(home, office, begin.Add(121*time.Minute), begin.Add(140*time.Minute)).Stay(office, begin.Add(141*time.Minute), begin.Add(6*time.Hour)))
	id := testkit.JSON[testkit.M](u.Post("/timeline/jobs", nil).Want(200))["jobId"].(string)
	var job struct {
		Status string
		Steps  []struct {
			Phase    string
			Counters map[string]int
		}
	}
	b.Eventually("the job has ended", func() bool {
		job = testkit.JSON[struct {
			Status string
			Steps  []struct {
				Phase    string
				Counters map[string]int
			}
		}](u.Get("/timeline/jobs/" + id).Want(200))
		return job.Status == "COMPLETED"
	})
	text := string(b.Anonymous().Get("/api/prometheus/metrics").Want(200).Body)
	for _, stage := range []string{"state_machine", "location_resolution"} {
		if !regexp.MustCompile(`geopulse_timeline_regeneration_stage_duration_seconds_count\{component="timeline",trigger="manual",stage="` + stage + `",result="success"\} 1\n`).MatchString(text) {
			t.Errorf("%s is not measured", stage)
		}
	}
	for _, step := range job.Steps {
		if _, known := step.Counters["batchResolved"]; step.Phase == "geocoding" && (!known || step.Counters["individualResolved"] != 0) {
			t.Errorf("got %+v", step)
		}
	}
}

// Who wants to know what a rebuild may have changed is told about all of it, also about what is older than what was asked for.
func TestChangesOfARebuildAreTold(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	begin := time.Date(2026, 9, 8, 6, 0, 0, 0, time.UTC)
	home, office := testkit.Place{Lat: 49.8420, Lon: 24.0310}, testkit.Place{Lat: 49.8350, Lon: 24.0750}
	var from, to time.Time
	calls := 0
	b.Timelines.OnChange(func(_ context.Context, id uuid.UUID, a, z time.Time) error {
		if id != u.ID {
			t.Errorf("got %v", id)
		}
		from, to = a, z
		calls++
		return nil
	})
	u.Record(new(testkit.Track).Stay(home, begin, begin.Add(2*time.Hour)).Drive(home, office, begin.Add(121*time.Minute), begin.Add(140*time.Minute)).Stay(office, begin.Add(141*time.Minute), begin.Add(6*time.Hour)))
	u.Update()
	if calls != 1 || from.After(begin) || to.Before(begin.Add(6*time.Hour)) {
		t.Errorf("%d calls, the last from %v to %v", calls, from, to)
	}
	// Points arrive for the end of the first stay, which was made longer: the stay itself begins before them.
	u.Record(new(testkit.Track).Stay(home, begin.Add(-3*time.Hour), begin.Add(-5*time.Minute)))
	u.Update()
	if calls != 2 || from.After(begin.Add(-3*time.Hour)) || to.Before(begin.Add(6*time.Hour)) {
		t.Errorf("%d calls, the last from %v to %v", calls, from, to)
	}
	latest := testkit.Value[time.Time](b, `SELECT max(timestamp + stay_duration * interval '1 second') FROM timeline_stays`)
	if to.Before(latest) {
		t.Errorf("the timeline ends at %v, told was %v", latest, to)
	}
	if u.Update(); calls != 2 {
		t.Errorf("nothing has changed, but %d calls", calls)
	}
}
