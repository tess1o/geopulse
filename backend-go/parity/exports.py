"""Exports the same recording on Java and Go and compares the downloaded files. Run with parity/stack.sh exports.py."""
import csv
import io
import json
import math
import re
import time
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET
import zipfile
from datetime import datetime, timedelta, timezone

from both import SIDES, at_once, compare, everywhere, query, user

START = "2025-08-06T08:00:00Z"
END = "2025-08-07T00:00:00Z"
POINTS = 24
OWNER = "export-owner"
TYPES = ["rawgps", "timeline", "datagaps", "favorites", "userinfo", "locationsources", "reversegeocodinglocation",
         "timelinelabels", "timelineedits", "tripworkspace", "notificationtemplates", "geofencing", "notes", "weathersamples", "mapmatching"]
FORMATS = {
    "geopulse": ("geopulse", "a.zip", {"dataTypes": TYPES}),
    "debug": ("debug", "debug.zip", {"latitudeShift": 0, "longitudeShift": 20}),
    "csv": ("csv", "a.csv", {}),
    "geojson": ("geojson", "a.geojson", {}),
    "owntracks-ocat": ("owntracks", "a.json", {"owntracksLayout": "ocat"}),
    "owntracks-legacy": ("owntracks", "a.json", {"owntracksLayout": "array"}),
    "gpx": ("gpx", "a.gpx", {}),
    "gpx-by-trip": ("gpx", "a.zip", {"gpxLayout": "zip-per-trip"}),
    "gpx-by-day": ("gpx", "a.zip", {"gpxLayout": "zip-per-day"}),
}


def request(side, token, method, path, body=None, headers=None):
    path = path if path.startswith("/api/v1/") else "/api/v1" + path
    req = urllib.request.Request(SIDES[side][0] + path, body, method=method,
                                 headers={"Cookie": "gp_session=" + token, **(headers or {})})
    try:
        with urllib.request.urlopen(req, timeout=60) as response:
            return response.status, response.read(), response.headers
    except urllib.error.HTTPError as err:
        return err.code, err.read(), err.headers


def unwrap(data):
    result = json.loads(data)
    return result.get("data", result) if isinstance(result, dict) else result


def api(side, token, method, path, body=None, expected=200):
    status, data, _ = request(side, token, method, path, json.dumps(body).encode() if body is not None else None,
                              {"Content-Type": "application/json"})
    if status != expected:
        raise RuntimeError(f"{side} {method} {path}: {status}, expected {expected}: {data[:500]!r}")
    return unwrap(data) if data else None


def wait(side, token, path, done, seconds=120):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = api(side, token, "GET", path)
        if done(result):
            return result
        time.sleep(.15)
    raise RuntimeError(f"{side} {path} did not finish: {result}")


def seed():
    token = user(OWNER)
    user("export-friend")
    everywhere(f"""
        INSERT INTO gps_points (user_id, timestamp, coordinates, accuracy, velocity, altitude, battery, source_type, device_id, telemetry, created_at)
        SELECT u.id, '{START}'::timestamptz + n * interval '5 minutes',
            st_setsrid(st_makepoint(30.5234567 + CASE WHEN n < 10 THEN 0 WHEN n < 15 THEN (n-9)*.004 ELSE .024 END,
                                    50.4501234 + CASE WHEN n < 10 THEN 0 WHEN n < 15 THEN (n-9)*.003 ELSE .018 END), 4326),
            CASE WHEN n % 4 = 0 THEN NULL ELSE 4.25 END, CASE WHEN n BETWEEN 10 AND 14 THEN 35.75 ELSE 0 END,
            CASE WHEN n % 3 = 0 THEN NULL ELSE 102.5 END, CASE WHEN n % 5 = 0 THEN NULL ELSE 81 END,
            'OWNTRACKS', CASE WHEN n < 15 THEN 'Phone alpha' ELSE 'Phone beta' END,
            CASE WHEN n % 2 = 0 THEN '{{"ignition":1,"batt_v":12.6}}'::jsonb END, '{START}'
        FROM users u CROSS JOIN generate_series(0, {POINTS - 1}) n WHERE u.full_name = '{OWNER}';
        CREATE TEMP TABLE me AS SELECT id, '{START}'::timestamptz AS at FROM users WHERE full_name = '{OWNER}';
        UPDATE users SET timezone = 'Europe/Kyiv', timeline_preferences = '{{"staypointRadiusMeters": 61, "staypointVelocityThreshold": 7.25, "useVelocityAccuracy": false, "tripDetectionAlgorithm": "single"}}' WHERE id = (SELECT id FROM me);
        INSERT INTO favorite_history (id, user_id) SELECT ('00000000-0000-0000-0000-00000000000' || n)::uuid, id FROM me, generate_series(1, 3) n;
        INSERT INTO favorite_locations (user_id, name, type, city, country, geometry, valid_from, valid_until, history_id)
        SELECT id, v.name, v.type, 'Kyiv', 'Ukraine', st_geomfromtext(v.shape, 4326), v.since::timestamptz, v.until::timestamptz, ('00000000-0000-0000-0000-00000000000' || v.history)::uuid FROM me, (VALUES
            ('Home, north', 'POINT', 'POINT(30.5234567 50.4501234)', NULL, NULL, 1), ('Old cafe', 'POINT', 'POINT(30.6 50.5)', NULL, '2020-01-01', 2), ('New shop', 'POINT', 'POINT(30.6 50.5)', '2020-01-01', NULL, 2),
            ('Garden "L"', 'AREA', 'POLYGON((30.7 50.6, 30.73 50.6, 30.73 50.61, 30.71 50.61, 30.71 50.63, 30.7 50.63, 30.7 50.6))', NULL, NULL, 3)) v(name, type, shape, since, until, history);
        INSERT INTO timeline_labels (id, user_id, name, start_time, end_time, source, is_active, color, show_as_preset, created_at, updated_at)
        SELECT 500, id, 'Holiday', at, '{END}', 'OWNTRACKS', true, '#123456', false, at, at FROM me;
        INSERT INTO trips (id, user_id, timeline_label_id, name, start_time, end_time, status, color, notes, created_at, updated_at)
        SELECT 500, id, 500, 'Holiday trip', at, '{END}'::timestamptz, 'COMPLETED', '#654321', 'Some notes', at, at FROM me UNION ALL SELECT 501, id, NULL, 'Some day', NULL, NULL, 'UNPLANNED', NULL, NULL, at, at FROM me;
        INSERT INTO trip_plan_items (trip_id, title, notes, latitude, longitude, planned_day, priority, order_index, is_visited, visit_confidence, visit_source, visited_at, manual_override_state, travel_mode, created_at, updated_at)
        SELECT 500, 'Museum', 'Closed on Mondays', 50.5, 30.6, '2025-08-06'::date, 'MUST', 0, true, 0.75, 'MANUAL', at, 'CONFIRMED', 'WALK', at, at FROM me UNION ALL SELECT 500, 'Somewhere', NULL, NULL, NULL, NULL, 'OPTIONAL', 1, false, NULL, NULL, NULL, NULL, NULL, at, at FROM me;
        INSERT INTO trip_collaborators (trip_id, collaborator_user_id, access_role, created_at, updated_at) SELECT 500, (SELECT id FROM users WHERE full_name = 'export-friend'), 'EDIT', at, at FROM me;
        INSERT INTO notification_templates (id, user_id, name, destination, title_template, body_template, default_for_enter, default_for_leave, enabled, send_in_app, external_routing_mode, apprise_config_key, apprise_tag, created_at, updated_at)
        SELECT 500, id, 'Entered', 'json://example.com', 'Title', 'Body', false, false, true, false, 'KEY_TAG', 'key', 'tag', at, at FROM me;
        INSERT INTO geofence_rules (id, owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds, enter_template_id, status, created_at, updated_at)
        SELECT 500, id, 'Fence', 51, 31, 50.9, 30.9, true, false, 60, 500, 'PAUSED', at, at FROM me;
        INSERT INTO geofence_rule_subjects (rule_id, subject_user_id, created_at) SELECT 500, (SELECT id FROM users WHERE full_name = 'export-friend'), at FROM me;
        INSERT INTO gps_source_config (id, user_id, source_type, username, password_hash, active, connection_type, filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed, enable_duplicate_detection, duplicate_detection_threshold_minutes, device_id)
        SELECT '00000000-0000-0000-0000-0000000000a1'::uuid, id, 'OWNTRACKS', 'phone', '$2a$10$abcdefghijklmnopqrstuv', true, 'HTTP', true, 50, 200, true, 3, 'ab' FROM me;
        INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location, location_source, anchor_type, created_at, updated_at)
        SELECT id, 'First note', E'A note in *both* databases\n"quoted" \\ and an emoji \U0001F600', 'A note', at, st_setsrid(st_makepoint(30.5234567, 50.4501234), 4326), 'EXPLICIT', 'TIMESTAMP', at, at FROM me
        UNION ALL SELECT id, NULL, 'No title', NULL, at + interval '1 hour', NULL, 'NONE', 'TIMESTAMP', at, at FROM me;
        INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, provider_latitude, latitude_bucket, longitude_bucket, observed_at, fetched_at, timezone, weather_code, temperature,
            humidity, wind_speed, raw_data, created_at, updated_at)
        SELECT id, 'OPEN_METEO', 'ONGOING', 50.45, 30.52, 50.4, 50.5, 30.5, at, at, 'Europe/Kyiv', 3, 21.5, 0.55, 12.25, '{{"hourly": [1, 2.5, null]}}', at, at FROM me;
        DROP TABLE me;
    """)

    def rebuild(side):
        job = api(side, token, "POST", "/timeline/jobs")
        ready = wait(side, token, "/timeline/jobs/" + job["jobId"], lambda j: j.get("terminal", False))
        if str(ready["status"]).upper() != "COMPLETED":
            raise RuntimeError(f"{side} did not build the fixture: {ready}")

    at_once(rebuild)
    # The addresses are from the local server in geocoder.py. Corrections come through the API.
    everywhere(f"""
        UPDATE reverse_geocoding_location SET created_at = '{START}', last_accessed_at = '{START}';
        INSERT INTO timeline_trip_path_matches (trip_id, user_id, provider, profile, config_hash, input_hash, status, attempts, next_attempt_at, completed_at, matched_segments_json, source, priority, created_at, updated_at)
        SELECT t.id, u.id, 'valhalla', 'auto', 'config', 'input', 'MATCHED', 1, '{START}', '{START}', '[[[50.45,30.52],[50.46,30.54]]]', 'ON_DEMAND', 100, '{START}', '{START}' FROM timeline_trips t JOIN users u ON u.id = t.user_id WHERE u.full_name = '{OWNER}';
    """)

    def correct(side):
        rows = [json.loads(row) for row in query(side, f"""SELECT jsonb_build_object('op', 'SET_LABEL', 'anchorStart', timestamp, 'anchorEnd', timestamp + make_interval(secs => stay_duration),
                'payload', jsonb_build_object('visitName', 'Breakfast')) FROM timeline_stays s JOIN users u ON u.id = s.user_id WHERE u.full_name = '{OWNER}' ORDER BY timestamp LIMIT 1""")]
        rows += [json.loads(row) for row in query(side, f"""SELECT jsonb_build_object('op', 'SET_TRIP_TYPE', 'anchorStart', timestamp, 'anchorEnd', timestamp + make_interval(secs => trip_duration),
                'payload', jsonb_build_object('movementType', 'TRAIN')) FROM timeline_trips t JOIN users u ON u.id = t.user_id WHERE u.full_name = '{OWNER}' ORDER BY timestamp LIMIT 1""")]
        if len(rows) != 2:
            raise RuntimeError(f"{side} has no stay and trip to correct")
        for row in rows:
            status, data, _ = request(side, token, "POST", "/timeline/corrections", json.dumps(row).encode(), {"Content-Type": "application/json"})
            if status >= 300:
                raise RuntimeError(f"{side} refused a correction: {status} {data[:300]!r}")
            wait(side, token, "/users/me", lambda _: query(side, "SELECT count(*) FROM timeline_rebuild_requests")[0] == "0")

    at_once(correct)
    everywhere(f"UPDATE timeline_edits SET created_at = '{START}', updated_at = '{START}', group_id = ('00000000-0000-0000-0000-0000000000' || lpad(seq::text, 2, '0'))::uuid")
    return token


def download(side, token, key):
    kind, _, options = FORMATS[key]
    endpoint = "/exports/debug" if kind == "debug" else "/exports"
    body = {"startTime": START, "endTime": END, **options}
    if kind != "debug":
        body["format"] = kind
    created = api(side, token, "POST", endpoint, body)
    path = "/exports/" + created["exportJobId"]
    ready = wait(side, token, path, lambda j: j["status"] in ("completed", "failed"))
    if ready["status"] != "completed" or ready["progress"] != 100:
        raise RuntimeError(f"{side} {key} export failed: {ready}")
    status, data, _ = request(side, token, "GET", ready["downloadUrl"])
    if status != 200 or not data:
        raise RuntimeError(f"{side} {key} download returned {status}: {data[:500]!r}")
    api(side, token, "DELETE", path, expected=204)
    return data


VOLATILE = {"exportJobId", "exportDate", "export_date", "lastAccessedAt", "last_accessed_at", "fileSizeBytes"}


def clean(value):
    if isinstance(value, dict):
        return {k: clean(v) for k, v in value.items() if k not in VOLATILE and v is not None}
    if isinstance(value, list):
        return [clean(v) for v in value]
    if isinstance(value, str) and re.match(r"^\d{4}-\d\d-\d\dT", value):
        t = datetime.fromisoformat(value)
        return "now" if abs(t - datetime.now(timezone.utc)) < timedelta(hours=2) else t.isoformat()  # the last gap goes on
    return value


def gpx(data):
    root = ET.fromstring(data)
    for node in root.iter():
        node.tag = node.tag.partition("}")[2] or node.tag

    def element(node):
        text = (node.text or "").strip()
        attributes = {key: float(value) if key in ("lat", "lon") else value for key, value in node.attrib.items()}
        # In the files of a ZIP, Java writes all points three times, also as allTrackPoints and validTrackPoints, which GPX does not have, and empty elements (finding 35).
        children = [element(child) for child in node if child.tag not in ("allTrackPoints", "validTrackPoints")]
        return node.tag, attributes, clean(text), [c for c in children if c[1] or c[2] or c[3]]

    # The schema wants the waypoints first. Go does that, Java does not.
    locations = [element(child) for tag in ("wpt", "rte", "trk") for child in root if child.tag == tag]
    return locations, sum(1 for child in root.iter() if child.tag in {"wpt", "trkpt", "rtept"})


def parsed(kind, data):
    if zipfile.is_zipfile(io.BytesIO(data)):
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            entries = [entry for entry in archive.namelist() if not entry.endswith("/")]
            if kind == "gpx":
                files = [gpx(archive.read(entry)) for entry in entries]
                return sorted((content for content, _ in files), key=lambda row: json.dumps(row, sort_keys=True)), sum(n for _, n in files), len(entries)
            files = {entry: clean(json.loads(archive.read(entry))) for entry in entries if entry.endswith(".json")}
            for entry in entries:
                if entry not in files:
                    files[entry] = archive.read(entry).decode().splitlines()
            points = files.get("raw-gps-data.json", {}).get("points", []) if kind == "geopulse" else files.get("gps_data.json", [])
            if isinstance(points, dict):
                points = points.get("locations", [])
            return files, len(points), len(entries)
    if kind == "gpx":
        content, points = gpx(data)
        return content, points, 1
    if kind == "csv":
        rows = [clean(row) for row in csv.DictReader(io.StringIO(data.decode()))]
        for row in rows:
            if row.get("telemetry"):
                row["telemetry"] = json.loads(row["telemetry"])
            for name in ("latitude", "longitude", "accuracy", "velocity", "altitude", "battery"):
                if row.get(name):
                    row[name] = float(row[name])
        return rows, len(rows), 1
    output = clean(json.loads(data))
    rows = output.get("features", output.get("locations", [])) if isinstance(output, dict) else output
    return output, len(rows), 1


def expected(kind, answers):
    """Takes out what is different on purpose, after checking it."""
    java, go = answers["java"][0], answers["go"][0]
    if kind == "geopulse":
        kept = go.pop("raw-gps-telemetry.json")["points"]  # Java loses it
        if len(kept) != POINTS // 2 or any(p["telemetry"] != {"ignition": 1, "batt_v": 12.6} for p in kept):
            raise RuntimeError(f"go exported other telemetry: {kept[:3]}")
    if kind == "debug":  # Java tells names and places in corrections and labels (finding 16)
        text = json.dumps(go)
        if any(secret in text for secret in ("Breakfast", "Home, north", "30.52345")):
            raise RuntimeError("the debug export of go tells a name or a place")
        for files in (java, go):
            for stay in files["timeline.json"]["stays"]:
                stay.pop("visitName", None)
            for edit in files["timeline_edits.json"]["edits"]:
                for name in ("locationName", "longitude", "startLongitude", "endLongitude"):
                    edit["beforeValues"].pop(name, None)


def same_number(a, b):
    return type(a) in (int, float) and type(b) in (int, float) and math.isclose(a, b, rel_tol=1e-8, abs_tol=1e-7)


def main():
    token = seed()
    files = points = entries = failed = 0
    for key, (kind, _, _) in FORMATS.items():
        try:
            answers = at_once(lambda side: parsed(kind, download(side, token, key)))
            for side, (_, count, n) in answers.items():
                minimum = POINTS if kind != "gpx" else POINTS // 2
                if n == 0 or count < minimum:
                    raise RuntimeError(f"{side} {key}: only {count} GPS records in {n} entries, need {minimum}")
                print(f"{side:4} {key:17} {count:3} GPS records, {n:2} entries")
                files, points, entries = files + 1, points + count, entries + n
            expected(kind, answers)
            differences = compare(answers["java"][0], answers["go"][0], key, same_number)
            if differences:
                failed += 1
                print(f"{len(differences)} differences in {key}:", *differences[:10], sep="\n  ")
        except (ValueError, KeyError, RuntimeError, ET.ParseError, zipfile.BadZipFile) as err:
            failed += 1
            print(f"{key}: {err}")
    print(f"Compared {files} exports, {entries} entries, {points} GPS records. {failed} format comparisons failed.")
    return failed != 0 or files != 2 * len(FORMATS) or entries < 32 or points < 16 * POINTS


if __name__ == "__main__":
    raise SystemExit(main())
