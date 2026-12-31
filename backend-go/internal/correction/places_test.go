package correction_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func (f *fixture) name(start string) string { f.t.Helper(); return f.u.StayAt(clock(start)).Name }

func (f *fixture) wantName(when, start, want string) {
	f.t.Helper()
	if got := f.name(start); got != want {
		f.t.Fatalf("%s: the stay is at %q, want %q", when, got, want)
	}
}

func (f *fixture) address(start string) int64 {
	f.t.Helper()
	return testkit.Value[int64](f.Backend, `SELECT geocoding_id FROM timeline_stays WHERE user_id = $1 AND timestamp = $2`, f.u.ID, clock(start))
}

func (f *fixture) renameAddress(id int64, name string) {
	f.t.Helper()
	f.u.Put(fmt.Sprintf("/geocoding/%d", id), M{"displayName": name}).Want(200)
}

func at0(p testkit.Place) M { return M{"latitude": p.Lat, "longitude": p.Lon} }

// A place that is renamed has the new name at every visit, also at those the user has entered.
func TestRenamedPlaces(t *testing.T) {
	t.Parallel()
	unnamed := func(from, to string, p testkit.Place) M {
		return M{"segmentType": "STAY", "startTime": clock(from), "endTime": clock(to), "latitude": p.Lat, "longitude": p.Lon}
	}
	t.Run("favorite", func(t *testing.T) {
		t.Parallel()
		f := commute(t)
		id := favorite(f.u, "Bakery", bakery)
		f.u.WaitForRebuild()
		f.save(fill(unnamed("08:16", "08:20", bakery)))
		typed := stayed("08:27", "08:31", "Coffee with Anna")
		f.save(fill(typed))
		f.wantName("saved", "08:16", "Bakery")
		f.u.Put(fmt.Sprintf("/favorites/%d", id), M{"name": "Corner Bakery"}).Want(200)
		f.wantName("renamed", "08:16", "Corner Bakery")
		f.u.Rebuild()
		f.wantName("rebuilt", "08:16", "Corner Bakery")
		f.wantName("typed", "08:27", "Coffee with Anna")

		// Deleted, the stay is still there, at the address of the place
		f.u.Delete(fmt.Sprintf("/favorites/%d", id)).Want(200)
		f.u.WaitForRebuild()
		f.u.Rebuild()
		f.wantName("deleted", "08:16", "Kyiv, Ukraine")
		if s := f.u.StayAt(clock("08:16")); s.FavoriteID != nil || s.Duration != 4*time.Minute {
			t.Errorf("stay = %+v", s)
		}
	})
	t.Run("address", func(t *testing.T) {
		t.Parallel()
		f := commute(t)
		f.save(fill(unnamed("08:27", "08:31", pharmacy)))
		f.wantName("saved", "08:27", "Kyiv, Ukraine")
		f.renameAddress(f.address("08:27"), "Corner Pharmacy")
		f.wantName("renamed", "08:27", "Corner Pharmacy")
		f.u.Rebuild()
		f.wantName("rebuilt", "08:27", "Corner Pharmacy")

		// Another visit there, on a time without points
		f.save(fill(M{"segmentType": "STAY", "startTime": clock("20:00"), "endTime": clock("21:00"), "geocodingId": f.address("08:27")}))
		f.renameAddress(f.address("20:00"), "Client")
		f.u.Rebuild()
		f.wantName("rebuilt", "20:00", "Client")
		f.wantName("rebuilt", "08:27", "Client")
	})
}

// A stay the user has entered gets another place with the usual change of the place (issues #667 and #677).
func TestAnotherPlaceForAnEnteredStay(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.save(fill(stayed("08:16", "08:20", "Station Road")))
	f.wantName("saved", "08:16", "Station Road")
	place := func(payload M) answer { t.Helper(); return f.save(edit("SET_PLACE", "08:16", "08:20", payload)) }

	custom := at0(bakery)
	custom["locationName"], custom["locationNameCustom"] = "Car Park", true
	place(custom)
	f.save(edit("SET_LABEL", "08:16", "08:20", M{"visitName": "Parking spot"}))
	if got := f.u.Draw(); !strings.Contains(got, "stay 08:16-08:20 Car Park (Parking spot)") {
		t.Errorf("timeline = %s", got)
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM timeline_stays WHERE location_name = 'Car Park' AND favorite_id IS NULL AND geocoding_id IS NULL
		AND abs(st_y(location) - $1) < 1e-6 AND abs(st_x(location) - $2) < 1e-6`, bakery.Lat, bakery.Lon); n != 1 {
		t.Error("the stay is not where it was entered")
	}

	f.save(fill(M{"segmentType": "STAY", "startTime": clock("20:00"), "endTime": clock("21:00"), "latitude": 50.1, "longitude": 24.5}))
	known := f.address("20:00")
	place(M{"geocodingId": known})
	f.wantName("a known address", "08:16", "Kyiv, Ukraine")
	f.renameAddress(known, "Corner Shop")
	f.u.Rebuild()
	f.wantName("the address renamed", "08:16", "Corner Shop")

	id := favorite(f.u, "Corner Bakery", bakery)
	f.u.WaitForRebuild()
	place(M{"favoriteId": id})
	f.wantName("a favorite", "08:16", "Corner Bakery")
	f.u.Put(fmt.Sprintf("/favorites/%d", id), M{"name": "The Bakery"}).Want(200)
	f.u.Rebuild()
	f.wantName("the favorite renamed", "08:16", "The Bakery")
	if s := f.u.StayAt(clock("08:16")); s.FavoriteID == nil || *s.FavoriteID != id || s.Duration != 4*time.Minute {
		t.Errorf("stay = %+v", s)
	}
	f.wantName("others stay", "06:00", "Home")
	f.u.WantAsRebuilt()

	other := f.User("ben")
	foreign := favorite(other, "Private", bakery)
	f.refused(edit("SET_PLACE", "08:16", "08:20", M{"favoriteId": foreign}), 400, "INVALID_TIMELINE_REQUEST")
	f.refused(edit("SET_PLACE", "08:16", "08:20", M{"favoriteId": id, "geocodingId": known}), 400, "INVALID_TIMELINE_REQUEST")
}

// What the user has entered does not come from points, so it stays when they are deleted.
func TestEnteredStaysWithoutPoints(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.u.Record(new(testkit.Track).Stay(home, clock("06:00"), clock("08:00")).Drive(home, office, clock("08:01"), clock("08:20")).Stay(office, clock("08:21"), clock("10:00")).
		Stay(bakery, clock("14:00"), clock("15:00")))
	f.u.Update()
	meeting := stayed("09:56", "14:00", "Meeting")
	meeting["latitude"], meeting["longitude"] = 49.82, 24.01
	f.save(fill(meeting))
	const morning = "stay 06:00-08:01 Home, trip 08:02-08:21 CAR, stay 08:21-09:56 Office, stay 09:56-14:00 Meeting, "
	f.check(morning + "stay 14:00-15:00 Kyiv, Ukraine")

	// The regular job never begins at such a stay, which would make it ask for a complete rebuild each time
	for _, r := range testkit.Uploads(new(testkit.Track).Drive(bakery, home, clock("15:01"), clock("15:20")).Stay(home, clock("15:21"), clock("17:00")).Messages(), 10*time.Minute) {
		f.u.Deliver(r)
		if !f.u.Update() || f.u.PendingRebuild() != nil {
			t.Fatal("the points are not in the timeline")
		}
		if got := f.u.Draw(); !strings.HasPrefix(got, morning) {
			t.Fatalf("timeline = %s", got)
		}
	}
	if f.u.Update() {
		t.Error("something was rebuilt without new points")
	}
	f.u.WantAsRebuilt()

	ids := testkit.Value[[]int64](f.Backend, `SELECT array_agg(id) FROM gps_points`)
	f.u.Post("/gps/points/bulk", M{"gpsPointIds": ids}).Want(200)
	f.u.WaitForRebuild()
	f.check("stay 09:56-14:00 Meeting")
	// A point that does not count changes nothing
	f.u.Deliver([]testkit.Message{{Lat: 49.82, Lon: 24.01, Time: clock("09:30"), Accuracy: 500}})
	f.u.Update()
	if got := f.u.Draw(); !strings.Contains(got, "stay 09:56-14:00 Meeting") {
		t.Errorf("timeline = %s", got)
	}
}

func TestNoteFindsTheStayMadeFromAGap(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.u.Record(new(testkit.Track).Stay(office, clock("08:00"), clock("10:00")).Stay(home, clock("14:00"), clock("15:00")))
	f.u.Rebuild()
	f.want("stay 08:00-10:00 Office, gap 10:00-14:00, stay 14:00-15:00 Home")
	note := testkit.Value[int64](f.Backend, `INSERT INTO timeline_notes (user_id, content_markdown, event_time, anchor_type, source_item_start_time, source_item_duration_seconds,
			source_start_latitude, source_start_longitude, created_at, updated_at)
		VALUES ($1, 'At the meeting', $2, 'STAY', $2, 3600, $3, $4, now(), now()) RETURNING id`, f.u.ID, clock("10:10"), bakery.Lat, bakery.Lon)
	f.save(fill(stayed("10:00", "14:00", "Meeting")))
	if ok := testkit.Value[bool](f.Backend, `SELECT anchor_type = 'STAY' AND stay_id = (SELECT id FROM timeline_stays WHERE location_name = 'Meeting') FROM timeline_notes WHERE id = $1`, note); !ok {
		t.Error("the note does not belong to the stay")
	}
}

// A note looks for its stay from 6 hours before the old one until 6 hours after it, in whole seconds.
func TestNoteFindsAStayOnlyAroundItsOwnTime(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.u.Record(new(testkit.Track).Stay(office, clock("12:00"), clock("19:00")))
	f.u.Rebuild()
	start := testkit.Value[time.Time](f.Backend, `SELECT timestamp FROM timeline_stays`)
	for seconds, want := range map[float64]bool{-21601: false, -21600.5: false, -21600: true, -21599: true, 0: true, 21599.999: true, 21600: true, 21600.999: true, 21601: false} {
		f.Exec(`DELETE FROM timeline_notes`)
		f.Exec(`INSERT INTO timeline_notes (user_id, content_markdown, event_time, anchor_type, source_item_start_time, source_start_latitude, source_start_longitude, created_at, updated_at)
			VALUES ($1, 'Lunch', $2, 'STAY', $2, $3, $4, now(), now())`, f.u.ID, start.Add(-time.Duration(seconds*1000)*time.Millisecond), office.Lat, office.Lon)
		f.u.Rebuild()
		if got := testkit.Value[bool](f.Backend, `SELECT stay_id IS NOT NULL FROM timeline_notes`); got != want {
			t.Errorf("a stay %v s later: found %v", seconds, got)
		}
	}
}

// Three trips were changed to boats with an older version, which had found them a few minutes later and 500 to 900 m away (issue #631).
func TestTypesFromAnOlderVersionStillFindTheirTrips(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	r := b.Recording("631").WithoutBoats()
	u := r.NewUser(b, "anna")
	u.Deliver(r.Messages)
	seq := 0
	for start, seconds := range map[string]int{"2026-05-03T07:21:12Z": 8139, "2026-05-03T11:29:02Z": 154, "2026-05-03T12:22:21Z": 9035} {
		seq++
		b.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, status, created_at, updated_at)
			VALUES ($1, gen_random_uuid(), $2, 'SET_MOVEMENT_TYPE', $3::timestamptz, $3::timestamptz + $4 * interval '1 second', $3::timestamptz, $3::timestamptz + $4 * interval '1 second',
				'{"payloadType": "SET_TRIP_TYPE", "movementType": "BOAT"}', 'ACTIVE', now(), now())`, u.ID, seq, start, seconds)
	}
	u.Rebuild()
	for _, during := range []string{"08:30", "11:30", "13:00"} {
		if kind := testkit.Value[string](b, `SELECT coalesce((SELECT movement_type || ' ' || movement_type_source FROM timeline_trips WHERE timestamp <= $1::timestamptz
			AND timestamp + trip_duration * interval '1 second' > $1::timestamptz), 'no trip')`, "2026-05-03T"+during+":00Z"); kind != "BOAT MANUAL" {
			t.Errorf("at %s: %s\n%s", during, kind, u.Draw())
		}
	}
	if n := testkit.Value[int](b, `SELECT count(DISTINCT correction_id) FROM timeline_correction_effects`); n != 3 {
		t.Errorf("%d of the 3 corrections apply", n)
	}
}
