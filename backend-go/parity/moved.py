"""Corrections of a recording that changes afterwards: moved in time or place, or with parts deleted. Compares the timelines and corrections after a rebuild of
everything with Java: moved.py [seed]"""
import random
import re
import sys
import time

from both import Comparison, at_once, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)


class CorrectionComparison(Comparison):
    def clean(self, value, key=None):
        value = super().clean(value, key)
        if isinstance(value, dict):  # Go leaves out what is false or empty, and has other IDs
            return {k: "ID" if k.endswith("eocodingId") or k == "id" else v for k, v in value.items() if v is not False and v != []}
        return value


c = CorrectionComparison()
session = user("owner")
for side in c.saved:
    c.saved[side]["owner"] = session
cookie = {"Cookie": "gp_session={owner}"}


def recording():
    """A day of stays at a few places with trips between them."""
    places = [(50.45 + rnd.uniform(-.1, .1), 30.52 + rnd.uniform(-.1, .1)) for _ in range(4)]
    rows, minute, at = [], 0, places[0]
    while minute < 1200:
        for _ in range(rnd.randint(8, 40)):
            rows.append((minute, at[0] + rnd.gauss(0, 3e-5), at[1] + rnd.gauss(0, 3e-5), 0))
            minute += 5
        to = rnd.choice([p for p in places if p != at])
        steps = rnd.randint(8, 40)
        for i in range(1, steps):
            rows.append((minute, at[0] + (to[0] - at[0]) * i / steps, at[1] + (to[1] - at[1]) * i / steps, rnd.uniform(15, 70)))
            minute += 1
        at = to
    everywhere(f"""DELETE FROM timeline_correction_effects; DELETE FROM timeline_edits; DELETE FROM gps_points; INSERT INTO gps_points (user_id, device_id, timestamp, coordinates, accuracy, battery, velocity, altitude, source_type, created_at)
        SELECT u.id, 'x', '2026-02-01'::timestamptz + v.m * interval '1 minute', st_setsrid(st_makepoint(v.lon, v.lat), 4326), 10, 50, v.speed, 100, 'OWNTRACKS', now()
        FROM users u, (VALUES {",".join(f"({m},{a:.7f},{o:.7f},{s:.2f})" for m, a, o, s in rows)}) v(m, lat, lon, speed)""")


def wait(side):
    for _ in range(600):
        status, *_ = c.send(side, "GET", "/timeline/jobs/current", None, cookie, None)
        if status == 204 and query(side, "SELECT count(*) FROM timeline_rebuild_requests") == ["0"]:
            return
        time.sleep(.05)
    raise RuntimeError(f"the job of {side} does not end")


def events(side):
    return query(side, """SELECT concat_ws('|', 'stay', timestamp, timestamp + stay_duration * interval '1 second') FROM timeline_stays
        UNION ALL SELECT concat_ws('|', 'trip', timestamp, timestamp + trip_duration * interval '1 second') FROM timeline_trips ORDER BY 1""")


# Go also counts the gap that still goes on as an effect of a correction before it, Java does not. The timelines are the same.
def timeline(side):
    return [re.sub(r"\.0\b(?=[,}])", "", row) for row in query(side, """
        SELECT concat_ws(' ', 'stay', timestamp, stay_duration, location_name, visit_name, st_astext(location, 6), explanation) FROM timeline_stays
        UNION ALL SELECT concat_ws(' ', 'trip', timestamp, trip_duration, movement_type, movement_type_source, distance_meters, explanation) FROM timeline_trips
        UNION ALL SELECT concat_ws(' ', 'gap', start_time, CASE WHEN end_time < now() - interval '1 hour' THEN end_time END) FROM timeline_data_gaps
        UNION ALL SELECT concat_ws(' ', 'correction', e.seq, e.kind, e.status, (SELECT count(*) FROM timeline_correction_effects c LEFT JOIN timeline_data_gaps g ON c.target_type = 'DATA_GAP' AND g.id = c.target_id WHERE c.correction_id = e.id AND coalesce(g.end_time, '-infinity') < now() - interval '1 hour')) FROM timeline_edits e ORDER BY 1""")]


def rebuild(what):
    c.both("POST", "/timeline/jobs", headers=cookie, save={"job": lambda a: a["jobId"]})
    at_once(wait)
    c.state(what, timeline)


def correct(number):
    kind, start, end = rnd.choice(events("java")).split("|")
    minutes = lambda n: query("java", f"SELECT to_char('{start}'::timestamptz + {n} * interval '1 minute', 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"')")[0]
    whole = lambda t: query("java", f"SELECT to_char('{t}'::timestamptz, 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"')")[0]
    length = int(query("java", f"SELECT extract(epoch FROM '{end}'::timestamptz - '{start}')::int / 60")[0])
    if rnd.random() < .4 and length > 8:
        a = rnd.randrange(1, length - 4)
        place = {"latitude": 50.4, "longitude": 30.6}
        activity = {"startTime": minutes(a), "endTime": minutes(a + 3)} | rnd.choice([{"segmentType": "STAY", "locationName": "Stop", **place},
            {"segmentType": "TRIP", "movementType": "WALK", "startPlace": place, "endPlace": {"latitude": 50.41, "longitude": 30.61}}])
        body = {"activities": [activity]}
    else:
        op, payload = rnd.choice([("CLEAR", {"resolution": "GAP"}), ("RESIZE", {"start": minutes(2), "end": minutes(max(3, length - 2))}), ("MERGE", {"direction": "NEXT"}),
                                  ("SET_TRIP_TYPE", {"movementType": "TRAIN"}) if kind == "trip" else ("SET_LABEL", {"visitName": "Label"})])
        body = {"op": op, "anchorStart": whole(start), "anchorEnd": whole(end), "payload": payload}
    c.both("POST", "/timeline/corrections", body, cookie, {"group": lambda a: a["groupId"], f"group{number}": lambda a: a["groupId"]})
    at_once(wait)
    c.state(body, timeline)


for _ in range(5):
    recording()
    rebuild("recording")
    for number in range(4):
        correct(number)
    for number in rnd.sample(range(4), 2):  # what others are made on cannot be undone alone
        if f"group{number}" not in c.saved["java"]:
            continue  # both have refused it
        c.both("POST", f"/timeline/corrections/{{group{number}}}/undo", headers=cookie)
        at_once(wait)
        c.state(f"undo of {number}", timeline)
    c.both("POST", "/timeline/corrections/{group0}/restore", headers=cookie)
    at_once(wait)
    c.state("restore", timeline)
    hour = rnd.randrange(20)
    changes = [f"UPDATE gps_points SET coordinates = st_translate(coordinates, {rnd.uniform(-1, 1)}, 0)",
               f"UPDATE gps_points SET timestamp = timestamp + interval '2 days'; UPDATE gps_points SET timestamp = timestamp - interval '2 days' + {rnd.randrange(-30, 30)} * interval '1 minute'",
               f"DELETE FROM gps_points WHERE timestamp >= '2026-02-01T{hour:02}:00Z' AND timestamp < '2026-02-01T{min(hour + rnd.randrange(1, 8), 23):02}:00Z'"]
    for change in [*rnd.sample(changes, 3), "DELETE FROM gps_points"]:
        everywhere(change)
        rebuild(change)
    c.both("POST", "/timeline/corrections/{group}/undo?cascade=true", headers=cookie)
    at_once(wait)
    c.state("undo", timeline)
c.finish()
