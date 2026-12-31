"""Compare timeline jobs with Java: their steps, counters, summary and diagnostics, and the timeline they make.

jobs.py SEED boats does that for users with boat trips, and compares the setup of these."""
import random
import re
import sys
import time

from both import Comparison, at_once, everywhere, query, user

# What is measured or belongs to the runtime is compared by its type only.
MEASURED = {"heapUsedBytes", "processBytes", "containerBytes", "heapMaxBytes", "containerLimitBytes", "processPeakAtStartBytes", "processPeakAtEndBytes",
            "containerPeakAtStartBytes", "containerPeakAtEndBytes", "cpuCount", "durationMs", "build", "memoryOptions", "poolMaxSize"}


class JobComparison(Comparison):
    def clean(self, value, key=None):
        if key == "steps":  # by name, so that one more or less does not hide the others
            return {f"{i} {step['phase']}": super(JobComparison, self).clean(step) for i, step in enumerate(value)}
        return type(value).__name__ if key in MEASURED else super().clean(value, key)


c = JobComparison(accepted=lambda a, b: a is None and b == 0  # Go says that an empty timeline has 0 stays
                  or isinstance(a, str) and isinstance(b, str) and {a, b} in ({"QUEUED", "RUNNING"}, {"UNKNOWN", "STARTING_BOAT_SETUP"}) or [a, b] in ([0, 1], [1, 0]))  # a setup may have begun already
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
users = {name: user(name) for name in ("owner", "other", "empty")}
for side in c.saved:
    c.saved[side].update(users)


BOATS = "boats" in sys.argv


def both(method, path, who="owner", **options):
    return c.both(method, path, headers={"Cookie": "gp_session={" + who + "}"}, **options)


def points(who, days):
    """A recording of stays at a few places and drives between them, the same for both."""
    places = [(50.45 + rnd.uniform(-.1, .1), 30.52 + rnd.uniform(-.1, .1)) for _ in range(5)]
    rows, minute, at = [], 0, places[0]
    while minute < days * 1440:
        for _ in range(rnd.randint(3, 60)):
            rows.append((minute, at[0] + rnd.gauss(0, 5e-5), at[1] + rnd.gauss(0, 5e-5), 0))
            minute += 5
        if rnd.random() < .1:
            minute += rnd.randint(200, 900)
        to = rnd.choice([p for p in places if p != at])
        steps = rnd.randint(8, 40)
        for i in range(1, steps):
            rows.append((minute, at[0] + (to[0] - at[0]) * i / steps, at[1] + (to[1] - at[1]) * i / steps, rnd.uniform(5, 70)))
            minute += 1
        at = to
    everywhere(f"""INSERT INTO gps_points (user_id, device_id, timestamp, coordinates, accuracy, battery, velocity, altitude, source_type, created_at)
        SELECT u.id, 'x', '2026-02-01'::timestamptz + v.m * interval '1 minute', st_setsrid(st_makepoint(v.lon, v.lat), 4326), 10, 50, v.speed, 100, 'OWNTRACKS', now()
        FROM users u, (VALUES {",".join(f"({m},{a:.7f},{o:.7f},{s:.2f})" for m, a, o, s in rows)}) v(m, lat, lon, speed) WHERE u.full_name = '{who}'""")
    return places


def timeline(side):
    return [re.sub(r"\.0\b(?=[,}])", "", row) for row in query(side, """
        SELECT concat_ws(' ', 'stay', timestamp, stay_duration, location_name, favorite_id IS NOT NULL, st_astext(location, 6), explanation) FROM timeline_stays
        UNION ALL SELECT concat_ws(' ', 'trip', timestamp, trip_duration, movement_type, distance_meters, water_evidence_available, round(water_distance_meters::numeric, 3), round(water_distance_ratio::numeric, 6),
            round(longest_water_segment_meters::numeric, 3), water_sample_count, explanation) FROM timeline_trips
        UNION ALL SELECT concat_ws(' ', 'point', p.timestamp, on_water, water_source) FROM gps_points p JOIN gps_point_environment e ON e.gps_point_id = p.id
        UNION ALL SELECT concat_ws(' ', 'gap', start_time, CASE WHEN end_time < now() - interval '1 hour' THEN end_time END) FROM timeline_data_gaps ORDER BY 1""")]


def job(who):
    both("POST", "/timeline/jobs", who, save={"job": lambda a: a["jobId"]})

    def wait(side):
        for _ in range(300):
            status, body, *_ = c.send(side, "GET", "/timeline/jobs/{job}", None, {"Cookie": "gp_session={" + who + "}"}, None)
            if status != 200 or body["terminal"]:
                return
            time.sleep(.1)
        raise RuntimeError(f"the job of {side} does not end")
    at_once(wait)
    both("GET", "/timeline/jobs/{job}", who)
    both("GET", "/timeline/jobs/{job}/diagnostics", who)
    both("GET", "/timeline/jobs/current", who)
    both("GET", "/timeline/jobs/history", who)
    c.state(f"a job of {who}", timeline)


SETUP = "/trip-planning/boat-setup"


def setup(who):
    """Prepares boat trips and waits until that is done."""
    both("GET", SETUP, who)
    both("PUT", "/preferences/timeline", who, body={"boatEnabled": True}, save={"setup": lambda a: a["boatSetupJobId"]})

    def wait(side):
        for _ in range(300):
            status, body, *_ = c.send(side, "GET", SETUP + "/jobs/{setup}", None, {"Cookie": "gp_session={" + who + "}"}, None)
            if status != 200 or body["status"] in ("READY", "FAILED"):
                return
            time.sleep(.1)
        raise RuntimeError(f"the setup of {side} does not end")
    at_once(wait)
    both("GET", SETUP + "/jobs/{setup}", who)
    both("GET", SETUP, who)
    both("POST", SETUP, who)
    c.state(f"the setup of {who}", timeline)


if BOATS:
    everywhere("UPDATE users SET timeline_preferences = '{\"tripDetectionAlgorithm\": \"multiple\"}' WHERE full_name = 'other'")
    places = points("owner", 12)
    points("other", 12)
    both("GET", SETUP)
    for path in (SETUP + "/jobs/x", SETUP + "/jobs/00000000-0000-0000-0000-000000000000"):
        both("GET", path)
    job("owner")
    lakes = ",".join(f"('lake {i}', 'lake', st_multi(st_buffer(st_setsrid(st_makepoint({rnd.uniform(30.42, 30.62)}, {rnd.uniform(50.35, 50.55)}), 4326), {rnd.uniform(.01, .05)})))" for i in range(6))
    everywhere(f"""INSERT INTO water_surface_polygons (source, water_type, geom) VALUES {lakes};
        INSERT INTO geo_dataset_metadata (dataset_name, source_url, source_version, feature_count, imported_at) VALUES ('water_surface_polygons:test', 'test', '1', 6, '2026-01-01')""")
    for who in ("owner", "other", "empty"):
        setup(who)
        job(who)
    points("empty", 6)  # these are found by the rebuild itself
    job("empty")
    both("PUT", "/preferences/timeline", body={"boatMinWaterRatio": .3, "boatMinWaterDistanceMeters": 500, "boatMinContinuousWaterDistanceMeters": 200})
    c.state("easier options", timeline)
    job("owner")
    both("PUT", "/preferences/timeline", body={"boatEnabled": False})
    c.state("no boats", timeline)
    both("PUT", "/preferences/timeline", body={"boatEnabled": True, "staypointRadiusMeters": 60})
    c.finish()
    sys.exit()

for who in users:
    both("GET", "/timeline/jobs/current", who)
    both("GET", "/timeline/jobs/history", who)
for path in ("not-a-uuid", "00000000-0000-0000-0000-000000000000", "%20"):
    both("GET", f"/timeline/jobs/{path}")
    both("GET", f"/timeline/jobs/{path}/diagnostics")
job("empty")
places = points("owner", 12)
job("owner")
both("GET", "/timeline/jobs/{job}", "other")
both("GET", "/timeline/jobs/{job}/diagnostics", "other")
for i, (lat, lon) in enumerate(places[:2]):  # with favorites and known addresses
    everywhere(f"INSERT INTO favorite_locations (user_id, name, type, geometry) SELECT id, 'Place {i}', 'POINT', st_setsrid(st_makepoint({lon}, {lat}), 4326) FROM users WHERE full_name = 'owner'")
job("owner")
everywhere("UPDATE users SET timeline_preferences = '{\"isMergeEnabled\": false}'")
points("other", 5)
job("other")
c.finish()
