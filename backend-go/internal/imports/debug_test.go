package imports_test

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func (f fixture) debugExport(u *testkit.User, from, to time.Time, more M) []byte {
	f.t.Helper()
	q := M{"startTime": from, "endTime": to, "latitudeShift": 0, "longitudeShift": 40}
	for name, value := range more {
		q[name] = value
	}
	path := "/exports/" + testkit.JSON[M](u.Post("/exports/debug", q).Want(200))["exportJobId"].(string)
	f.b.Eventually("the export has ended", func() bool { return testkit.JSON[M](u.Get(path).Want(200))["status"] == "completed" })
	defer u.Delete(path)
	return u.Get(path + "/content").Want(200).Body
}

func (f fixture) debugImport(u *testkit.User, file []byte, values map[string]string) M {
	f.t.Helper()
	body, contentType := form(f.t, file, "debug.zip", values)
	answer := f.wait(u, "/debug-imports", testkit.JSON[M](u.PostBody("/debug-imports", contentType, body).Want(200)))
	report, ok := answer["report"].(M)
	if !ok {
		f.t.Fatalf("got %v", answer)
	}
	return report
}

func contents(t *testing.T, file []byte) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range archive.File {
		in, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(in)
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name] = string(text)
	}
	return files
}

func parsedJSON[T any](t *testing.T, text string) (v T) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v: %.200s", err, text)
	}
	return v
}

func codes(report M) (all []string) {
	for _, w := range report["warnings"].([]any) {
		all = append(all, w.(M)["code"].(string))
	}
	return all
}

// A real day with corrections comes back as it was, 40 degrees further in the east and without its names.
func TestARecordingWithCorrectionsMakesTheSameTimeline(t *testing.T) {
	f := empty(t)
	recording := f.b.Recording("627").WithoutBoats()
	source := recording.NewUser(f.b, "source")
	source.Deliver(recording.Messages)
	source.Rebuild()
	source.Patch("/users/me", M{"timezone": "Europe/Kyiv"}).Want(200)
	from, to := time.Date(2026, 10, 7, 21, 0, 0, 0, time.UTC), time.Date(2026, 10, 8, 20, 59, 59, 0, time.UTC)
	first := func(kind string) (start, end time.Time, name string) {
		table := map[string]string{"trip": "timeline_trips WHERE user_id = $1 AND timestamp >= $2", "stay": "timeline_stays WHERE user_id = $1 AND timestamp >= $2"}[kind]
		text := testkit.Value[string](f.b, `SELECT concat_ws(' ', extract(epoch FROM timestamp), `+map[string]string{"trip": "trip_duration, movement_type", "stay": "stay_duration, 'STAY'"}[kind]+`) FROM `+table+` ORDER BY timestamp LIMIT 1`, source.ID, from)
		var epoch float64
		var seconds int
		_, _ = fmt.Sscan(text, &epoch, &seconds, &name)
		start = time.UnixMicro(int64(epoch * 1e6)).UTC()
		return start, start.Add(time.Duration(seconds) * time.Second), name
	}
	correct := func(op string, start, end time.Time, payload M) {
		t.Helper()
		if r := source.Post("/timeline/corrections", M{"op": op, "anchorStart": start, "anchorEnd": end, "payload": payload}); r.Status >= 300 {
			t.Fatalf("%s: %s", op, r.Body)
		}
		source.WaitForRebuild()
	}
	start, end, name := first("trip")
	manual := map[bool]string{true: "WALK", false: "BICYCLE"}[name == "BICYCLE"]
	correct("SET_TRIP_TYPE", start, end, M{"movementType": manual})
	start, end, _ = first("stay")
	correct("SET_LABEL", start, end, M{"visitName": "Sensitive customer visit"})

	issueAt := "2026-10-08T12:30:00Z"
	file := f.debugExport(source, from, to, M{"issueDescription": "Drive home shows as one long stay", "issueTime": issueAt})
	edits := contents(t, file)["timeline_edits.json"]
	if strings.Contains(edits, "Sensitive") || !strings.Contains(edits, manual) {
		t.Errorf("got %s", edits)
	}
	copied := f.b.User("copy")
	report := f.debugImport(copied, file, nil)
	c := report["comparison"].(M)
	if c["available"] != true || c["matches"] != true || len(c["rows"].([]any)) < 3 || slices.Contains(codes(report), "TIMELINE_DIFFERS") {
		t.Errorf("got %v, %v", c, report["warnings"])
	}
	issue := report["issue"].(M)
	if issue["description"] != "Drive home shows as one long stay" || issue["time"] != issueAt || report["requestedRange"].(M)["start"] != from.Format(time.RFC3339) || report["timezoneApplied"] != true ||
		report["timelineStatus"].(M)["last_built_at"] == nil {
		t.Errorf("got %v, %v, %v", issue, report["requestedRange"], report["timelineStatus"])
	}
	if zone := testkit.Value[string](f.b, `SELECT timezone FROM users WHERE id = $1`, copied.ID); zone != "Europe/Kyiv" {
		t.Errorf("got %s", zone)
	}
	events := func(u *testkit.User, east float64) string {
		return testkit.Value[string](f.b, `SELECT string_agg(line, E'\n' ORDER BY line) FROM (
			SELECT concat_ws(' ', timestamp, 'STAY', stay_duration, visit_name IS NOT NULL, round((st_x(location) - $4)::numeric, 8), round(st_y(location)::numeric, 8)) AS line FROM timeline_stays WHERE user_id = $1 AND timestamp BETWEEN $2 AND $3
			UNION ALL SELECT concat_ws(' ', timestamp, 'TRIP', trip_duration, movement_type, movement_type_source) FROM timeline_trips WHERE user_id = $1 AND timestamp BETWEEN $2 AND $3)`, u.ID, from, to, east)
	}
	if got, want := events(copied, 40), events(source, 0); got != want || !strings.Contains(want, manual+" MANUAL") || !strings.Contains(want, " t ") {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	// The report says what has become different.
	files := contents(t, file)
	timeline := parsedJSON[M](t, files["timeline.json"])
	for _, trip := range timeline["trips"].([]any) {
		if trip := trip.(M); trip["timestamp"].(string) >= from.Format(time.RFC3339) {
			trip["duration"] = trip["duration"].(float64) + 600
			break
		}
	}
	files["timeline.json"] = jsonText(timeline)
	report = f.debugImport(f.b.User("other copy"), zipFiles(t, files), nil)
	c = report["comparison"].(M)
	if c["matches"] != false || c["different"] != 1.0 || !slices.Contains(codes(report), "TIMELINE_DIFFERS") {
		t.Errorf("got %v, %v", c, report["warnings"])
	}
	for _, row := range c["rows"].([]any) {
		if row := row.(M); row["status"] == "DIFFERENT" {
			expected, actual := row["expected"].(M), row["actual"].(M)
			if expected["type"] != "TRIP" || expected["durationSeconds"].(float64) != actual["durationSeconds"].(float64)+600 {
				t.Errorf("got %v", row)
			}
		}
	}

	// The points in the order in which they had arrived make the same timeline too.
	want := testkit.Value[string](f.b, `SELECT string_agg(concat_ws(' ', timestamp, stay_duration), ', ' ORDER BY timestamp) FROM timeline_stays WHERE user_id = $1 AND timestamp BETWEEN $2 AND $3`, copied.ID, from, to)
	var messages []testkit.Message
	for _, p := range parsedJSON[[]M](t, files["gps_data.json"]) {
		number := func(name string) float64 { v, _ := p[name].(float64); return v }
		messages = append(messages, testkit.Message{Lat: number("lat"), Lon: number("lon"), Time: time.UnixMilli(int64(number("tst_ms"))).UTC(), Arrived: time.UnixMilli(int64(number("created_at_ms"))).UTC(),
			Accuracy: number("acc"), Speed: number("vel")})
	}
	live := recording.NewUser(f.b, "live")
	f.b.Exec(`DELETE FROM favorite_locations WHERE user_id = $1`, live.ID)
	f.b.Exec(`DELETE FROM reverse_geocoding_location WHERE user_id = $1`, live.ID)
	f.b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) SELECT $1, name, type, geometry FROM favorite_locations WHERE user_id = $2`, live.ID, copied.ID)
	live.Replay(testkit.Uploads(messages, time.Hour))
	if got := testkit.Value[string](f.b, `SELECT string_agg(concat_ws(' ', timestamp, stay_duration), ', ' ORDER BY timestamp) FROM timeline_stays WHERE user_id = $1 AND timestamp BETWEEN $2 AND $3`, live.ID, from, to); got != want || want == "" {
		t.Errorf("as they arrived: got\n%s\nwant\n%s", got, want)
	}
	live.WantAsRebuilt()
}

func TestTheDetailsOfPointsInDebugExports(t *testing.T) {
	f := empty(t)
	f.b.Exec(`INSERT INTO geo_dataset_metadata (dataset_name, source_url, feature_count) VALUES ('water_surface_polygons:test', 'test', 1)`)
	source := f.b.User("source")
	first := time.Date(2026, 9, 1, 10, 0, 0, 123e6, time.UTC)
	f.b.Exec(`INSERT INTO gps_points (user_id, timestamp, created_at, coordinates, velocity, accuracy, source_type) SELECT $1, $2::timestamptz + make_interval(secs => n * 0.5), '2026-09-01T10:05:00.456Z',
		st_setsrid(st_makepoint(30.52, 50.45), 4326), 4, 5, CASE WHEN n < 2 THEN 'OVERLAND' ELSE 'HOME_ASSISTANT' END FROM generate_series(0, 2) n`, source.ID, first)
	version := testkit.Value[string](f.b, `SELECT dataset_name || ':' || extract(epoch FROM imported_at) FROM geo_dataset_metadata`)
	if v, err := f.b.App.Water.Version(t.Context(), f.b.DB); err != nil {
		t.Fatal(err)
	} else {
		version = v
	}
	f.b.Exec(`INSERT INTO gps_point_environment (gps_point_id, environment_dataset_version, on_water) SELECT id, $2, timestamp = $3 FROM gps_points WHERE user_id = $1 AND source_type = 'OVERLAND'`, source.ID, version, first)

	file := f.debugExport(source, first.Add(-time.Minute), first.Add(time.Minute), nil)
	files := contents(t, file)
	points, metadata := parsedJSON[[]M](t, files["gps_data.json"]), parsedJSON[M](t, files["metadata.json"])
	if len(points) != 3 || points[0]["on_water"] != true || points[1]["on_water"] != false || points[2]["on_water"] != nil || metadata["gps_point_count"] != 3.0 {
		t.Errorf("got %v, %v", points, metadata)
	}
	report := f.debugImport(f.other, file, nil)
	if report["water"].(M)["flagsImported"] != 2.0 || report["imported"].(M)["gpsPoints"] != 3.0 {
		t.Errorf("got %v, %v", report["water"], report["imported"])
	}
	details := func(u *testkit.User) string {
		return testkit.Value[string](f.b, `SELECT string_agg(concat_ws(' ', p.timestamp, p.created_at, source_type, velocity, accuracy, st_y(coordinates), coalesce(e.on_water::text, '-')), E'\n' ORDER BY p.timestamp)
			FROM gps_points p LEFT JOIN gps_point_environment e ON e.gps_point_id = p.id AND e.environment_dataset_version = $2 WHERE user_id = $1`, u.ID, version)
	}
	if got, want := details(f.other), details(source); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// An area that is no rectangle keeps its shape, also when it is moved.
func TestAreasOfDebugExports(t *testing.T) {
	f := start(t)
	f.b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Garden', 'AREA', st_geomfromtext('POLYGON((30.51 50.44, 30.53 50.44, 30.53 50.46, 30.52 50.455, 30.51 50.46, 30.51 50.44))', 4326))`, f.anna.ID)
	f.anna.Rebuild()
	f.debugImport(f.other, f.debugExport(f.anna, begin.Add(-time.Hour), begin.Add(5*time.Hour), nil), nil)
	shape := func(u *testkit.User, east float64) string {
		return testkit.Value[string](f.b, `SELECT st_astext(st_translate(geometry, $2, 0), 7) FROM favorite_locations WHERE user_id = $1 AND type = 'AREA'`, u.ID, -east)
	}
	if got, want := shape(f.other, 40), shape(f.anna, 0); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
