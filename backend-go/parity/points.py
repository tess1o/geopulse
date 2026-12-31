"""Compares what users see and change of their points. Arguments: seed, random steps."""
import random
import sys
import time
from datetime import datetime, timezone
from urllib.parse import quote

from both import SIDES, Comparison, call, everywhere, query, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "120"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
sessions = {name: user(name) for name in ("owner", "other", "empty")}
signed_in = {"Cookie": "gp_session=" + sessions["owner"]}
c = Comparison({"Sort order must be 'asc' or 'desc'", "Invalid date/time format", "GPS point not found", "HTTP 404 Not Found", "A parameter has an invalid value"},
               lambda a, b: a == "?" or type(a) is type(b) is int and abs(a - b) == 1 and a > 59)  # ages in seconds
both = lambda method, path, body=None, who=signed_in: c.both(method, path, body, who)
P = "/gps/points"
now = datetime.now(timezone.utc).replace(microsecond=0).isoformat()
# No two points have the same value: Java returns those in any order.
everywhere(f"""
    INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, battery, velocity, altitude, source_type, created_at, telemetry)
    SELECT u.id, 'phone', st_setsrid(st_makepoint(24 + (n % 300) * 0.00031, 49.8 + (n % 70) * 0.00017), 4326), timestamptz '2026-03-01T06:00:00Z' + n * interval '7 minutes' + (n % 3) * interval '123.456 milliseconds',
        CASE WHEN n = 11 THEN NULL ELSE n % 97 + n * 0.0001 END, CASE WHEN n = 13 THEN NULL ELSE n % 100 + n * 0.0001 END, CASE WHEN n = 17 THEN NULL ELSE (n % 130) * 1.1 + n * 0.0001 END,
        CASE WHEN n = 19 THEN NULL ELSE 300 + n % 40 * 0.5 + n * 0.0001 END, (ARRAY['OWNTRACKS', 'OWNTRACKS', 'GPX', 'OVERLAND'])[n % 4 + 1], now() - interval '1 day',
        CASE WHEN n % 5 = 0 THEN '{{"ignition": 1, "batt_v": 12.504, "x": "a,\\"b"}}'::jsonb WHEN n % 7 = 0 THEN '{{}}'::jsonb END
    FROM users u, generate_series(1, 700) n WHERE u.full_name = 'owner';
    INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, velocity, source_type, created_at)
    SELECT u.id, st_setsrid(st_makepoint(0.00001, -0.5), 4326), timestamptz '{now}' - n * interval '1 minute', 12345678.5 + n, 0.00012 * n, 'MANUAL', now() FROM users u, generate_series(1, 5) n WHERE u.full_name <> 'empty';
    INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
    SELECT id, '2026-03-01T06:00:00Z', 7200, st_setsrid(st_makepoint(24, 49.8), 4326), 'A', now(), now() FROM users WHERE full_name = 'owner';
    INSERT INTO favorite_locations (user_id, name, type, geometry) SELECT id, 'Point', 'POINT', st_setsrid(st_makepoint(24.0031, 49.8017), 4326) FROM users WHERE full_name = 'owner';
    INSERT INTO favorite_locations (user_id, name, type, geometry) SELECT id, 'Area', 'AREA', st_makeenvelope(24.05, 49.80, 24.06, 49.82, 4326) FROM users WHERE full_name = 'owner'""")
ids = {side: [int(i) for i in query(side, "SELECT p.id FROM gps_points p JOIN users u ON u.id = p.user_id WHERE u.full_name = 'owner' ORDER BY p.id")] for side in SIDES}
other = {side: int(query(side, "SELECT min(p.id) FROM gps_points p JOIN users u ON u.id = p.user_id WHERE u.full_name = 'other'")[0]) for side in SIDES}
assert ids["java"] == ids["go"] and other["java"] == other["go"]
ids, other = ids["java"], other["java"]


def rows(side):
    return query(side, "SELECT id, timestamp, st_astext(coordinates), accuracy, velocity FROM gps_points ORDER BY id")


def settle():
    """A change of points starts a rebuild; the next request must not meet it."""
    for side in SIDES:
        for who in ("owner", "other"):
            for _ in range(200):
                if call(side, sessions[who], "GET", "/timeline/jobs/current")[0] == 204:
                    break
                time.sleep(0.05)


DAY = "from=2026-03-01T00:00:00Z&to=2026-03-02T00:00:00Z"
reads = [P, P + "/latest", P + "/status", P + "/summary", P + "/map", P + "/path", P + "/exports"]
for path in reads:
    for who in sessions:
        both("GET", path, who={"Cookie": "gp_session=" + sessions[who]})
    both("GET", path, who={})
    for q in (DAY, "from=x", "to=2026-03-01", "from=2026-03-02&to=2026-03-02", "from=2026-03-02T00:00:00Z&to=2026-03-01T00:00:00Z", "from=&to=", "from=2026-03-01T08:00:00%2B02:00"):
        both("GET", f"{path}?{q}")
for q in ("simplify=false", "simplify=x", "simplify=TRUE", DAY + "&simplify=false"):
    both("GET", f"{P}/path?{q}")
for q in ("limit=0", "limit=25001", "limit=x", "limit=3", "limit=25000"):
    both("GET", f"{P}/map?{q}")
for q in ("page=0", "page=-1", "page=x", "size=0", "size=1001", "size=1.5", "page=2&size=3", "page=99999", "sortDirection=up", "sortDirection=ASC", "sortBy=x&sortDirection=asc", "sortBy=ACCURACY&size=30", "sortBy=battery&sortDirection=asc&size=9",
          "sortBy=velocity", "sortBy=altitude&page=3", "page=0&size=0", "includeLocationTimezones=x&size=1"):
    both("GET", f"{P}?{q}")
filters = ["accuracyMin=x", "accuracyMin=50", "accuracyMax=10.25", "speedMin=20&speedMax=40.7", "sourceTypes=GPX", "sourceTypes=GPX, OVERLAND,", "sourceTypes=gpx", "sourceTypes=GPX,x", "sourceTypes=,", DAY + "&sourceTypes=GPX&accuracyMin=5"]
for q in filters:
    for path in (P, P + "/summary", P + "/exports"):
        both("GET", f"{path}?{q.replace(' ', '%20')}")
for q in (f"ids={ids[0]}, {ids[3]}&accuracyMin=99999", "ids=,", "ids=1,x", f"ids={other}", "ids=999999999"):
    both("GET", f"{P}/exports?{quote(q, safe='=&,')}")
texts = {side: [call(side, sessions["owner"], "GET", f"{P}/exports{q}")[1] for q in ("", "?" + DAY, "?sourceTypes=MANUAL", f"?ids={ids[4]}")] for side in SIDES}
for java, go in zip(texts["java"], texts["go"]):
    a, b = java.splitlines(), go.splitlines()
    c.checked += 1
    if a != b:
        c.different += 1
        print(f"--- the exported file: {len(a)} and {len(b)} lines", *[f"    java {x}\n    go   {y}" for x, y in zip(a, b) if x != y][:4], sep="\n")
for i in (ids[9], ids[170], ids[10], other, 999999999, "x"):
    both("GET", f"{P}/{i}/location")

edit = {"coordinates": {"lat": 49.9, "lng": 24.9}, "velocity": 12.5, "accuracy": 3}
for body in (None, {}, b"null", b"[]", {"coordinates": None}, {"coordinates": {}}, {"coordinates": {"lat": 91, "lng": -181}}, {**edit, "velocity": -1, "accuracy": -0.1}, {**edit, "velocity": None, "accuracy": None}, {**edit, "velocity": "x"},
             {**edit, "coordinates": {"lat": "49.123456789", "lng": 24}}, edit):
    both("PUT", f"{P}/{ids[20]}", body)
    c.state(f"PUT {body}", rows)
    settle()
for i in (other, 999999999, "x"):
    both("PUT", f"{P}/{i}", edit)
    both("DELETE", f"{P}/{i}")
one = lambda i, **change: {"id": i, **edit, **change}
for body in (None, {}, {"edits": []}, {"edits": [{}]}, {"edits": [one(ids[21]), {"id": None, "coordinates": {"lat": 100}}]}, {"edits": [one(ids[21]), one(ids[21])]}, {"edits": [one(ids[21]), one(other)]},
             {"edits": [one(ids[21]), one(999999999)]}, {"edits": [one(ids[21])] * 1001}, {"edits": [one(ids[21]), one(ids[22], velocity=13.5)]}):
    both("PUT", P + "/bulk", body)
    c.state(f"PUT bulk {str(body)[:80]}", rows)
    settle()
for body in (None, {}, {"gpsPointIds": []}, {"gpsPointIds": ["x"]}, {"gpsPointIds": [999999999]}, {"gpsPointIds": [ids[30], other]}, {"gpsPointIds": [ids[30], ids[31], 999999999]}, {"gpsPointIds": [ids[30]]}):
    both("POST", P + "/bulk", body)
    c.state(f"POST bulk {body}", rows)
    settle()
both("DELETE", f"{P}/{ids[40]}")
settle()
both("DELETE", f"{P}/{ids[40]}")
for source in ("x", "csv", "gpx", "GPX"):
    both("DELETE", f"{P}/sources/{source}")
    c.state(f"DELETE {source}", rows)
    settle()
for step in range(steps):
    parts = [rnd.choice(("", f"page={rnd.randrange(1, 9)}")), rnd.choice(("", f"size={rnd.randrange(1, 60)}")), rnd.choice(("", "sortBy=" + rnd.choice(("timestamp", "accuracy", "velocity", "battery", "altitude")))),
             rnd.choice(("", "sortDirection=asc", "sortDirection=desc")), rnd.choice(("", f"accuracyMin={rnd.randrange(50)}")), rnd.choice(("", f"accuracyMax={rnd.randrange(30, 99)}")),
             rnd.choice(("", f"speedMin={rnd.randrange(90)}")), rnd.choice(("", f"speedMax={rnd.randrange(60, 150)}")), rnd.choice(("", "sourceTypes=OWNTRACKS", "sourceTypes=MANUAL,OVERLAND")),
             rnd.choice(("", f"from=2026-03-0{rnd.randrange(1, 5)}")), rnd.choice(("", f"to=2026-03-0{rnd.randrange(3, 6)}T12:00:00Z"))]
    q = "&".join(p for p in parts if p)
    both("GET", rnd.choice((P, P, P + "/summary", P + "/map", P + "/path", P + "/exports")) + "?" + q)
both("DELETE", P)
c.state("DELETE all", rows)
for path in reads:
    both("GET", path)
c.finish()
