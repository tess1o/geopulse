"""Compares the timeline options of users: the limits of each, and the types trips get. Arguments: seed, random steps."""
import pathlib
import random
import re
import sys
import time

from both import SIDES, Comparison, everywhere, query, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "150"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
token = user("options")
signed_in = {"Cookie": "gp_session=" + token}
PATH = "/preferences/timeline"
# Numbers for a boolean are refused by Go; Java takes 5 for true.
# The parameters "pattern" and "min" of violations are written a little differently.
c = Comparison(accepted=lambda a, b: a == "?" or str(a).strip("^$()").rstrip("0") == str(b).strip("^$()").rstrip("0"))

java = next(pathlib.Path("../backend/src/main/java").rglob("UpdateTimelinePreferencesRequest.java")).read_text()
options, limits = {}, {}
for line in java.splitlines():
    if m := re.search(r'@(?:Decimal)?(Min|Max)\(value = "?([\d._]+)"?', line):
        limits[m[1]] = float(m[2].replace("_", ""))
    elif m := re.search(r"private (Boolean|Integer|Double|String) (\w+);", line):
        options[m[2]] = (m[1], limits)
        limits = {}


def idle():
    """Waits until no job runs, so that both answer with a new one."""
    for side in SIDES:
        while c.send(side, "GET", "/timeline/jobs/current", None, signed_in, None)[0] != 204:
            time.sleep(0.1)


def put(body):
    c.both("PUT", PATH, body, signed_in)
    idle()


read = lambda: c.both("GET", "/timeline/preferences", headers=signed_in)
read()
for body in ({}, b"null", b"[]", b"{", {"unknown": 1}, {"tripArrivalMinPoints": 4}, {"carEnabled": None}, {"tripDetectionAlgorithm": "multiple"}, {"tripDetectionAlgorithm": "x"},
             {"preferredMotorizedType": "CAR"}, {"preferredMotorizedType": "TRAIN"}, {"preferredMotorizedType": ""}, {"staypointRadiusMeters": "x"},
             {"staypointRadiusMeters": 60.7}, {"walkingMaxAvgSpeed": "x"}, {"carEnabled": "x"}, {"staypointRadiusMeters": 0, "shortDistanceKm": 9}):
    put(body)
for name, (kind, limit) in options.items():
    step = 1 if kind == "Integer" else 0.01
    for value in ([limit["Min"] - step, limit["Min"]] if "Min" in limit else []) + ([limit["Max"], limit["Max"] + step] if "Max" in limit else []):
        c.both("PUT", PATH, {name: int(value) if kind == "Integer" else round(value, 2)}, signed_in)
idle()
read()
c.both("DELETE", PATH, headers=signed_in)
idle()
read()

# Trips of all kinds. No points are recorded, so a rebuild would remove them: only options for the type of trips follow.
rows = []
for i in range(400):
    seconds, known = rnd.choice((0, 60, 600, 3600, 20000)) + rnd.randrange(600), rnd.random() < 0.85
    average = rnd.choice((1, 2, 4, 8, 15, 30, 80, 200)) * rnd.uniform(0.5, 1.5)
    number = lambda ok, v: f"{v:.4f}" if ok else "NULL"
    altitude = rnd.random() < 0.3
    rows.append(f"""(now() - interval '{i} hours', {seconds}, {int(average * seconds * rnd.uniform(0.3, 1.5))}, {number(known, average)}, {number(known, average * rnd.uniform(1, 7))},
        {number(known and rnd.random() < 0.95, rnd.uniform(0, 60))}, {number(altitude, rnd.uniform(0, 3000))}, {number(altitude, rnd.uniform(0, 8))},
        {rnd.randrange(50) if rnd.random() < 0.8 else 'NULL'}, '{rnd.choice(("AUTO",) * 9 + ("MANUAL",))}')""")
everywhere(f"""INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, avg_gps_speed, max_gps_speed, speed_variance,
        altitude_sustained_height_meters, altitude_vertical_speed_p90, altitude_sample_count, movement_type_source, movement_type, start_point, end_point, created_at, last_updated)
    SELECT u.id, t, s, d, a, m, v, h, p, n, source, 'UNKNOWN', st_setsrid(st_makepoint(24, 49), 4326), st_setsrid(st_makepoint(24.1, 49), 4326), now(), now()
    FROM users u, (VALUES {",".join(rows)}) AS r (t, s, d, a, m, v, h, p, n, source) WHERE u.email = 'options@example.invalid'""")
structural = re.compile("^(staypoint|useVelocity|tripDet|isMerge|merge|dataGap|gap|tripSus|tripArrivalDet|boat)")
of_types = {k: v for k, v in options.items() if not structural.match(k)}
types = "SELECT timestamp::date, trip_duration, distance_meters, avg_gps_speed, max_gps_speed, speed_variance, movement_type, movement_type_source, altitude_sample_count FROM timeline_trips t ORDER BY t.timestamp"
seen, wrong = set(), 0
for step in range(steps):
    body = {}
    for name in rnd.sample(sorted(of_types), rnd.randint(1, 8)):
        kind, limit = of_types[name]
        body[name] = {"Boolean": lambda: rnd.random() < 0.7, "String": lambda: rnd.choice(("CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT")),
                      "Integer": lambda: rnd.randint(int(limit["Min"]), int(limit["Max"])),
                      "Double": lambda: round(rnd.uniform(limit["Min"], limit["Max"]), 1)}[kind]()
    c.both("PUT", PATH, body, signed_in)
    rows = {side: query(side, types) for side in SIDES}
    seen |= {r.split("|")[6] for r in rows["go"]}
    for a, b in zip(rows["java"], rows["go"], strict=True):
        if a != b:
            wrong += 1
            if wrong <= 10:
                print(f"--- after step {step} {body}\n    java {a}\n    go   {b}")
read()
print(f"{steps} times {len(rows['go'])} trips compared, {wrong} different; types seen: {sorted(seen)}")
c.different += wrong
c.finish()
