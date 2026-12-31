package export_test

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"io"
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

// day is a user with two stays and a trip between them.
func day(t *testing.T) (*testkit.Backend, *testkit.User) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	u.Record(new(testkit.Track).Stay(home, begin, begin.Add(time.Hour)).Drive(home, work, begin.Add(61*time.Minute), begin.Add(85*time.Minute)).
		Stay(work, begin.Add(86*time.Minute), begin.Add(3*time.Hour)))
	u.Rebuild()
	return b, u
}

func request(more M) M {
	q := M{"startTime": begin.Add(-time.Hour), "endTime": begin.Add(5 * time.Hour)}
	for name, value := range more {
		q[name] = value
	}
	return q
}

// export makes a file and downloads it.
func export(b *testkit.Backend, u *testkit.User, path string, q M) (file []byte, job M) {
	b.T().Helper()
	job = testkit.JSON[M](u.Post(path, q).Want(200))
	address := "/exports/" + job["exportJobId"].(string)
	b.Eventually("the export has ended", func() bool {
		job = testkit.JSON[M](u.Get(address).Want(200))
		return job["status"] != "processing"
	})
	if job["status"] != "completed" {
		b.T().Fatalf("got %v", job)
	}
	return u.Get(address + "/content").Want(200).Body, job
}

func unzip(t *testing.T, file []byte) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range archive.File {
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(in)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(text)
	}
	return files
}

func parse(t *testing.T, text string) (v M) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v: %.300s", err, text)
	}
	return v
}

func TestTheArchiveHasEverything(t *testing.T) {
	b, u := day(t)
	types := []string{"rawgps", "timeline", "datagaps", "favorites", "userinfo", "locationsources", "reversegeocodinglocation", "timelinelabels", "timelineedits", "tripworkspace",
		"notificationtemplates", "geofencing", "notes", "weathersamples", "mapmatching"}
	file, _ := export(b, u, "/exports", request(M{"dataTypes": types}))
	files := unzip(t, file)
	if len(files) != len(types)+2 { // with the metadata, and the telemetry of the points
		t.Errorf("got %d files", len(files))
	}
	for _, text := range files {
		parse(t, text)
	}
	timeline := parse(t, files["timeline-data.json"])
	if len(timeline["stays"].([]any)) != 2 || len(timeline["trips"].([]any)) != 1 || len(parse(t, files["raw-gps-data.json"])["points"].([]any)) == 0 || parse(t, files["metadata.json"])["version"] != "1.2" {
		t.Errorf("got %.500s", files["timeline-data.json"])
	}
	b.Eventually("the user is told", func() bool { return testkit.Value[int](b, `SELECT count(*) FROM user_notifications`) > 0 })
	if text := testkit.Value[string](b, `SELECT string_agg(type || ' ' || title, ', ') FROM user_notifications`); text != "EXPORT_COMPLETED Your export is ready" {
		t.Errorf("told %s", text)
	}
}

func TestOtherFormats(t *testing.T) {
	b, u := day(t)
	points := testkit.Value[int](b, `SELECT count(*) FROM gps_points`)
	count := func(text, part string) int { return strings.Count(text, part) }
	file, _ := export(b, u, "/exports", request(M{"format": "csv"}))
	if n := count(string(file), "\n"); n != points+1 {
		t.Errorf("%d lines for %d points", n, points)
	}
	file, _ = export(b, u, "/exports", request(M{"format": "geojson"}))
	if n := len(parse(t, string(file))["features"].([]any)); n != points {
		t.Errorf("%d features", n)
	}
	file, _ = export(b, u, "/exports", request(M{"format": "owntracks"}))
	if v := parse(t, string(file)); v["count"] != float64(points) || len(v["locations"].([]any)) != points {
		t.Errorf("got %.300s", file)
	}
	file, _ = export(b, u, "/exports", request(M{"format": "gpx"}))
	if text := string(file); count(text, "<wpt ") != 2 || count(text, "<trk>") != 2 || count(text, "<trkpt ") <= points {
		t.Errorf("got %.900s", text)
	}
	for layout, want := range map[string]int{"zip-per-trip": 3, "zip-per-day": 1} {
		file, _ = export(b, u, "/exports", request(M{"format": "gpx", "gpxLayout": layout}))
		if files := unzip(t, file); len(files) != want {
			t.Errorf("%s has %d files", layout, len(files))
		}
		jobs := testkit.JSON[M](u.Get("/exports").Want(200))["items"].([]any)
		u.Delete("/exports/" + jobs[0].(M)["exportJobId"].(string)).Want(204)
	}
	u.Post("/exports", request(M{"format": "csv"})).Want(200)
	u.Post("/exports", request(M{"format": "csv"})).WantProblem(429, "RATE_LIMIT_EXCEEDED")
}

func TestTheDebugExportTellsNoPlaces(t *testing.T) {
	b, u := day(t)
	b.Exec(`UPDATE timeline_stays SET location_name = 'Secret Street', visit_name = 'Secret Visit'`)
	// What a correction has changed, and what was there before it.
	b.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, before_values, status, created_at, updated_at)
		SELECT user_id, gen_random_uuid(), 900, 'SET_VISIT_NAME', timestamp, timestamp + interval '10 minutes', timestamp, timestamp + interval '10 minutes', '{"visitName": "Secret Meeting"}',
			'{"visitName": "Secret Flat", "locationName": "Secret Street", "latitude": 50.45, "longitude": 30.52, "startLongitude": 30.53, "endLongitude": 30.54}', 'ACTIVE', now(), now()
		FROM timeline_stays WHERE user_id = $1 ORDER BY timestamp LIMIT 1`, u.ID)
	file, _ := export(b, u, "/exports/debug", request(M{"latitudeShift": 0, "longitudeShift": 200}))
	files := unzip(t, file)
	for name, text := range files {
		if strings.Contains(text, "Secret") || strings.Contains(text, "30.5") {
			t.Errorf("%s tells it: %.300s", name, text)
		}
	}
	if edits := files["timeline_edits.json"]; !strings.Contains(edits, "beforeValues") || strings.Count(edits, "-129.4") < 3 {
		t.Errorf("old values are missing or not moved: %.600s", edits)
	}
	if len(files) != 8 || !strings.Contains(files["gps_data.json"], `"lon":-129.4`) {
		t.Errorf("got %d files, %.300s", len(files), files["gps_data.json"])
	}
}
