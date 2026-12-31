package imports_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// empty has only a user without anything.
func empty(t *testing.T) fixture {
	t.Parallel()
	b := testkit.Start(t)
	return fixture{t, b, nil, b.User("other")}
}

// saved are the points of the user in one line each.
func (f fixture) saved() string {
	return testkit.Value[string](f.b, `SELECT coalesce(string_agg(concat_ws(' ', to_char(timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS'), st_y(coordinates) || ',' || st_x(coordinates),
		coalesce(velocity::text, '-'), coalesce(accuracy::text, '-'), coalesce(altitude::text, '-'), coalesce(battery::text, '-'), device_id, source_type), E'\n' ORDER BY timestamp, st_x(coordinates)), '')
		FROM gps_points WHERE user_id = $1`, f.other.ID)
}

func (f fixture) want(what, points string) {
	f.t.Helper()
	if got := f.saved(); got != points {
		f.t.Errorf("%s:\ngot\n%s\nwant\n%s", what, got, points)
	}
}

func (f fixture) forget() { f.b.Exec(`DELETE FROM gps_points WHERE user_id = $1`, f.other.ID) }

func (f fixture) fails(file, name, format, reason string) {
	f.t.Helper()
	before := f.saved()
	job := f.upload(f.other, []byte(file), name, format, nil)
	if job["status"] != "failed" || job["timelineJobId"] != nil || !strings.Contains(job["error"].(M)["fallback"].(string), reason) {
		f.t.Errorf("%s %.80s: got %v", format, file, job)
	}
	f.want("after a file that was refused", before)
}

func gpxFile(points ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><gpx version="1.1" creator="GeoPulseTest"><trk><name>A</name><trkseg>` + strings.Join(points, "") + `</trkseg></trk></gpx>`
}

func TestWhatPointsBecomeOfEachFormat(t *testing.T) {
	f := empty(t)
	const track = `<trkpt lat="51.5073" lon="-0.1235"><ele>300</ele><time>2025-08-04T12:00:00.123Z</time><speed>5</speed></trkpt><trkpt lat="51.5073" lon="-0.1235"><time>2025-08-04T12:00:00.456Z</time></trkpt>`
	const wanted = "2025-08-04T12:00:00.123 51.5073,-0.1235 18 - 300 - gpx-import GPX\n2025-08-04T12:00:00.456 51.5073,-0.1235 - - - - gpx-import GPX"
	for _, c := range []struct{ format, name, text, want string }{
		{"gpx", "a.gpx", gpxFile(track), wanted},
		{"gpx", "a.gpx", `<gpx version="1.1" creator="x"><wpt lat="51.5" lon="-0.5"><ele>300</ele><time>2025-08-04T12:00:00Z</time></wpt><wpt lat="51.6" lon="-0.6"><time>2025-08-04T12:30:00Z</time></wpt>
			<wpt lat="51.7" lon="-0.7"><ele>310</ele><name>No time</name></wpt></gpx>`,
			"2025-08-04T12:00:00.000 51.5,-0.5 0 - 300 - gpx-waypoint-import GPX\n2025-08-04T12:30:00.000 51.6,-0.6 0 - - - gpx-waypoint-import GPX"},
		{"google-timeline", "a.json", `[{"startTime":"2025-08-04T12:00:00Z","endTime":"2025-08-04T12:30:00Z","activity":{"start":"geo:51.507223,-0.123966","end":"geo:51.507197,-0.123981","distanceMeters":"4340.7",
			"topCandidate":{"type":"in passenger vehicle"}}},{"startTime":"2025-08-04T13:00:00Z","endTime":"2025-08-04T13:06:00Z","visit":{"topCandidate":{"placeLocation":"geo:51.5,-0.1"}}}]`,
			"2025-08-04T12:00:00.000 51.507223,-0.123966 8.6814 - - - google-timeline-import GOOGLE_TIMELINE\n2025-08-04T12:30:00.000 51.507197,-0.123981 8.6814 - - - google-timeline-import GOOGLE_TIMELINE\n" +
				"2025-08-04T13:00:00.000 51.5,-0.1 0 - - - google-timeline-import GOOGLE_TIMELINE\n2025-08-04T13:05:00.000 51.5,-0.1 0 - - - google-timeline-import GOOGLE_TIMELINE\n" +
				"2025-08-04T13:06:00.000 51.5,-0.1 0 - - - google-timeline-import GOOGLE_TIMELINE"},
		{"google-timeline", "a.json", `{"semanticSegments":[],"rawSignals":[{"position":{"LatLng":"50.06°, 14.35°","accuracyMeters":13,"altitudeMeters":90.5,"source":"WIFI","timestamp":"2025-08-04T12:44:37.000+01:00","speedMetersPerSecond":0.5}},
			{"wifiScan":{}}]}`, "2025-08-04T11:44:37.000 50.06,14.35 1.8 13 90.5 - google-timeline-import GOOGLE_TIMELINE"},
		{"google-timeline", "a.json", `{"locations":[{"latitudeE7":324564025,"longitudeE7":350534863,"accuracy":78,"altitude":140,"source":"WIFI","timestamp":"2025-08-04T00:00:12.137Z"}]}`,
			"2025-08-04T00:00:12.137 32.4564025,35.0534863 - 78 140 - google-timeline-import GOOGLE_TIMELINE"},
		{"owntracks", "a.json", `{"count":2,"locations":[{"_type":"location","lat":37.7749,"lon":-122.4194,"tst":1767225600,"acc":5.0,"batt":85,"vel":12,"alt":110,"tid":"ab"},{"_type":"location","lat":37.7849,"lon":-122.4094,"tst":1767225660}]}`,
			"2026-01-01T00:00:00.000 37.7749,-122.4194 12 5 110 85 ab OWNTRACKS\n2026-01-01T00:01:00.000 37.7849,-122.4094 - - - - owntracks-import OWNTRACKS"},
		{"geojson", "a.geojson", `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"MultiPoint","coordinates":[[13.781120419502258,46.48409390449524],[13.79,46.49]]},"properties":{"accuracy":[48,62.5],"altitude":[763,null],
			"speed":[0,null],"battery":[50,49],"time":["2026-07-05T11:30:31.000Z","2026-07-05T11:36:07.000Z"]}},{"type":"Feature","geometry":{"type":"Point","coordinates":[1,2,3]},"properties":{"timestamp":"2026-07-05T12:00:00Z","velocity":5,"deviceId":"x"}}]}`,
			"2026-07-05T11:30:31.000 46.4840939,13.78112042 0 48 763 50 geojson-import GEOJSON\n2026-07-05T11:36:07.000 46.49,13.79 - 62.5 - 49 geojson-import GEOJSON\n2026-07-05T12:00:00.000 2,1 5 - 3 - x GEOJSON"},
	} {
		f.completed(f.upload(f.other, []byte(c.text), c.name, c.format, nil))
		f.want(c.format, c.want)
		if n := testkit.Value[int](f.b, `SELECT count(*) FROM gps_points WHERE user_id = $1 AND (st_y(coordinates) <> round(st_y(coordinates)::numeric, 8) OR st_x(coordinates) <> round(st_x(coordinates)::numeric, 8))`, f.other.ID); n > 0 {
			t.Errorf("%s: %d points are not rounded", c.format, n)
		}
		f.forget()
	}

	// Several files in one, with others and a broken one.
	file := zipFiles(t, map[string]string{"a.gpx": gpxFile(track), "folder/b.GPX": gpxFile(strings.ReplaceAll(track, "2025-08-04", "2025-08-05")), "readme.txt": "text", "data.json": `{"key": "value"}`, "broken.gpx": "<invalid xml"})
	f.completed(f.upload(f.other, file, "a.zip", "gpx-zip", nil))
	f.want("files in an archive", wanted+"\n"+strings.ReplaceAll(wanted, "2025-08-04", "2025-08-05"))
	f.forget()

	f.fails("<invalid xml", "a.gpx", "gpx", "")
	f.fails(`<gpx version="1.1" creator="Test"></gpx>`, "a.gpx", "gpx", "no valid GPS data")
	f.fails(string(zipFiles(t, nil)), "a.zip", "gpx-zip", "")
	f.fails(`{ invalid json }`, "a.json", "owntracks", "")
	f.fails(`[]`, "a.json", "owntracks", "no valid GPS data")
	f.fails(`[{"_type":"location","lat":37.7749,"lon":null,"tst":null},{"lat":null,"lon":-122.4,"tst":1234567890},{"lat":37.7,"lon":-122.4,"tst":null}]`, "a.json", "owntracks", "no valid GPS data")
	f.fails(`{ invalid`, "a.json", "google-timeline", "")
	f.fails(`[]`, "a.json", "google-timeline", "no valid GPS data")
	f.fails(`[{"startTime":"2025-08-04T12:00:00Z","endTime":"2025-08-04T13:00:00Z"}]`, "a.json", "google-timeline", "no valid GPS data")
	f.fails(`{ invalid`, "a.geojson", "geojson", "")
	f.fails(`{"type":"FeatureCollection","features":[]}`, "a.geojson", "geojson", "no valid GPS data")
	f.fails(`{"type":"Point","coordinates":[-122.4194,37.7749]}`, "a.geojson", "geojson", "FeatureCollection")
}

func csvFile(lines ...string) string {
	return "timestamp,latitude,longitude,accuracy,velocity,altitude,battery,device_id,source_type\n" + strings.Join(lines, "\n") + "\n"
}

// row is a point every minute, each a little further in the north.
func row(first time.Time, i int) string {
	return fmt.Sprintf("%s,%f,-122.4194,,,,,,", first.Add(time.Duration(i)*time.Minute).Format(time.RFC3339), 37+float64(i)*0.0001)
}

func rows(first time.Time, from, to int) (all []string) {
	for i := from; i < to; i++ {
		all = append(all, row(first, i))
	}
	return all
}

func TestWhichPointsAreNew(t *testing.T) {
	f := empty(t)
	send := func(lines ...string) M { return f.upload(f.other, []byte(csvFile(lines...)), "a.csv", "csv", nil) }
	count := func(what string, want int) {
		t.Helper()
		if n := f.points(f.other); n != want {
			t.Errorf("%s: %d points, want %d", what, n, want)
		}
	}
	const at = "2025-01-01T12:00:00Z,"
	// The time and the place decide, also between formats, and nothing else does.
	f.completed(send(at + "37.7749,-122.4194,50,,,,phone,"))
	for i, c := range []struct {
		line string
		want int
	}{
		{at + "37.7749,-122.4194,1,5,6,7,tablet,OWNTRACKS", 1}, // better values
		{at + "37.774900001,-122.4194,,,,,,", 1},               // less than the precision
		{at + "37.7749001,-122.4194001,,,,,,", 2},
		{"2025-01-01T12:00:01Z,37.7749,-122.4194,,,,,,", 3},
		{"2025-01-01T12:00:00.001Z,37.7749,-122.4194,,,,,,", 4},
		{at + "90,0,,,,,,\n" + at + "-90,0,,,,,,\n" + at + "0,180,,,,,,\n" + at + "0,-180,,,,,,", 8},
		{at + "90.1,0,,,,,,\n" + at + "0,180.1,,,,,,\n" + at + "NaN,1,,,,,,\n" + at + "1,1,,,,,,", 9},
	} {
		if job := send(c.line); job["status"] != "completed" {
			t.Errorf("%d: got %v", i, job)
		}
		count(c.line, c.want)
	}
	if got := testkit.Value[string](f.b, `SELECT accuracy || ' ' || device_id FROM gps_points WHERE accuracy IS NOT NULL`); got != "50 phone" {
		t.Errorf("the first one was changed: %s", got)
	}
	job := f.upload(f.other, []byte(gpxFile(`<trkpt lat="37.7749" lon="-122.4194"><time>2025-01-01T12:00:00Z</time></trkpt>`)), "a.gpx", "gpx", nil)
	if job["status"] != "completed" {
		t.Errorf("got %v", job)
	}
	count("the same point from another format", 9)
	f.forget()

	// Batches of any size, with all, some or none of the points known.
	first := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, size := range []string{"1", "7", "1000"} {
		f.b.Set("import.csv-streaming-batch-size", size)
		f.completed(send(rows(first, 0, 100)...))
		count("all are new, by "+size, 100)
		for range 2 {
			send(rows(first, 0, 100)...)
			count("none is new, by "+size, 100)
		}
		f.completed(send(rows(first, 50, 150)...))
		count("some are new, by "+size, 150)
		f.forget()
	}
	f.completed(send(rows(first, 0, 2500)...))
	count("a large file", 2500)
	f.forget()
}

func TestClearingBeforeAnImport(t *testing.T) {
	f := empty(t)
	day := func(n int) time.Time { return time.Date(2025, 1, n, 12, 0, 0, 0, time.UTC) }
	daily := func(from, to int) []byte {
		var lines []string
		for n := from; n <= to; n++ {
			lines = append(lines, row(day(n), n))
		}
		return []byte(csvFile(lines...))
	}
	send := func(from, to int, options M) {
		t.Helper()
		f.completed(f.upload(f.other, daily(from, to), "a.csv", "csv", options))
	}
	days := func(want string) {
		t.Helper()
		if got := testkit.Value[string](f.b, `SELECT string_agg(extract(day FROM timestamp AT TIME ZONE 'UTC') || coalesce(device_id, ''), ' ' ORDER BY timestamp) FROM gps_points WHERE user_id = $1`, f.other.ID); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	send(1, 5, nil)
	f.b.Exec(`UPDATE gps_points SET device_id = 'old', coordinates = st_translate(coordinates, 1, 0) WHERE user_id = $1`, f.other.ID)
	send(10, 12, M{"clearDataBeforeImport": true}) // another period
	days("1old 2old 3old 4old 5old 10 11 12")
	send(4, 6, M{"clearDataBeforeImport": true}) // only the period of the file
	days("1old 2old 3old 4 5 6 10 11 12")
	f.b.Exec(`UPDATE gps_points SET device_id = 'old', coordinates = st_translate(coordinates, 1, 0) WHERE user_id = $1`, f.other.ID)
	send(1, 12, M{"clearDataBeforeImport": true, "startTime": day(2), "endTime": day(3).Add(time.Hour)}) // only what is wanted of it
	days("1old 2 3 4old 5old 6old 10old 11old 12old")
	send(1, 12, M{"startTime": day(11), "endTime": day(12).Add(time.Hour)})
	days("1old 2 3 4old 5old 6old 10old 11old 11 12old 12")
}

// A batch that cannot be saved takes back those before it, and what was deleted for them.
func TestABatchThatFails(t *testing.T) {
	f := empty(t)
	for _, name := range []string{"csv", "owntracks", "geojson", "gpx", "googletimeline"} {
		f.b.Set("import."+name+"-streaming-batch-size", "2")
	}
	f.completed(f.upload(f.other, []byte(csvFile("2026-01-01T00:00:30Z,10,20,,,,,,")), "a.csv", "csv", nil))
	before := f.saved()
	f.b.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.timestamp = '2026-01-01T00:02:00Z' THEN RAISE EXCEPTION 'the disk is full'; END IF; RETURN NEW; END $$`)
	f.b.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON gps_points FOR EACH ROW EXECUTE FUNCTION refuse()`)
	each := func(format string) []any {
		return []any{fmt.Sprintf(format, 0), fmt.Sprintf(format, 1), fmt.Sprintf(format, 2)}
	}
	track := gpxFile(fmt.Sprint(each(`<trkpt lat="37.7" lon="-122.4"><time>2026-01-01T00:0%d:00Z</time></trkpt>`)...))
	for format, c := range map[string][2]string{
		"csv":             {"a.csv", csvFile(fmt.Sprintf("%s\n%s\n%s", each("2026-01-01T00:0%d:00Z,37.7,-122.4,,,,,,")...))},
		"owntracks":       {"a.json", fmt.Sprintf(`[%s,%s,%s]`, `{"lat":37.7,"lon":-122.4,"tst":1767225600}`, `{"lat":37.7,"lon":-122.4,"tst":1767225660}`, `{"lat":37.7,"lon":-122.4,"tst":1767225720}`)},
		"geojson":         {"a.geojson", fmt.Sprintf(`{"type":"FeatureCollection","features":[%s,%s,%s]}`, each(`{"type":"Feature","geometry":{"type":"Point","coordinates":[-122.4,37.7]},"properties":{"timestamp":"2026-01-01T00:0%d:00Z"}}`)...)},
		"gpx":             {"a.gpx", track},
		"gpx-zip":         {"a.zip", string(zipFiles(t, map[string]string{"a.gpx": track}))},
		"google-timeline": {"a.json", fmt.Sprintf(`{"locations":[%s,%s,%s]}`, each(`{"latitudeE7":377000000,"longitudeE7":-1224000000,"timestamp":"2026-01-01T00:0%d:00Z"}`)...)},
	} {
		job := f.upload(f.other, []byte(c[1]), c[0], format, M{"clearDataBeforeImport": true})
		if job["status"] != "failed" || job["timelineJobId"] != nil || !strings.Contains(job["error"].(M)["fallback"].(string), "the disk is full") {
			t.Errorf("%s: got %v", format, job)
		}
		f.want(format, before)
	}
	f.b.Exec(`DROP TRIGGER refuse ON gps_points`)
	f.completed(f.upload(f.other, []byte(track), "a.gpx", "gpx", nil)) // nothing is left locked
}
