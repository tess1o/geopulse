package imports_test

import (
	"encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func jsonText(v any) string {
	text, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(text)
}

// archive has metadata and these files.
func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	all := map[string]string{"metadata.json": `{"version":"1.2"}`}
	for name, text := range files {
		all[name] = text
	}
	return zipFiles(t, all)
}

func (f fixture) reason(job M) string {
	f.t.Helper()
	if job["status"] != "failed" || job["timelineJobId"] != nil {
		f.t.Fatalf("got %v", job)
	}
	return job["error"].(M)["fallback"].(string)
}

// An archive cannot make friends of people who have not agreed, or share their data.
func TestFriendsAreNeitherExportedNorImported(t *testing.T) {
	f := start(t)
	f.b.Exec(`INSERT INTO user_friends (user_id, friend_id) VALUES ($1, $2), ($2, $1)`, f.anna.ID, f.other.ID)
	f.b.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline) VALUES ($1, $2, true)`, f.anna.ID, f.other.ID)
	attacker := f.b.User("attacker")
	victim := M{"userId": f.anna.ID, "friendId": attacker.ID, "email": f.anna.Email, "shareTimeline": true, "shareLiveLocation": true}
	friends, permissions := jsonText(M{"friends": []M{victim}}), jsonText(M{"permissions": []M{victim}})
	before := testkit.Value[string](f.b, `SELECT concat_ws(' ', (SELECT count(*) FROM user_friends), (SELECT count(*) FROM user_friend_permissions))`)
	job := f.upload(attacker, archive(t, map[string]string{"friends.json": friends, "friend-permissions.json": permissions, "notification-templates.json": `{"templates":[{"id":1,"name":"Imported"}]}`}), "a.zip", "geopulse", nil)
	if job["status"] != "completed" || fmt.Sprint(job["detectedDataTypes"]) != "[notificationtemplates]" {
		t.Errorf("got %v", job)
	}
	if n := testkit.Value[int](f.b, `SELECT count(*) FROM notification_templates WHERE user_id = $1 AND name = 'Imported'`, attacker.ID); n != 1 {
		t.Error("the rest of the archive was not imported")
	}
	if got := f.reason(f.upload(attacker, archive(t, map[string]string{"friends.json": friends, "friend-permissions.json": permissions}), "a.zip", "geopulse", nil)); !strings.Contains(got, "no data files found") {
		t.Errorf("got %s", got)
	}
	if after := testkit.Value[string](f.b, `SELECT concat_ws(' ', (SELECT count(*) FROM user_friends), (SELECT count(*) FROM user_friend_permissions))`); after != before {
		t.Errorf("got %s friends and permissions, before %s", after, before)
	}
	if file := string(f.export("/exports", M{"dataTypes": []string{"rawgps", "userinfo", "favorites"}})); strings.Contains(file, "friend") {
		t.Error("the export has a file with friends")
	}
}

func (f fixture) favorites() string {
	return testkit.Value[string](f.b, `SELECT coalesce(string_agg(concat_ws(' ', name, round(st_area(geometry)::numeric, 6), to_char(valid_from, 'YYYY'), '..', to_char(valid_until, 'YYYY')), ', ' ORDER BY name, valid_until), '')
		FROM favorite_locations WHERE user_id = $1`, f.other.ID)
}

func TestFavoritesOfArchives(t *testing.T) {
	f := start(t)
	point := func(id int, name string, lat, lon float64) M {
		return M{"id": id, "name": name, "latitude": lat, "longitude": lon}
	}
	area := func(id int, name string, size float64) M {
		return M{"id": id, "name": name, "northEastLatitude": 40 + size, "northEastLongitude": 20 + size, "southWestLatitude": 40, "southWestLongitude": 20}
	}
	file := func(points, areas []M) []byte {
		return archive(t, map[string]string{"favorites.json": jsonText(M{"points": points, "areas": areas})})
	}
	want := func(what, favorites string) {
		t.Helper()
		if got := f.favorites(); got != favorites {
			t.Errorf("%s:\ngot  %s\nwant %s", what, got, favorites)
		}
	}
	send := func(content []byte, options M) M {
		t.Helper()
		job := f.upload(f.other, content, "a.zip", "geopulse", options)
		if job["status"] != "completed" {
			t.Fatalf("got %v", job)
		}
		return job
	}
	clear := M{"clearDataBeforeImport": true}

	send(file([]M{point(1, "Keep A", home.Lat, home.Lon), point(2, "Local C", work.Lat, work.Lon)}, []M{area(3, "Resize B", 0.01)}), nil)
	f.completed(f.upload(f.other, f.export("/exports", M{"format": "csv"}), "a.csv", "csv", nil))
	if got := f.other.Timeline(); !strings.Contains(got, "Keep A") || !strings.Contains(got, "Local C") {
		t.Fatalf("got %s", got)
	}
	send(file([]M{point(1, "Keep A", home.Lat, home.Lon), point(9, "New N", 1, 1)}, nil), nil)
	want("added to the others", "Keep A 0.000000 .., Local C 0.000000 .., New N 0.000000 .., Resize B 0.000100 ..")
	job := send(file([]M{point(1, "Keep A", home.Lat, home.Lon), point(9, "New N", 1, 1)}, []M{area(3, "Resize B", 0.02)}), clear)
	want("instead of the others", "Keep A 0.000000 .., New N 0.000000 .., Resize B 0.000400 ..")
	if got := f.other.Timeline(); job["timelineJobId"] == nil || !strings.Contains(got, "Keep A") || strings.Contains(got, "Local C") {
		t.Errorf("the timeline does not follow: %s", got)
	}
	send(file(nil, nil), clear)
	want("none", "")
	if got := f.other.Timeline(); strings.Contains(got, "Keep A") {
		t.Errorf("the timeline does not follow: %s", got)
	}

	// Two versions of a place are again versions of one, and a favorite of the same name that is always valid is another one.
	const until, history = "2025-11-06T00:00:00Z", "11111111-1111-1111-1111-111111111111"
	cafe, salon, other := point(1, "Cafe", 48.85, 2.35), point(2, "Salon", 48.85, 2.35), point(3, "Cafe", 48.85, 2.35)
	cafe["validUntil"], cafe["historyId"], salon["validFrom"], salon["historyId"] = until, history, until, history
	histories := func() string {
		return testkit.Value[string](f.b, `SELECT string_agg(names, ', ' ORDER BY names) FROM (SELECT string_agg(name, '+' ORDER BY name) AS names FROM favorite_locations WHERE user_id = $1 GROUP BY history_id)`, f.other.ID)
	}
	for range 2 {
		send(file([]M{cafe, salon, other}, nil), nil)
		want("versions", "Cafe 0.000000 .. 2025, Cafe 0.000000 .., Salon 0.000000 2025 ..")
		if got := histories(); got != "Cafe, Cafe+Salon" {
			t.Errorf("got %s", got)
		}
	}
	// A version that is new here continues the place that is here, whose revision tells that it has changed.
	f.b.Exec(`DELETE FROM favorite_locations WHERE user_id = $1 AND (name = 'Salon' OR valid_until IS NULL)`, f.other.ID)
	revision := func() string {
		return testkit.Value[string](f.b, `SELECT concat_ws(' ', h.id, h.revision) FROM favorite_history h JOIN favorite_locations l ON l.history_id = h.id WHERE l.name = 'Cafe' AND l.user_id = $1`, f.other.ID)
	}
	before := revision()
	send(file([]M{cafe, salon}, nil), nil)
	after := revision()
	if histories() != "Cafe+Salon" || after == before || strings.Fields(after)[0] != strings.Fields(before)[0] {
		t.Errorf("got %s, revision %s, before %s", histories(), after, before)
	}
}

// An address of an archive belongs to the user, who has named it only if the archive says so.
func TestWhoHasNamedTheAddressesOfAnArchive(t *testing.T) {
	f := start(t)
	address := `{"id":%d,"requestLatitude":%d,"requestLongitude":23,"displayName":"Address %[1]d","providerName":"nominatim"%[3]s}`
	file := archive(t, map[string]string{"reverse-geocoding.json": `{"locations":[` + fmt.Sprintf(address, 1, 12, "") + "," + fmt.Sprintf(address, 2, 13, `,"nameEdited":true`) + `]}`})
	if job := f.upload(f.other, file, "a.zip", "geopulse", nil); job["status"] != "completed" {
		t.Fatalf("got %v", job)
	}
	if got := testkit.Value[string](f.b, `SELECT string_agg(display_name || ' ' || name_edited, ', ' ORDER BY display_name) FROM reverse_geocoding_location WHERE user_id = $1`, f.other.ID); got != "Address 1 false, Address 2 true" {
		t.Errorf("got %s", got)
	}
}

// The addresses stay when the rest of an archive fails, because another request to a provider would cost something. Everything else is as before.
func TestAnArchiveThatFails(t *testing.T) {
	f := start(t)
	other := f.other
	f.b.Exec(`INSERT INTO favorite_locations (user_id, geometry, name, type) VALUES ($1, st_setsrid(st_makepoint(1, 2), 4326), 'Existing', 'POINT')`, other.ID)
	other.Record(new(testkit.Track).Stay(home, begin, begin.Add(time.Hour)))
	other.Rebuild()
	state := func() string {
		return fmt.Sprint(f.favorites(), f.points(other), other.Draw(), testkit.Value[string](f.b, `SELECT concat_ws(' ', (SELECT count(*) FROM timeline_rebuild_requests WHERE user_id = $1), (SELECT count(*) FROM timeline_labels WHERE user_id = $1),
			(SELECT count(*) FROM gps_source_config WHERE user_id = $1), (SELECT timeline_preferences::text FROM users WHERE id = $1))`, other.ID))
	}
	before := state()
	good := map[string]string{
		"reverse-geocoding.json": `{"locations":[{"id":5,"requestLatitude":12,"requestLongitude":23,"displayName":"Address","providerName":"nominatim"}]}`,
		"favorites.json":         `{"points":[{"id":1,"name":"Imported","latitude":5,"longitude":6}],"areas":[]}`,
		"raw-gps-data.json":      fmt.Sprintf(`{"points":[{"timestamp":%q,"latitude":12,"longitude":23}]}`, begin.Format(time.RFC3339)),
		"timeline-labels.json":   fmt.Sprintf(`{"timelineLabels":[{"id":1,"name":"Label","startTime":%q}]}`, begin.Format(time.RFC3339)),
		"location-sources.json":  `{"sources":[{"type":"OWNTRACKS","username":"imported","active":true}]}`,
		"user-info.json":         `{"user":{"preferences":{"staypointRadiusMeters":77}}}`,
		"map-matching.json":      `{"pathMatches":[]}`,
	}
	with := func(name, text string) []byte {
		files := map[string]string{}
		for n, t := range good {
			files[n] = t
		}
		files[name] = text
		return archive(t, files)
	}
	first := begin.Format(time.RFC3339)
	for name, text := range map[string]string{
		"favorites.json":              `{"points":[{"id":1,"name":"Nowhere"}]}`,
		"raw-gps-data.json":           fmt.Sprintf(`{"points":[{"timestamp":%q,"latitude":12,"longitude":23,"deviceId":%q}]}`, first, strings.Repeat("x", 300)),
		"timeline-labels.json":        fmt.Sprintf(`{"timelineLabels":[{"name":"Label","startTime":%q,"endTime":%q}]}`, first, first),
		"trip-workspace.json":         `{"trips":[{"id":1,"name":"Trip","startTime":"then"}]}`,
		"timeline-edits.json":         fmt.Sprintf(`{"edits":[{"id":1,"seq":1,"kind":"SET_VISIT_NAME","anchorStart":%[1]q,"anchorEnd":%[1]q,"affectedFrom":%[1]q,"affectedTo":%[1]q,"payloadVersion":9}]}`, first),
		"notes.json":                  `{"notes":[{"contentMarkdown":"x","eventTime":"then"}]}`,
		"user-info.json":              `{"user":{"preferences":{"staypointRadiusMeters":"wide"}}}`,
		"location-sources.json":       `{"sources":[{"type":"OWNTRACKS","connectionType":"PIGEON"}]}`,
		"notification-templates.json": fmt.Sprintf(`{"templates":[{"name":%q}]}`, strings.Repeat("x", 3000)),
		"geofencing.json":             `{"rules":[{"name":"Fence","northEastLat":100,"northEastLon":1,"southWestLat":0,"southWestLon":0}]}`,
		"weather-samples.json":        `{"samples":[{"provider":"x","observedAt":"then"}]}`,
		"map-matching.json":           `{"pathMatches":[{"provider":"x","profile":"x","configHash":"x","inputHash":"x","matchedSegmentsJson":"[]","status":"MATCHED","attempts":"many"}]}`,
	} {
		for _, options := range []M{nil, {"clearDataBeforeImport": true}} {
			f.reason(f.upload(other, with(name, text), "a.zip", "geopulse", options))
			if after := state(); after != before {
				t.Errorf("%s: got\n%s\nwant\n%s", name, after, before)
			}
		}
		if n := testkit.Value[int](f.b, `SELECT count(*) FROM reverse_geocoding_location WHERE user_id = $1 AND display_name = 'Address'`, other.ID); n != 1 {
			t.Errorf("%s: %d addresses", name, n)
		}
	}
	for name, content := range map[string][]byte{"text": []byte("no archive"), "a part": with("notes.json", "")[:200], "broken points": with("raw-gps-data.json", `{"points":[{"timestamp":`)} {
		f.reason(f.upload(other, content, "a.zip", "geopulse", M{"clearDataBeforeImport": true}))
		if after := state(); after != before {
			t.Errorf("%s: got\n%s\nwant\n%s", name, after, before)
		}
	}
	f.completed(f.upload(other, with("notes.json", `{"notes":[]}`), "a.zip", "geopulse", nil)) // the files are right without the mistakes
	if got := f.favorites(); !strings.Contains(got, "Imported") || f.points(other) == 0 {
		t.Errorf("got %s", got)
	}
}

// Before version 1.2 of archives, and 1.1 of debug exports, the speed of a stay was in meters per second.
func TestTheSpeedOfOldArchives(t *testing.T) {
	f := empty(t)
	speed := func() float64 {
		return testkit.Value[float64](f.b, `SELECT (timeline_preferences->>'staypointVelocityThreshold')::float8 FROM users WHERE id = $1`, f.other.ID)
	}
	for version, value := range map[string]string{"1.0": "2.5", "1.1": "2.5", "1.2": "9"} {
		f.b.Exec(`UPDATE users SET timeline_preferences = '{}' WHERE id = $1`, f.other.ID)
		job := f.upload(f.other, zipFiles(t, map[string]string{"metadata.json": fmt.Sprintf(`{"version":%q}`, version), "user-info.json": `{"user":{"preferences":{"staypointVelocityThreshold":` + value + `}}}`}), "a.zip", "geopulse", nil)
		if got := speed(); job["status"] != "completed" || got != 9 {
			t.Errorf("version %s: got %v km/h, %v", version, got, job)
		}
	}
	f.upload(f.other, archive(t, map[string]string{"user-info.json": `{"user":{"preferences":{"staypointRadiusMeters":"77","noSuchOption":60,"useVelocityAccuracy":null}}}`}), "a.zip", "geopulse", nil)
	if got := testkit.Value[string](f.b, `SELECT timeline_preferences::text FROM users WHERE id = $1`, f.other.ID); !strings.Contains(got, `"staypointRadiusMeters": 77`) || strings.Contains(got, "noSuch") || strings.Contains(got, "null") {
		t.Errorf("got %s", got)
	}
	f.reason(f.upload(f.other, zipFiles(t, map[string]string{"metadata.json": `{"version":"2.0"}`, "favorites.json": `{}`}), "a.zip", "geopulse", nil))
	for version, value := range map[string]string{"1.0": "2.5", "1.1": "9"} {
		f.b.Exec(`UPDATE users SET timeline_preferences = '{}' WHERE id = $1`, f.other.ID)
		body, contentType := form(t, zipFiles(t, map[string]string{
			"metadata.json":        fmt.Sprintf(`{"export_version":%q,"timezone":"UTC"}`, version),
			"timeline_config.json": `{"staypointVelocityThreshold":` + value + `}`,
			"gps_data.json":        fmt.Sprintf(`[{"_type":"location","lat":50,"lon":30,"tst":%d}]`, begin.Unix()),
		}), "debug.zip", nil)
		answer := f.wait(f.other, "/debug-imports", testkit.JSON[M](f.other.PostBody("/debug-imports", contentType, body).Want(200)))
		if got := speed(); got != 9 {
			t.Errorf("debug export %s: got %v km/h, %v", version, got, answer)
		}
	}
}

// Every option of the timeline arrives, with a value of its own.
func TestAllOptionsOfTheTimelineMove(t *testing.T) {
	f := start(t)
	options, fields := M{}, reflect.TypeFor[timelineconfig.Config]()
	for i := range fields.NumField() {
		name, _, _ := strings.Cut(fields.Field(i).Tag.Get("json"), ",")
		if name == "-" || strings.HasPrefix(name, "path") { // how lines are drawn is no option of the timeline, and saved somewhere else
			continue
		}
		switch kind := fields.Field(i).Type.Kind(); kind {
		case reflect.Bool:
			options[name] = i%2 == 0
		case reflect.Int:
			options[name] = 100 + i
		case reflect.Float64:
			options[name] = 100.5 + float64(i)
		case reflect.String:
			options[name] = fmt.Sprint("value-", i)
		default:
			t.Fatalf("%s is a %s", name, kind)
		}
	}
	f.b.Exec(`UPDATE users SET timeline_preferences = $2::jsonb WHERE id = $1`, f.anna.ID, jsonText(options))
	saved := func(u *testkit.User) string {
		return testkit.Value[string](f.b, `SELECT coalesce(timeline_preferences::text, '') FROM users WHERE id = $1`, u.ID)
	}
	f.upload(f.other, f.export("/exports", M{"dataTypes": []string{"userinfo"}}), "a.zip", "geopulse", nil)
	if got, want := saved(f.other), saved(f.anna); got != want || len(options) < 40 {
		t.Errorf("%d options: got\n%s\nwant\n%s", len(options), got, want)
	}
	f.b.Exec(`UPDATE users SET timeline_preferences = NULL WHERE id = $1`, f.other.ID)
	body, contentType := form(t, f.export("/exports/debug", M{"latitudeShift": 0, "longitudeShift": 0}), "debug.zip", nil)
	f.wait(f.other, "/debug-imports", testkit.JSON[M](f.other.PostBody("/debug-imports", contentType, body).Want(200)))
	if got, want := saved(f.other), saved(f.anna); got != want {
		t.Errorf("debug export: got\n%s\nwant\n%s", got, want)
	}
}

// PostgreSQL must not look through all rows of the user for each new one: hourly weather of ten years took 20 minutes.
func TestLargeArchivesReadFewRows(t *testing.T) {
	const count = 4000
	for name, row := range map[string]string{
		"weather-samples.json samples weather_samples":                `{"provider":"x","observedAt":"%[2]s","latitudeBucket":1,"longitudeBucket":1}`,
		"timeline-labels.json timelineLabels timeline_labels":         `{"name":"x%[1]d","startTime":"%[2]s"}`,
		"map-matching.json pathMatches timeline_trip_path_matches":    `{"provider":"v","profile":"a","configHash":"c","inputHash":"%[1]d","status":"MATCHED","matchedSegmentsJson":"[]"}`,
		"reverse-geocoding.json locations reverse_geocoding_location": `{"id":%[1]d,"requestLatitude":1.%[1]d,"requestLongitude":3,"displayName":"%[2]s","providerName":"y"}`,
	} {
		part := strings.Fields(name)
		t.Run(part[1], func(t *testing.T) {
			f := empty(t)
			rows := make([]string, count)
			for i := range rows {
				rows[i] = fmt.Sprintf(row, i+10_000, begin.Add(time.Duration(i-count)*time.Hour).Format(time.RFC3339))
			}
			if job := f.upload(f.other, archive(t, map[string]string{part[0]: `{"` + part[1] + `":[` + strings.Join(rows, ",") + `]}`}), "a.zip", "geopulse", nil); job["status"] != "completed" {
				t.Fatalf("got %v", job)
			}
			f.b.Eventually("the statistics are there", func() bool {
				return testkit.Value[int](f.b, `SELECT n_tup_ins FROM pg_stat_user_tables WHERE relname = $1`, part[2]) == count
			})
			if read := testkit.Value[int](f.b, `SELECT coalesce(max(seq_tup_read), 0) + coalesce(sum(idx_tup_read), 0)::bigint FROM pg_stat_user_tables t JOIN pg_stat_user_indexes i USING (relid) WHERE t.relname = $1`, part[2]); read > 100*count {
				t.Errorf("%d rows were read to save %d", read, count)
			}
		})
	}
}

// What is read as a whole, and each record of the rest, has to fit into the memory of a small server.
func TestValuesThatAreTooLarge(t *testing.T) {
	f := empty(t)
	long := strings.Repeat("x", 33<<20)
	at := begin.Format(time.RFC3339)
	for name, text := range map[string]string{
		"favorites.json":         `{"points":[{"name":"` + long + long + `"}]}`,
		"timeline-labels.json":   `{"timelineLabels":[{"name":"` + long + `","startTime":"` + at + `"}]}`,
		"raw-gps-data.json":      `{"points":[{"timestamp":"` + at + `","latitude":1,"longitude":1,"deviceId":"` + long + `"}]}`,
		"weather-samples.json":   `{"other":"` + long + `","samples":[]}`,
		"timeline-edits.json":    `{"edits":["` + long + long + `"]}`,
		"location-sources.json":  `{"sources":["` + long + long + `"]}`,
		"reverse-geocoding.json": `{"locations":["` + long + `"]}`,
	} {
		if reason := f.reason(f.upload(f.other, archive(t, map[string]string{name: text}), "a.zip", "geopulse", nil)); !strings.Contains(reason, "too large") && !strings.Contains(reason, "more than 32 MB") {
			t.Errorf("%s: got %.200s", name, reason)
		}
	}
}

// Sources with a token have no username, so that cannot tell them apart.
func TestSourcesWithTokensStayApart(t *testing.T) {
	f := start(t)
	source := func(kind, token string, device any) M {
		return M{"type": kind, "token": token, "deviceId": device, "active": true, "connectionType": "HTTP"}
	}
	f.b.Exec(`INSERT INTO gps_source_config (id, user_id, source_type, token, active, connection_type) VALUES (gen_random_uuid(), $1, 'OVERLAND', 'mine', true, 'HTTP')`, f.other.ID)
	text, _ := json.Marshal(M{"sources": []M{source("OVERLAND", "first", nil), source("OVERLAND", "second", nil), source("TRACCAR", "t", nil), source("TRACCAR", "t", "car"), source("TRACCAR", "t", "bike")}})
	file := archive(t, map[string]string{"location-sources.json": string(text)})
	for range 2 { // the second time all of them are known
		f.upload(f.other, file, "a.zip", "geopulse", M{"dataTypes": []string{"locationsources"}})
		if got := testkit.Value[string](f.b, `SELECT string_agg(concat_ws('/', source_type, token, device_id), ' ' ORDER BY source_type, token, device_id NULLS FIRST) FROM gps_source_config WHERE user_id = $1`, f.other.ID); got !=
			"OVERLAND/first OVERLAND/mine OVERLAND/second TRACCAR/t TRACCAR/t/bike TRACCAR/t/car" {
			t.Errorf("got %s", got)
		}
	}
}
