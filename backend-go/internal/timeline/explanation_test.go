package timeline_test

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
)

type M = testkit.M

type why struct {
	Kind         string
	ID           int64
	RadiusMeters int
	Location     *testkit.Place
	Centre       *struct{ Latitude, Longitude float64 }
	StartPoint   *struct{ Latitude, Longitude float64 }
	Settings     M
	Explanation  struct {
		Start, End struct {
			Code   string
			Params M
		}
	}
	Points   []whyPoint
	Filtered struct {
		InEvent         int
		ThresholdMeters float64
	}
	IngestionFilters []M
}

type whyPoint struct {
	Timestamp      time.Time
	Part           string
	Used           bool
	OutsideRadius  bool
	AccuracyMeters float64
	Reasons        []string
}

func (w *why) with(reason string) (points []whyPoint) {
	for _, p := range w.Points {
		if slices.Contains(p.Reasons, reason) {
			points = append(points, p)
		}
	}
	return points
}

func (w *why) leftOut() (points []whyPoint) {
	for _, p := range w.Points {
		if p.Part == "EVENT" && !p.Used {
			points = append(points, p)
		}
	}
	return points
}

// A day that is really built: at home, where some positions are far off, a drive to the office, an afternoon in a cafe that has only bad positions,
// and home again.
func TestExplanationsOfAWholeDay(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	b.Exec(`UPDATE users SET timeline_preferences = '{"useVelocityAccuracy": true, "staypointMaxAccuracyThreshold": 60, "dataGapThresholdSeconds": 3600, "dataGapMinDurationSeconds": 1800,
		"gapStayInferenceEnabled": false, "gapTripInferenceEnabled": false}' WHERE id = $1`, u.ID)
	b.Exec(`INSERT INTO gps_source_config (id, user_id, source_type, token, active, connection_type, filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed)
		VALUES (gen_random_uuid(), $1, 'OVERLAND', 'a-secret-token', true, 'HTTP', true, 100, 250)`, u.ID)
	home, office, cafe := testkit.Place{Lat: 40.7589, Lon: -73.9851}, testkit.Place{Lat: 40.7505, Lon: -73.9934}, testkit.Place{Lat: 40.7550, Lon: -73.9800}
	begin := time.Date(2024, 8, 15, 8, 0, 0, 0, time.UTC)
	at := func(minutes float64) time.Time { return begin.Add(time.Duration(minutes * float64(time.Minute))) }
	point := func(p testkit.Place, minutes, speed, accuracy float64) {
		b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, velocity, source_type, created_at) VALUES ($1, 'x', st_setsrid(st_makepoint($2, $3), 4326), $4, $5, $6, 'OVERLAND', now())`,
			u.ID, p.Lon, p.Lat, at(minutes), accuracy, speed)
	}
	for m := 0.0; m <= 120; m += 5 {
		point(home, m, 0, 5)
	}
	for _, m := range []float64{32.5, 47.5, 62.5} {
		point(testkit.Place{Lat: home.Lat + 0.0027, Lon: home.Lon}, m, 0, 200)
	}
	for i := range 14 {
		p := float64(i) / 13
		point(testkit.Place{Lat: home.Lat + (office.Lat-home.Lat)*p, Lon: home.Lon + (office.Lon-home.Lon)*p}, math.Floor((121+29*p)*60)/60, 10, 8)
	}
	for m := 151.0; m <= 420; m += 10 {
		point(office, m, 0, 5)
	}
	for m := 480.0; m <= 540; m += 5 {
		point(cafe, m, 0, 500)
	}
	for m := 660.0; m <= 720; m += 5 {
		point(home, m, 0, 5)
	}
	u.Rebuild()

	explain := func(kind, table, order string) *why {
		t.Helper()
		id := testkit.Value[int64](b, `SELECT id FROM `+table+` WHERE user_id = $1 ORDER BY `+order+` LIMIT 1`, u.ID)
		r := u.Get(fmt.Sprintf("/timeline/%s/%d/explanation", kind, id)).Want(200)
		if strings.Contains(string(r.Body), "a-secret-token") {
			t.Error("the answer has the token of the source")
		}
		w := testkit.JSON[why](r)
		if w.ID != id {
			t.Errorf("got %d", w.ID)
		}
		return &w
	}
	trip := testkit.Value[time.Time](b, `SELECT timestamp FROM timeline_trips WHERE user_id = $1 ORDER BY timestamp LIMIT 1`, u.ID)
	arrived := trip.Add(time.Duration(testkit.Value[int64](b, `SELECT trip_duration FROM timeline_trips WHERE user_id = $1 ORDER BY timestamp LIMIT 1`, u.ID)) * time.Second)

	stay := explain("stays", "timeline_stays", "timestamp")
	left := stay.leftOut()
	if stay.Kind != "STAY" || stay.Explanation.End.Code != "MOVED_AWAY" || float64(stay.RadiusMeters) != stay.Settings["staypointRadiusMeters"] || stay.Settings["staypointMaxAccuracyThreshold"] != 60.0 ||
		len(left) != 3 || stay.Filtered.InEvent != 3 || stay.Filtered.ThresholdMeters != 60 || slices.ContainsFunc(left, func(p whyPoint) bool { return p.AccuracyMeters != 200 }) {
		t.Errorf("stay: %+v", stay)
	}
	if moved := stay.with("MOVED_AWAY"); len(moved) != 1 || moved[0].Part != "AFTER" || !moved[0].Timestamp.Equal(trip) || !moved[0].OutsideRadius {
		t.Errorf("moved away: %+v", moved)
	}
	if sure := stay.with("CONFIRMED"); len(sure) != 1 || sure[0].Timestamp.Before(begin.Add(time.Duration(stay.Settings["staypointMinDurationMinutes"].(float64))*time.Minute)) {
		t.Errorf("confirmed: %+v", sure)
	}
	if stay.Centre == nil || math.Abs(stay.Centre.Latitude-home.Lat) > 1e-4 {
		t.Errorf("centre: %+v", stay.Centre)
	}
	if f := stay.IngestionFilters; len(f) != 1 || f[0]["maxAccuracyMeters"] != 100.0 || f[0]["maxSpeedKmh"] != 250.0 || f[0]["sourceType"] != "OVERLAND" {
		t.Errorf("filters: %v", f)
	}

	drive := explain("trips", "timeline_trips", "timestamp")
	from, to := drive.with("LEFT_STAY"), drive.with("ARRIVAL")
	if drive.Kind != "TRIP" || drive.Explanation.Start.Code != "LEFT_STAY" || drive.Explanation.End.Code != "ARRIVAL" || drive.StartPoint == nil || len(from) != 1 || !from[0].Timestamp.Equal(trip) {
		t.Errorf("trip: %+v", drive)
	}
	if n, _ := drive.Explanation.End.Params["points"].(float64); len(to) == 0 || len(to) != int(n) || !to[0].Timestamp.Equal(arrived) || slices.ContainsFunc(to[1:], func(p whyPoint) bool { return p.Part != "AFTER" }) {
		t.Errorf("arrival: %+v, the trip ends at %v", to, arrived)
	}

	gap := explain("data-gaps", "timeline_data_gaps", "start_time")
	edges := gap.with("NO_POINTS")
	inside := 0
	for _, p := range gap.Points {
		if p.Part == "EVENT" {
			inside++
		}
	}
	if gap.Kind != "DATA_GAP" || gap.Explanation.Start.Code != "NO_POINTS" || inside == 0 || inside != len(gap.leftOut()) || gap.Filtered.InEvent != inside || gap.Centre != nil ||
		len(edges) != 2 || edges[0].Part != "BEFORE" || edges[1].Part != "AFTER" || edges[0].Timestamp.After(at(420)) || !edges[1].Timestamp.Equal(at(660)) {
		t.Errorf("gap: %+v", gap)
	}
	u.Get("/timeline/trips/999999999/explanation").WantProblem(404, "TRIP_NOT_FOUND")
	u.Get("/timeline/data-gaps/999999999/explanation").WantProblem(404, "DATA_GAP_NOT_FOUND")
}

func TestShortStopsAreExplained(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, velocity, source_type, created_at)
		SELECT $1, 'x', st_setsrid(st_makepoint(24.03, lat), 4326), '2026-10-08T17:00Z'::timestamptz + m * interval '1 minute', 5, 0, 'MANUAL', now()
		FROM (VALUES (0, 49.84), (2, 49.84), (4, 49.8416), (10, 49.8432), (12, 49.8432), (14, 49.8432)) p(m, lat)`, u.ID)
	id := testkit.Value[int64](b, `INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, explanation, created_at, last_updated)
		VALUES ($1, '2026-10-08T17:00Z', 600, 400, st_setsrid(st_makepoint(24.03, 49.84), 4326), st_setsrid(st_makepoint(24.03, 49.8432), 4326),
		'{"start": {"code": "SHORT_STOP", "params": {"stopSeconds": 120, "minMinutes": 7}}, "notes": [], "end": {"code": "ARRIVAL", "params": {"stopSeconds": 240, "points": 3}}}', now(), now()) RETURNING id`, u.ID)
	w := testkit.JSON[why](u.Get(fmt.Sprintf("/timeline/trips/%d/explanation", id)).Want(200))
	minutes := func(points []whyPoint) (at []int) {
		for _, p := range points {
			at = append(at, p.Timestamp.Minute())
		}
		return at
	}
	if stop, arrival := minutes(w.with("SHORT_STOP")), minutes(w.with("ARRIVAL")); !slices.Equal(stop, []int{0, 2}) || !slices.Equal(arrival, []int{10, 12, 14}) {
		t.Errorf("stop %v, arrival %v", stop, arrival)
	}
}

func TestStatusAtACertainTime(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, u.ID)
	token := u.WithAPIToken("read")
	if s := testkit.JSON[M](token.Get("/users/me/status").Want(200)); s["state"] != "NO_DATA" || s["today"].(M)["tripCount"] != 0.0 {
		t.Errorf("got %v", s)
	}
	stay := func(at string, seconds int, name string) {
		b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
			VALUES ($1, $2::text::timestamptz, $3, st_setsrid(st_makepoint(30.5, 50.4), 4326), $4, now(), now())`, u.ID, at, seconds, name)
	}
	trip := func(at string, seconds, meters int) {
		b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, created_at, last_updated)
			VALUES ($1, $2::text::timestamptz, $3, $4, st_setsrid(st_makepoint(30.5, 50.4), 4326), st_setsrid(st_makepoint(30.6, 50.5), 4326), now(), now())`, u.ID, at, seconds, meters)
	}
	seen := func(at string) {
		b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, source_type, created_at) VALUES ($1, 'x', st_setsrid(st_makepoint(30.52, 50.45), 4326), $2::text::timestamptz, 5, 'HOME_ASSISTANT', now())`, u.ID, at)
	}
	type status struct {
		State string
		Stay  *struct {
			PlaceName       string
			Since           time.Time
			DurationSeconds int
		}
		Trip      *struct{ DurationSeconds, DistanceMeters int }
		DataGap   *struct{ Since time.Time }
		LastPoint struct{ AgeSeconds int }
		Today     struct {
			Date                                                              string
			TripCount, DistanceMeters, MovingSeconds, StayCount, UniquePlaces int
		}
	}
	now := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	read := func() (s status) {
		t.Helper()
		text, err := timeline.StatusAt(t.Context(), b.DB, u.ID, now)
		if err == nil {
			err = json.Unmarshal(text, &s, json.MatchCaseInsensitiveNames(true))
		}
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	trip("2026-05-19T20:00Z", 900, 5000) // yesterday in Kyiv
	stay("2026-05-19T21:30Z", 37_800, "Home")
	trip("2026-05-20T08:00Z", 1200, 3000)
	stay("2026-05-20T08:20Z", 6000, "Gym")
	seen("2026-05-20T09:58Z")
	s := read()
	if s.State != "STAY" || s.Stay == nil || s.Stay.PlaceName != "Gym" || !s.Stay.Since.Equal(now.Add(-100*time.Minute)) || s.Stay.DurationSeconds != 6000 || s.Trip != nil || s.LastPoint.AgeSeconds != 120 {
		t.Errorf("got %+v", s)
	}
	if got := fmt.Sprint(s.Today); got != "{2026-05-20 1 3000 1200 2 2}" {
		t.Errorf("today: %s", got)
	}

	b.Exec(`DELETE FROM timeline_stays; DELETE FROM timeline_trips; DELETE FROM gps_points`)
	stay("2026-05-20T07:00Z", 3600, "Home")
	trip("2026-05-20T09:30Z", 1500, 9000)
	seen("2026-05-20T09:55Z")
	if s := read(); s.State != "TRIP" || s.Trip == nil || s.Trip.DurationSeconds != 1800 || s.Trip.DistanceMeters != 9000 {
		t.Errorf("got %+v", s)
	}
	b.Exec(`INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at) VALUES ($1, '2026-05-20T09:55Z', '2026-05-20T10:00Z', 300, now())`, u.ID)
	if s := read(); s.State != "DATA_GAP" || s.DataGap == nil || !s.DataGap.Since.Equal(now.Add(-5*time.Minute)) {
		t.Errorf("got %+v", s)
	}
}

// An area is shown at a point inside it, and stays in it count although they are far from there.
func TestLookupInAFavoriteArea(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	id := testkit.Value[int64](b, `INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Campus', 'AREA', st_makeenvelope(30.10, 50.10, 30.20, 50.20, 4326)) RETURNING id`, u.ID)
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
		VALUES ($1, '2026-01-01T12:00Z', 1800, st_setsrid(st_makepoint(30.19, 50.19), 4326), 'Campus building', now(), now())`, u.ID)
	found := testkit.JSON[struct {
		FavoriteMatches []struct{ Latitude, Longitude float64 }
		VisitMatches    []struct {
			FavoriteID  int64
			MatchReason string
			VisitCount  int
		}
	}](u.Get("/timeline/location-lookup?latitude=50.11&longitude=30.11").Want(200))
	if f := found.FavoriteMatches; len(f) != 1 || math.Abs(f[0].Latitude-50.15) > 1e-5 || math.Abs(f[0].Longitude-30.15) > 1e-5 {
		t.Errorf("got %+v", f)
	}
	if v := found.VisitMatches; len(v) != 1 || v[0].FavoriteID != id || v[0].MatchReason != "Inside favorite area" || v[0].VisitCount != 1 {
		t.Errorf("got %+v", v)
	}
}
