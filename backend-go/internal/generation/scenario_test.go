package generation_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func clock(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return t
}

// on returns a function for times of one day, such as on("2026-09-08")("06:00").
func on(day string) func(string) time.Time {
	return func(text string) time.Time { return clock(day + "T" + text + ":00Z") }
}

type event struct {
	Kind, What string
	Start, End time.Time
	Lon        float64
}

// events returns the timeline without the data gap that goes on.
func events(b *testkit.Backend, u *testkit.User) (all []event) {
	rows, err := b.DB.Query(b.T().Context(), `
		SELECT 'stay', location_name, timestamp, timestamp + stay_duration * interval '1 second', st_x(location) FROM timeline_stays WHERE user_id = $1
		UNION ALL SELECT 'trip', movement_type, timestamp, timestamp + trip_duration * interval '1 second', st_x(start_point) FROM timeline_trips WHERE user_id = $1
		UNION ALL SELECT 'gap', '', start_time, end_time, 0 FROM timeline_data_gaps WHERE user_id = $1 AND end_time < now() - interval '1 hour' ORDER BY 3, 4`, u.ID)
	if err != nil {
		b.T().Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.Kind, &e.What, &e.Start, &e.End, &e.Lon); err != nil {
			b.T().Fatal(err)
		}
		all = append(all, e)
	}
	return all
}

// draw writes events as "stay 06:00-08:00 Home, trip 08:01-08:20 CAR".
func draw(events []event) string {
	parts := make([]string, len(events))
	for i, e := range events {
		parts[i] = strings.TrimSpace(fmt.Sprintf("%s %s-%s %s", e.Kind, e.Start.Format("15:04"), e.End.Format("15:04"), e.What))
	}
	return strings.Join(parts, ", ")
}

func want(t *testing.T, b *testkit.Backend, u *testkit.User, timeline string) {
	t.Helper()
	if got := draw(events(b, u)); got != timeline {
		t.Errorf("got  %s\nwant %s\n%s", got, timeline, u.Timeline())
	}
}

func options(b *testkit.Backend, u *testkit.User, options testkit.M) {
	b.Exec(`UPDATE users SET timeline_preferences = $2 WHERE id = $1`, u.ID, options)
}

// A drive home ends in a data gap. It must not be shown a second time, as a walk over the gap to the stay at home (issue #627).
func TestNoTripAcrossADataGap(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	day := b.Recording("627").WithoutBoats()
	u := day.NewUser(b, "anna")
	u.Deliver(day.Messages)
	u.Rebuild()
	all := events(b, u)
	var afternoon []string
	for i, e := range all {
		if e.Kind == "trip" && e.Start.After(clock("2026-10-08T11:00:00Z")) {
			afternoon = append(afternoon, fmt.Sprint(e.What, " ", e.Start.Format(time.TimeOnly), " ", e.End.Format(time.TimeOnly)))
		}
		if i > 0 && e.Start.Before(all[i-1].End) {
			t.Errorf("%v overlaps %v", e, all[i-1])
		}
	}
	if !slices.Equal(afternoon, []string{"CAR 11:48:07 11:59:00"}) {
		t.Errorf("trips = %v", afternoon)
	}
	if !slices.ContainsFunc(all, func(e event) bool {
		return e.Kind == "gap" && e.Start.Equal(clock("2026-10-08T11:59:00Z")) && e.End.Equal(clock("2026-10-08T18:51:15Z"))
	}) {
		t.Errorf("the gap is not there: %v", all)
	}
}

// The phone sent only a few points while it stood still, all with the speed of a drive (issue #632).
func TestStopsWithFewPoints(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	day := b.Recording("632").WithoutBoats()
	u := day.NewUser(b, "anna")
	u.Deliver(day.Messages)
	u.Rebuild()
	if n := testkit.Value[int](b, `SELECT count(*) FROM timeline_stays WHERE timestamp IN ('2026-10-17T07:34:47Z', '2026-10-17T09:56:13Z') AND explanation->'start'->>'code' = 'SPARSE_STOP'`); n != 2 {
		t.Errorf("%d of the 2 stops were found:\n%s", n, u.Timeline())
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM timeline_trips WHERE timestamp >= '2026-10-17' AND timestamp < '2026-10-18'`); n != 2 {
		t.Errorf("%d trips, want 2", n)
	}
}

// At home, with two points in the same second: one 71 m away and one at home.
func glitch() (messages []testkit.Message) {
	add := func(lat, lon float64, at string, accuracy float64) {
		messages = append(messages, testkit.Message{Lat: lat, Lon: lon, Time: clock("2026-10-24T" + at + "Z"), Accuracy: accuracy})
	}
	for at := clock("2026-10-24T04:00:05Z"); at.Before(clock("2026-10-24T05:52:00Z")); at = at.Add(150 * time.Second) {
		add(51.507084, -0.124115, at.Format(time.TimeOnly), 5)
	}
	add(51.507036, -0.124147, "05:52:05", 23)
	add(51.507036, -0.124179, "05:54:35", 10)
	messages[len(messages)-1].Speed = 9
	add(51.507147, -0.124000, "05:57:00", 22)
	add(51.506539, -0.124756, "05:57:07", 42)
	add(51.507054, -0.124116, "05:57:07", 17)
	for at := clock("2026-10-24T05:59:35Z"); at.Before(clock("2026-10-24T07:00:00Z")); at = at.Add(150 * time.Second) {
		add(51.507094, -0.124066, at.Format(time.TimeOnly), 8)
	}
	return messages
}

func TestAGlitchDuringAStay(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	user := func(name string, merge bool) *testkit.User {
		u := b.User(name)
		options(b, u, testkit.M{"tripDetectionAlgorithm": "multiple", "staypointRadiusMeters": 50, "staypointMinDurationMinutes": 5, "isMergeEnabled": merge,
			"mergeMaxDistanceMeters": 600, "mergeMaxTimeGapMinutes": 10, "tripArrivalMinPoints": 2, "tripArrivalDetectionMinDurationSeconds": 60, "tripSustainedStopMinDurationSeconds": 70})
		u.Post("/favorites/points", testkit.M{"name": "Home", "lat": 51.50715989, "lon": -0.12410197}).Want(201)
		u.WaitForRebuild()
		return u
	}
	u := user("anna", true)
	u.Deliver(glitch())
	u.Rebuild()
	want(t, b, u, "stay 04:00-06:59 Home")
	for _, minutes := range []time.Duration{1, 5, 15} {
		live := user(fmt.Sprint("live", int(minutes)), true)
		live.Replay(testkit.Uploads(glitch(), minutes*time.Minute))
		want(t, b, live, "stay 04:00-06:59 Home")
		live.WantAsRebuilt()
	}
	// A user who does not want stays to be merged sees the short trip that was recorded
	apart := user("ben", false)
	var points []testkit.Message
	for at := clock("2026-10-24T04:00:05Z"); at.Before(clock("2026-10-24T07:00:00Z")); at = at.Add(150 * time.Second) {
		points = append(points, testkit.Message{Lat: 51.50715989, Lon: -0.12410197, Time: at, Accuracy: 8})
	}
	apart.Deliver(append(points, testkit.Message{Lat: 51.506539, Lon: -0.124756, Time: clock("2026-10-24T05:57:07Z"), Accuracy: 42},
		testkit.Message{Lat: 51.50715989, Lon: -0.12410197, Time: clock("2026-10-24T05:57:07Z"), Accuracy: 17}))
	apart.Rebuild()
	if got := draw(events(b, apart)); strings.Count(got, "stay") != 2 || strings.Count(got, "trip") != 1 {
		t.Errorf("without merging: %s", got)
	}
}

func TestPlacesWithTheSameNameAreNotOne(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u, at := b.User("anna"), on("2026-10-24")
	options(b, u, testkit.M{"mergeMaxDistanceMeters": 600})
	first, second := testkit.Place{Lat: 51.5070, Lon: -0.1240}, testkit.Place{Lat: 51.5110, Lon: -0.1190}
	for _, p := range []testkit.Place{first, second} {
		b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Home', 'POINT', st_setsrid(st_makepoint($2, $3), 4326))`, u.ID, p.Lon, p.Lat)
	}
	u.Record(new(testkit.Track).Stay(first, at("06:00"), at("08:00")).Drive(first, second, at("08:01"), at("08:05")).Stay(second, at("08:06"), at("10:00")))
	u.Rebuild()
	if got := draw(events(b, u)); strings.Count(got, "stay") != 2 {
		t.Errorf("timeline = %s", got)
	}
}

func TestLatestStayWithoutAddressIsTriedAgain(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_RETRY_MAX_RETRIES": "0", "GEOPULSE_GEOCODING_CB_REQUEST_VOLUME": "1000"})
	u, at := b.User("anna"), on("2026-09-10")
	home, office := testkit.Place{Lat: 48.4647, Lon: 35.0462}, testkit.Place{Lat: 48.4577, Lon: 35.0902}
	b.Geocoder.Break()
	u.Record(new(testkit.Track).Stay(home, at("06:00"), at("08:00")).Drive(home, office, at("08:01"), at("08:20")).Stay(office, at("08:21"), at("12:00")))
	for range 2 {
		if !u.Update() {
			t.Fatal("nothing was rebuilt")
		}
		if stays := u.Stays(); len(stays) != 2 || !strings.HasPrefix(stays[1].Name, "Address not found") {
			t.Fatalf("stays = %v", stays)
		}
		if from := u.PendingRebuild(); from == nil || from.Before(at("08:19")) || from.After(at("08:22")) {
			t.Fatalf("a rebuild from %v is pending", from)
		}
	}
	b.Geocoder.Repair()
	u.Update()
	for _, s := range u.Stays() {
		if s.Name != "Kyiv, Ukraine" {
			t.Errorf("a stay is at %q", s.Name)
		}
	}
	if u.PendingRebuild() != nil || u.Update() {
		t.Error("something is left to do")
	}
}

func TestSmallestOfOverlappingAreas(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	b.Geocoder.Streets()
	at := on("2026-09-08")
	office, lab := testkit.Office, testkit.Office.Shift(0, 200)
	day := new(testkit.Track).Stay(office, at("08:00"), at("09:00")).Stay(lab, at("09:05"), at("10:00")).
		Drive(lab, testkit.Home, at("10:01"), at("10:20")).Stay(testkit.Home, at("10:21"), at("11:00"))
	var timelines []string
	for name, sizes := range map[string][]float64{"campus first": {400, 60}, "office first": {60, 400}} {
		u := b.User(strings.ReplaceAll(name, " ", "-"))
		for _, half := range sizes {
			u.Area(map[float64]string{400: "Campus", 60: "Office"}[half], office, half)
		}
		u.Record(day)
		u.Rebuild()
		timelines = append(timelines, draw(events(b, u)))
	}
	if timelines[0] != timelines[1] || !strings.HasPrefix(timelines[0], "stay 08:00-09:00 Office") || !strings.Contains(timelines[0], "Campus") {
		t.Errorf("timelines = %s\n%s", timelines[0], timelines[1])
	}

	// A single place is found like the stays of a rebuild: near the edge of an area, and near a point there
	u, edge := b.User("single"), office.Shift(0, 70)
	u.Area("Campus", office, 400)
	u.Area("Office", office, 60)
	other := b.User("other")
	other.Area("Office", office, 60)
	door := edge.Shift(0, 3)
	b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Door', 'POINT', st_setsrid(st_makepoint($2, $3), 4326))`, other.ID, door.Lon, door.Lat)
	for _, c := range []struct {
		u     *testkit.User
		place testkit.Place
		want  string
	}{{u, office, "Office"}, {u, office.Shift(0, 50), "Office"}, {u, edge, "Campus"}, {other, office, "Office"}, {other, edge, "Office"}, {other, office.Shift(0, 80), "Door"}} {
		if got, err := b.Timelines.PlaceName(t.Context(), c.u.ID, c.place.Lat, c.place.Lon, at("08:00")); err != nil || got != c.want {
			t.Errorf("at %v: %q, %v; want %q", c.place, got, err, c.want)
		}
	}
}

func TestStaysAcrossThe180thMeridian(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	at := on("2026-09-08")
	const lat, east, west = -16.80, 179.9997, -179.9997 // on Taveuni in Fiji, 32 m from the meridian
	u := b.User("anna")
	var messages []testkit.Message
	add := func(lon float64, at time.Time, speed float64) {
		messages = append(messages, testkit.Message{Lat: lat, Lon: lon, Time: at, Accuracy: 10, Speed: speed})
	}
	for i := range 24 {
		add([]float64{east, west}[i%2], at("06:00").Add(time.Duration(i)*5*time.Minute), 0)
	}
	for i := 1; i <= 10; i++ {
		add(180-0.001*float64(i), at("08:00").Add(time.Duration(i)*time.Minute), 40)
	}
	u.Deliver(messages)
	u.Rebuild()
	stay := events(b, u)[0]
	if stay.Kind != "stay" || !stay.Start.Equal(at("06:00")) || stay.End.Before(at("07:55")) || max(stay.Lon, -stay.Lon) < 179.999 {
		t.Errorf("stay = %+v", stay)
	}
	// Its explanation measures from the same center
	why := testkit.JSON[struct {
		Points []struct {
			Part                     string
			OutsideRadius            bool
			DistanceFromCentreMeters float64
		}
	}](u.Get(fmt.Sprintf("/timeline/stays/%d/explanation", u.Stays()[0].ID)).Want(200))
	n := 0
	for _, p := range why.Points {
		if p.Part == "EVENT" {
			if n++; p.OutsideRadius || p.DistanceFromCentreMeters >= 50 {
				t.Errorf("point = %+v", p)
			}
		}
	}
	if n == 0 {
		t.Error("the explanation has no points")
	}

	// Toward the meridian, four hours without points, and then 425 m on the other side
	ben := b.User("ben")
	options(b, ben, testkit.M{"gapStayInferenceEnabled": true})
	messages = nil
	for i := range 5 {
		add(179.990+0.002*float64(i), at("08:00").Add(time.Duration(i)*time.Minute), 25)
	}
	for i := range 5 {
		add(-179.998+0.002*float64(i), at("12:04").Add(time.Duration(i)*time.Minute), 25)
	}
	ben.Deliver(messages)
	ben.Rebuild()
	stays := slices.DeleteFunc(events(b, ben), func(e event) bool { return e.Kind != "stay" })
	if len(stays) != 1 || !stays[0].Start.Equal(at("08:04")) || max(stays[0].Lon, -stays[0].Lon) < 179.99 {
		t.Errorf("stays = %+v", stays)
	}
}

func TestNightsWithoutPoints(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	home, office := testkit.Place{Lat: 40.7589, Lon: -73.9851}, testkit.Place{Lat: 40.7505, Lon: -73.9934}
	evening, morning := on("2024-08-15"), on("2024-08-16")
	for _, c := range []struct {
		name  string
		infer bool
		wake  testkit.Place
		want  string
	}{
		{"shown as a gap", false, home, "stay 20:00-21:00 Kyiv, Ukraine, gap 21:00-08:00, stay 08:00-09:00 Kyiv, Ukraine"},
		{"inferred at the same place", true, home, "stay 20:00-09:00 Kyiv, Ukraine"},
		{"never inferred at another place", true, office, "stay 20:00-21:00 Kyiv, Ukraine, gap 21:00-08:00, stay 08:00-09:00 Kyiv, Ukraine"},
	} {
		u := b.User(strings.ReplaceAll(c.name, " ", "-"))
		options(b, u, testkit.M{"gapStayInferenceEnabled": c.infer, "gapStayInferenceMaxGapHours": 24})
		u.Record(new(testkit.Track).Stay(home, evening("20:00"), evening("21:00")).Stay(c.wake, morning("08:00"), morning("09:00")))
		u.Rebuild()
		want(t, b, u, c.want)
	}

	// A phone that sends a point only after some distance: slow points hours apart, but no farther than 480 m
	u := b.User("sparse")
	options(b, u, testkit.M{"gapStayInferenceEnabled": true, "gapStayInferenceMaxGapHours": 24})
	var messages []testkit.Message
	for _, p := range []struct {
		lat, lon float64
		at       string
		speed    float64
	}{{51.8582276, 1.1342692, "05:59:58", 52}, {51.8590565, 1.1408599, "06:05:18", 45}, {51.85935, 1.1451401, "08:07:50", 1.5}, {51.8585587, 1.1383040, "14:25:22", 1.2},
		{51.8586, 1.1385, "14:35:22", 0.5}} {
		messages = append(messages, testkit.Message{Lat: p.lat, Lon: p.lon, Time: clock("2026-03-27T" + p.at + "Z"), Accuracy: 8, Speed: p.speed})
	}
	u.Deliver(messages)
	u.Rebuild()
	from, to := clock("2026-03-27T08:07:50Z"), clock("2026-03-27T14:25:22Z")
	covered := false
	for _, e := range events(b, u) {
		if e.Kind == "gap" && e.Start.Before(to) && e.End.After(from) {
			t.Errorf("a gap: %+v", e)
		}
		covered = covered || e.Kind == "stay" && !e.Start.After(from) && !e.End.Before(to)
	}
	if !covered {
		t.Errorf("no stay from %v to %v: %s", from, to, draw(events(b, u)))
	}
}

func TestPointsAreReadCompletelyWithAnyPageSize(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("anna")
	b.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, velocity, altitude, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(30 + i * .001, 50), 4326), '2026-01-01Z'::timestamptz + (i / 4) * interval '1 second', 5, 10, 280, 'OWNTRACKS', now()
		FROM generate_series(0, 40) i`, u.ID)
	for _, from := range []time.Time{time.Unix(0, 0), clock("2026-01-01T00:00:02Z")} {
		all := testkit.Value[[]int64](b, `SELECT array_agg(id ORDER BY timestamp, id) FROM gps_points WHERE timestamp >= $1`, from)
		for _, size := range []int{1, 2, 7, 40, 41, 100} {
			var read []int64
			n, err := generation.EachPoint(t.Context(), b.DB, u.ID, from, size, func(p generation.Point) { read = append(read, p.ID) })
			if err != nil || n != len(all) || !slices.Equal(read, all) {
				t.Errorf("pages of %d from %v: %v, %v; want %v", size, from, read, err, all)
			}
		}
	}
}
