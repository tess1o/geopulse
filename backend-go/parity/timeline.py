"""Compare timeline reads, user activity, explanations and map-point lookups with Java."""
import math
import random
import sys
from datetime import datetime, timedelta, timezone
from urllib.parse import urlencode

from both import SIDES, Comparison, everywhere, query, user

class TimelineComparison(Comparison):
    def clean(self, value, key=None):
        if isinstance(value, dict) and "generatedAt" in value and "lastPoint" in value:
            now = datetime.fromisoformat(value["generatedAt"])
            for field in ("lastPoint", "stay", "trip", "dataGap"):
                if item := value.get(field):
                    at, duration = ("timestamp", "ageSeconds") if field == "lastPoint" else ("since", "durationSeconds")
                    elapsed = max(0, int((now - datetime.fromisoformat(item[at])).total_seconds()))
                    if item[duration] == elapsed:
                        item[duration] = "ELAPSED"
        return super().clean(value, key)


c = TimelineComparison({"Invalid value for latitude", "Invalid value for longitude"},
               lambda a, b: isinstance(a, float) and isinstance(b, (float, int)) and math.isclose(a, b, abs_tol=1e-7, rel_tol=1e-9))
users = {name: user(name) for name in ("owner", "friend", "other")}
for side in SIDES:
    c.saved[side].update(users)
    for name in users:
        c.saved[side][name + "_id"] = query(side, f"SELECT id FROM users WHERE full_name = '{name}'")[0]


def both(path, who="owner"):
    return c.both("GET", path, headers={"Cookie": "gp_session={" + who + "}"})


today = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(minutes=2)
everywhere(f"""
    UPDATE users SET timezone = 'Europe/Kyiv';
    INSERT INTO user_friends (user_id, friend_id, created_at)
    SELECT a.id, b.id, now() FROM users a, users b WHERE a.full_name IN ('owner', 'friend') AND b.full_name IN ('owner', 'friend') AND a.id <> b.id;
    INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location, created_at, updated_at)
    SELECT a.id, b.id, true, false, now(), now() FROM users a, users b WHERE a.full_name = 'friend' AND b.full_name = 'owner';
    INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES
        (1, 'Kyiv', 50.45, 30.52, 'UA', 'Europe/Kyiv'), (2, 'Paris', 48.85, 2.35, 'FR', 'Europe/Paris'),
        (3, 'Warsaw', 52.23, 21.01, 'PL', 'Europe/Warsaw');
    INSERT INTO favorite_locations (id, user_id, name, type, geometry, valid_from)
    SELECT 99, id, 'Park', 'AREA', st_makeenvelope(30.51, 50.44, 30.53, 50.46, 4326), '2026-01-01' FROM users WHERE full_name = 'owner';
    INSERT INTO timeline_stays (id, user_id, timestamp, stay_duration, location, location_name, explanation, created_at, last_updated)
    SELECT 100 + n, id, '2026-02-01'::timestamptz + n * interval '1 day', 600, st_setsrid(st_makepoint(30.52 + n/10000.0, 50.45), 4326),
        'Kyiv ' || n, '{{"start":{{"code":"FIRST_POINT"}},"end":{{"code":"MOVED_AWAY","params":{{"radiusMeters":55}}}}}}', now(), now()
    FROM users, generate_series(1, 6) n WHERE full_name = 'owner';
    INSERT INTO timeline_trips (id, user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
    SELECT 201, id, '2026-02-02T00:10:00Z', 600, 1000, st_setsrid(st_makepoint(30.52, 50.45), 4326),
        st_setsrid(st_makepoint(21.01, 52.23), 4326), 'CAR', now(), now() FROM users WHERE full_name = 'owner';
    INSERT INTO timeline_data_gaps (id, user_id, start_time, end_time, duration_seconds, created_at)
    SELECT 301, id, '2026-02-02T00:20:00Z', '2026-02-03T00:00:00Z', 85200, now() FROM users WHERE full_name = 'owner';
    INSERT INTO gps_points (user_id, timestamp, coordinates, accuracy, velocity, created_at, source_type)
    SELECT id, '2026-02-02'::timestamptz + n * interval '1 minute', st_setsrid(st_makepoint(30.52 + n/10000.0, 50.45), 4326),
        CASE WHEN n = 4 THEN 200 ELSE 5 END, 0, now(), 'MANUAL'
    FROM users, generate_series(-5, 13) n WHERE full_name = 'owner';
    INSERT INTO gps_points (user_id, timestamp, coordinates, accuracy, created_at, source_type)
    SELECT id, '{today.isoformat()}', st_setsrid(st_makepoint(21.01, 52.23), 4326), 5, now(), 'MANUAL' FROM users WHERE full_name = 'friend';
""")

day = "from=2026-02-01T00:00:00Z&to=2026-02-08T00:00:00Z"
for who in users:
    for url in (f"/timeline?{day}", f"/timeline?{day}&includeLocationTimezones=true", f"/timeline/count?{day}",
                f"/timeline/multi-user?{day}", f"/timeline/multi-user?{day}&userIds={{owner_id}}%2C{{friend_id}}",
                "/users/me/status", "/timeline/stays/101/explanation", "/timeline/trips/201/explanation", "/timeline/data-gaps/301/explanation"):
        both(url, who)
for args in ("", "latitude=0", "longitude=0", "latitude=91&longitude=1", "latitude=x&longitude=1",
             "latitude=50.45&longitude=30.52", "latitude=50.46&longitude=30.53&includeLocationTimezones=true",
             "latitude=52.23&longitude=21.01&includeLocationTimezones=true"):
    both("/timeline/location-lookup?" + args)
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
for _ in range(30):
    lat = 50.45 + rnd.uniform(-.02, .02)
    lon = 30.52 + rnd.uniform(-.02, .02)
    both("/timeline/location-lookup?" + urlencode({"latitude": lat, "longitude": lon, "includeLocationTimezones": "true"}))
c.finish()
