package imports_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// TestAnArchiveKeepsEveryColumn fills all columns of the tables in an archive, moves it to another account and compares them. A column that a migration adds
// makes it fail until the archive has it or it is listed here with the reason.
func TestAnArchiveKeepsEveryColumn(t *testing.T) {
	f := start(t)
	b, anna := f.b, f.anna
	at := func(minutes int) string {
		return "'" + begin.Add(123456*time.Microsecond).Format(time.RFC3339Nano) + "'::timestamptz + interval '" + fmt.Sprint(minutes) + " minutes'"
	}
	friend := b.User("friend")
	run := func(sql string) {
		t.Helper()
		b.Exec(strings.NewReplacer("@user", "'"+anna.ID.String()+"'", "@friend", "'"+friend.ID.String()+"'", "@t1", at(1), "@t2", at(2), "@t3", at(3), "@t4", at(4)).Replace(sql))
	}
	run(`UPDATE gps_points SET telemetry = '{"a": 1}', altitude = 100.5, battery = 77.5, velocity = 12.25, accuracy = 5.5, device_id = 'phone', coordinates = st_snaptogrid(coordinates, 0.001) WHERE user_id = @user`)
	run(`INSERT INTO favorite_history (id, user_id) VALUES ('00000000-0000-0000-0000-000000000001', @user), ('00000000-0000-0000-0000-000000000002', @user), ('00000000-0000-0000-0000-000000000003', @user)`)
	run(`INSERT INTO favorite_locations (id, user_id, geometry, name, type, city, country, merge_impact, valid_from, valid_until, history_id) VALUES
		(800, @user, st_setsrid(st_makepoint(10.5, 20.5), 4326), 'Point', 'POINT', 'City', 'Country', true, @t1, @t2, '00000000-0000-0000-0000-000000000001'),
		(801, @user, st_geomfromtext('POLYGON((1 1, 2 1, 2 2, 1.5 3, 1 1))', 4326), 'Area', 'AREA', 'City 2', 'Country 2', true, @t1, @t2, '00000000-0000-0000-0000-000000000002'),
		(802, @user, st_makeenvelope(1, 1, 2, 3, 4326), 'Area', 'AREA', 'City 2', 'Country 2', true, @t1, @t2, '00000000-0000-0000-0000-000000000003')`) // the same name, in the same place
	run(`INSERT INTO timeline_labels (id, user_id, name, start_time, end_time, source, is_active, color, show_as_preset, created_at, updated_at) VALUES
		(800, @user, 'Label', @t1, @t2, 'OWNTRACKS', true, '#123456', false, @t3, @t4)`)
	run(`INSERT INTO trips (id, user_id, timeline_label_id, name, start_time, end_time, status, color, notes, created_at, updated_at) VALUES
		(800, @user, 800, 'Trip', @t1, @t2, 'CANCELLED', '#654321', 'Notes', @t3, @t4)`)
	run(`INSERT INTO trip_plan_items (trip_id, title, notes, latitude, longitude, planned_day, priority, order_index, is_visited, visit_confidence, visit_source, visited_at, manual_override_state, created_at,
			updated_at, travel_mode) VALUES (800, 'Item', 'Notes', 1.5, 2.5, '2026-01-02', 'MUST', 7, true, 0.5, 'MANUAL', @t2, 'CONFIRMED', @t3, @t4, 'WALK')`)
	run(`INSERT INTO trip_collaborators (trip_id, collaborator_user_id, access_role, created_at, updated_at) VALUES (800, @friend, 'EDIT', @t3, @t4)`)
	run(`INSERT INTO notification_templates (id, user_id, name, destination, title_template, body_template, default_for_enter, default_for_leave, enabled, created_at, updated_at, send_in_app,
			external_routing_mode, apprise_config_key, apprise_tag) VALUES
		(800, @user, 'Enter', 'json://a', 'Title', 'Body', false, false, false, @t3, @t4, false, 'KEY_TAG', 'key', 'tag'), (801, @user, 'Leave', 'json://b', 'Title', 'Body', false, false, false, @t3, @t4, false, 'KEY_TAG', 'key', 'tag')`)
	run(`INSERT INTO geofence_rules (id, owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds, enter_template_id, leave_template_id,
			status, created_at, updated_at) VALUES (800, @user, 'Rule', 4, 3, 2, 1, false, true, 7, 800, 801, 'PAUSED', @t3, @t4)`)
	run(`INSERT INTO geofence_rule_subjects (rule_id, subject_user_id, created_at) VALUES (800, @friend, @t3)`)
	run(`INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location, location_source, anchor_type, source_item_start_time, source_item_duration_seconds, source_start_latitude,
			source_start_longitude, source_end_latitude, source_end_longitude, source_distance_meters, created_at, updated_at) VALUES
		(@user, 'Title', 'Text', 'Snippet', @t2, st_setsrid(st_makepoint(1.5, 2.5), 4326), 'EXPLICIT', 'TRIP', @t1, 5, 1.1, 1.2, 1.3, 1.4, 99, @t3, @t4)`)
	run(`INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, provider_latitude, provider_longitude, latitude_bucket, longitude_bucket, observed_at, fetched_at, timezone,
			weather_code, temperature, apparent_temperature, humidity, precipitation, rain, snowfall, cloud_cover, wind_speed, wind_gust, wind_direction, pressure, raw_data, created_at, updated_at) VALUES
		(@user, 'OPEN_METEO', 'HISTORICAL_BACKFILL', 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, @t1, @t2, 'Europe/Kyiv', 3, 4.1, 5.1, 6.1, 7.1, 8.1, 9.1, 10.1, 11.1, 12.1, 13.1, 14.1, '{"a": [1]}', @t3, @t4)`)
	run(`INSERT INTO timeline_trip_path_matches (trip_id, user_id, provider, profile, config_hash, input_hash, status, attempts, next_attempt_at, last_attempt_at, completed_at, matched_segments_json,
			created_at, updated_at, source, priority) SELECT id, @user, 'VALHALLA', 'car', 'config', 'input', 'MATCHED', 3, @t1, @t2, @t3, '[[[1,2],[3,4]]]', @t3, @t4, 'BACKFILL', 5 FROM timeline_trips WHERE user_id = @user`)
	run(`INSERT INTO reverse_geocoding_location (id, user_id, request_coordinates, result_coordinates, bounding_box, display_name, provider_name, created_at, last_accessed_at, city, country) VALUES
		(800, @user, st_setsrid(st_makepoint(1.5, 2.5), 4326), st_setsrid(st_makepoint(1.6, 2.6), 4326), st_makeenvelope(1, 2, 3, 4, 4326), 'Address', 'nominatim', @t1, @t2, 'City', 'Country')`)
	run(`UPDATE timeline_stays SET geocoding_id = 800, favorite_id = NULL WHERE id = (SELECT min(id) FROM timeline_stays WHERE user_id = @user)`)
	run(`INSERT INTO gps_source_config (id, user_id, source_type, username, password_hash, token, active, connection_type, filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed, enable_duplicate_detection,
			duplicate_detection_threshold_minutes, device_id) VALUES (gen_random_uuid(), @user, 'OWNTRACKS', 'name', 'hash', 'token', true, 'MQTT', true, 11, 12, true, 13, 'device')`)

	const internal, remade = "work of the backend, not data of the user", "made again by the rebuild after the import"
	tables := []struct {
		name, where string
		left        map[string]string // columns that are not in archives, and why
	}{
		{"gps_points", "user_id = $1", map[string]string{"created_at": "when the point arrived in this account"}},
		{"favorite_locations", "user_id = $1", map[string]string{"history_id": "a new one, because the old one may be in use on the same server", "merge_impact": internal, "name_refresh_pending": internal}},
		{"timeline_labels", "user_id = $1", nil},
		{"trips", "user_id = $1", map[string]string{"timeline_label_id": "the new ID, checked below"}},
		{"trip_plan_items", "trip_id IN (SELECT id FROM trips WHERE user_id = $1)", map[string]string{"trip_id": "the new ID"}},
		{"trip_collaborators", "trip_id IN (SELECT id FROM trips WHERE user_id = $1)", map[string]string{"trip_id": "the new ID", "updated_at": "Java does not export it"}},
		{"notification_templates", "user_id = $1", nil},
		{"geofence_rules", "owner_user_id = $1", map[string]string{"enter_template_id": "the new ID, checked below", "leave_template_id": "the new ID, checked below"}},
		{"geofence_rule_subjects", "rule_id IN (SELECT id FROM geofence_rules WHERE owner_user_id = $1)", map[string]string{"rule_id": "the new ID"}},
		{"timeline_notes", "user_id = $1", map[string]string{"stay_id": remade, "trip_id": remade, "deleted_at": "deleted notes are not exported"}},
		{"weather_samples", "user_id = $1", nil},
		{"timeline_trip_path_matches", "user_id = $1", map[string]string{"trip_id": remade, "locked_at": internal, "last_error": internal}},
		{"reverse_geocoding_location", "user_id = $1 AND display_name = 'Address'", nil},
		{"gps_source_config", "user_id = $1", map[string]string{"api_token_id": "API tokens stay where they were made", "payload_encryption_secret_encrypted": "encrypted anew, in a test of its own", "payload_encryption_secret_key_id": internal}},
	}
	file := f.export("/exports", M{"dataTypes": []string{"rawgps", "timeline", "favorites", "locationsources", "timelinelabels", "tripworkspace", "notificationtemplates", "geofencing", "notes", "weathersamples", "mapmatching",
		"reversegeocodinglocation"}})
	f.b.Exec(`UPDATE notification_templates SET default_for_enter = false, default_for_leave = false WHERE user_id = $1`, f.other.ID)
	for i := range 2 { // the second time everything is there already
		if job := f.upload(f.other, file, "a.zip", "geopulse", nil); job["status"] != "completed" {
			t.Fatalf("got %v", job)
		}
		for _, table := range tables {
			ignored := []string{"id", "user_id", "owner_user_id"}
			for column := range table.left {
				ignored = append(ignored, column)
			}
			if table.name == "geofence_rules" || table.name == "notification_templates" { // every account has some from the start
				table.where += " AND name IN ('Rule', 'Enter', 'Leave')"
			}
			rows := func(u *testkit.User) string {
				return testkit.Value[string](b, `SELECT coalesce(string_agg(o::text, E'\n' ORDER BY o::text), '') FROM (SELECT to_jsonb(t) - $2::text[] AS o FROM `+table.name+` t WHERE `+table.where+`)`, u.ID, ignored)
			}
			want := rows(anna)
			got := strings.Split(rows(f.other), "\n")
			lines := strings.Split(want, "\n")
			if len(lines) != len(got) {
				t.Errorf("%s, import %d: %d rows, want %d", table.name, i+1, len(got), len(lines))
			}
			for n, row := range lines {
				if n >= len(got) || got[n] != row || want == "" {
					t.Errorf("%s, import %d: %d rows\ngot  %q\nwant %s", table.name, i+1, len(got), got[min(n, len(got)-1)], row)
					break
				}
			}
			if empty := testkit.Value[string](b, `SELECT coalesce(string_agg(DISTINCT key, ' '), '') FROM (SELECT key FROM `+table.name+` t, jsonb_each(to_jsonb(t) - $2::text[]) WHERE `+table.where+`
			GROUP BY key HAVING bool_and(value = 'null'))`, anna.ID, ignored); empty != "" {
				t.Errorf("%s: this test must fill %s", table.name, empty)
			}
		}
	}
	if got := testkit.Value[string](b, `SELECT concat_ws(' ', l.name, e.name, v.name) FROM trips t JOIN timeline_labels l ON l.id = t.timeline_label_id AND l.user_id = $1, geofence_rules r
		JOIN notification_templates e ON e.id = r.enter_template_id AND e.user_id = $1 JOIN notification_templates v ON v.id = r.leave_template_id AND v.user_id = $1
		WHERE t.user_id = $1 AND r.owner_user_id = $1 AND r.name = 'Rule'`, f.other.ID); got != "Label Enter Leave" {
		t.Errorf("got the references %q", got)
	}
}

// The secret of a tracker is readable in an archive, because every server encrypts with a key of its own.
func TestSecretsOfLocationSources(t *testing.T) {
	f := start(t)
	f.anna.Post("/gps/sources", M{"type": "OWNTRACKS", "username": "phone", "password": "password", "connectionType": "HTTP", "payloadEncryptionSecret": "owntracks-secret"}).Want(201)
	sources := func(file []byte) string { return contents(t, file)["location-sources.json"] }
	first := f.export("/exports", M{"dataTypes": []string{"locationsources"}})
	if !strings.Contains(sources(first), `"payloadEncryptionSecret":"owntracks-secret"`) {
		t.Fatalf("got %s", sources(first))
	}
	if job := f.upload(f.other, first, "a.zip", "geopulse", nil); job["status"] != "completed" {
		t.Fatalf("got %v", job)
	}
	if saved := testkit.Value[string](f.b, `SELECT payload_encryption_secret_encrypted FROM gps_source_config WHERE user_id = $1`, f.other.ID); strings.Contains(saved, "owntracks") {
		t.Errorf("the secret is not encrypted: %s", saved)
	}
	f.anna = f.other
	if text := sources(f.export("/exports", M{"dataTypes": []string{"locationsources"}})); !strings.Contains(text, `"payloadEncryptionSecret":"owntracks-secret"`) {
		t.Errorf("got %s", text)
	}
}

// A day is enough for the largest file.
func TestTheTimeForAnImport(t *testing.T) {
	f := empty(t)
	for _, s := range testkit.JSON[[]M](f.b.Admin("admin").Get("/admin/settings/categories/import").Want(200)) {
		if s["key"] == "import.transaction-timeout-minutes" {
			if s["defaultValue"] != "1440" {
				t.Errorf("got %v", s)
			}
			return
		}
	}
	t.Error("there is no such setting")
}
