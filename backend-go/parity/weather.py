"""Compare the weather with Java: which targets are made, what is stored, what happens after failures, and what administrators see: weather.py [seed]"""
import json
import random
import re
import sys
import time
from datetime import datetime, timedelta, timezone

from both import PORT, SIDES, Comparison, at_once, everywhere, query, user

FAKES = PORT + 99


class WeatherComparison(Comparison):
    def clean(self, value, key=None):
        if key == "id":
            return "ROW"
        if key == "lastErrorCode" and value in ("PROVIDER_UNAVAILABLE", "HTTP_500"):
            return "FAILED"  # the HTTP client of Java makes its own error of each status
        if key in ("reason", "fetchBlockedReason", "lastErrorMessage", "message", "lastError", "url", "trigger"):  # in other words, and with the address of the server
            return "TEXT" if value else None
        return super().clean(value, key)


c = WeatherComparison({"Resource not found", "Times must use ISO-8601 format"}, lambda a, b: isinstance(a, float) and isinstance(b, float) and abs(a - b) < 1e-9 or a is None and b is False or b is None and a is False or a == {"fields": "startTime,endTime"} and b is None)
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
for name in ("admin", "anna", "ben"):
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
everywhere("UPDATE users SET role = 'ADMIN' WHERE full_name = 'admin'")
START = datetime.now(timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0) - timedelta(days=400)


def put(key, value, kind="STRING"):
    for side, host in (("java", "host.docker.internal"), ("go", "127.0.0.1")):
        text = value.replace("HOST", host)
        query(side, f"""INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('{key}', '{text}', '{kind}', 'weather', now())
            ON CONFLICT (key) DO UPDATE SET value = excluded.value""")


second = rnd.random() < .7
for key, value, kind in (("enabled", "true", "BOOLEAN"), ("backfill.enabled", "true", "BOOLEAN"), ("ongoing.enabled", "false", "BOOLEAN"), ("open-meteo.forecast-url", f"http://HOST:{FAKES}/weather", "STRING"),
                         ("open-meteo.archive-url", f"http://HOST:{FAKES}/weather/", "STRING"), ("pirate.enabled", str(second).lower(), "BOOLEAN"), ("pirate.base-url", f"http://HOST:{FAKES}/weather", "STRING"),
                         ("pirate.time-machine-url", f"http://HOST:{FAKES}/weather", "STRING"), ("secondary-provider", "PIRATE_WEATHER", "STRING"),
                         ("coordinate-precision", str(rnd.choice([1, 2, 3])), "INTEGER")):
    put("weather." + key, value, kind)

# A timeline of a year, with stays that last for months and trips over the sea without points
rows, minute = [], 0
while minute < 380 * 1440:
    lat, lon = round(rnd.uniform(-60, 60), 5), round(rnd.uniform(-179, 179), 5)
    length = rnd.choice([1, 30, 119, 120, 121, 300, 1439, 1440, 3000, 100000])
    rows.append(f"('stay', {minute}, {length * 60}, {lat}, {lon}, {lat}, {lon})")
    minute += length + rnd.choice([0, 0, 700])
    length = rnd.choice([0, 20, 125, 700, 2600])
    lat2, lon2 = lat + rnd.uniform(-5, 5), lon + rnd.uniform(-.9, .9)
    rows.append(f"('trip', {minute}, {length * 60}, {lat}, {lon}, {lat2:.5f}, {lon2:.5f})")
    minute += length
for who in ("anna", "ben"):
    everywhere(f"""CREATE TEMP TABLE e AS SELECT u.id AS user_id, v.* FROM users u, (VALUES {",".join(rows if who == "anna" else rows[:40])}) v(kind, m, seconds, lat, lon, lat2, lon2) WHERE u.full_name = '{who}';
        INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
            SELECT user_id, '{START.isoformat()}'::timestamptz + m * interval '1 minute', seconds, 'x', st_setsrid(st_makepoint(lon, lat), 4326), now(), now() FROM e WHERE kind = 'stay';
        INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
            SELECT user_id, '{START.isoformat()}'::timestamptz + m * interval '1 minute', seconds, 5, st_setsrid(st_makepoint(lon, lat), 4326), st_setsrid(st_makepoint(lon2, lat2), 4326), 'CAR', now(), now() FROM e WHERE kind = 'trip';
        INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, source_type, created_at)
            SELECT user_id, 'x', st_setsrid(st_makepoint(lon + n * .013, lat + n * .017), 4326), '{START.isoformat()}'::timestamptz + (m + n * 47) * interval '1 minute', 'OWNTRACKS', now()
            FROM e, generate_series(0, 9) n WHERE kind = 'trip' AND m % 3 > 0 AND n * 47 * 60 <= seconds; DROP TABLE e""")


def admin(method, path, body=None):
    return c.both(method, path, body, {"Cookie": "gp_session={admin}"})


def rest():
    def wait(side):
        for _ in range(1200):
            _, body, *_ = c.send(side, "GET", "/admin/weather/status", None, {"Cookie": "gp_session={admin}"}, None)
            if not body["processing"]["running"]:
                return
            time.sleep(.05)
        raise RuntimeError(f"the worker of {side} does not rest")
    at_once(wait)


def state(side):
    return query(side, """SELECT concat_ws('|', 'target', u.full_name, provider, target_at, round(latitude_bucket::numeric, 3), round(longitude_bucket::numeric, 3), source, priority, status, attempts,
            CASE WHEN next_attempt_at > now() + interval '1 minute' THEN 'LATER' END) FROM weather_sample_targets JOIN users u ON u.id = user_id
        UNION ALL SELECT concat_ws('|', 'sample', u.full_name, provider, source, observed_at, round(requested_latitude::numeric, 4), round(requested_longitude::numeric, 4), provider_latitude, round(latitude_bucket::numeric, 3), weather_samples.timezone,
            weather_code, temperature, round(humidity::numeric, 6), rain, snowfall, round(cloud_cover::numeric, 6), pressure) FROM weather_samples JOIN users u ON u.id = user_id
        UNION ALL SELECT concat_ws('|', 'range', u.full_name, range_start, cursor_at, range_end) FROM weather_backfill_reconciliations JOIN users u ON u.id = user_id
        UNION ALL SELECT concat_ws('|', 'health', provider_key, status, replace(last_error_code, 'HTTP_500', 'PROVIDER_UNAVAILABLE'), failure_count, round(extract(epoch FROM circuit_open_until - now()) / 300)) FROM external_integration_health
        UNION ALL SELECT concat_ws('|', 'usage', request_count, ongoing_request_count, backfill_request_count) FROM weather_daily_request_usage""")


def both(what):
    rest()
    if "-v" in sys.argv:
        print(what, admin("GET", "/admin/weather/status"))
    admin("GET", "/admin/weather/status")
    c.state(what, state)


admin("POST", "/admin/weather/process-now")
both("the start")
for body in ({}, {"startTime": None, "endTime": None}, {"startTime": START.isoformat(), "endTime": START.isoformat()}, {"startTime": "x", "endTime": "y"}, {"userId": "x"},
             {"userId": "00000000-0000-0000-0000-000000000001", "startTime": "2020-01-01T00:00:00Z", "endTime": "2021-01-01T00:00:00Z"}):
    admin("POST", "/admin/weather/backfill", body)
for method, path in (("POST", "/admin/weather/backfill"), ("GET", "/admin/weather/status"), ("POST", "/admin/weather/process-now"), ("POST", "/admin/settings/weather/connection-tests")):
    c.both(method, path, {} if method == "POST" else None, {"Cookie": "gp_session={anna}"})
    c.both(method, path, {} if method == "POST" else None)
for _ in range(4):  # parts of the history, with a server that fails in some places
    day = rnd.randrange(-30, 380)
    period = {"startTime": (START + timedelta(days=day)).isoformat().replace("+00:00", "Z"), "endTime": (START + timedelta(days=day + rnd.choice([1, 20, 200]))).isoformat().replace("+00:00", "Z")}
    # One user at a time, because the order of several is any in Java, and it matters when the server fails
    period["userId"] = query("java", f"SELECT id FROM users WHERE full_name = '{rnd.choice(['anna', 'anna', 'ben'])}'")[0]
    answer = admin("POST", "/admin/weather/backfill", period)
    if "-v" in sys.argv:
        print(period, answer, query("go", "SELECT count(*), min(timestamp), max(timestamp) FROM timeline_stays"))
    both(period)
    everywhere("UPDATE external_integration_health SET circuit_open_until = now(), next_probe_at = now(); UPDATE weather_sample_targets SET next_attempt_at = now()")
    admin("POST", "/admin/weather/process-now")
    both("once more")
for q in ("", "?from=2020-01-01T00:00:00Z&to=2030-01-01T00:00:00Z&minLat=0&maxLat=90", "?minLat=10&maxLat=-10&minLon=-50&maxLon=50", "?from=x", "?from=2026-01-01T00:00:00Z&to=2025-01-01T00:00:00Z", "?minLat=x"):
    c.both("GET", "/weather/samples" + q, headers={"Cookie": "gp_session={anna}"})
c.both("GET", "/weather/status", headers={"Cookie": "gp_session={anna}"})
admin("POST", "/admin/settings/weather/connection-tests")
c.state("the test", state)
assert query("go", "SELECT count(*) > 20 FROM weather_samples") == ["t"], "there is hardly any weather, so nothing was compared"
print(query("go", """SELECT concat_ws(', ', (SELECT string_agg(n || ' ' || status, ', ') FROM (SELECT status, count(*) AS n FROM weather_sample_targets GROUP BY 1) t),
    (SELECT string_agg(n || ' samples of ' || provider, ', ') FROM (SELECT provider, count(*) AS n FROM weather_samples GROUP BY 1) s), (SELECT string_agg(provider_key || ' is ' || status, ', ') FROM external_integration_health))""")[0])
c.finish()
