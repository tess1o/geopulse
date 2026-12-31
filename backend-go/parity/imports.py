"""Cross-imports files from both backends and compares what was saved. Run with parity/stack.sh imports.py."""
import io
import json
import uuid
import zipfile
from datetime import datetime

from both import SIDES, at_once, compare, everywhere, query, user
from exports import END, FORMATS, POINTS, START, download, request, same_number, seed, unwrap, wait


def upload(side, token, name, kind, content, options=None, seconds=120):
    path = "/debug-imports" if kind == "debug" else "/imports"
    status, _, headers = request(side, token, "GET", "/users/me")
    csrf = next((c.split(";", 1)[0].partition("=")[2] for c in headers.get_all("Set-Cookie", []) if c.startswith("csrf-token=")), "")
    if status != 200 or not csrf:
        raise RuntimeError(f"{side} did not issue the CSRF token for import: {status}")
    boundary = uuid.uuid4().hex

    def form_field(key, value):
        return f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode()

    data = b"" if kind == "debug" else form_field("format", kind)
    if options is not None:
        data += form_field("options", json.dumps(options))
    data += (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{name}"\r\n'
             "Content-Type: application/octet-stream\r\n\r\n").encode() + content + f"\r\n--{boundary}--\r\n".encode()
    headers = {"Content-Type": "multipart/form-data; boundary=" + boundary, "X-CSRF-Token": csrf,
               "Cookie": f"gp_session={token}; csrf-token={csrf}"}
    status, answer, _ = request(side, token, "POST", path, data, headers)
    result = unwrap(answer)
    if status < 200 or status >= 300:
        return status, result
    identifier = result.get("job", result)["importJobId"]
    result = wait(side, token, path + "/" + identifier, lambda res: res.get("job", res)["status"] in ("completed", "failed"), seconds)
    return status, result


def gps(side, name, ids=False):
    identity = "p.id," if ids else ""
    raw = query(side, f"""SELECT jsonb_build_array({identity} p.timestamp, round(st_y(p.coordinates)::numeric, 7), round(st_x(p.coordinates)::numeric, 7),
            p.accuracy, p.velocity, p.altitude, p.battery, p.source_type, p.device_id, nullif(p.telemetry, '{{}}'))
        FROM gps_points p JOIN users u ON u.id = p.user_id WHERE u.full_name = '{name}' ORDER BY p.timestamp, st_x(p.coordinates), st_y(p.coordinates)""")
    return [json.loads(row) for row in raw]


# Tables of an archive, the rows of a user, and the columns that are not compared, because each side has its own.
IDS = "id user_id owner_user_id created_at updated_at".split()
TABLES = [
    ("favorite_locations", "user_id", "history_id merge_impact"), ("timeline_labels", "user_id", ""), ("trips", "user_id", "timeline_label_id"), ("notification_templates", "user_id", ""),
    ("geofence_rules", "owner_user_id", "enter_template_id leave_template_id"), ("timeline_notes", "user_id", "stay_id trip_id"), ("weather_samples", "user_id", ""),
    ("reverse_geocoding_location", "user_id", "last_accessed_at"), ("gps_source_config", "user_id", "payload_encryption_secret_encrypted"),
    ("timeline_edits", "user_id", "group_id superseded_by place_favorite_id place_geocoding_id payload"),
]
OTHERS = [
    ("trip_plan_items", "trip_id IN (SELECT id FROM trips WHERE user_id = (SELECT id FROM owner))", "trip_id"),
    ("trip_collaborators", "trip_id IN (SELECT id FROM trips WHERE user_id = (SELECT id FROM owner))", "trip_id"),
    ("geofence_rule_subjects", "rule_id IN (SELECT id FROM geofence_rules WHERE owner_user_id = (SELECT id FROM owner))", "rule_id"),
]


def native_state(side, name):
    parts = []
    for table, where, ignored in [(t, f"{column} = (SELECT id FROM owner)", i) for t, column, i in TABLES] + OTHERS:
        columns = ",".join(IDS + ignored.split())
        parts.append(f"SELECT jsonb_build_array('{table}', jsonb_strip_nulls(to_jsonb(t) - '{{{columns}}}'::text[])) AS item FROM {table} t WHERE {where}")
    parts.append("SELECT jsonb_build_array('preferences', timeline_preferences) FROM users WHERE id = (SELECT id FROM owner)")
    parts.append("SELECT jsonb_build_array('payload', jsonb_strip_nulls(payload - '{favoriteId,geocodingId}'::text[])) FROM timeline_edits WHERE user_id = (SELECT id FROM owner)")
    parts.append("""SELECT jsonb_build_array('references', l.name, e.name) FROM trips t JOIN timeline_labels l ON l.id = t.timeline_label_id AND l.user_id = t.user_id
        JOIN geofence_rules r ON r.owner_user_id = t.user_id JOIN notification_templates e ON e.id = r.enter_template_id AND e.user_id = t.user_id WHERE t.user_id = (SELECT id FROM owner)""")
    parts.append("""SELECT jsonb_build_array('history', string_agg(name, '+' ORDER BY name)) FROM favorite_locations WHERE user_id = (SELECT id FROM owner) GROUP BY history_id""")
    parts.append("""SELECT jsonb_build_array('stay', timestamp, stay_duration, location_name, visit_name) FROM timeline_stays WHERE user_id = (SELECT id FROM owner)""")
    parts.append("""SELECT jsonb_build_array('trip', timestamp, trip_duration, movement_type, distance_meters) FROM timeline_trips WHERE user_id = (SELECT id FROM owner)""")
    # A row is in one line, whatever is in it.
    rows = query(side, f"WITH owner AS (SELECT id FROM users WHERE full_name = '{name}') " + " UNION ALL ".join(parts) + " ORDER BY item")
    return [json.loads(row) for row in rows]


def expected(kind, state):
    """Takes out what is different on purpose, after checking it."""
    java, go = state["java"], state["go"]
    if kind in ("csv", "geopulse"):  # java ignores this column, and has the telemetry in no archive
        exporter_has_it = kind == "csv"
        kept = sum(row[9] == {"ignition": 1, "batt_v": 12.6} for row in go[0])
        if kept != (POINTS // 2 if exporter_has_it else 0) or any(row[9] for row in java[0]):  # here go has the archive of java
            raise RuntimeError(f"{kind}: {kept} points in go have their telemetry")
        for row in go[0] + java[0]:
            row[9] = None
    if kind == "gpx":  # a waypoint and a point of the track are one point, whichever comes first in the file
        for row in go[0] + java[0]:
            if row[8] not in ("gpx-import", "gpx-waypoint-import"):
                raise RuntimeError(f"unknown device {row[8]}")
            row[8] = None
    if kind in ("debug", "geopulse"):
        # Exports of java tell names and places in corrections (finding 16). It writes times as numbers, and asks for addresses that it has just imported (finding 38).
        for rows in (go[1], java[1]):
            for row in rows:
                if row[0] == "timeline_edits":
                    before = row[1]["before_values"]
                    for name in ("start", "end"):
                        before[name] = before[name] if isinstance(before[name], (int, float)) else datetime.fromisoformat(before[name]).timestamp()
                    for name in ("locationName", "longitude", "startLongitude", "endLongitude") if kind == "debug" else ():
                        before.pop(name, None)
                if kind == "debug" and row[0] == "stay" and row[3] in ("Kyiv, Ukraine", "Place 1"):
                    row[3] = "an address"
    return java, go


def zipped(files):
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as archive:
        for name, contents in files.items():
            archive.writestr(name, contents if isinstance(contents, str) else json.dumps(contents))
    return buffer.getvalue()


def refused(result):
    status, body = result
    return status in (400, 422) or 200 <= status < 300 and body.get("job", body)["status"] == "failed"


def rollback():
    name = "parity-rollback"
    token = user(name)
    everywhere(f"""INSERT INTO gps_points (user_id, timestamp, coordinates, device_id, source_type, created_at)
        SELECT id, '{START}'::timestamptz + n * interval '1 minute', st_setsrid(st_makepoint(21.5 + n * .01, 45.5), 4326), 'previous', 'OWNTRACKS', '{START}'
        FROM users CROSS JOIN generate_series(0, 3) n WHERE full_name = '{name}'""")
    files = {
        "metadata.json": {"version": "1.2", "format": "geopulse", "dataTypes": ["rawgps", "favorites", "userinfo", "reversegeocodinglocation"]},
        "reverse-geocoding.json": {"locations": [{"id": 1, "requestLatitude": 12, "requestLongitude": 23,
                                                    "displayName": "Imported cache entry", "providerName": "nominatim"}]},
        "favorites.json": {"points": [{"id": 1, "name": "Uncommitted favorite", "latitude": 12, "longitude": 23}], "areas": []},
        "raw-gps-data.json": {"points": [{"timestamp": START, "latitude": 12, "longitude": 23},
                                         {"timestamp": END, "latitude": 13, "longitude": 24}]},
        "user-info.json": '{"dataType":"userinfo","user":',
    }
    corrupted = zipped(files)
    failures = (
        ("not a ZIP", "bad.zip", "geopulse", b"not a ZIP archive"),
        ("truncated ZIP", "truncated.zip", "geopulse", corrupted[:-17]),
        ("wrong archive", "missing-metadata.zip", "geopulse", zipped({"foreign.json": {}})),
        ("wrong CSV", "bad.csv", "csv", b"lat,lon\n12,23\n"),
        ("truncated OwnTracks", "bad.json", "owntracks", b'[{"_type":"location","lat":12,"lon":23,"tst":1754467200},'),
        ("wrong declared format", "wrong.txt", "geojson", b'{"type":"FeatureCollection","features":[]}'),
        ("late failure after clearing", "rollback.zip", "geopulse", corrupted),
    )

    def check(side):
        failures_seen = problems = 0
        original = gps(side, name, ids=True)
        if len(original) != 4:
            raise RuntimeError(f"{side} rollback fixture has {len(original)} points, expected 4")
        for label, filename, kind, payload in failures:
            result = upload(side, token, filename, kind, payload, {"clearDataBeforeImport": True})
            if refused(result):
                failures_seen += 1
            else:
                problems += 1
                print(f"{side} accepted {label}: {result}")
            if gps(side, name, ids=True) != original:
                problems += 1
                print(f"{side} changed original GPS data after {label}")
        state = native_state(side, name)
        if [row for row in state if row != ["preferences", None]] != [state[-1]] or state[-1][0] != "reverse_geocoding_location" or state[-1][1]["display_name"] != "Imported cache entry":
            problems += 1
            print(f"{side} has unexpected state after the rollback: {state}")
        print(f"{side}: {failures_seen}/{len(failures)} failed as expected, {len(original)} original GPS rows checked after each attempt")
        return failures_seen, problems

    return at_once(check)


def main():
    token = seed()
    imported = points = extras = failed = 0
    for key, (kind, filename, _) in FORMATS.items():
        name = "parity-import-" + key
        destination = user(name)
        try:
            exports = at_once(lambda side: download(side, token, key))

            def transfer(side):
                other = "go" if side == "java" else "java"
                result = upload(side, destination, filename, kind, exports[other])
                status, body = result
                job = body.get("job", body)
                if status != 200 or job.get("status") != "completed":
                    raise RuntimeError(f"{other} -> {side} {key} did not import: {result}")
                return gps(side, name), native_state(side, name)

            if key == "geopulse":  # java reuses the ID of a source and fails when somebody on the same server has it (finding 36)
                everywhere("CREATE TABLE IF NOT EXISTS kept AS SELECT * FROM gps_source_config; DELETE FROM gps_source_config")
            state = at_once(transfer)
            for side, (rows, other) in state.items():
                minimum = POINTS if kind != "gpx" else POINTS // 2
                if len(rows) < minimum or kind == "geopulse" and len({row[0] for row in other}) < 19:
                    raise RuntimeError(f"{side} received too little {key} data: {len(rows)} GPS rows, {len(other)} other rows")
                print(f"{key:17} into {side:4}: {len(rows):3} GPS rows and {len(other)} other rows")
                imported, points, extras = imported + 1, points + len(rows), extras + len(other)
            expected(kind, state)
            differences = compare(state["java"], state["go"], key, same_number)
            if differences:
                failed += 1
                print(f"{len(differences)} differences in the database after {key}:", *differences[:10], sep="\n  ")
        except (ValueError, KeyError, RuntimeError, zipfile.BadZipFile) as err:
            failed += 1
            print(f"{key}: {err}")
    rolled = rollback()
    refusals = sum(count for count, _ in rolled.values())
    errors = failed + sum(problems for _, problems in rolled.values())
    print(f"Compared {imported} cross-imports, {points} GPS rows, {extras} other rows and {refusals} invalid uploads. {errors} comparisons failed.")
    return errors != 0 or imported != 2 * len(FORMATS) or points < 16 * POINTS or extras < 8 or refusals != 14


if __name__ == "__main__":
    raise SystemExit(main())
