package imports_test

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"fmt"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

var (
	home  = testkit.Place{Lat: 50.45, Lon: 30.52}
	work  = testkit.Place{Lat: 50.52, Lon: 30.61}
	begin = time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -3).Add(8 * time.Hour)
)

type fixture struct {
	t           *testing.T
	b           *testkit.Backend
	anna, other *testkit.User
}

// start has anna with a day, and another user without anything.
func start(t *testing.T) fixture {
	t.Parallel()
	b := testkit.Start(t)
	f := fixture{t, b, b.User("anna"), b.User("other")}
	f.anna.Record(new(testkit.Track).Stay(home, begin, begin.Add(time.Hour)).Drive(home, work, begin.Add(61*time.Minute), begin.Add(85*time.Minute)).
		Stay(work, begin.Add(86*time.Minute), begin.Add(3*time.Hour)))
	f.anna.Rebuild()
	return f
}

func (f fixture) export(path string, more M) []byte {
	f.t.Helper()
	q := M{"startTime": begin.Add(-time.Hour), "endTime": begin.Add(5 * time.Hour)}
	for name, value := range more {
		q[name] = value
	}
	id := testkit.JSON[M](f.anna.Post(path, q).Want(200))["exportJobId"].(string)
	f.b.Eventually("the export has ended", func() bool {
		return testkit.JSON[M](f.anna.Get("/exports/" + id).Want(200))["status"] == "completed"
	})
	file := f.anna.Get("/exports/" + id + "/content").Want(200).Body
	f.anna.Delete("/exports/" + id).Want(204)
	return file
}

func form(t *testing.T, file []byte, name string, values map[string]string) (body []byte, contentType string) {
	t.Helper()
	var out bytes.Buffer
	w := multipart.NewWriter(&out)
	for name, value := range values {
		_ = w.WriteField(name, value)
	}
	part, err := w.CreateFormFile("file", name)
	if err == nil {
		_, err = part.Write(file)
	}
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	return out.Bytes(), w.FormDataContentType()
}

// wait returns a job when it has ended.
func (f fixture) wait(u *testkit.User, path string, job M) M {
	f.t.Helper()
	if inner, ok := job["job"].(M); ok {
		job = inner
	}
	id := job["importJobId"].(string)
	var answer M
	f.b.Eventually("the import has ended", func() bool {
		answer = testkit.JSON[M](u.Get(path + "/" + id).Want(200))
		state := answer
		if inner, ok := answer["job"].(M); ok {
			state = inner
		}
		return state["status"] == "completed" || state["status"] == "failed"
	})
	return answer
}

func (f fixture) upload(u *testkit.User, file []byte, name, format string, options M) M {
	f.t.Helper()
	text, _ := json.Marshal(options)
	body, contentType := form(f.t, file, name, map[string]string{"format": format, "options": string(text)})
	return f.wait(u, "/imports", testkit.JSON[M](u.PostBody("/imports", contentType, body).Want(200)))
}

func (f fixture) completed(job M) {
	f.t.Helper()
	if job["status"] != "completed" || job["progress"] != 100.0 || job["timelineJobId"] == nil {
		f.t.Fatalf("got %v", job)
	}
}

func (f fixture) sameTimeline() {
	f.t.Helper()
	if a, o := f.anna.Draw(), f.other.Draw(); a != o || a == "" {
		f.t.Errorf("the timelines are not the same:\n%s\n%s", a, o)
	}
}

func zipFiles(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, text := range files {
		entry, err := w.Create(name)
		if err == nil {
			_, err = entry.Write([]byte(text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func TestClearArchiveFailureRollsBackUserDataAndKeepsGeocoding(t *testing.T) {
	f := start(t)
	f.other.Record(new(testkit.Track).Stay(home, begin, begin.Add(30*time.Minute)))
	points := func() string {
		return testkit.Value[string](f.b, `SELECT coalesce(jsonb_agg(jsonb_build_array(id, timestamp, st_astext(coordinates)) ORDER BY id), '[]')::text
			FROM gps_points WHERE user_id = $1`, f.other.ID)
	}
	before := points()
	if before == "[]" {
		t.Fatal("the destination must have GPS data before replacement")
	}
	file := zipFiles(t, map[string]string{
		"metadata.json":          `{"version":"1.2"}`,
		"reverse-geocoding.json": `{"locations":[{"id":500,"requestLatitude":12,"requestLongitude":23,"displayName":"Imported address","providerName":"nominatim"}]}`,
		"raw-gps-data.json": fmt.Sprintf(`{"points":[{"timestamp":%q,"latitude":12,"longitude":23},{"timestamp":%q,"latitude":13,"longitude":24}]}`,
			begin.Format(time.RFC3339), begin.Add(time.Hour).Format(time.RFC3339)),
		"notes.json": `{"notes":[{"contentMarkdown":"fails after GPS insertion","eventTime":"invalid"}]}`,
	})
	job := f.upload(f.other, file, "rollback.zip", "geopulse", M{"clearDataBeforeImport": true})
	if job["status"] != "failed" || !strings.Contains(job["error"].(M)["fallback"].(string), "timeline_notes") {
		t.Fatalf("expected an error after replacing points: %v", job)
	}
	if after := points(); after != before {
		t.Errorf("original GPS data changed\nbefore: %s\nafter: %s", before, after)
	}
	if n := testkit.Value[int](f.b, `SELECT count(*) FROM reverse_geocoding_location WHERE user_id = $1 AND display_name = 'Imported address'`, f.other.ID); n != 1 {
		t.Errorf("got %d independently imported address rows, want 1", n)
	}
}

func TestEveryFormatMakesTheSameTimeline(t *testing.T) {
	f := start(t)
	files := map[string]string{"csv": "a.csv", "geojson": "a.geojson", "owntracks": "a.json"}
	for format, name := range files {
		file := f.export("/exports", M{"format": format})
		f.completed(f.upload(f.other, file, name, format, M{"clearDataBeforeImport": true}))
		if got, want := f.points(f.other), f.points(f.anna); got != want {
			t.Errorf("%s has %d points, want %d", format, got, want)
		}
		f.sameTimeline()
		again := f.upload(f.other, file, name, format, nil)
		if again["status"] != "completed" || again["coverageUpdate"] != nil || f.points(f.other) != f.points(f.anna) {
			t.Errorf("%s again: %v", format, again)
		}
		f.b.Exec(`DELETE FROM gps_points WHERE user_id = $1`, f.other.ID)
	}
	f.completed(f.upload(f.other, f.export("/exports", M{"format": "gpx"}), "a.gpx", "gpx", nil))
	f.b.Exec(`DELETE FROM gps_points WHERE user_id = $1`, f.other.ID)
	f.completed(f.upload(f.other, f.export("/exports", M{"format": "gpx", "gpxLayout": "zip-per-day"}), "a.zip", "gpx", nil))
}

func (f fixture) points(u *testkit.User) int {
	return testkit.Value[int](f.b, `SELECT count(*) FROM gps_points WHERE user_id = $1`, u.ID)
}

func TestAnArchiveMovesToAnotherAccount(t *testing.T) {
	f := start(t)
	b, anna := f.b, f.anna
	anna.Post("/favorites/points", M{"name": "Home", "lat": home.Lat, "lon": home.Lon}).Want(201)
	anna.WaitForRebuild()
	anna.Post("/notes", M{"title": "A note", "contentMarkdown": "text", "eventTime": begin.Add(30 * time.Minute)}).Want(201)
	b.Exec(`INSERT INTO timeline_labels (id, user_id, name, start_time, end_time) VALUES (900, $1, 'Holiday', $2, $3)`, anna.ID, begin, begin.Add(24*time.Hour))
	b.Exec(`INSERT INTO trips (id, user_id, timeline_label_id, name, start_time, end_time, status) VALUES (901, $1, 900, 'Holiday', $2, $3, 'UPCOMING')`, anna.ID, begin, begin.Add(24*time.Hour))
	b.Exec(`INSERT INTO trip_plan_items (trip_id, title, latitude, longitude, priority, order_index) VALUES (901, 'Museum', 50, 30, 'MUST', 1), (901, 'Somewhere', NULL, NULL, 'OPTIONAL', 2)`)
	b.Exec(`INSERT INTO geofence_rules (owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, enter_template_id)
		SELECT $1, 'Fence', 51, 31, 50, 30, min(id) FROM notification_templates WHERE user_id = $1`, anna.ID)
	b.Exec(`INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, temperature) VALUES ($1, 'OPEN_METEO', 'ONGOING', 50, 30, 50, 30, $2, 21.5)`, anna.ID, begin)
	b.Exec(`UPDATE gps_points SET telemetry = '{"ignition":1,"batt_v":12.6}' WHERE id = (SELECT min(id) FROM gps_points WHERE user_id = $1)`, anna.ID)
	telemetry := func(u *testkit.User) string {
		return testkit.Value[string](b, `SELECT coalesce(string_agg(telemetry::text, ',' ORDER BY timestamp), '') FROM gps_points WHERE user_id = $1`, u.ID)
	}
	types := []string{"rawgps", "timeline", "favorites", "userinfo", "locationsources", "timelinelabels", "timelineedits", "tripworkspace", "notificationtemplates", "geofencing", "notes", "weathersamples", "mapmatching"}
	file := f.export("/exports", M{"dataTypes": types})
	for range 2 { // the second time everything is there already
		job := f.upload(f.other, file, "a.zip", "geopulse", nil)
		if job["status"] != "completed" {
			t.Fatalf("got %v", job)
		}
		f.sameTimeline()
		got := testkit.Value[string](b, `SELECT concat_ws(' ', (SELECT count(*) FROM favorite_locations WHERE user_id = $1), (SELECT count(*) FROM timeline_notes WHERE user_id = $1),
			(SELECT count(*) FROM timeline_labels WHERE user_id = $1), (SELECT count(*) FROM trips t JOIN timeline_labels l ON l.id = t.timeline_label_id AND l.user_id = $1),
			(SELECT count(*) FROM trip_plan_items i JOIN trips t ON t.id = i.trip_id WHERE t.user_id = $1), (SELECT count(*) FROM geofence_rules WHERE owner_user_id = $1),
			(SELECT string_agg(temperature::text, ',') FROM weather_samples WHERE user_id = $1))`, f.other.ID)
		if got != "1 1 1 1 2 1 21.5" {
			t.Errorf("got %s", got)
		}
		if got, want := telemetry(f.other), telemetry(anna); got != want || want == "" {
			t.Errorf("native import telemetry %q, want %q", got, want)
		}
	}
	cleared := f.upload(f.other, file, "a.zip", "geopulse", M{"clearDataBeforeImport": true, "dataTypes": []string{"favorites"}})
	f.completed(cleared)
	f.sameTimeline()
}

func TestTheTelemetryOfPointsIsKept(t *testing.T) {
	f := start(t)
	all := func(u *testkit.User) string {
		return testkit.Value[string](f.b, `SELECT coalesce(string_agg(concat_ws(' ', timestamp, telemetry), ',' ORDER BY timestamp), '') FROM gps_points WHERE user_id = $1`, u.ID)
	}
	f.b.Exec(`UPDATE gps_points SET telemetry = jsonb_build_object('n', id, 'text', 'a "b", c', 'more', jsonb_build_array(1, null)) WHERE user_id = $1 AND id % 3 = 0`, f.anna.ID)
	want := all(f.anna)
	if strings.Count(want, `"n"`) < 3 {
		t.Fatalf("not enough telemetry: %s", want)
	}
	for format, name := range map[string]string{"geopulse": "a.zip", "csv": "a.csv", "owntracks": "a.json"} {
		body := M{"format": format}
		if format == "geopulse" {
			body = M{"dataTypes": []string{"rawgps"}}
		}
		f.completed(f.upload(f.other, f.export("/exports", body), name, format, nil))
		if got := all(f.other); got != want {
			t.Errorf("%s: got  %s\nwant %s", format, got, want)
		}
		f.b.Exec(`DELETE FROM gps_points WHERE user_id = $1`, f.other.ID)
	}

	// Telemetry without its point, twice, broken or missing is no reason to lose the telemetry of the next points.
	at := func(minutes int) string { return begin.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339) }
	point := func(id, minutes int) string {
		return fmt.Sprintf(`{"id":%d,"timestamp":%q,"latitude":50,"longitude":30}`, id, at(minutes))
	}
	more := func(id, minutes int, value string) string {
		return fmt.Sprintf(`{"id":%d,"timestamp":%q,"telemetry":%s}`, id, at(minutes), value)
	}
	file := zipFiles(t, map[string]string{
		"metadata.json":     `{"version":"1.2"}`,
		"raw-gps-data.json": `{"points":[` + strings.Join([]string{point(1, 1), point(9, 2), point(3, 3), point(4, 4), point(5, 5), point(6, 6)}, ",") + `]}`,
		"raw-gps-telemetry.json": `{"other":{},"points":[` + strings.Join([]string{more(7, 0, `{"a":0}`), more(1, 1, `{"a":1}`), more(2, 2, `{"a":2}`), more(2, 2, `{"a":2}`), more(3, 3, `"text"`),
			more(4, 4, `{"a":"\u0000"}`), more(6, 6, `{"a":6}`)}, ",") + `]}`,
	})
	f.completed(f.upload(f.other, file, "a.zip", "geopulse", nil))
	if got := testkit.Value[string](f.b, `SELECT string_agg(coalesce(telemetry->>'a', '-'), ' ' ORDER BY timestamp) FROM gps_points WHERE user_id = $1`, f.other.ID); got != "1 - - - - 6" {
		t.Errorf("got %s", got)
	}
}

func TestADebugExportMakesTheSameTimeline(t *testing.T) {
	f := start(t)
	file := f.export("/exports/debug", M{"latitudeShift": 0, "longitudeShift": 40})
	body, contentType := form(t, file, "debug.zip", nil)
	answer := f.wait(f.other, "/debug-imports", testkit.JSON[M](f.other.PostBody("/debug-imports", contentType, body).Want(200)))
	report, ok := answer["report"].(M)
	if !ok {
		t.Fatalf("got %v", answer)
	}
	c := report["comparison"].(M)
	if c["available"] != true || c["matches"] != true || c["matching"].(float64) < 3 || len(report["warnings"].([]any)) != 0 || report["timelineConfigApplied"] != true {
		t.Errorf("got %v and %v", c, report["warnings"])
	}
}

func TestALargeFileComesInParts(t *testing.T) {
	f := start(t)
	f.b.Set("import.chunk-size-mb", "1")
	file := f.export("/exports", M{"format": "csv"})
	file = append(file, bytes.Repeat([]byte("\n"), 2<<20-len(file)+100)...)
	u := testkit.JSON[M](f.other.Post("/import-uploads", M{"fileName": "a.csv", "fileSize": len(file), "importFormat": "csv"}).Want(200))
	path := "/import-uploads/" + u["uploadId"].(string)
	if u["totalChunks"] != 3.0 {
		t.Fatalf("got %v", u)
	}
	f.other.Post("/import-uploads", M{"fileName": "b.csv", "fileSize": 5, "importFormat": "csv"}).WantProblem(409, "IMPORT_ACTIVE_UPLOAD_CONFLICT")
	f.anna.Get(path).WantProblem(404, "IMPORT_UPLOAD_NOT_FOUND")
	for _, part := range []int{2, 0, 0, 1} {
		var out bytes.Buffer
		w := multipart.NewWriter(&out)
		p, _ := w.CreateFormFile("chunk", "blob")
		_, _ = p.Write(file[part<<20 : min(len(file), (part+1)<<20)])
		w.Close()
		f.other.SendBody("PUT", fmt.Sprint(path, "/parts/", part), w.FormDataContentType(), out.Bytes()).Want(200)
		if part == 0 {
			f.other.Post(path+"/completion", nil).WantProblem(409, "IMPORT_UPLOAD_INCOMPLETE")
		}
	}
	if s := testkit.JSON[M](f.other.Get(path).Want(200)); s["complete"] != true || s["progress"] != 100.0 {
		t.Errorf("got %v", s)
	}
	f.completed(f.wait(f.other, "/imports", testkit.JSON[M](f.other.Post(path+"/completion", nil).Want(200))))
	f.sameTimeline()
	f.other.Get(path).WantProblem(404, "IMPORT_UPLOAD_NOT_FOUND")
}

func TestTheDropFolder(t *testing.T) {
	f := start(t)
	root := t.TempDir()
	f.b.Set("import.drop-folder.enabled", "true")
	f.b.Set("import.drop-folder.path", root)
	f.b.Set("import.drop-folder.poll-interval-seconds", "1")
	f.b.Set("import.drop-folder.stable-age-seconds", "1")
	folder := filepath.Join(root, f.other.Email)
	put := func(name string, content []byte) {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Minute)
		_ = os.Chtimes(path, old, old)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	put("points.json", f.export("/exports", M{"format": "owntracks"}))
	put("wrong.json", []byte(`{"a":1}`))
	f.b.Eventually("both files are gone", func() bool {
		if err := f.b.Imports.ScanDropFolder(t.Context()); err != nil {
			t.Fatal(err)
		}
		files, _ := os.ReadDir(folder)
		return len(files) == 1 && files[0].Name() == ".failed"
	})
	f.sameTimeline()
	reason, err := os.ReadFile(filepath.Join(folder, ".failed", "wrong.json.error.json"))
	if err != nil || !strings.Contains(string(reason), "Unsupported or invalid file format") {
		t.Errorf("got %s, %v", reason, err)
	}
}

func TestWhatIsRefused(t *testing.T) {
	f := start(t)
	send := func(name, format, options string, content []byte, status int, code string) {
		t.Helper()
		body, contentType := form(t, content, name, map[string]string{"format": format, "options": options})
		f.other.PostBody("/imports", contentType, body).WantProblem(status, code)
	}
	send("a.csv", "excel", "", []byte("x"), 400, "INVALID_IMPORT_FORMAT")
	send("a.txt", "csv", "", []byte("x"), 400, "INVALID_IMPORT_FILE_TYPE")
	send("a.csv", "csv", "", nil, 400, "INVALID_IMPORT_FILE")
	send("a.csv", "csv", `{"startTime":"2026-01-01T00:00:00Z"}`, []byte("x"), 400, "INVALID_DATE_RANGE")
	job := f.upload(f.other, []byte("a,b\n1,2\n"), "a.csv", "csv", nil)
	if job["status"] != "failed" || !strings.Contains(job["error"].(M)["fallback"].(string), "Invalid CSV header") {
		t.Errorf("got %v", job)
	}
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	w.Close()
	if job := f.upload(f.other, archive.Bytes(), "a.zip", "geopulse", nil); job["status"] != "failed" || !strings.Contains(job["error"].(M)["fallback"].(string), "metadata.json") {
		t.Errorf("got %v", job)
	}
	entries, err := os.ReadDir(f.b.ImportDirectory())
	if err != nil && !os.IsNotExist(err) || len(entries) > 0 {
		t.Errorf("files are left: %v, %v", entries, err)
	}
}
