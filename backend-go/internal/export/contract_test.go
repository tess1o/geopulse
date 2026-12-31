package export_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestTheLifeOfAnExport(t *testing.T) {
	b, u := day(t)
	other := b.User("other")
	template := u.Get("/exports/csv-template").Want(200)
	if !strings.HasPrefix(template.Header.Get("Content-Type"), "text/csv") || !strings.HasPrefix(string(template.Body), "timestamp,latitude,longitude") {
		t.Errorf("got the template %s %s", template.Header.Get("Content-Type"), template.Body)
	}

	tx, err := b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `LOCK TABLE gps_points`); err != nil { // so that the export cannot end
		t.Fatal(err)
	}
	from, to := begin.Format(time.RFC3339), begin.Add(time.Hour).Format(time.RFC3339)
	created := testkit.JSON[M](u.Post("/exports", M{"startTime": from, "endTime": to}).Want(200))
	if got := fmt.Sprint(created["status"], created["format"], created["dataTypes"], created["startTime"], created["endTime"]); got != fmt.Sprint("processing", "geopulse", []any{"rawgps"}, from, to) {
		t.Errorf("got %s", got)
	}
	b.WaitUntilBlocked(tx)
	path := "/exports/" + created["exportJobId"].(string)
	if job := testkit.JSON[M](u.Get(path).Want(200)); job["status"] != "processing" || job["progressMessage"].(M)["fallback"] == "" {
		t.Errorf("got %v", job)
	}
	if jobs := testkit.JSON[M](u.Get("/exports?page=0&size=10").Want(200))["items"].([]any); len(jobs) != 1 {
		t.Errorf("got %v", jobs)
	}
	u.Get(path+"/content").WantProblem(409, "EXPORT_NOT_READY")
	for _, method := range []string{"GET", "DELETE"} {
		other.Send(method, path, nil).WantProblem(404, "EXPORT_NOT_FOUND")
	}
	other.Get(path+"/content").WantProblem(404, "EXPORT_NOT_FOUND")
	u.Delete(path).Want(204)
	u.Get(path).WantProblem(404, "EXPORT_NOT_FOUND")

	gpx := testkit.JSON[M](u.Post("/exports", request(M{"format": "gpx", "gpxLayout": "zip-per-day", "dataTypes": []string{"timeline", "favorites"}})).Want(200))
	if fmt.Sprint(gpx["format"], gpx["dataTypes"]) != "gpx[rawgps]" {
		t.Errorf("got %v", gpx)
	}
	u.Delete("/exports/" + gpx["exportJobId"].(string)).Want(204)
}

func TestExportsThatAreRefused(t *testing.T) {
	b, u := day(t)
	debug := func(more M) M {
		q := request(M{"latitudeShift": 0, "longitudeShift": 0})
		for name, value := range more {
			q[name] = value
		}
		return q
	}
	for _, c := range []struct {
		path string
		body M
		code string
	}{
		{"", request(M{"dataTypes": []string{"rawgps", "gps"}}), "INVALID_EXPORT_REQUEST"},
		{"", request(M{"dataTypes": []string{"rawgps", "friends", "friendpermissions"}}), "INVALID_EXPORT_REQUEST"},
		{"", request(M{"format": "debug"}), "INVALID_EXPORT_REQUEST"},
		{"", M{"format": "gpx"}, "INVALID_DATE_RANGE"},
		{"", request(M{"startTime": time.Now().Add(24 * time.Hour)}), "INVALID_DATE_RANGE"},
		{"", request(M{"startTime": begin, "endTime": begin.Add(-time.Hour)}), "INVALID_DATE_RANGE"},
		{"", request(M{"format": "json"}), "BAD_REQUEST"},
		{"", request(M{"format": "gpx", "gpxLayout": "zip"}), "BAD_REQUEST"},
		{"/debug", M{"latitudeShift": 0, "longitudeShift": 0}, "INVALID_DEBUG_EXPORT_REQUEST"},
		{"/debug", request(nil), "INVALID_DEBUG_EXPORT_REQUEST"},
		{"/debug", debug(M{"startTime": begin, "endTime": begin.Add(-time.Hour)}), "INVALID_DEBUG_EXPORT_REQUEST"},
		{"/debug", debug(M{"latitudeShift": 5}), "INVALID_DEBUG_EXPORT_REQUEST"},
		{"/debug", debug(M{"issueDescription": strings.Repeat("x", 4001)}), "INVALID_DEBUG_EXPORT_REQUEST"},
	} {
		u.Post("/exports"+c.path, c.body).WantProblem(400, c.code)
	}
	absent := "/exports/" + uuid.New().String()
	u.Get(absent).WantProblem(404, "EXPORT_NOT_FOUND")
	u.Get(absent+"/content").WantProblem(404, "EXPORT_NOT_FOUND")
	u.Delete(absent).WantProblem(404, "EXPORT_NOT_FOUND")
	b.Anonymous().Get("/exports").WantProblem(401, "AUTHENTICATION_REQUIRED")
	b.Anonymous().Post("/exports", request(nil)).WantProblem(401, "AUTHENTICATION_REQUIRED")
	if _, job := export(b, u, "/exports/debug", debug(M{"issueDescription": strings.Repeat("x", 4000)})); job["format"] != "debug" {
		t.Errorf("got %v", job)
	}
}

func TestWhatThePointsLookLike(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	formats := []string{"geojson", "owntracks", "csv", "gpx"}
	for _, format := range formats { // nothing in the period
		file, _ := export(b, u, "/exports", request(M{"format": format}))
		switch text := string(file); format {
		case "geojson":
			if text != `{"type":"FeatureCollection","features":[]}` {
				t.Errorf("got %s", text)
			}
		case "owntracks":
			if text != `{"count":0,"locations":[]}` {
				t.Errorf("got %s", text)
			}
		case "csv":
			if strings.Count(text, "\n") != 1 {
				t.Errorf("got %s", text)
			}
		}
	}
	for _, j := range testkit.JSON[M](u.Get("/exports").Want(200))["items"].([]any) {
		u.Delete("/exports/" + j.(M)["exportJobId"].(string)).Want(204)
	}

	const count = 2500 // more than a batch of the settings
	b.Set("export.batch-size", "1000")
	b.Exec(`INSERT INTO gps_points (user_id, timestamp, coordinates, altitude, velocity, accuracy, battery, device_id, source_type, telemetry)
		SELECT $1, $2::timestamptz + make_interval(secs => n / 3), st_setsrid(st_makepoint(-122.4194 + n * 0.0001, 37.7749 + n * 0.0001), 4326), 100, 15, 5, 95, 'phone', 'OWNTRACKS',
			CASE WHEN n = 0 THEN '{"ignition": 1, "batt_v": 12.6}'::jsonb END FROM generate_series(0, $3::int - 1) n`, u.ID, begin, count)
	for _, format := range formats {
		file, job := export(b, u, "/exports", request(M{"format": format}))
		if job["progress"] != 100.0 || job["fileSizeBytes"] != float64(len(file)) {
			t.Errorf("got %v", job)
		}
		text := string(file)
		switch format {
		case "geojson":
			features := parse(t, text)["features"].([]any)
			if got := fmt.Sprint(len(features), features[0].(M)["geometry"], features[0].(M)["properties"]); got != fmt.Sprintf(
				"%d map[coordinates:[-122.4194 37.7749 100] type:Point] map[accuracy:5 altitude:100 battery:95 deviceId:phone sourceType:OWNTRACKS timestamp:%s velocity:15]", count, begin.Format(time.RFC3339)) {
				t.Errorf("got %s", got)
			}
		case "owntracks":
			v := parse(t, text)
			locations, before := v["locations"].([]any), 0.0
			for _, l := range locations {
				if at := l.(M)["tst"].(float64); at < before {
					t.Fatalf("%v comes after %v", at, before)
				} else {
					before = at
				}
			}
			first := locations[0].(M)
			if got := fmt.Sprint(v["count"], len(locations), first["_type"], first["lat"], first["lon"], first["alt"], first["vel"], first["batt"], first["tid"], first["ext"]); got !=
				"2500 2500location37.7749 -122.4194 100 15 95phonemap[batt_v:12.6 ignition:1]" {
				t.Errorf("got %s", got)
			}
		case "csv":
			lines := strings.Split(text, "\n")
			if want := begin.Format(time.RFC3339) + `,37.7749,-122.4194,5.0,15.0,100.0,95.0,phone,OWNTRACKS,"{""batt_v"": 12.6, ""ignition"": 1}"`; len(lines) != count+2 || lines[1] != want {
				t.Errorf("got %d lines, %s\nwant %s", len(lines), lines[1], want)
			}
		case "gpx":
			if strings.Count(text, "<trkpt ") != count || !strings.Contains(text, "<name>GeoPulse Export</name>") || !strings.Contains(text, `lat="37.7749" lon="-122.4194"`) {
				t.Errorf("got %.600s", text)
			}
		}
	}
	u.Delete("/exports/" + testkit.JSON[M](u.Get("/exports").Want(200))["items"].([]any)[0].(M)["exportJobId"].(string)).Want(204)
	file, _ := export(b, u, "/exports", request(M{"format": "owntracks", "owntracksLayout": "array"}))
	if text := string(file); !strings.HasPrefix(text, `[{"_type":"location"`) || !strings.HasSuffix(text, "}]") || strings.Count(text, `"tst"`) != count {
		t.Errorf("got %.200s", text)
	}
}

func TestWhatUsersAreToldAboutExports(t *testing.T) {
	b, u := day(t)
	told := func(kind string) M {
		t.Helper()
		var text string
		b.Eventually("the user is told", func() bool {
			text = testkit.Value[string](b, `SELECT coalesce((SELECT jsonb_build_object('source', source, 'key', dedupe_key, 'text', message, 'more', metadata)::text FROM user_notifications WHERE owner_user_id = $1 AND type = $2), '')`, u.ID, kind)
			return text != ""
		})
		return parse(t, text)
	}
	file, job := export(b, u, "/exports", request(M{"format": "gpx"}))
	id := job["exportJobId"].(string)
	got := told("EXPORT_COMPLETED")
	more := got["more"].(M)
	if text := got["text"].(string); got["source"] != "EXPORT" || got["key"] != "export:"+id+":EXPORT_COMPLETED" || !strings.Contains(text, "GPX") || !strings.Contains(text, " KB") || !strings.Contains(text, "24 hours") ||
		more["targetRoute"] != "/app/data-export-import?tab=export&exportJobId="+id || more["format"] != "gpx" || more["fileSizeBytes"] != float64(len(file)) {
		t.Errorf("got %v", got)
	}

	b.Exec(`ALTER TABLE gps_points RENAME TO gone`) // so that an export fails
	job = testkit.JSON[M](u.Post("/exports", request(nil)).Want(200))
	id = job["exportJobId"].(string)
	got = told("EXPORT_FAILED")
	if text := got["text"].(string); got["key"] != "export:"+id+":EXPORT_FAILED" || !strings.Contains(text, "GeoPulse") || !strings.Contains(text, "gps_points") || got["more"].(M)["fileSizeBytes"] != nil {
		t.Errorf("got %v", got)
	}
	if job = testkit.JSON[M](u.Get("/exports/" + id).Want(200)); job["status"] != "failed" || job["error"].(M)["fallback"] == "" || job["downloadUrl"] != nil {
		t.Errorf("got %v", job)
	}
	u.Get("/exports/" + id + "/content").Want(409)
}
