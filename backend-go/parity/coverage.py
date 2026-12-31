"""Compare the map of explored places with Java: coverage.py [seed]. Both backends calculate the tiles from the same random points, which are then changed, added and deleted; the tiles are compared after each step."""
import math
import random
import sys
import time
from datetime import datetime, timedelta, timezone

from both import SIDES, Comparison, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
NOW = datetime.now(timezone.utc).replace(microsecond=0)
counts = {"tiles": 0, "months": 0, "cells": 0, "runs": 0, "cells in answers": 0}


class Coverage(Comparison):
    def clean(self, value, key=None):
        if isinstance(value, dict) and "processingStartedAt" in value and value.get("processing"):
            return "RUNNING"  # how far it is differs
        if key == "timelineJobId":
            return None  # none while the job of the point before is running
        return super().clean(value, key)


c = Coverage(accepted=lambda a, b: isinstance(a, float) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9) or "RUNNING" in (a, b))
for name in ("owner", "off"):
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
cookie, off = {"Cookie": "gp_session={owner}"}, {"Cookie": "gp_session={off}"}
who = "(SELECT id FROM users WHERE full_name = 'owner')"


def track(begin, points):
    """Walks, stays, drives, jumps and gaps. IDs are the same in both, because they decide about points at the same time."""
    lat, lon, now, rows = rnd.uniform(-60, 60), rnd.uniform(-179, 179), begin, []
    while len(rows) < points:
        speed, seconds = rnd.choice([(1.4, 10), (0, 30), (15, 15), (35, 5), (59, 20), (62, 20)])
        course = rnd.uniform(0, 2 * math.pi)
        for _ in range(rnd.randrange(5, 60)):
            now += timedelta(seconds=seconds)
            course += rnd.uniform(-.2, .2)
            lat += (speed * seconds * math.sin(course) + rnd.uniform(-4, 4)) / 111195
            lon += (speed * seconds * math.cos(course) + rnd.uniform(-4, 4)) / 111195 / math.cos(math.radians(lat))
            rows.append((now, lat, lon, rnd.choice(["NULL", 5, 12, 49.9, 50, 50.1, 200])))
            if rnd.random() < .02:
                rows.append((now + timedelta(milliseconds=1), lat + .0002, lon, 5))
        if rnd.random() < .3:
            now += timedelta(seconds=rnd.choice([280, 300, 301, 5000, 90000, 2000000]))
        if rnd.random() < .1:
            lat, lon = rnd.uniform(-60, 60), rnd.uniform(-179, 179)
    return rows


def store(rows):
    values = ",".join(f"({who}, st_setsrid(st_makepoint({lon}, {lat}), 4326), '{at.isoformat()}'::timestamptz, {accuracy}::float8, 'OWNTRACKS', now())" for at, lat, lon, accuracy in rows)
    everywhere(f"INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at) VALUES {values} ON CONFLICT DO NOTHING")


def wait():
    """Until both have nothing left to do."""
    counts["runs"] += 1
    for side in SIDES:
        for _ in range(600):
            left = query(side, f"""SELECT processing OR full_build_requested OR rollup_rebuild_needed OR EXISTS (SELECT 1 FROM coverage_dirty_months d WHERE d.user_id = c.user_id) FROM coverage_state c WHERE user_id = {who}""")
            if left == ["f"]:
                break
            time.sleep(.05)
        else:
            sys.exit(f"{side} does not finish")


def tiles(side):
    return query(side, f"""SELECT concat_ws('|', 'month', month, grid_m, tile_x, tile_y, md5(cell_idx::text || cell_count::text)) FROM coverage_tile_months WHERE user_id = {who}
        UNION ALL SELECT concat_ws('|', 'all', grid_m, tile_x, tile_y, md5(cell_idx::text || cell_count::text)) FROM coverage_tiles WHERE user_id = {who}
        UNION ALL SELECT concat_ws('|', 'state', last_processed, last_processed_point_id, tracking, full_build_requested, last_failure_at) FROM coverage_state WHERE user_id = {who}
        UNION ALL SELECT concat_ws('|', 'marked', month) FROM coverage_dirty_months WHERE user_id = {who} ORDER BY 1""")


def compare(what):
    wait()
    c.state(what, tiles)
    counts["tiles"] += int(query("go", "SELECT count(*) FROM coverage_tile_months")[0])
    counts["months"] = max(counts["months"], int(query("go", "SELECT count(DISTINCT month) FROM coverage_tile_months")[0]))
    counts["cells"] += int(query("go", "SELECT coalesce(sum(cardinality(cell_idx)), 0) FROM coverage_tiles")[0])
    c.both("GET", "/coverage/status", headers=cookie)
    c.both("GET", "/coverage/summary?grid=20", headers=cookie)


paths = ["/status", "/summary", "/summary?grid=1000", "/summary?grid=7", "/summary?grid=x", "/cells", "/cells?bbox=", "/cells?bbox=1,2,3", "/cells?bbox=1,2,3,4,5", "/cells?bbox=1,2,3,x", "/cells?bbox=1,2,3,NaN", "/cells?bbox=+1+,+2,3,4",
         "/cells?bbox=-181,1,2,3", "/cells?bbox=1,1,2,91", "/cells?bbox=1,1,2,2&grid=5", "/cells?bbox=1,1,2,2&limit=0", "/cells?bbox=1,1,2,2&limit=-1", "/cells?bbox=1,1,2,2&limit=x", "/cells?bbox=1,1,2,2&limit=99999999", "/cells?bbox=1,1,1,1",
         "/tiles/1/1/1", "/tiles/1/1/1?grid=7", "/tiles/x/1/1?grid=20", "/tiles/1/x/1?grid=20", "/tiles/1/1/1?grid=20", "/tiles/0/0/0?grid=40000", "/tiles/0/1/0?grid=40000", "/tiles/0/-1/0?grid=40000", "/tiles/25/1/1?grid=20", "/tiles/-1/0/0?grid=20",
         "/tiles/11/5/5?grid=20", "/tiles/12/5/5?grid=20", "/tiles/24/5/5?grid=20", "/tiles/9999999999/5/5?grid=20", "/tiles/5/99999999999999999999/5?grid=20"]
for path in paths:
    c.both("GET", "/coverage" + path, headers=off)
c.both("POST", "/coverage/recalculations", headers=off)
c.both("GET", "/coverage/status")
for body in (b"", {}, {"enabled": None}, {"enabled": "x"}, {"enabled": 5}, {"enabled": False}):
    c.both("PUT", "/coverage/settings", body, off)

begin = NOW - timedelta(days=rnd.choice([100, 500]))
recorded = track(begin, 2500)
store(recorded[:1800])
c.both("PUT", "/coverage/settings", {"enabled": True}, cookie)
compare("the first build")
for path in paths:
    c.both("GET", "/coverage" + path, headers=cookie)
store(recorded[1800:])
c.both("PUT", "/coverage/settings", {"enabled": True}, cookie)
compare("new points")

for step in range(8):
    ids = query("go", f"SELECT id FROM gps_points WHERE user_id = {who} ORDER BY timestamp")
    some = ",".join(rnd.sample(ids, min(len(ids), rnd.choice([1, 5, 30]))))
    kind = rnd.choice(["move", "accuracy", "time", "delete", "month", "old", "recalculate"]) if step and len(ids) > 500 else "old" if step else "move"
    if kind == "move":
        everywhere(f"UPDATE gps_points SET coordinates = st_translate(coordinates, {rnd.uniform(-.01, .01)}, {rnd.uniform(-.01, .01)}) WHERE id IN ({some})")
    elif kind == "accuracy":
        everywhere(f"UPDATE gps_points SET accuracy = {rnd.choice([5, 50, 51])} WHERE id IN ({some})")
    elif kind == "time":
        everywhere(f"UPDATE gps_points SET timestamp = timestamp + interval '{rnd.choice([-40, -1, 1, 40])} days' + interval '7 milliseconds' WHERE id = {rnd.choice(ids)}")
    elif kind == "delete":
        everywhere(f"DELETE FROM gps_points WHERE id IN ({some})")
    elif kind == "month":
        everywhere(f"DELETE FROM gps_points WHERE date_trunc('month', timestamp) = (SELECT date_trunc('month', timestamp) FROM gps_points WHERE id = {rnd.choice(ids)})")
    elif kind == "old":
        store(track(begin - timedelta(days=rnd.randrange(1, 90)), 200))
    if kind == "recalculate":
        c.both("POST", "/coverage/recalculations", headers=cookie)
    else:
        if rnd.random() < .5:
            c.both("PUT", "/coverage/settings", {"enabled": False}, cookie)
        c.both("PUT", "/coverage/settings", {"enabled": True}, cookie)
    compare(f"{step}: {kind}")

corners = [tuple(map(float, row.split("|"))) for row in query("go", f"SELECT concat_ws('|', st_x(coordinates), st_y(coordinates)) FROM gps_points WHERE user_id = {who} ORDER BY timestamp")]
for _ in range(60):
    lon, lat = rnd.choice(corners)
    size, grid = rnd.choice([.0005, .005, .05, 1, 40]), rnd.choice([20, 50, 250, 1000, 5000, 20000, 40000])
    box = [max(-180, lon - size), max(-85, lat - size), min(180, lon + size * rnd.random()), min(85, lat + size * rnd.random())]
    answer = c.both("GET", f"/coverage/cells?bbox={','.join(map(str, box))}&grid={grid}" + rnd.choice(["", "&limit=3", "&limit=1000"]), headers=cookie)
    counts["cells in answers"] += len(answer["body"]["cells"])
    z = rnd.randrange(8, 20)
    x, y = int((lon + 180) / 360 * 2 ** z), int((1 - math.asinh(math.tan(math.radians(lat))) / math.pi) / 2 * 2 ** z)
    answer = c.both("GET", f"/coverage/tiles/{z}/{x}/{y}?grid={grid}", headers=cookie)
    counts["cells in answers"] += len((answer["body"] or {}).get("cells") or ())

# Points that are changed in the app start a run.
for _ in range(4):
    point = rnd.choice(query("go", f"SELECT concat_ws('|', id, st_x(coordinates), st_y(coordinates)) FROM gps_points WHERE user_id = {who} ORDER BY id"))
    i, lon, lat = point.split("|")
    if rnd.random() < .5:
        c.both("DELETE", f"/gps/points/{i}", headers=cookie)
    else:
        c.both("PUT", f"/gps/points/{i}", {"coordinates": {"lat": float(lat) + .001, "lng": float(lon)}, "accuracy": 5, "velocity": 1}, cookie)
    compare(f"point {i} changed in the app")
everywhere(f"DELETE FROM gps_points WHERE user_id = {who}")
c.both("PUT", "/coverage/settings", {"enabled": True}, cookie)
compare("no points")
print("compared:", counts)
if counts["tiles"] < 500 or counts["cells"] < 5000 or counts["cells in answers"] < 100:
    sys.exit("too little was compared")
c.finish()
