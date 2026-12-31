package correction_test

import (
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

var grandma = testkit.Place{Lat: 49.82, Lon: 24.01}

type committed struct {
	GroupID               uuid.UUID
	Corrections           int
	RegenerationStartTime time.Time
	JobID                 *uuid.UUID
}

const reconstructions = "/trip-planning/reconstructions"

func (f *fixture) reconstruct(body M) committed {
	f.t.Helper()
	c := testkit.JSON[committed](f.u.Post(reconstructions+"/commit", body).Want(200))
	f.u.WaitForRebuild()
	return c
}

func (f *fixture) previewReconstruction(body M) preview {
	f.t.Helper()
	return testkit.JSON[preview](f.u.Post(reconstructions+"/preview", body).Want(200))
}

func segments(segments ...M) M { return M{"segments": segments} }

func was(from, to, name string) M {
	s := M{"segmentType": "stay", "startTime": clock(from), "endTime": clock(to), "latitude": grandma.Lat, "longitude": grandma.Lon}
	if name != "" {
		s["locationName"] = " " + name + " "
	}
	return s
}

func went(from, to, how string, ends ...testkit.Place) M {
	var waypoints []M
	for _, p := range ends {
		waypoints = append(waypoints, at0(p))
	}
	return M{"segmentType": "TRIP", "startTime": clock(from), "endTime": clock(to), "movementType": how, "waypoints": waypoints}
}

// visit goes to grandma after work and back.
func visit(name, there, back string) M {
	return segments(went("12:10", "12:50", there, office, grandma), went("15:10", "15:50", back, grandma, office), was("13:00", "15:00", name))
}

// officeDay has no points in the afternoon.
func officeDay(t *testing.T) *fixture {
	f := empty(t)
	f.u.Record(new(testkit.Track).StayEvery(2*time.Minute, home, clock("06:00"), clock("08:00")).Drive(home, office, clock("08:01"), clock("08:20")).
		StayEvery(10*time.Minute, office, clock("08:21"), clock("12:01")).StayEvery(10*time.Minute, office, clock("16:00"), clock("17:00")))
	f.u.Rebuild()
	return f
}

func (f *fixture) points() (n int) {
	return testkit.Value[int](f.Backend, `SELECT count(*) FROM gps_points WHERE user_id = $1`, f.u.ID)
}

func TestReconstructionOfAnAfternoon(t *testing.T) {
	t.Parallel()
	f := officeDay(t)
	points := f.points()
	has := func(parts ...string) {
		t.Helper()
		timeline := f.u.Draw()
		for _, part := range parts {
			if !strings.Contains(timeline, part) {
				t.Errorf("%q is not in %s", part, timeline)
			}
		}
	}
	first := f.reconstruct(visit("Grandma's", "PUBLIC_TRANSPORT", "motorcycle"))
	if first.Corrections != 3 || !first.RegenerationStartTime.Equal(clock("12:10")) || first.JobID == nil {
		t.Errorf("got %+v", first)
	}
	has("trip 12:10-12:50 PUBLIC_TRANSPORT!", "stay 13:00-15:00 Grandma's", "trip 15:10-15:50 MOTORCYCLE!")
	f.u.WantAsRebuilt()

	// Once more for the same time replaces it without asking
	second := f.reconstruct(visit("Grandma's place", "WALK", ""))
	has("trip 12:10-12:50 WALK!", "stay 13:00-15:00 Grandma's place", "trip 15:10-15:50 CAR!")
	f.u.WantAsRebuilt()
	for _, c := range f.all() {
		if want := map[bool]string{true: "IN_EFFECT", false: "REPLACED"}[c.GroupID == second.GroupID]; c.Status != want {
			t.Errorf("a correction of the group %v is %s", c.GroupID, c.Status)
		}
	}
	if len(f.all()) != 6 {
		t.Errorf("there are %d corrections", len(f.all()))
	}
	// Also when points were recorded at that time
	f.reconstruct(segments(was("10:00", "11:00", "Lunch")))
	has("stay 10:00-11:00 Lunch")
	if f.points() != points {
		t.Error("points were changed")
	}
}

func TestShortReconstructedStay(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.shortestStay(7)
	short := func(name string) M { return segments(was("14:24", "14:27", name)) }
	exact := func(when string) {
		t.Helper()
		if s := f.u.StayAt(clock("14:24")); s.Duration != 3*time.Minute {
			t.Errorf("%s: %+v", when, s)
		}
	}
	saved := answer{GroupID: f.reconstruct(short("")).GroupID}
	exact("without points")
	f.u.WantAsRebuilt()
	f.undo(saved)
	f.wantStatus(saved, "UNDONE", false)
	f.restore(saved)
	exact("restored")

	// Stays at the same place before and after do not swallow it
	record := func(from, to string) {
		f.u.Record(new(testkit.Track).StayEvery(3*time.Minute, grandma, clock(from), clock(to)))
		f.u.Update()
		exact("with points until " + to)
	}
	record("14:24", "14:27")
	record("14:00", "14:21")
	record("14:30", "15:00")
	record("15:03", "15:30")
	f.u.WantAsRebuilt()
	exact("after a rebuild")
}

// What the user has corrected on the timeline is not replaced without asking.
func TestReconstructionOverACorrection(t *testing.T) {
	t.Parallel()
	f := empty(t)
	earlier := f.save(fill(stayed("14:24", "14:27", "Earlier correction")))
	body := segments(was("14:24", "14:27", "Visit"))
	f.u.Post(reconstructions+"/commit", body).WantProblem(409, "TIMELINE_EDIT_CONFLICT")
	p := f.previewReconstruction(body)
	if !p.warns("REPLACES_CORRECTION") || p.Token == "" {
		t.Errorf("preview = %+v", p)
	}
	body["replacesGroupId"] = earlier.GroupID
	body["previewToken"] = "of another preview"
	f.u.Post(reconstructions+"/commit", body).WantProblem(409, "TIMELINE_PREVIEW_STALE")
	body["previewToken"] = f.previewReconstruction(body).Token
	f.reconstruct(body)
	f.wantStatus(earlier, "REPLACED", false)
	f.check("stay 14:24-14:27 Visit")
}

// The activities of a planned trip lie within its dates, which may be in the future.
func TestReconstructionOfAPlannedTrip(t *testing.T) {
	t.Parallel()
	f := empty(t)
	future := time.Now().UTC().Truncate(time.Hour).AddDate(0, 0, 7)
	plan := func(u *testkit.User, body M) int64 {
		return testkit.JSON[struct{ ID int64 }](u.Post("/trips", body).Want(201)).ID
	}
	trip := plan(f.u, M{"name": "Trip", "startTime": future, "endTime": future.Add(3 * time.Hour)})
	stay := func(trip any, from, to time.Duration) M {
		s := was("00:00", "00:00", "Hotel")
		s["startTime"], s["endTime"] = future.Add(from), future.Add(to)
		body := segments(s)
		if trip != nil {
			body["tripId"] = trip
		}
		return body
	}
	for name, body := range map[string]M{
		"after the trip":            stay(trip, time.Hour, 4*time.Hour),
		"before the trip":           stay(trip, -time.Hour, time.Hour),
		"a trip without dates":      stay(plan(f.u, M{"name": "Ideas"}), 0, time.Hour),
		"the future without trip":   stay(nil, 0, time.Hour),
		"the future without trip 0": stay(0, 0, time.Hour),
	} {
		for _, step := range []string{"/preview", "/commit"} {
			if r := f.u.Post(reconstructions+step, body); r.Status != 400 {
				t.Errorf("%s: %s answers %d %s", name, step, r.Status, r.Body)
			}
		}
	}
	ben := f.User("ben")
	f.u.Post(reconstructions+"/commit", stay(plan(ben, M{"name": "Trip", "startTime": future, "endTime": future.Add(3 * time.Hour)}), 0, time.Hour)).WantProblem(404, "TRIP_NOT_FOUND")
	// A friend who may change the plan may still not change the timeline of the owner
	f.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, f.u.ID, ben.ID)
	f.Exec(`INSERT INTO trip_collaborators (trip_id, collaborator_user_id, access_role) VALUES ($1, $2, 'EDIT')`, trip, ben.ID)
	ben.Post(reconstructions+"/commit", stay(trip, 0, time.Hour)).WantProblem(404, "TRIP_NOT_FOUND")
	if len(f.all()) != 0 {
		t.Errorf("something was saved: %+v", f.all())
	}
	f.reconstruct(stay(trip, 0, time.Hour))
	f.reconstruct(stay(trip, 30*time.Minute, 2*time.Hour)) // replaces the first
	if s := f.u.StayAt(future.Add(30 * time.Minute)); s.Name != "Hotel" || s.Duration != 90*time.Minute || len(f.u.Stays()) != 1 {
		t.Errorf("got %+v", f.u.Stays())
	}
}

func TestInvalidReconstructions(t *testing.T) {
	t.Parallel()
	f := empty(t)
	without := func(m M, field string) M { delete(m, field); return m }
	for name, c := range map[string]struct {
		body M
		code string
	}{
		"nothing":                   {segments(), "VALIDATION_FAILED"},
		"no type":                   {segments(without(was("10:00", "11:00", ""), "segmentType")), "VALIDATION_FAILED"},
		"no start":                  {segments(without(was("10:00", "11:00", ""), "startTime")), "VALIDATION_FAILED"},
		"no time":                   {segments(was("10:00", "10:00", "")), "INVALID_TRIP_RECONSTRUCTION"},
		"no position":               {segments(without(was("10:00", "11:00", ""), "latitude")), "INVALID_TRIP_RECONSTRUCTION"},
		"a trip to nowhere":         {segments(went("10:00", "11:00", "CAR", home)), "INVALID_TRIP_RECONSTRUCTION"},
		"an unknown way to travel":  {segments(went("10:00", "11:00", "ROCKET", home, office)), "INVALID_TRIP_RECONSTRUCTION"},
		"two things at once":        {segments(was("10:00", "11:00", ""), went("10:59", "12:00", "CAR", home, office)), "INVALID_TRIP_RECONSTRUCTION"},
		"a place that is not there": {segments(went("10:00", "11:00", "CAR", home, testkit.Place{Lat: 91})), "VALIDATION_FAILED"},
	} {
		if r := f.u.Post(reconstructions+"/commit", c.body); r.Status != 400 || !strings.Contains(string(r.Body), c.code) {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
}
