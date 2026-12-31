"""Compares the memories of a random history of several years, week by week. Arguments: seed, number of weeks."""
import json
import random
import sys
from datetime import date, datetime, timedelta, timezone

from both import Comparison, everywhere, query, user

seed, weeks = (int(a) for a in (sys.argv[1:] + ["1", "60"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
session = {"Cookie": "gp_session=" + user("anna")}
somebody = {"Cookie": "gp_session=" + user("ben")}
me = query("java", "SELECT id FROM users WHERE full_name = 'anna'")[0]
everywhere("UPDATE users SET timezone = 'Europe/Kyiv'")
c = Comparison({"INVALID_HIDDEN_MEMORY", "INVALID_MEMORY_EDITION"}, lambda a, b: a == "?")
c.IGNORED = c.IGNORED | {"createdAt"}
both = lambda method, path, body=None, save=None, who=session: c.both(method, path, body, who, save)

# id, name, latitude, longitude, city, country, whose: a favorite, an address the user has changed, or a shared one
PLACES = [("Home", 50.45, 30.52, "Kyiv", "Ukraine", "favorite"), ("Office (Main street 1)", 50.46, 30.60, "Kyiv", "Ukraine", "shared"), ("Gym", 50.40, 30.50, "Kyiv", "Ukraine", "favorite"),
          ("Cafe", 50.44, 30.53, "Kyiv", "Ukraine", "favorite"), ("Old cafe", 50.43, 30.51, "Kyiv", "Ukraine", "own"), ("Museum (Rynok 1, Lviv)", 49.84, 24.03, "Lviv", "Ukraine", "shared"),
          ("Hotel (Svobody 5)", 49.842, 24.028, "Lviv", "Ukraine", "shared"), ("Friends", 49.23, 28.47, "Vinnytsia", "Ukraine", "favorite"), ("Wawel (Krakow)", 50.054, 19.935, "Krakow", "Poland", "shared"),
          ("Hostel", 50.06, 19.94, "Krakow", "Poland", "own"), ("Tower (Tokyo ~ *)", 35.65, 139.74, "Tokyo ~*'", "Japan", "shared"), ("Temple (Kyoto)", 35.0, 135.77, "Kyoto", "Japan", "shared"),
          ("Lake", 46.5, 7.9, None, "Switzerland", "shared"), ("Somewhere", 12.0, 12.0, None, None, "shared"), ("Village (Road 3)", 50.6, 30.9, "Brovary", "Ukraine", "shared")]
statements = []
for i, (name, lat, lon, city, country, kind) in enumerate(PLACES, 1):
    text = lambda v: "NULL" if v is None else "'" + v.replace("'", "''") + "'"
    if kind == "favorite":
        history = f"00000000-0000-0000-0000-{i:012d}"
        statements.append(f"INSERT INTO favorite_history (id, user_id) VALUES ('{history}', '{me}')")
        statements.append(f"INSERT INTO favorite_locations (id, user_id, name, type, geometry, city, country, history_id) VALUES ({i}, '{me}', {text(name)}, 'POINT', st_setsrid(st_makepoint({lon}, {lat}), 4326), {text(city)}, {text(country)}, '{history}')")
    else:
        owner = f"'{me}'" if kind == "own" else "NULL"
        statements.append(f"""INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, display_name, provider_name, city, country, user_id, name_edited, created_at, last_accessed_at)
            VALUES ({i}, st_setsrid(st_makepoint({lon}, {lat}), 4326), st_setsrid(st_makepoint({lon}, {lat}), 4326), {text(name)}, 'x', {text(city)}, {text(country)}, {owner}, {kind == 'own'}, now(), now())""")
statements.append("""INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES (1, 'Kyiv', 50.45, 30.5, 'UA', 'Europe/Kyiv'), (2, 'Krakow', 50.06, 19.9, 'PL', 'Europe/Warsaw'),
    (3, 'Tokyo', 35.6, 139.7, 'JP', 'Asia/Tokyo'), (4, 'Kyoto', 35, 135.7, 'JP', 'Asia/Tokyo'), (5, 'Interlaken', 46.6, 7.8, 'CH', 'Europe/Zurich')""")
end = datetime(2026, 12, 27, tzinfo=timezone.utc)
at = datetime(2021, rnd.randint(1, 12), rnd.randint(1, 28), 5, tzinfo=timezone.utc)
stays, trips, here = [], [], 0


def stay(place, hours):
    global at, here
    name, lat, lon, *_, kind = PLACES[place]
    if place != here:
        (_, lat0, lon0, *_), km = PLACES[here], None
        far = abs(lat - lat0) + abs(lon - lon0)
        meters, seconds = int(far * 80_000) + 500, int(min(40_000, 900 + far * 3000))
        trips.append(f"('{me}', '{at.isoformat()}', {seconds}, {meters}, '{rnd.choice(['CAR', 'CAR', 'TRAIN', 'WALK'] if far < 5 else ['FLIGHT', 'TRAIN'])}', st_setsrid(st_makepoint({lon0}, {lat0}), 4326), st_setsrid(st_makepoint({lon}, {lat}), 4326), now(), now())")
        at += timedelta(seconds=seconds)
        here = place
    seconds = int(hours * 3600) + rnd.randrange(600)
    favorite, address = (place + 1, "NULL") if kind == "favorite" else ("NULL", place + 1)
    visit = "'Our evening'" if rnd.random() < .01 else "NULL"
    stays.append(f"('{me}', '{at.isoformat()}', {seconds}, st_setsrid(st_makepoint({lon}, {lat}), 4326), '{name.replace(chr(39), chr(39) * 2)}', {visit}, {favorite}, {address}, now(), now())")
    at += timedelta(seconds=seconds)


while at < end:
    r = rnd.random()
    if r < .02:  # nothing is recorded for a while
        at += timedelta(days=rnd.randint(1, 12))
    elif r < .06:  # a journey
        there = rnd.choice([[5, 6], [8, 9], [10, 11], [12], [7], [13], [11, 10, 5]])
        for _ in range(rnd.randint(1, 9)):
            for place in there:
                stay(place, rnd.uniform(.5, 14))
        stay(0, 9)
    elif r < .12:  # a day somewhere near
        stay(rnd.choice([14, 7, 3, 4 if at.year < 2024 else 3, 2]), rnd.uniform(.5, 6))
        stay(0, rnd.uniform(4, 14))
    else:
        stay(0, rnd.uniform(6, 14))
        stay(1 if at.weekday() < 5 else rnd.choice([0, 2, 3, 4 if at.year < 2024 else 3]), rnd.uniform(1, 9))
for table, columns, rows in (("timeline_stays", "user_id, timestamp, stay_duration, location, location_name, visit_name, favorite_id, geocoding_id, created_at, last_updated", stays),
                             ("timeline_trips", "user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated", trips)):
    for i in range(0, len(rows), 500):
        statements.append(f"INSERT INTO {table} ({columns}) VALUES " + ", ".join(rows[i:i + 500]))
some = lambda: (datetime(2021, 6, 1, tzinfo=timezone.utc) + timedelta(minutes=rnd.randrange(60 * 24 * 365 * 5))).isoformat()
for i in range(60):
    t = datetime.fromisoformat(some())
    place = f"st_setsrid(st_makepoint({rnd.choice([30.5, 24.03, 139.7])}, 50), 4326)" if rnd.random() < .7 else "NULL"
    statements.append(f"INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location, created_at, updated_at) VALUES ('{me}', {rnd.choice([chr(39) + '  ' + chr(39), chr(39) + f'Note {i}' + chr(39)])}, 'x', 'text {i}', '{t.isoformat()}', {place}, now(), now())")
for i in range(14):
    t = datetime.fromisoformat(some())
    until = f"'{(t + timedelta(days=rnd.choice([1, 4, 9, 45]))).isoformat()}'"
    statements.append(f"INSERT INTO timeline_labels (id, user_id, name, start_time, end_time, color, created_at, updated_at) VALUES ({i + 1}, '{me}', 'Label {i}', '{t.isoformat()}', {until}, '#ff0000', now(), now())")
    if i % 2:
        statements.append(f"INSERT INTO trips (user_id, name, start_time, end_time, status, timeline_label_id, created_at, updated_at) VALUES ('{me}', 'Trip {i}', '{t.isoformat()}', {until}, '{rnd.choice(['COMPLETED', 'COMPLETED', 'CANCELLED'])}', {rnd.choice(['NULL', i + 1])}, now(), now())")
for s in statements:
    everywhere(s)

M, H = "/memories", "/memories/hidden"
both("GET", M)
both("GET", M, who=somebody)
both("GET", M, who={})
for q in ("edition=x", "edition=2026-12-26", "edition=2030-01-06", "edition=2015-01-04", "edition="):
    both("GET", f"{M}?{q}")
sundays = [date(2026, 12, 27) - timedelta(weeks=w) for w in range(5 * 52)]
kinds, cards, offered = set(), 0, []
for sunday in rnd.sample(sundays, weeks):
    answer = both("GET", f"{M}?edition={sunday}")["body"]
    cards += len(answer["cards"])
    for card in answer["cards"]:
        kinds.add(card["subject"])
        assert card["subject"] != "WEEK" or card["facts"]["placeCount"] >= 0
        offered += [(sunday, t) for t in card["hideTargets"]]
assert cards > weeks and len(kinds) >= 6 and "WEEK" in kinds, (cards, kinds)
print(f"{len(stays)} stays, {cards} cards in {weeks} weeks: {sorted(kinds)}")
for body in ({}, {"kind": "x"}, {"kind": "CITY"}, {"kind": "CITY", "subjectKey": "a", "label": " "}, {"kind": "CITY", "subjectKey": "a", "label": "a", "dateFrom": "2026-01-01"}, {"kind": "DATES", "subjectKey": "dates:x", "label": "a"},
             {"kind": "DATES", "subjectKey": "dates:2026-01-01/2026-01-02", "label": "a", "dateFrom": "2026-01-01", "dateTo": "2026-01-02"}, {"kind": "DATES", "subjectKey": "dates:2026-01-02/2026-01-01", "label": "a", "dateFrom": "2026-01-02", "dateTo": "2026-01-01"},
             {"kind": "EVENT", "subjectKey": "@2026-01-01/2026-01-02", "label": "a", "dateFrom": "2026-01-01", "dateTo": "2026-01-02"}, {"kind": "PLACE", "subjectKey": "x" * 2001, "label": "a"}, {"kind": "PLACE", "subjectKey": "x", "label": "é" * 501}):
    both("POST", H, body)
for sunday, target in rnd.sample(offered, min(20, len(offered))):
    both("POST", H, target, {"rule": lambda b: b["id"]})
    both("GET", f"{M}?edition={sunday}")
    if rnd.random() < .3:
        both("POST", H, target)
    if rnd.random() < .5:
        both("DELETE", H + "/{rule}", who=somebody)
        both("DELETE", H + "/{rule}")
both("GET", H)
for sunday in rnd.sample(sundays, weeks // 2):
    both("GET", f"{M}?edition={sunday}")
for q in ("", "?start=2024-01-01T00:00:00Z", "?start=x&end=y", "?start=2024-01-01T00:00:00Z&end=2024-01-02T00:00:00Z", "?start=2024-01-02T00:00:00Z&end=2024-01-01T00:00:00Z", "?start=2022-01-01T00:00:00Z&end=2024-01-01T00:00:00Z",
          "?start=2024-01-01T00:00:00Z&end=2024-01-02T00:00:00Z&limit=7", "?limit=0"):
    both("GET", M + "/photos" + q)
c.finish()
