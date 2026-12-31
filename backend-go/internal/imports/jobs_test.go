package imports_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

const aCollection = `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[30,50]},"properties":{"timestamp":"2026-01-10T10:00:00Z"}}]}`

func TestTheEndpointsOfImports(t *testing.T) {
	f := empty(t)
	stranger, anonymous := f.b.User("stranger"), f.b.Anonymous()
	post := func(u *testkit.User, path, name string, values map[string]string) *testkit.Response {
		body, contentType := form(t, []byte(aCollection), name, values)
		return u.PostBody(path, contentType, body)
	}
	geojson := map[string]string{"format": "geojson"}

	created := testkit.JSON[M](post(f.other, "/imports", "a.geojson", geojson).Want(200)) // no options
	path := "/imports/" + created["importJobId"].(string)
	if created["uploadedFileName"] != "a.geojson" || created["fileSizeBytes"] != float64(len(aCollection)) {
		t.Errorf("got %v", created)
	}
	f.completed(f.wait(f.other, "/imports", created))
	if list := testkit.JSON[M](f.other.Get("/imports").Want(200)); len(list["items"].([]any)) != 1 || list["items"].([]any)[0].(M)["importJobId"] != created["importJobId"] {
		t.Errorf("got %v", list)
	}
	stranger.Get(path).WantProblem(404, "IMPORT_JOB_NOT_FOUND")
	stranger.Delete(path).WantProblem(404, "IMPORT_JOB_NOT_FOUND")
	f.other.Delete(path).Want(204)
	f.other.Get(path).WantProblem(404, "IMPORT_JOB_NOT_FOUND")

	// The options may be a field or a file of the form with a type of its own.
	const options = `{"clearDataBeforeImport":true,"startTime":"2026-02-01T00:00:00Z","endTime":"2026-02-28T00:00:00Z"}`
	var text bytes.Buffer
	w := multipart.NewWriter(&text)
	file, _ := w.CreateFormFile("file", "a.geojson")
	_, _ = file.Write([]byte(aCollection))
	_ = w.WriteField("format", "geojson")
	part, _ := w.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="options"`}, "Content-Type": {"application/json"}})
	_, _ = part.Write([]byte(options))
	w.Close()
	f.forget()
	for name, response := range map[string]*testkit.Response{"field": post(f.other, "/imports", "a.geojson", map[string]string{"format": "geojson", "options": options})} {
		if job := f.wait(f.other, "/imports", testkit.JSON[M](response.Want(200))); job["status"] != "completed" || f.points(f.other) != 0 {
			t.Errorf("%s: got %v, %d points", name, job, f.points(f.other))
		}
	}
	if job := f.wait(f.other, "/imports", testkit.JSON[M](f.other.PostBody("/imports", w.FormDataContentType(), text.Bytes()).Want(200))); job["status"] != "completed" || f.points(f.other) != 0 {
		t.Errorf("got %v, %d points", job, f.points(f.other))
	}

	for _, wrong := range []string{`{not json`, `[]`} {
		post(f.other, "/imports", "a.geojson", map[string]string{"format": "geojson", "options": wrong}).WantProblem(400, "BAD_REQUEST")
	}
	for _, wrong := range []string{`{"startTime":"2026-01-01T00:00:00Z"}`, `{"endTime":"2026-01-01T00:00:00Z"}`, `{"startTime":"2026-01-02T00:00:00Z","endTime":"2026-01-01T00:00:00Z"}`} {
		post(f.other, "/imports", "a.geojson", map[string]string{"format": "geojson", "options": wrong}).WantProblem(400, "INVALID_DATE_RANGE")
	}
	for query, code := range map[string]string{"page=-1": "INVALID_PAGE", "size=0": "INVALID_LIMIT", "size=101": "INVALID_LIMIT"} {
		f.other.Get("/imports?"+query).WantProblem(400, code)
	}
	absent := uuid.New().String()
	f.other.Get("/imports/"+absent).WantProblem(404, "IMPORT_JOB_NOT_FOUND")
	f.other.Delete("/imports/"+absent).WantProblem(404, "IMPORT_JOB_NOT_FOUND")

	upload := func(more M) M {
		q := M{"fileName": "a.geojson", "fileSize": len(aCollection), "importFormat": "geojson"}
		for name, value := range more {
			q[name] = value
		}
		return q
	}
	for _, c := range []struct {
		more M
		code string
	}{
		{M{"importFormat": "not-a-format"}, "INVALID_IMPORT_FORMAT"}, {M{"fileSize": 0}, "INVALID_IMPORT_REQUEST"}, {M{"fileName": "payload.txt"}, "INVALID_IMPORT_FILE_TYPE"}, {M{"options": "{}"}, "BAD_REQUEST"},
		{M{"options": M{"startTime": "2026-01-02T00:00:00Z", "endTime": "2026-01-01T00:00:00Z"}}, "INVALID_DATE_RANGE"},
	} {
		f.other.Post("/import-uploads", upload(c.more)).WantProblem(400, c.code)
	}
	f.other.Get("/import-uploads/"+absent).WantProblem(404, "IMPORT_UPLOAD_NOT_FOUND")
	f.other.Post("/import-uploads/"+absent+"/completion", nil).WantProblem(404, "IMPORT_UPLOAD_NOT_FOUND")
	started := testkit.JSON[M](f.other.Post("/import-uploads", upload(nil)).Want(200))
	session := "/import-uploads/" + started["uploadId"].(string)
	if p := f.other.Post(session+"/completion", nil).WantProblem(409, "IMPORT_UPLOAD_INCOMPLETE")["parameters"].(M); p["receivedChunks"] != 0.0 || p["totalChunks"] != 1.0 {
		t.Errorf("got %v", p)
	}
	stranger.Delete(session).WantProblem(404, "IMPORT_UPLOAD_NOT_FOUND")
	f.other.Delete(session).Want(204)
	f.other.Get(session).WantProblem(404, "IMPORT_UPLOAD_NOT_FOUND")

	post(anonymous, "/imports", "a.geojson", geojson).WantProblem(401, "AUTHENTICATION_REQUIRED")
	anonymous.Get("/imports").WantProblem(401, "AUTHENTICATION_REQUIRED")
	anonymous.Post("/import-uploads", upload(nil)).WantProblem(401, "AUTHENTICATION_REQUIRED")
	post(anonymous, "/debug-imports", "a.zip", nil).WantProblem(401, "AUTHENTICATION_REQUIRED")
	post(f.other, "/debug-imports", "notes.txt", nil).WantProblem(400, "INVALID_DEBUG_IMPORT")
	body, contentType := form(t, zipFiles(t, map[string]string{"metadata.json": `{}`}), "dump.zip", nil)
	f.other.PostBody("/debug-imports", contentType, body).WantProblem(400, "INVALID_DEBUG_IMPORT")
}

// covered are all cells of a user, once their calculation has ended.
func (f fixture) covered(u *testkit.User) string {
	f.t.Helper()
	f.b.Eventually("the coverage is there", func() bool {
		return testkit.JSON[M](u.Get("/coverage/status").Want(200))["processing"] == false &&
			testkit.Value[int](f.b, `SELECT count(*) FROM coverage_dirty_months WHERE user_id = $1`, u.ID) == 0
	})
	return testkit.Value[string](f.b, `SELECT coalesce(string_agg(concat_ws('/', grid_m, tile_x, tile_y, cell_idx, cell_count), ' ' ORDER BY grid_m, tile_x, tile_y, cell_idx), '') FROM coverage_tiles WHERE user_id = $1`, u.ID)
}

func TestTheCoverageFollowsImports(t *testing.T) {
	f := start(t)
	enable := func(u *testkit.User) { u.Put("/coverage/settings", M{"enabled": true}).Want(200) }
	enable(f.anna)
	want := f.covered(f.anna)
	if want == "" {
		t.Fatal("anna has no coverage")
	}
	same := func(what string) {
		t.Helper()
		if got := f.covered(f.other); got != want {
			t.Errorf("%s:\ngot  %.300s\nwant %.300s", what, got, want)
		}
	}
	send := func(options M) M {
		return f.upload(f.other, f.export("/exports", M{"format": "csv"}), "a.csv", "csv", options)
	}

	job := send(nil)
	if f.completed(job); job["coverageUpdate"] != "off" {
		t.Errorf("got %v", job)
	}
	enable(f.other)
	same("switched on after the import")

	f.b.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 1, 1) WHERE user_id = $1`, f.other.ID)
	job = send(M{"clearDataBeforeImport": true})
	if f.completed(job); job["coverageUpdate"] != "updating" {
		t.Errorf("got %v", job)
	}
	same("points were replaced")
	if job = send(nil); job["status"] != "completed" || job["coverageUpdate"] != nil {
		t.Errorf("nothing new, got %v", job)
	}

	// While the coverage is at work, an import does not wait for it, and the run takes the new points too.
	f.forget()
	if err := f.b.App.Coverage.UpdateAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	tx, err := f.b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `LOCK TABLE coverage_tile_months`); err != nil {
		t.Fatal(err)
	}
	f.completed(f.upload(f.other, []byte(csvFile("2026-01-10T10:00:00Z,10,20,,,,,,", "2026-01-10T10:01:00Z,10.001,20,,,,,,")), "a.csv", "csv", nil))
	f.b.WaitUntilBlocked(tx)
	job = send(nil)
	if f.completed(job); job["coverageUpdate"] != "updating" || testkit.JSON[M](f.other.Get("/coverage/status").Want(200))["processing"] != true {
		t.Errorf("got %v", job)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	all := " " + f.covered(f.other) + " "
	for _, cell := range strings.Fields(want) {
		if !strings.Contains(all, " "+cell+" ") {
			t.Fatalf("the cell %s of the second import is missing", cell)
		}
	}
}

// refuse makes every new row of a table fail.
func (f fixture) refuse(table string) (again func()) {
	f.b.Exec(`CREATE OR REPLACE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'the disk is full'; END $$`)
	f.b.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION refuse()`)
	return func() { f.b.Exec(`DROP TRIGGER refuse ON ` + table) }
}

func TestAnImportWithoutATimeline(t *testing.T) {
	f := start(t)
	file := f.export("/exports", M{"format": "csv"})
	f.other.Put("/coverage/settings", M{"enabled": true}).Want(200)

	// When nobody can be told that the timeline changes, the points are not saved.
	again := f.refuse("timeline_rebuild_requests")
	if reason := f.reason(f.upload(f.other, file, "a.csv", "csv", nil)); !strings.Contains(reason, "the disk is full") || f.points(f.other) != 0 {
		t.Errorf("got %s and %d points", reason, f.points(f.other))
	}
	again()

	// When the timeline fails afterwards, they are: the regular job tries it again.
	again = f.refuse("timeline_stays")
	job := f.upload(f.other, file, "a.csv", "csv", nil)
	if job["status"] != "failed" || job["coverageUpdate"] != "updating" || f.points(f.other) != f.points(f.anna) || f.other.PendingRebuild() == nil {
		t.Errorf("got %v and %d points", job, f.points(f.other))
	}
	if !strings.Contains(job["error"].(M)["fallback"].(string), "the data is imported") {
		t.Errorf("got %v", job["error"])
	}
	if f.covered(f.other) == "" {
		t.Error("there is no coverage")
	}
	again()
	f.other.Rebuild()
	f.sameTimeline()
}

// home and work are looked up once each, however often they are visited, and a later rebuild asks nobody.
func TestVisitsOfOnePlaceShareItsAddress(t *testing.T) {
	f := empty(t)
	f.b.Geocoder.Streets()
	release := f.b.Geocoder.Hold()
	defer release()
	place := testkit.Place{Lat: 12.91, Lon: 77.45}
	var points []string
	at := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	for _, p := range []testkit.Place{place, {Lat: 12.91, Lon: 77.47}, {Lat: 12.91, Lon: 77.45004}, {Lat: 12.91, Lon: 77.47}, {Lat: 12.91, Lon: 77.44996}, {Lat: 12.91, Lon: 77.47}} {
		for range 13 {
			points = append(points, fmt.Sprintf(`{"_type":"location","lat":%f,"lon":%f,"tst":%d,"acc":5}`, p.Lat, p.Lon, at.Unix()))
			at = at.Add(5 * time.Minute)
		}
	}
	body, contentType := form(t, []byte("["+strings.Join(points, ",")+"]"), "visits.json", map[string]string{"format": "owntracks"})
	job := testkit.JSON[M](f.other.PostBody("/imports", contentType, body).Want(200))
	path := "/imports/" + job["importJobId"].(string)
	f.b.Eventually("the timeline is being made", func() bool {
		job = testkit.JSON[M](f.other.Get(path).Want(200))
		return job["timelineJobId"] != nil
	})
	if job["status"] != "processing" || job["phase"] != "timeline_generation" || job["progress"].(float64) < 75 {
		t.Errorf("got %v", job)
	}
	f.other.Post("/import-uploads", M{"fileName": "b.csv", "fileSize": 5, "importFormat": "csv"}).WantProblem(409, "IMPORT_ACTIVE_JOB_CONFLICT")
	release()
	job = f.wait(f.other, "/imports", job)
	f.completed(job)
	timeline := testkit.JSON[M](f.other.Get("/timeline/jobs/" + job["timelineJobId"].(string)).Want(200))
	if timeline["status"] != "COMPLETED" || timeline["progressPercentage"] != 100.0 {
		t.Errorf("got %v", timeline)
	}
	visits := func() string {
		return testkit.Value[string](f.b, `SELECT string_agg(coalesce(geocoding_id::text, 'none'), ' ' ORDER BY timestamp) FROM timeline_stays WHERE user_id = $1`, f.other.ID)
	}
	first, calls := visits(), f.b.Geocoder.Calls()
	ids := strings.Fields(first)
	if len(ids) != 6 || ids[0] == ids[1] || ids[0] == "none" || ids[2] != ids[0] || ids[4] != ids[0] || ids[3] != ids[1] || ids[5] != ids[1] || calls != 2 {
		t.Errorf("got %s after %d lookups", first, calls)
	}
	f.other.Rebuild()
	if visits() != first || f.b.Geocoder.Calls() != calls || testkit.Value[int](f.b, `SELECT count(*) FROM reverse_geocoding_location`) != 2 {
		t.Errorf("after a rebuild: %s, %d lookups", visits(), f.b.Geocoder.Calls())
	}
}

func TestWhatUsersAreToldAboutImports(t *testing.T) {
	f := empty(t)
	told := func(job M, kind string) M {
		t.Helper()
		id := job["importJobId"].(string)
		var text string
		f.b.Eventually("the user is told", func() bool {
			text = testkit.Value[string](f.b, `SELECT coalesce((SELECT jsonb_build_object('source', source, 'text', message, 'more', metadata)::text FROM user_notifications WHERE dedupe_key = $1), '')`, "import:"+id+":"+kind)
			return text != ""
		})
		return parsedJSON[M](t, text)
	}
	got := told(f.upload(f.other, []byte(aCollection), "trip.geojson", "geojson", nil), "IMPORT_COMPLETED")
	if got["source"] != "IMPORT" || !strings.Contains(got["text"].(string), "trip.geojson") || got["more"].(M)["targetRoute"] != "/app/data-export-import?tab=import" {
		t.Errorf("got %v", got)
	}
	f.b.Exec(`CREATE FUNCTION talk() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION '%', repeat('x', 500); END $$`)
	f.b.Exec(`CREATE TRIGGER talk BEFORE INSERT ON gps_points FOR EACH ROW EXECUTE FUNCTION talk()`)
	got = told(f.upload(f.other, []byte(gpxFile(`<trkpt lat="1" lon="1"><time>2026-01-01T00:00:00Z</time></trkpt>`)), "trip.gpx", "gpx", nil), "IMPORT_FAILED")
	if text := got["text"].(string); len(text) > 400 || !strings.HasSuffix(text, "…") {
		t.Errorf("got %s", text)
	}
}

// Everybody has their own copy of the same file, and clearing deletes nothing of others.
func TestSeveralUsersImportOneFile(t *testing.T) {
	f := start(t)
	third := f.b.User("third")
	mine := func(u *testkit.User) string {
		return testkit.Value[string](f.b, `SELECT coalesce(string_agg(id::text, ' ' ORDER BY id), '') FROM gps_points WHERE user_id = $1`, u.ID)
	}
	f.b.Exec(`UPDATE gps_points SET coordinates = st_snaptogrid(coordinates, 0.00001)`) // rounded, as all points that arrive
	file := f.export("/exports", M{"dataTypes": []string{"rawgps"}})
	before := mine(f.anna)
	f.completed(f.upload(f.other, file, "a.zip", "geopulse", nil))
	theirs := mine(f.other)
	f.completed(f.upload(third, file, "a.zip", "geopulse", M{"clearDataBeforeImport": true}))
	f.completed(f.upload(third, file, "a.zip", "geopulse", M{"clearDataBeforeImport": true}))
	if job := f.upload(f.anna, file, "a.zip", "geopulse", nil); job["status"] != "completed" {
		t.Errorf("got %v", job)
	}
	if mine(f.anna) != before || mine(f.other) != theirs || f.points(third) != f.points(f.anna) {
		t.Error("the points of the others have changed")
	}
}
