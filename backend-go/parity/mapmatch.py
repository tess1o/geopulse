"""Compares the matching of trips with roads: what is asked of Valhalla, what is made of its answers, and what users and administrators see.
Arguments: seed, number of trips."""
import http.server
import json
import math
import random
import re
import sys
import threading
import time
from collections import Counter

from both import PORT, SIDES, Comparison, everywhere, query, user

seed, trips = (int(a) for a in (sys.argv[1:] + ["1", "120"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
asked = {side: [] for side in SIDES}
broken = False


total = 0


class Valhalla(http.server.BaseHTTPRequestHandler):
    """The answer depends on the points alone, so that both backends get the same one. It never is 200 with something else than JSON: Java
    gives such a trip up at once, because its client calls that an answer with a wrong status, and Go tries again (HANDOFF.md)."""

    def answer(self):
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        side, _, path = self.path[1:].partition("/")
        status, content = 200, {"version": "3.5.1"}
        if path == "trace_route":
            q = json.loads(body)
            for point in q["shape"]:
                point.update({k: float(v) for k, v in point.items() if k == "accuracy" and v is not None})
                if point.get("accuracy", 0) is None:  # Java sends null, Go leaves it out
                    del point["accuracy"]
            asked[side].append(json.dumps(q, sort_keys=True))
            line = [[p["lon"], p["lat"]] for p in q["shape"]]
            luck = random.Random(json.dumps(line)).randrange(12)
            geometry = {"type": "LineString", "coordinates": line}
            if luck == 1:
                status, content = 400, {"error_code": 444, "error": "Map Match algorithm failed to find path"}
            elif luck == 2:
                status, content = 500, b"out of memory"
            elif luck == 3:
                status, content = 429, b"later"
            elif luck == 4:
                content = {"type": "Feature", "geometry": None}
            else:
                if luck == 5:
                    geometry["coordinates"] = line[:max(2, len(line) // 5)]  # much too short
                elif luck == 6:
                    geometry["coordinates"] = [[x + 0.05, y] for x, y in line]  # somewhere else
                elif luck == 7:
                    geometry["coordinates"] = [p for x, y in line for p in ([x, y], [x + 0.00012345678, y])]
                elif luck == 8:
                    geometry = {"type": "MultiLineString", "coordinates": [line[:len(line) // 2 + 1], line[len(line) // 2:]]}
                elif luck == 9:
                    geometry["coordinates"] = line[:1]
                content = {"type": "Feature", "geometry": geometry, "properties": {}}
        elif path != "status":
            status, content = 404, {}
        if broken:
            status, content = 503, b"down"
        content = content if isinstance(content, bytes) else json.dumps(content).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(content)))
        self.end_headers()
        self.wfile.write(content)

    do_GET = do_POST = answer

    def log_message(self, *_):
        pass


threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0", PORT + 97), Valhalla).serve_forever, daemon=True).start()
sessions = {name: {"Cookie": "gp_session=" + user(name)} for name in ("anna", "ben", "root")}
everywhere("""UPDATE users SET role = 'ADMIN' WHERE full_name = 'root';
    UPDATE users SET timeline_display_preferences = '{"mapMatchingEnabled": true}' WHERE full_name = 'anna'""")
NO_ROUTE = re.compile("com.fasterxml.*|valhalla: json.*", re.S)  # the text of a JSON library


def alike(a, b):
    return a == "?" or a is None and b == [] or "coalesced wake" in (a, b)  # woken while it still worked, or just after


c = Comparison({"HTTP 404 Not Found"}, alike)
c.saved = {"java": {"valhalla": f"http://host.docker.internal:{PORT + 97}/java"}, "go": {"valhalla": f"http://127.0.0.1:{PORT + 97}/go"}}
clean, fill = c.clean, c.fill
targets = {side: [] for side in SIDES}  # the results get other numbers, because Go uses some up without need
c.fill = lambda side, text: fill(side, re.sub(r'"#(\d+)"', lambda m: str((targets[side] + [0] * 999)[int(m[1])]), text))
c.clean = lambda v, key=None: ("ADDRESS" if isinstance(v, str) and str(PORT + 97) in v else NO_ROUTE.sub("NO ROUTE", v) if isinstance(v, str) and NO_ROUTE.match(v) else type(v).__name__ if key in ("targetId", "lastWorkerCycleCompletedAt", "startedAt") else clean(v, key))
both = lambda method, path, body=None, who="anna": c.both(method, path, body, sessions[who])
ADMIN = "/admin/settings/map-matching"


def trip(number, who):
    minutes, movement = rnd.choice((4, 20, 45, 120)), rnd.choice(("CAR", "CAR", "CAR", "BICYCLE", "WALK", "RUNNING", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN"))
    start = f"timestamptz '2026-03-01T06:00:00Z' + interval '{number * 3} hours'"
    lat, lon, angle, every, rows = 50.4 + rnd.random() / 10, 30.4 + rnd.random() / 10, rnd.random() * 6, rnd.choice((10, 30, 90)), []
    for second in range(0, minutes * 60 + 1, every):
        if rnd.random() < 0.05:
            continue
        angle += rnd.uniform(-0.4, 0.4)
        meters = every * rnd.choice((0, 8, 12))
        lat, lon = lat + meters * math.cos(angle) / 111_320, lon + meters * math.sin(angle) / 71_000
        rows.append(f"({second}, {lat:.7f}, {lon:.7f}, {rnd.choice(('5', '12.5', '80', '900', 'NULL'))})")
    everywhere(f"""INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, source_type, created_at)
            SELECT u.id, 'phone', st_setsrid(st_makepoint(lon, lat), 4326), {start} + s * interval '1 second', a::float8, 'OWNTRACKS', now() FROM users u, (VALUES {", ".join(rows)}) v (s, lat, lon, a) WHERE full_name = '{who}';
        INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
            SELECT id, {start}, {minutes * 60}, 1000, '{movement}', st_setsrid(st_makepoint(30.4, 50.4), 4326), st_setsrid(st_makepoint({lon}, {lat}), 4326), now(), now() FROM users WHERE full_name = '{who}'""")


def rows(side):
    found = query(side, """SELECT trip_id, u.full_name, m.status, attempts, m.profile, m.source, priority, split_part(last_error, chr(10), 1), input_hash, completed_at IS NULL,
            CASE WHEN m.status = 'PENDING' THEN round(extract(epoch FROM next_attempt_at - now()) / 60) END, matched_segments_json::jsonb::text
        FROM timeline_trip_path_matches m JOIN users u ON u.id = m.user_id ORDER BY trip_id, input_hash""")
    return [re.sub(r"\|(com\.fasterxml|valhalla: json)[^|]*(\n[^|]*)?", "|NO ROUTE", r) for r in found] + query(side, """
        SELECT 'period', u.full_name, r.source, total_trips, scanned_trips, r.completed_at IS NULL FROM map_matching_reconciliations r JOIN users u ON u.id = r.user_id ORDER BY 2, 3""")


def work(why):
    """Changing a setting wakes both workers."""
    both("PUT", "/admin/settings/keys/map-matching.max-attempts", {"value": str(rnd.randrange(3, 6))}, "root")
    idle = 0
    while idle < 3:
        time.sleep(0.2)
        busy = any(c.send(side, "GET", ADMIN + "/status", None, sessions["root"], None)[1]["worker"]["running"] for side in SIDES)
        idle = 0 if busy else idle + 1
    c.state(why, rows)
    java, go = (Counter(asked[side]) for side in SIDES)
    if java != go:
        c.different += 1
        print(f"--- asked of Valhalla {why}: only Java {sum((java - go).values())}, only Go {sum((go - java).values())}", *(f"    {side} {list(more)[0][:600]}" for side, more in (("java", java - go), ("go  ", go - java)) if more), sep="\n")
    global total
    total += len(asked["go"])
    asked["java"], asked["go"] = [], []
    both("GET", ADMIN + "/status", who="root")


for number in range(trips):
    trip(number, rnd.choice(("anna", "anna", "anna", "ben")))
both("POST", "/map-matching-jobs", {"tripIds": [1, 2]})  # switched off
for body in (None, {}, b"[]", b"{", {"tripIds": None}, {"tripIds": []}, {"tripIds": ["x"]}, {"tripIds": [None, 1]}, {"tripIds": [1] * 3}, {"tripIds": [-1, 999999]}, {"tripIds": list(range(1, 300))}):
    both("POST", "/map-matching-jobs", body)
for path in ("/rebuilds", "/valhalla/connection-tests"):
    both("POST", ADMIN + path, {}, "root")
for key, value in (("enabled", "true"), ("valhalla.base-url", "x"), ("valhalla.base-url", "{valhalla}/"), ("quiet-period-seconds", "1")):
    both("PUT", f"/admin/settings/keys/map-matching.{key}", {"value": value}, "root")
both("POST", ADMIN + "/valhalla/connection-tests", {}, "root")
for who in ("anna", "ben"):
    both("POST", "/map-matching-jobs", {"tripIds": rnd.sample(range(1, trips + 1), 12)}, who)
both("POST", "/map-matching-jobs", {"tripIds": [None, 1, 1, -5, 999999]})
work("trips somebody has opened")
both("POST", ADMIN + "/rebuilds", {}, "root")
both("PUT", "/admin/settings/keys/map-matching.backfill.enabled", {"value": "true"}, "root")
work("the whole history")
for side in SIDES:
    targets[side] = query(side, "SELECT id FROM timeline_trip_path_matches ORDER BY trip_id")
for body in ({"targetIds": [f"#{n}" for n in range(60)]}, {"targetIds": ["#3", "#1", "#3", None]}, {}, {"targetIds": []}, {"targetIds": ["x"]}):
    both("POST", "/map-matching-jobs/searches", body)
    both("POST", "/map-matching-jobs/searches", body, "ben")
for first in range(1, trips + 1, 20):
    both("POST", "/map-matching-jobs", {"tripIds": list(range(first, first + 20))})
for attempt in range(3):
    everywhere("UPDATE timeline_trip_path_matches SET next_attempt_at = now() WHERE status = 'PENDING'")
    work(f"trying again {attempt}")
broken = True
both("POST", ADMIN + "/valhalla/connection-tests", {}, "root")
for mode in ("?mode=x", "?mode=unsuccessful", "", "?mode=ALL"):
    both("POST", ADMIN + "/rebuilds" + mode, {}, "root")
    work(f"a rebuild{mode} while the server is down")
broken = False
both("POST", ADMIN + "/rebuilds?mode=all", {}, "root")
work("everything again")
matched = query("go", "SELECT count(*) FILTER (WHERE status = 'MATCHED'), count(*) FROM timeline_trip_path_matches")[0]
print(f"compared: {total} requests to Valhalla, {matched.split('|')[0]} of {matched.split('|')[1]} trips matched")
if total < trips or int(matched.split("|")[0]) < trips // 5:
    print("too little was compared")
    c.different += 1
c.finish()
