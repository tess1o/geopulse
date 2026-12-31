"""Compare planned trips with Java: trips, their labels, collaborators, stops, routes, visits, summaries, search, reconstructions, and why movements have
their type: trips.py [seed] [steps]"""
import json
import math
import random
import re
import sys
import time
from collections import Counter
from datetime import datetime, timedelta, timezone
from urllib.parse import urlencode

from both import PORT, SIDES, Comparison, at_once, compare, everywhere, query, user

FAKES = PORT + 99


class TripComparison(Comparison):
    def clean(self, value, key=None):
        if key in ("id", "tripId", "timelineLabelId", "planItemId", "matchedStayId", "fromItemId", "toItemId", "favoriteId", "geocodingId", "itemId", "targetId") and isinstance(value, int):
            return "ROW"  # Hibernate gives other numbers
        if key == "token" or key == "previewToken":
            return "TOKEN"
        if key == "parameters":
            value = {k: v for k, v in value.items() if k not in ("tripId", "itemId") and not (k == "conflictingGroupId" and "replacesGroupId" in value)}  # Go says both
        value = super().clean(value, key)
        if key == "instance":
            return re.sub(r"/\d+", "/N", value)
        if isinstance(value, dict):
            if value.get("endTime") == "TIME":  # a gap that goes on ends when it is looked for
                value.pop("durationSeconds", None)
            return {k: v for k, v in value.items() if v is not False and v != []}
        return value


def near(a, b):
    return isinstance(a, (int, float)) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-6) or (a, b) == ("?", None)  # Java's name for a body that is missing


c = TripComparison({"Resource not found", "Invalid value for limit", "lat and lon are required", "The timeline changed since it was reviewed. Review the changes again."}, near)
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
steps = int(sys.argv[2]) if len(sys.argv) > 2 else 150
people = ("anna", "ben", "carl")  # ben is a friend of anna, carl is not
for name in people:
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
        c.saved[side][name + "_id"] = query(side, f"SELECT id FROM users WHERE full_name = '{name}'")[0]
for side, host in (("java", "host.docker.internal"), ("go", "127.0.0.1")):
    query(side, f"""INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('map-matching.enabled', 'true', 'BOOLEAN', 'map-matching', now()),
        ('map-matching.valhalla.base-url', 'http://{host}:{FAKES}', 'STRING', 'map-matching', now()) ON CONFLICT (key) DO UPDATE SET value = excluded.value""")
now = datetime.now(timezone.utc).replace(hour=0, minute=0, second=0, microsecond=0)
FIRST = now - timedelta(days=20)
places = [(50.45, 30.52), (50.47, 30.60), (50.40, 30.45), (50.43, 30.70), (50.50, 30.40)]


def at(day, minute=0):
    return (FIRST + timedelta(days=day, minutes=minute)).strftime("%Y-%m-%dT%H:%M:%SZ")


def recording():
    rows, minute, here = [], 0, places[0]
    while minute < 6 * 1440:
        if rnd.random() < .15:
            minute += rnd.randint(200, 900)
        for _ in range(rnd.randint(4, 40)):
            rows.append((minute, here[0] + rnd.gauss(0, 3e-5), here[1] + rnd.gauss(0, 3e-5), 0))
            minute += 5
        to = rnd.choice([p for p in places if p != here])
        count = rnd.choice([12, 25, 80])
        for i in range(1, count):
            rows.append((minute, here[0] + (to[0] - here[0]) * i / count, here[1] + (to[1] - here[1]) * i / count, rnd.choice([0, 4, 20, 60]) + rnd.uniform(0, 5)))
            minute += 1
        here = to
    everywhere(f"""INSERT INTO gps_points (user_id, device_id, timestamp, coordinates, accuracy, battery, velocity, altitude, source_type, created_at)
        SELECT u.id, 'x', '{at(0)}'::timestamptz + v.m * interval '1 minute', st_setsrid(st_makepoint(v.lon, v.lat), 4326), 10, 50, v.speed, 100, 'OWNTRACKS', now()
        FROM users u, (VALUES {",".join(f"({m},{a:.7f},{o:.7f},{s:.2f})" for m, a, o, s in rows)}) v(m, lat, lon, speed) WHERE u.full_name = 'anna'""")


recording()
everywhere(f"""INSERT INTO user_friends (user_id, friend_id, created_at) SELECT a.id, b.id, now() FROM users a, users b WHERE (a.full_name, b.full_name) IN (('anna', 'ben'), ('ben', 'anna'));
    UPDATE users SET timezone = 'Europe/Kyiv';
    INSERT INTO favorite_locations (user_id, name, type, city, country, geometry, valid_from, valid_until)
    SELECT u.id, v.name, v.type, v.city, v.country, v.shape, v.since::timestamptz, v.until::timestamptz FROM users u, (VALUES
        ('Café Home', 'POINT', 'Kyiv', 'Ukraine', st_setsrid(st_makepoint(30.52, 50.45), 4326), NULL, NULL),
        ('Office park', 'AREA', NULL, 'Ukraine', st_makeenvelope(30.599, 50.469, 30.602, 50.471, 4326), NULL, NULL),
        ('Old home', 'POINT', 'Lviv', NULL, st_setsrid(st_makepoint(24.03, 49.84), 4326), NULL, '2024-01-01'),
        ('Old home', 'POINT', 'Lviv', NULL, st_setsrid(st_makepoint(24.03, 49.84), 4326), '2024-01-01', NULL),
        ('home', 'POINT', NULL, NULL, st_setsrid(st_makepoint(30.56, 50.452), 4326), NULL, NULL)) v(name, type, city, country, shape, since, until) WHERE u.full_name = 'anna'""")


def as_(who):
    return {"Cookie": "gp_session={" + who + "}"}


def ask(who, method, path, body=None, save=None):
    return c.both(method, path, body, as_(who), save)


def wait(side):
    for _ in range(900):
        status, *_ = c.send(side, "GET", "/timeline/jobs/current", None, as_("anna"), None)
        if status == 204 and query(side, "SELECT count(*) FROM timeline_rebuild_requests") == ["0"]:
            return
        time.sleep(.05)
    raise RuntimeError(f"the job of {side} does not end")


def timeline(side):
    return query(side, """SELECT concat_ws('|', 'stay', timestamp, stay_duration, location_name, round(st_y(location)::numeric, 6), round(st_x(location)::numeric, 6)) FROM timeline_stays
        UNION ALL SELECT concat_ws('|', 'trip', timestamp, trip_duration, distance_meters, movement_type, movement_type_source) FROM timeline_trips
        UNION ALL SELECT concat_ws('|', 'gap', start_time) FROM timeline_data_gaps WHERE start_time < now() - interval '1 hour'
        UNION ALL SELECT concat_ws('|', 'edit', kind, status, anchor_start, anchor_end, affected_from, affected_to, place_name) FROM timeline_edits""")


def state(side):
    return query(side, """SELECT concat_ws('|', 'trip', t.name, t.start_time, t.end_time, t.status, t.color, t.notes, l.name, l.start_time, l.end_time, l.color, l.source, l.show_as_preset, l.is_active)
            FROM trips t LEFT JOIN timeline_labels l ON l.id = t.timeline_label_id
        UNION ALL SELECT concat_ws('|', 'label', name, start_time, end_time, source, color) FROM timeline_labels
        UNION ALL SELECT concat_ws('|', 'share', t.name, u.full_name, s.access_role) FROM trip_collaborators s JOIN trips t ON t.id = s.trip_id JOIN users u ON u.id = s.collaborator_user_id
        UNION ALL SELECT concat_ws('|', 'stop', t.name, i.title, i.notes, i.latitude, i.longitude, i.planned_day, i.priority, i.travel_mode, i.order_index, i.is_visited, round(i.visit_confidence::numeric, 9), i.visit_source,
            CASE WHEN i.visited_at < now() - interval '1 hour' THEN i.visited_at END, i.manual_override_state) FROM trip_plan_items i JOIN trips t ON t.id = i.trip_id
        UNION ALL SELECT concat_ws('|', 'match', t.name, i.title, m.decision, round(m.confidence::numeric, 9), round(m.distance_meters::numeric, 4), m.dwell_seconds, s.timestamp)
            FROM trip_place_visit_match m JOIN trip_plan_items i ON i.id = m.plan_item_id JOIN trips t ON t.id = i.trip_id LEFT JOIN timeline_stays s ON s.id = m.stay_id""")


legs = Counter()


def looks(who, trip):
    for path in ("", "/plan-items", "/plan-items/route", "/visit-suggestions", "/summary", "/collaborators"):
        answer = ask(who, "GET", f"/trips/{trip}{path}")
        if path.endswith("route") and answer["status"] == 200:
            for leg in answer["body"].get("legs", []):
                legs[answer["body"].get("routingAvailable", False), leg["resolvedMode"], leg.get("routed", False)] += 1


keep = {"trip": lambda a: a["id"]}
stop = {"stop": lambda a: a["id"]}
ask("anna", "POST", "/timeline/jobs", {})
at_once(wait)
c.state("the first rebuild", timeline)
everywhere("UPDATE reverse_geocoding_location SET last_accessed_at = '2026-01-01'::timestamptz + st_x(request_coordinates) * interval '1 hour'")

# Requests that are wrong, and the borders
dated = {"name": "Dated", "startTime": at(0), "endTime": at(6), "color": "#1E90FF", "notes": "n"}
for body in (None, {}, [], {"name": None}, {"name": " "}, {"name": "x" * 151}, {"name": "x", "color": "red"}, {"name": "x", "color": ""}, {"name": "x", "notes": "n" * 4001}, {"name": "x", "startTime": at(1)},
             {"name": "x", "endTime": at(1)}, {"name": "x", "startTime": at(1), "endTime": at(1)}, {"name": "x", "startTime": at(2), "endTime": at(1)}, {"name": "x", "startTime": "tomorrow", "endTime": at(1)},
             {"name": 5}, {"name": "x", "status": "NEVER"}, {"name": "x", "status": "CANCELLED"}, {"name": " Ideas ", "notes": "later", "color": "#ff6b6b"}):
    ask("anna", "POST", "/trips", body)
    c.state(body, state)
ask("anna", "POST", "/trips", {"name": "Ideas"}, {"ideas": lambda a: a["id"]})
ask("anna", "POST", "/trips", dated, {"dated": lambda a: a["id"], "label": lambda a: a["timelineLabelId"]})
for body in ({}, {"name": "x"}, {"name": "x", "startTime": at(1)}, {**dated, "status": "nope"}, {**dated, "status": "CANCELLED", "name": "Off"}, {**dated, "status": "ACTIVE", "name": "Still off"}):
    ask("anna", "PUT", "/trips/{dated}", body)
    c.state(body, state)
for body in ({"name": "Idea", "status": "ACTIVE"}, {"name": "Idea", "status": "UNPLANNED", "notes": None}, {"name": "Idea", "startTime": at(1)}):
    ask("anna", "PUT", "/trips/{ideas}", body)
ask("anna", "POST", "/trips", {**dated, "name": "Main"}, {"main": lambda a: a["id"]})
ask("anna", "POST", "/trips/{main}/plan-items", {"title": "First"}, stop)
for who in people:
    for trip in ("{main}", "{ideas}", "{dated}", "1", "x", "0", "-1", "99999999999999999999"):
        looks(who, trip)
for path in ("/trips", "/trips?status=", "/trips?status=all", "/trips?status=unplanned", "/trips?status=COMPLETED", "/trips?status=CANCELLED", "/trips?status=UPCOMING", "/trips?status=nope",
             "/trips/{main}/timeline", "/trips/{main}/path", "/trips/{ideas}/timeline", "/trips/{ideas}/path?from=x", "/trips/{ideas}/timeline?from=" + at(1), f"/trips/{{main}}/timeline?from={at(1)}",
             f"/trips/{{main}}/timeline?to={at(1)}&includeLocationTimezones=true", f"/trips/{{main}}/timeline?from={at(2)}&to={at(1)}", f"/trips/{{main}}/timeline?from={at(-1)}", f"/trips/{{main}}/path?to={at(7)}",
             f"/trips/{{main}}/path?from={at(1)}&to={at(2)}", "/trips/{main}/path?from=x", "/trips/{main}/timeline?to="):
    ask("anna", "GET", path)
c.both("GET", "/trips")
for path, body in (("/trips/from-timeline-label/{label}", None), ("/trips/from-timeline-label/1", None), ("/trips/from-timeline-label/x", None), ("/trips/{main}/nothing", {})):
    ask("anna", "POST", path, body)
    ask("ben", "POST", path, body)
for who, friend, body in (("anna", "{ben_id}", {}), ("anna", "{ben_id}", {"accessRole": "OWNER"}), ("anna", "{ben_id}", {"accessRole": None}), ("anna", "{carl_id}", {"accessRole": "VIEW"}),
                          ("anna", "{anna_id}", {"accessRole": "VIEW"}), ("anna", "x", {"accessRole": "VIEW"}), ("ben", "{ben_id}", {"accessRole": "EDIT"}), ("anna", "{ben_id}", {"accessRole": "VIEW"})):
    ask(who, "PUT", "/trips/{main}/collaborators/" + friend, body)
    c.state((who, friend, body), state)
for who in people:
    looks(who, "{main}")
    ask(who, "GET", "/trips/{main}/timeline")
    ask(who, "GET", "/trips/{main}/path")
    ask(who, "POST", "/trips/{main}/plan-items", {"title": f"By {who}"})
    ask(who, "PUT", "/trips/{main}", {**dated, "name": "Main", "notes": who})
for body in (None, {}, {"title": ""}, {"title": "t" * 256}, {"title": "t", "notes": "n" * 2001}, {"title": "t", "latitude": 91}, {"title": "t", "longitude": -181, "latitude": -91}, {"title": "t", "latitude": 50},
             {"title": "t", "orderIndex": -1}, {"title": "t", "priority": "HIGH"}, {"title": "t", "travelMode": "FLY"}, {"title": "t", "plannedDay": "2026-02-30"},
             {"title": "t", "plannedDay": "soon"}, {"title": "t", "plannedDay": "2026-02-03T10:00:00Z"}, {"title": " A ", "plannedDay": "2026-02-03", "priority": "MUST", "travelMode": "WALK", "orderIndex": 4}):
    ask("anna", "POST", "/trips/{main}/plan-items", body, stop)
    ask("anna", "PUT", "/trips/{main}/plan-items/{stop}", body)
    c.state(body, state)
for method, path, body in (("PUT", "/plan-items/1", {"title": "x"}), ("DELETE", "/plan-items/1", None), ("PUT", "/plan-items/x", {"title": "x"}), ("PUT", "/plan-items/order", {}),
                           ("PUT", "/plan-items/order", {"items": []}), ("PUT", "/plan-items/order", {"items": [None]}), ("PUT", "/plan-items/order", {"items": [{}]}), ("PUT", "/plan-items/order", {"items": [{"id": 1}]}),
                           ("PUT", "/plan-items/{stop}/visit-override", {}), ("PUT", "/plan-items/{stop}/visit-override", {"action": "MAYBE"}),
                           ("PUT", "/plan-items/1/visit-override", {"action": "MAYBE"}), ("PUT", "/plan-items/{stop}/visit-override", {"action": " confirm_visited "}),
                           ("PUT", "/plan-items/{stop}/visit-override", {"action": "CONFIRM_VISITED", "visitedAt": "x"}), ("DELETE", "?mode=all", None), ("DELETE", "/collaborators/x", None)):
    ask("anna", method, "/trips/{main}" + path, body)
    c.state((method, path, body), state)

for q in ("", "a", " a ", "ho", "home", "HOME", "old", "caf", "park", "kyiv", "%25", "_o", "nothing", "broken", "x&limit=1", "home&limit=0", "home&limit=99", "home&limit=x", "home&latitude=50", "home&latitude=91&longitude=1",
          "home&latitude=50.4&longitude=30.5", "home&longitude=x&latitude=1", "old&at=2023-01-01T00:00:00Z", "old&at=2025-01-01T00:00:00Z&limit=1", "old&at=x"):
    ask("anna", "GET", "/trip-planning/searches?q=" + q.replace(" ", "+"))
ask("ben", "GET", "/trip-planning/searches?q=home")
for q in ("", "latitude=50", "latitude=50.45&longitude=30.52", "latitude=50.47&longitude=30.6", "latitude=49.84&longitude=24.03", "latitude=10&longitude=20", "latitude=91&longitude=0", "latitude=x&longitude=0"):
    ask("anna", "GET", "/trip-planning/suggestions?" + q)

# Random changes of a few trips. Names say which it is, because the numbers differ.
trips, titles = {}, {}


def number(kind, name):
    return "{" + f"{kind}_{name}" + "}"


for step in range(steps):
    kind = rnd.choice(("trip", "trip", "stop", "stop", "stop", "stop", "edit", "order", "visit", "change", "share", "unlink", "delete", "remove", "label", "look", "look", "look"))
    who = rnd.choice(("anna", "anna", "ben"))
    start = rnd.uniform(-2, 7)
    dates = {"startTime": at(start), "endTime": at(start + rnd.choice([.2, 1, 4, 30]))}
    spot = rnd.choice(places)
    offset = rnd.choice([0, 1e-4, 5e-4, 9e-4, 2e-3])
    details = {"title": rnd.choice(["Café Home", "cafe  home", "Office-park", "home", "Kyiv, Ukraine", "Museum"]) + (f" {step}" if rnd.random() < .3 else ""), "notes": rnd.choice([None, "n"]),
               "plannedDay": rnd.choice([None, at(rnd.randrange(6))[:10]]), "travelMode": rnd.choice([None, None, "WALK", "BICYCLE", "DRIVE", "STRAIGHT"]), "priority": rnd.choice([None, "MUST", "OPTIONAL"])}
    if rnd.random() < .85:
        details |= {"latitude": round(spot[0] + offset, 7), "longitude": spot[1]}
    if rnd.random() < .05:
        details |= {"latitude": rnd.choice([-33.86, 48.85]), "longitude": rnd.choice([151.2, 2.35])}
    if rnd.random() < .3:
        details["orderIndex"] = rnd.randrange(6)
    if kind == "trip" or not trips:
        trips[step] = []
        ask("anna", "POST", "/trips", {"name": f"Trip {step}", **(dates if rnd.random() < .8 else {})}, {f"t_{step}": lambda a: a["id"]})
        c.state(kind, state)
        continue
    trip = rnd.choice(list(trips))
    base, stops = "/trips/" + number("t", trip), trips[trip]
    some = rnd.choice(stops) if stops else None
    item = f"{base}/plan-items/" + (number("s", some) if some is not None else "1")
    if kind == "stop":
        if ask(who, "POST", base + "/plan-items", details, {f"s_{step}": lambda a: a["id"]})["status"] == 201:
            stops.append(step)
    elif kind == "edit":
        ask(who, "PUT", item, details)
    elif kind == "order":
        ids = rnd.sample(stops, len(stops)) if rnd.random() < .85 else stops[1:]
        days = [rnd.choice([None, at(s % 4)[:10]]) for s in ids]
        ask(who, "PUT", base + "/plan-items/order", {"items": [{"id": number("s", s), "plannedDay": day} for s, day in zip(ids, days)]})  # an ID as text is accepted
    elif kind == "visit":
        ask(who, "PUT", item + "/visit-override", {"action": rnd.choice(["CONFIRM_VISITED", "REJECT_VISIT", "RESET_TO_AUTO"]), **({"visitedAt": at(2)} if rnd.random() < .5 else {})})
    elif kind == "change":
        ask(who, "PUT", base, {"name": f"Trip {trip}", **(dates if rnd.random() < .85 else {}), **({"status": rnd.choice(["CANCELLED", "ACTIVE", "UNPLANNED"])} if rnd.random() < .2 else {}), "color": "#4ECDC4"})
    elif kind == "share":
        ask("anna", rnd.choice(["PUT", "PUT", "PUT", "DELETE"]), base + "/collaborators/{ben_id}", {"accessRole": rnd.choice(["VIEW", "EDIT", "EDIT"])})
    elif kind == "unlink":
        ask(who, "DELETE", base + "/timeline-label")
    elif kind == "delete":
        if ask(who, "DELETE", base + "?mode=" + rnd.choice(["", "unlink_only", "DELETE_BOTH"]))["status"] == 204:
            del trips[trip]
    elif kind == "remove" and some is not None:
        if ask(who, "DELETE", item)["status"] == 204:
            stops.remove(some)
    elif kind == "label":
        ask("anna", "POST", "/timeline-labels", {"name": f"Trip {step}", **dates, "color": "#FF6B6B"}, {"l": lambda a: a["id"]})
        if ask("anna", "POST", "/trips/from-timeline-label/{l}", save={f"t_{step}": lambda a: a["id"]})["status"] == 201:
            trips[step] = []
        ask("anna", "POST", "/trips/from-timeline-label/{l}")
        if rnd.random() < .5:
            ask("anna", "PUT", "/timeline-labels/{l}", {"name": f"Trip {step}", "startTime": at(1), "endTime": at(3)})
    else:
        looks(who, number("t", trip))
        ask(who, "GET", "/trips" + rnd.choice(["", "?status=ACTIVE", "?status=COMPLETED", "?status=UNPLANNED"]))
        ask(who, "GET", f"{base}/timeline?" + urlencode({"from": at(1), "to": at(2)}))
    c.state((step, kind), state)

# Reconstructions
ask("anna", "POST", "/trips", {"name": "Rebuilt", "startTime": at(0), "endTime": at(40)}, {"rebuilt": lambda a: a["id"]})
TRIP = {"tripId": "{rebuilt}"}
stay = {"segmentType": "STAY", "startTime": at(7), "endTime": at(7, 60), "latitude": 50.45, "longitude": 30.52, "locationName": "  Hotel "}
move = {"segmentType": "trip", "startTime": at(7, 60), "endTime": at(7, 120), "movementType": "bicycle", "waypoints": [{"latitude": 50.45, "longitude": 30.52}, {"latitude": 50.46, "longitude": 30.55}, {"latitude": 50.47, "longitude": 30.60}]}


def rebuild(body, who="anna"):
    ask(who, "POST", "/trip-planning/reconstructions/preview", body)
    ask(who, "POST", "/trip-planning/reconstructions/commit", body)
    at_once(wait)
    c.state(body, timeline)
    c.state(body, state)


def without(d, *names, **more):
    return {**{k: v for k, v in d.items() if k not in names}, **more}


for body in ({}, {"segments": []}, {"segments": [None]}, {"segments": [{}]}, {**TRIP, "segments": [without(stay, "latitude")]}, {"segments": [without(stay, endTime=at(7))]}, {"segments": [without(stay, segmentType="NAP")]},
             {"segments": [without(stay, latitude=95)]}, {"segments": [without(stay, locationName="n" * 501)]}, {"segments": [without(move, waypoints=[])]}, {"segments": [without(move, waypoints=move["waypoints"][:1])]},
             {"segments": [without(move, waypoints=[{"latitude": 50}, {"longitude": 200, "latitude": 1}])]}, {"segments": [without(move, movementType="ROCKET")]},
             {**TRIP, "segments": [stay, without(move, startTime=at(7, 30))]}, {**TRIP, "segments": [without(stay, startTime=at(-3), endTime=at(-2))]}, {"tripId": 999999, "segments": [stay]}, {"tripId": "{ideas}", "segments": [stay]},
             {**TRIP, "segments": [stay], "previewToken": "wrong"}, {**TRIP, "segments": [stay], "replacesGroupId": "x"}, {**TRIP, "segments": [stay], "replacesGroupId": "00000000-0000-0000-0000-000000000001"}):
    rebuild(body)
rebuild({**TRIP, "segments": [stay]}, "ben")
rebuild({**TRIP, "segments": [move, stay]})
rebuild({**TRIP, "segments": [without(stay, endTime=at(7, 30), locationName=None)]})  # replaces the first
rebuild({"tripId": 0, "segments": [without(stay, startTime=at(8), endTime=at(8, 90))]})
rebuild({**TRIP, "segments": [without(stay, startTime=at(39), endTime=at(39, 90))]})  # in the future
for _ in range(max(3, steps // 15)):
    day, minute, segments, last = rnd.choice([0, 2, 7, 8, 9]), rnd.randrange(600), [], rnd.choice(places)
    for _ in range(rnd.randint(1, 4)):
        length = rnd.choice([10, 45, 200])
        if rnd.random() < .5:
            segments.append(without(stay, startTime=at(day, minute), endTime=at(day, minute + length), latitude=last[0], longitude=last[1], locationName=rnd.choice([None, "Hotel", ""])))
        else:
            to = rnd.choice(places)
            segments.append(without(move, startTime=at(day, minute), endTime=at(day, minute + length), movementType=rnd.choice([None, "WALK", "TRAIN", "car"]),
                                    waypoints=[{"latitude": p[0], "longitude": p[1]} for p in (last, rnd.choice(places), to)[::rnd.choice([1, 2])]]))
            last = to
        minute += length + rnd.choice([0, 0, 30])
    rebuild({**(TRIP if rnd.random() < .7 else {}), "segments": rnd.sample(segments, len(segments))})

# Why movements have their type. Only what both say about the numbers is compared: the sentences of Go differ where those of Java contradict the type, or say "null".
NULL = "NULL::float8"


def movement(n):
    seconds, kmh = rnd.choice([0, 60, 600, 3600, 20000]), rnd.choice([0, 4, 8, 12, 25, 60, 120, 300, 900])
    speeds = (kmh / 3.6 * rnd.choice([.3, .9, 1, 1.1, 3]), kmh / 3.6 * rnd.choice([1.2, 1.5, 9]), rnd.choice([NULL, 5.5, 40.5])) if rnd.random() < .75 else (NULL, NULL, NULL)
    water = rnd.choice([(3000.4, .8, 2000.4, "true"), (100.4, .1, 50.4, "true"), (NULL, NULL, NULL, "false")])
    altitude = rnd.choice([(NULL, NULL, "NULL::int"), (NULL, NULL, 3), (1200.4, 3.52, 90), (10.4, .2, 90)])
    return "(" + ",".join(map(str, (n, seconds, int(seconds * kmh / 3.6), rnd.choice(["'AUTO'", "'MANUAL'"]), *speeds, *water, *altitude))) + ")"


everywhere(f"""INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, movement_type_source, avg_gps_speed, max_gps_speed, speed_variance, low_accuracy_points_count,
        water_distance_meters, water_distance_ratio, longest_water_segment_meters, water_sample_count, water_evidence_available, altitude_sustained_height_meters, altitude_vertical_speed_p90, altitude_sample_count, created_at, last_updated)
    SELECT u.id, '2020-01-01'::timestamptz + v.n * interval '1 day', v.seconds, v.meters, st_setsrid(st_makepoint(30, 50), 4326), st_setsrid(st_makepoint(31, 50), 4326), 'CAR', v.source, v.speed, v.highest, v.variance, 2,
        v.water, v.ratio, v.longest, 9, v.known, v.height, v.climb, v.samples, now(), now()
    FROM users u, (VALUES {",".join(map(movement, range(150)))}) v(n, seconds, meters, source, speed, highest, variance, water, ratio, longest, known, height, climb, samples) WHERE u.full_name = 'anna'""")
options = [{"runningEnabled": True, "bicycleEnabled": True, "trainEnabled": True, "flightEnabled": True, "motorcycleEnabled": True, "preferredMotorizedType": "MOTORCYCLE"}, {"flightEnabled": False, "trainEnabled": False, "carEnabled": False},
           {"flightEnabled": True, "flightMinDistanceKm": 50, "flightAltitudeDetectionEnabled": False, "carEnabled": True, "runningEnabled": False}, {"boatEnabled": True, "trainEnabled": True}]
contradictions = 0
ids = at_once(lambda side: query(side, "SELECT id FROM timeline_trips ORDER BY timestamp, id"))
for option in options:
    for side in SIDES:  # directly, because the endpoint would classify the movements again
        query(side, "UPDATE users SET timeline_preferences = coalesce(timeline_preferences, '{}')::jsonb || '" + json.dumps(option) + "'::jsonb")
    for pair in zip(ids["java"], ids["go"]):
        answers = at_once(lambda side: c.send(side, "GET", f"/trips/{pair[side == 'go']}/timeline/classification", None, as_("anna"), None))
        java, go = answers["java"][1], answers["go"][1]
        for a in (java, go):
            a.pop("tripId", None)
            decided = [s["tripType"] for s in a.get("steps", []) if s["passed"]][-1:]
            a["agrees"] = decided == [a.get("algorithmClassification")]
        c.checked += 1
        if not go["agrees"]:
            print("--- the steps of Go do not lead to the type", go)
            c.different += 1
        highest = lambda a: [k["actual"] for s in a["steps"] for k in s["checks"] if k["name"].startswith("Max Speed")]
        # Java leaves out that a high speed shows a car, and that no car is that fast
        if not java.pop("agrees") or java["statistics"].get("avgGpsSpeedKmh") is None or "GPS errors" in str(go) or not java["statistics"]["gpsReliable"] and highest(java) != highest(go):
            contradictions += 1
            for a in (java, go):
                a.pop("steps"), a.pop("finalReason")
        for a in (java, go):
            a.pop("agrees", None)
            for s in a.get("steps", []):
                s["reason"] = re.sub(r"\d+\.\d", "N", s["reason"])  # Java rounds 0.25 up, Go down
            a["finalReason"] = re.sub(r"\d+(\.\d)?", "N", a.get("finalReason", ""))
        found = compare(c.clean(java), c.clean(go), "", c.accepted)
        if found:
            c.different += 1
            print("--- classification", option, *found[:6], sep="\n    ")
print("legs of plans (server, mode, routed):", dict(legs))
assert any(routed for _, _, routed in legs), "no leg was routed, so nothing was compared"
print("visits:", query("go", "SELECT coalesce(string_agg(n || ' ' || decision, ', '), 'none') FROM (SELECT decision, count(*) AS n FROM trip_place_visit_match GROUP BY 1) m")[0])
print(f"{contradictions} explanations without the steps, because those of Java contradict the type or there were no speeds")
ask("anna", "GET", "/trips/999999/timeline/classification")
ask("ben", "GET", "/trips/x/timeline/classification")
c.finish()
