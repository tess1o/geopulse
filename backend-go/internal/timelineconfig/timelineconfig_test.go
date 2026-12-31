package timelineconfig_test

import (
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

var (
	day    = time.Date(2025, 6, 10, 0, 0, 0, 0, time.UTC)
	home   = testkit.Place{Lat: 49.80, Lon: 24.00}
	office = testkit.Place{Lat: 49.84, Lon: 24.06}
)

func at(hour, minute int) time.Time {
	return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

// commuter goes to the office by car and back, with 6 km in 20 minutes each.
func commuter(b *testkit.Backend, name string) *testkit.User {
	u := b.User(name)
	u.Record(new(testkit.Track).Stay(home, at(0, 0), at(8, 0)).Drive(home, office, at(8, 1), at(8, 20)).Stay(office, at(8, 25), at(17, 0)).
		Drive(office, home, at(17, 1), at(17, 20)).Stay(home, at(17, 25), at(23, 0)))
	u.Rebuild()
	return u
}

func types(b *testkit.Backend, u *testkit.User) string {
	return testkit.Value[string](b, `SELECT coalesce(string_agg(movement_type || ' ' || movement_type_source, ', ' ORDER BY timestamp), '')
		FROM timeline_trips WHERE user_id = $1`, u.ID)
}

func options(u *testkit.User) M { return testkit.JSON[M](u.Get("/timeline/preferences").Want(200)) }

func TestOptionsOfTheServerAndOfUsers(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_TIMELINE_STAYPOINT_RADIUS_METERS": "200", "GEOPULSE_TIMELINE_STAYPOINT_VELOCITY_THRESHOLD": "20.0",
		"GEOPULSE_TIMELINE_PREFERRED_MOTORIZED_TYPE": "MOTORCYCLE", "GEOPULSE_TIMELINE_STAYPOINT_ACCURACY_THRESHOLD": ""})
	anna, ben := b.User("anna"), b.User("ben")
	want := func(u *testkit.User, radius, velocity float64, accuracy bool) {
		t.Helper()
		if o := options(u); o["staypointRadiusMeters"] != radius || o["staypointVelocityThreshold"] != velocity || o["useVelocityAccuracy"] != accuracy ||
			o["preferredMotorizedType"] != "MOTORCYCLE" || o["staypointMaxAccuracyThreshold"] != 60.0 {
			t.Errorf("got %v", o)
		}
	}
	want(anna, 200, 20, true)
	anna.Put("/preferences/timeline", M{"staypointRadiusMeters": 150, "staypointVelocityThreshold": 25}).Want(200)
	want(anna, 150, 25, true)
	want(ben, 200, 20, true)
	ben.Put("/preferences/timeline", M{"staypointRadiusMeters": 300}).Want(200)
	want(anna, 150, 25, true)

	// What is not sent, or is null, stays.
	anna.Put("/preferences/timeline", M{"useVelocityAccuracy": false, "staypointRadiusMeters": nil, "unknown": 1}).Want(200)
	want(anna, 150, 25, false)
	anna.Put("/preferences/timeline", M{}).Want(204)
	want(anna, 150, 25, false)
	anna.Delete("/preferences/timeline").Want(200)
	want(anna, 200, 20, true)
	want(ben, 300, 20, true)
	b.Anonymous().Get("/timeline/preferences").Want(401)
	b.Anonymous().Put("/preferences/timeline", M{}).Want(401)
}

func TestLimitsOfOptions(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	for _, c := range []struct {
		name  string
		value any
		code  string // "" when it is allowed
	}{
		{"preferredMotorizedType", "PUBLIC_TRANSPORT", ""}, {"preferredMotorizedType", "TRAIN", "PATTERN"}, {"preferredMotorizedType", "CARS", "PATTERN"},
		{"flightMinMaxSpeed", 150, ""}, {"flightMinMaxSpeed", 149.9, "DECIMAL_MIN"}, {"flightMinDistanceKm", 0, ""}, {"flightMinDistanceKm", 500.1, "DECIMAL_MAX"},
		{"flightAltitudeMinHeightMeters", 49, "DECIMAL_MIN"}, {"flightAltitudeMinVerticalSpeed", 0.3, ""}, {"flightAltitudeMinVerticalSpeed", 10.1, "DECIMAL_MAX"},
		{"staypointRadiusMeters", 0, "MIN"}, {"staypointRadiusMeters", 10_001, "MAX"}, {"tripDetectionAlgorithm", "", "PATTERN"},
		{"dataGapThresholdSeconds", 0, "MIN"}, {"dataGapThresholdSeconds", 1 << 30, ""},
	} {
		r := anna.Put("/preferences/timeline", M{c.name: c.value})
		if c.code == "" {
			if r.Status >= 300 || options(anna)[c.name] == nil {
				t.Errorf("%s %v: got %d %s", c.name, c.value, r.Status, r.Body)
			}
			continue
		}
		v := r.WantProblem(400, "VALIDATION_FAILED")["violations"].([]any)
		if len(v) != 1 || v[0].(M)["code"] != c.code || v[0].(M)["field"] != c.name {
			t.Errorf("%s %v: got %v", c.name, c.value, v)
		}
	}
	if p := anna.Put("/preferences/timeline", M{"carEnabled": "maybe"}).WantProblem(400, "BAD_REQUEST"); p["field"] != "carEnabled" {
		t.Errorf("got %v", p)
	}
	anna.Put("/preferences/timeline", M{"staypointRadiusMeters": 1e12}).WantProblem(400, "BAD_REQUEST")
	if v := anna.Put("/preferences/timeline", M{"staypointRadiusMeters": 0, "shortDistanceKm": 9}).WantProblem(400, "VALIDATION_FAILED")["violations"].([]any); len(v) != 2 {
		t.Errorf("got %v", v)
	}
}

func TestDetectionOptionsRebuildTheTimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := commuter(b, "anna")
	if n := len(anna.Stays()); n != 3 {
		t.Fatalf("got %d stays: %s", n, anna.Timeline())
	}
	job := testkit.JSON[M](anna.Put("/preferences/timeline", M{"staypointMinDurationMinutes": 600}).Want(200))["jobId"].(string)
	anna.WaitForRebuild()
	if got := testkit.JSON[M](anna.Get("/timeline/jobs/" + job).Want(200)); got["status"] != "COMPLETED" || got["type"] != "FULL_REBUILD" {
		t.Errorf("got %v", got)
	}
	if n := len(anna.Stays()); n == 3 {
		t.Errorf("still %d stays", n)
	}
	anna.WantAsRebuilt()
	if testkit.JSON[M](anna.Delete("/preferences/timeline").Want(200))["jobId"] == nil {
		t.Error("no job")
	}
	anna.WaitForRebuild()
	if n := len(anna.Stays()); n != 3 {
		t.Errorf("got %d stays", n)
	}
}

func TestClassificationOptionsOnlyChangeTheTypeOfTrips(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := commuter(b, "anna"), commuter(b, "ben")
	if got := types(b, anna); got != "CAR AUTO, CAR AUTO" {
		t.Fatalf("got %s", got)
	}
	stays := anna.Stays()
	b.Exec(`UPDATE timeline_trips SET movement_type_source = 'MANUAL' WHERE user_id = $1 AND timestamp < $2`, anna.ID, at(12, 0))
	anna.Put("/preferences/timeline", M{"motorcycleEnabled": true, "preferredMotorizedType": "MOTORCYCLE"}).Want(204)
	if got := types(b, anna); got != "CAR MANUAL, MOTORCYCLE AUTO" {
		t.Errorf("got %s", got)
	}
	if got := types(b, ben); got != "CAR AUTO, CAR AUTO" {
		t.Errorf("another user has %s", got)
	}
	if after := anna.Stays(); len(after) != len(stays) || after[0].ID != stays[0].ID || anna.PendingRebuild() != nil {
		t.Errorf("got %v", after)
	}

	// The types are those a rebuild would find.
	ben.Put("/preferences/timeline", M{"bicycleEnabled": true, "bicycleMinAvgSpeed": 10, "bicycleMaxAvgSpeed": 35, "bicycleMaxMaxSpeed": 80}).Want(204)
	quick := types(b, ben)
	ben.Rebuild()
	if full := types(b, ben); quick != full || quick == "CAR AUTO, CAR AUTO" {
		t.Errorf("got %s, a rebuild makes %s", quick, full)
	}
}

// It decides where trips end, so types alone are not enough.
func TestTheNumberOfPointsOfAnArrivalNeedsARebuild(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := commuter(b, "anna")
	r := anna.Put("/preferences/timeline", M{"tripArrivalMinPoints": 5})
	if r.Status != 202 && r.Status != 200 || options(anna)["tripArrivalMinPoints"] != 5.0 || !strings.Contains(string(r.Body), "obId") {
		t.Errorf("%d %s, %v", r.Status, r.Body, options(anna))
	}
}

func TestChangingTheTypeOfTripsWaitsForARebuild(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := commuter(b, "anna")
	tx, err := b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, anna.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		done <- anna.Put("/preferences/timeline", M{"carEnabled": false, "motorcycleEnabled": true}).Status
	}()
	b.WaitUntilBlocked(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status := <-done; status != 204 {
		t.Errorf("got %d", status)
	}
	if got := types(b, anna); got != "MOTORCYCLE AUTO, MOTORCYCLE AUTO" {
		t.Errorf("got %s", got)
	}
}

func TestDefaultOptions(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	o := options(b.User("anna"))
	for name, want := range (M{"useVelocityAccuracy": true, "staypointVelocityThreshold": 9.0, "staypointMaxAccuracyThreshold": 60.0, "tripDetectionAlgorithm": "single", "staypointRadiusMeters": 50.0,
		"staypointMinDurationMinutes": 7.0, "isMergeEnabled": true, "mergeMaxDistanceMeters": 400.0, "mergeMaxTimeGapMinutes": 15.0, "pathSimplificationEnabled": true,
		"pathSimplificationTolerance": 15.0, "pathMaxPoints": 100.0, "pathAdaptiveSimplification": true, "dataGapThresholdSeconds": 10800.0, "dataGapMinDurationSeconds": 1800.0}) {
		if o[name] != want {
			t.Errorf("%s is %v, want %v", name, o[name], want)
		}
	}
}
