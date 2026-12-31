package generation_test

import (
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

const window = 48 * time.Hour

// recentDays gives the user a timeline of three days up to an hour ago, made by the regular job as the points arrived.
func recentDays(u *testkit.User) {
	home, office := testkit.Place{Lat: 49.83711, Lon: 24.02122}, testkit.Place{Lat: 49.87733, Lon: 24.09344}
	u.Post("/favorites/points", testkit.M{"name": "Home", "lat": home.Lat, "lon": home.Lon}).Want(201)
	u.WaitForRebuild()
	end := time.Now().UTC().Truncate(time.Hour)
	for day := 2; day >= 0; day-- {
		at := func(hours int) time.Time { return end.AddDate(0, 0, -day).Add(time.Duration(hours-24) * time.Hour) }
		minute := time.Minute
		for _, part := range []*testkit.Track{
			new(testkit.Track).Stay(home, at(1), at(8)),
			new(testkit.Track).Drive(home, office, at(8).Add(minute), at(9).Add(-minute)).Stay(office, at(9), at(14)),
			new(testkit.Track).Stay(office, at(14).Add(5*minute), at(16)).Drive(office, home, at(16).Add(minute), at(17).Add(-minute)).Stay(home, at(17), at(23)),
		} {
			u.Record(part)
			u.Update()
		}
	}
}

func check(t *testing.T, b *testkit.Backend, u *testkit.User, want generation.CheckResult) {
	t.Helper()
	got, err := b.Jobs.Check(t.Context(), u.ID, time.Now().Add(-window))
	if err != nil || got != want {
		t.Fatalf("got %s, %v; want %s", got, err, want)
	}
}

func TestSafetyNetChangesNothingInACorrectTimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	recentDays(u)
	check(t, b, u, generation.Unchanged)
	u.WantAsRebuilt()

	// Also with a correction
	stay := u.Stays()[2]
	u.Post("/timeline/corrections", testkit.M{"op": "SET_LABEL", "anchorStart": stay.Start, "anchorEnd": stay.Start.Add(stay.Duration),
		"payload": testkit.M{"visitName": "Safety checked"}}).Want(200)
	u.WaitForRebuild()
	check(t, b, u, generation.Unchanged)
	if n := testkit.Value[int](b, `SELECT count(*) FROM timeline_stays WHERE visit_name = 'Safety checked'`); n != 1 {
		t.Errorf("%d stays with the label", n)
	}
}

func TestSafetyNetRepairsATimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	recentDays(u)
	correct := u.Timeline()
	b.Exec(`DELETE FROM timeline_stays WHERE id = (SELECT id FROM timeline_stays ORDER BY timestamp DESC LIMIT 1)`)
	if u.Timeline() == correct {
		t.Fatal("nothing was deleted")
	}
	check(t, b, u, generation.Corrected)
	if u.Timeline() != correct {
		t.Errorf("got\n%s\nwant\n%s", u.Timeline(), correct)
	}

	// What a correction made is there again as well, and still belongs to it
	stay := u.Stays()[len(u.Stays())-2]
	from := stay.Start.Add(time.Hour)
	u.Post("/timeline/corrections", testkit.M{"op": "PLACE_STAY", "anchorStart": from, "anchorEnd": from.Add(time.Hour),
		"payload": testkit.M{"locationName": "Safety stop", "locationNameCustom": true, "latitude": 50.0, "longitude": 24.0}}).Want(200)
	u.WaitForRebuild()
	correct = u.Timeline()
	b.Exec(`DELETE FROM timeline_stays WHERE location_name = 'Safety stop'`)
	check(t, b, u, generation.Corrected)
	if u.Timeline() != correct {
		t.Errorf("got\n%s\nwant\n%s", u.Timeline(), correct)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM timeline_correction_effects e JOIN timeline_stays s ON e.target_type = 'STAY' AND s.id = e.target_id
		WHERE s.location_name = 'Safety stop'`); n != 1 {
		t.Errorf("the correction has %d stays", n)
	}
}

func TestSafetyNetLeavesTheTimelineToOthers(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	recentDays(u)
	from := time.Now().Add(-window)
	deferred := func(what string) {
		t.Helper()
		check(t, b, u, generation.Deferred)
		if pending := u.PendingRebuild(); pending == nil || pending.After(from.Add(time.Minute)) {
			t.Errorf("%s: a rebuild from %v is pending", what, pending)
		}
	}
	u.Record(new(testkit.Track).Stay(testkit.Place{Lat: 49.83711, Lon: 24.02122}, time.Now().Add(-time.Minute), time.Now()))
	deferred("points are waiting")
	u.Update()

	tx, err := b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, u.ID); err != nil {
		t.Fatal(err)
	}
	deferred("somebody else rebuilds")
	tx.Rollback(t.Context())
	u.Update()

	b.Exec(`DELETE FROM timeline_stays`)
	b.Exec(`DELETE FROM reverse_geocoding_location`)
	b.Exec(`DELETE FROM favorite_locations`)
	release := b.Geocoder.Hold()
	u.Post("/timeline/jobs", nil).Want(200)
	deferred("a job is running")
	release()
	b.Eventually("the job ends", func() bool { return u.Get("/timeline/jobs/current").Status == 204 })
}

func TestSafetyNetIsForUsersWithRecentPoints(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	recent, inactive := b.User("recent"), b.User("inactive")
	recentDays(recent)
	inactive.Record(new(testkit.Track).Stay(testkit.Place{Lat: 49.8, Lon: 24}, time.Now().Add(-100*time.Hour), time.Now().Add(-90*time.Hour)))
	results, err := b.Jobs.CheckAll(t.Context(), time.Now().Add(-window))
	if err != nil || len(results) != 1 || results[generation.Unchanged] != 1 {
		t.Errorf("results = %v, %v", results, err)
	}
	if inactive.PendingRebuild() == nil {
		t.Error("the inactive user was rebuilt")
	}
}

func TestInterruptedRebuildsAreFreedAtTheStart(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	for i, status := range []string{"PROCESSING", "REGENERATING", "IDLE", "DELETING"} {
		b.Exec(`UPDATE users SET timeline_status = $2 WHERE id = $1`, b.User(string(rune('a'+i))).ID, status)
	}
	if err := b.Jobs.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM users WHERE timeline_status = 'IDLE'`); n != 3 {
		t.Errorf("%d users are idle, want 3", n)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM users WHERE timeline_status = 'DELETING'`); n != 1 {
		t.Error("a user who is being deleted was changed")
	}
}
