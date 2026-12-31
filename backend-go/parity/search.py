"""Compare the search in the timeline with Java: search.py [seed]. Random days, places, labels, weather and photos, searched with random filters
page by page. Both backends ask the same fake Immich."""
import json
import random
import sys
import threading
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import quote

from both import PORT, SIDES, Comparison, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
ZONES = {"kyiv": "Europe/Kyiv", "york": "America/New_York", "offset": "+05:30", "johns": "America/St_Johns", "paulo": "America/Sao_Paulo", "wrong": "Not/AZone"}
WORDS = ["Museum", "Central Park", "Kyiv", "Café \"x\"", "100%_done", "O'Hara", "back\\slash", "Lviv", "Québec", "picnic"]
CITIES = [("Kyiv", "Ukraine"), ("Lviv", "Ukraine"), ("London", "Canada"), ("London", "United Kingdom"), ("Québec", None), (None, "France")]
TYPES = ["WALK", "BICYCLE", "RUNNING", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN"]
BEGIN = {"johns": datetime(2009, 9, 20, tzinfo=timezone.utc), "paulo": datetime(2018, 10, 1, tzinfo=timezone.utc)}
DAYS = 75
photos, asked = [], {"metadata": 0, "smart": 0, "me": 0}
instant = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")


class Immich(BaseHTTPRequestHandler):
    def answer(self, status, value):
        text = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Length", str(len(text)))
        self.end_headers()
        self.wfile.write(text)

    def do_GET(self):
        asked["me"] += 1
        self.answer(200, {"id": "me"}) if self.headers["x-api-key"] != "wrong" else self.answer(401, {"message": "secret"})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        smart = self.path == "/api/search/smart"
        asked["smart" if smart else "metadata"] += 1
        if smart and self.headers["x-api-key"] == "plain":
            return self.answer(500, {"message": "no machine learning"})
        found = [p for p in photos if body.get("takenAfter", "") <= p["fileCreatedAt"] < body.get("takenBefore", "9")]
        if smart:
            found = [p for p in found if body["query"][0] in p["originalFileName"]]
        page, size = body.get("page") or 1, body.get("size") or 40
        items = found[(page - 1) * size:page * size]
        self.answer(200, {"assets": {"total": len(found), "count": len(items), "items": items, "nextPage": str(page + 1) if page * size < len(found) else None}})

    def log_message(self, *_):
        pass


immich = ThreadingHTTPServer(("0.0.0.0", PORT + 93), Immich)
threading.Thread(target=immich.serve_forever, daemon=True).start()

text = lambda s: "NULL" if s is None else "'" + s.replace("'", "''") + "'"


class Search(Comparison):
    """Cursors have the hash of the query, which each backend makes in its own way. Those of the other are never used."""

    def clean(self, v, key=None):
        return "CURSOR" if key in ("nextCursor", "retryCursor") and v else super().clean(v, key)


# Go calls the zone of a user without a valid one UTC. Java says Z, which browsers do not know.
c = Search(texts={"The content-type header value did not match the value in @Consumes"}, accepted=lambda a, b: (a, b) == ("Z", "UTC") or isinstance(a, (int, float)) and isinstance(b, (int, float)) and abs(a - b) < 1e-9)
sessions = {name: user(name) for name in [*ZONES, "empty"]}
everywhere("""INSERT INTO reverse_geocoding_location (id, user_id, request_coordinates, result_coordinates, display_name, provider_name, city, country, created_at, last_accessed_at)
    VALUES """ + ",".join(f"({900 + i}, NULL, st_setsrid(st_makepoint({i}, 1), 4326), st_setsrid(st_makepoint({i}, 1), 4326), {text(w)}, 'test', {text(CITIES[i % 6][0])}, {text(CITIES[i % 6][1])}, now(), now())"
                          for i, w in enumerate(WORDS)))
for n, (name, zone) in enumerate(ZONES.items()):
    me = f"(SELECT id FROM users WHERE full_name = '{name}')"
    everywhere(f"UPDATE users SET timezone = '{zone}' WHERE full_name = '{name}'")
    base = 1000 * (n + 1)
    rows = [f"INSERT INTO favorite_locations (id, user_id, name, city, country, type, geometry) VALUES ({base + i}, {me}, {text(WORDS[-i])}, {text(CITIES[i][0])}, {text(CITIES[i][1])}, 'POINT', st_setsrid(st_makepoint({i}, 2), 4326))" for i in range(6)]
    begin = BEGIN.get(name, datetime(2025, 9, 25, tzinfo=timezone.utc))
    moment, number = begin, 0
    while moment < begin + timedelta(days=DAYS):
        number += 1
        when, seconds = f"'{instant(moment)}'", rnd.choice([0, 60, 500, 3600, 30000, 200000])
        kind = rnd.random()
        if kind < .35:
            place = rnd.random()
            favorite = base + rnd.randrange(6) if place < .5 else None
            address = 900 + rnd.randrange(len(WORDS) - 3) if .4 < place < .9 else None
            rows.append(f"""INSERT INTO timeline_stays (id, user_id, timestamp, stay_duration, location, location_name, visit_name, favorite_id, geocoding_id, location_source, created_at, last_updated)
                VALUES ({base * 100 + number}, {me}, {when}, {seconds}, st_setsrid(st_makepoint(1.5, 2.5), 4326), {text(rnd.choice(WORDS))}, {text(rnd.choice([None, None, "Dinner"]))}, {favorite or "NULL"}, {address or "NULL"},
                {"'FAVORITE'" if favorite else "'GEOCODING'" if address else "'HISTORICAL'"}, now(), now())""")
        elif kind < .6:
            rows.append(f"""INSERT INTO timeline_trips (id, user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
                VALUES ({base * 100 + number}, {me}, {when}, {seconds}, {rnd.randrange(30000)}, '{rnd.choice(TYPES)}', st_setsrid(st_makepoint(1, 2), 4326), st_setsrid(st_makepoint(1, 3), 4326), now(), now())""")
        elif kind < .75:
            rows.append(f"""INSERT INTO timeline_notes (id, user_id, title, content_markdown, snippet, event_time, deleted_at)
                VALUES ({base * 100 + number}, {me}, {text(rnd.choice([None, *WORDS]))}, {text("About " + rnd.choice(WORDS))}, 'snippet', {when}, {"now()" if rnd.random() < .2 else "NULL"})""")
        elif kind < .78:
            end = rnd.choice(["NULL", f"'{instant(moment + timedelta(hours=rnd.randrange(1, 400)))}'"]) if rnd.random() < .5 else f"'{instant(moment + timedelta(hours=30))}'"
            rows.append(f"INSERT INTO timeline_labels (id, user_id, name, start_time, end_time) VALUES ({base * 100 + number}, {me}, {text(rnd.choice(WORDS))}, {when}, {end})")
        moment += timedelta(minutes=rnd.choice([1, 10, 200, 600, 3000 if rnd.random() < .3 else 30]))
    for hour in range(0, DAYS * 24, 3):
        if rnd.random() < .7:
            at = begin + timedelta(hours=hour)
            rows.append(f"""INSERT INTO weather_samples (id, user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, temperature, weather_code, rain, snowfall)
                VALUES ({base * 100 + hour}, {me}, 'OPEN_METEO', 'ONGOING', {rnd.choice([50, 50, -33.5, 69])}, {rnd.choice([30, -74])}, 50, {hour}, '{instant(at)}', {rnd.choice(["NULL", *range(-5, 30)])},
                {rnd.choice(["NULL", 0, 0, 1, 1, 2, 3, 3, 51, 61, 71, 85, 45])}, {rnd.choice(["NULL", 0, 0, 0, .4])}, {rnd.choice(["NULL", 0, 0, 0, 1.2])})""")
    for i in range(150 if n < 5 else 0):
        at = begin + timedelta(minutes=rnd.randrange(DAYS * 1440 // 3) * 3)
        photos.append({"id": f"{name}-{i}", "ownerId": rnd.choice(["me", "me", "partner"]), "originalFileName": rnd.choice("abc") + ".jpg", "fileCreatedAt": instant(at), "type": "IMAGE"})
    everywhere(";".join(rows))


def connect(name, key):
    for side in SIDES:
        host = "host.docker.internal" if side == "java" else "localhost"
        value = "NULL" if key is None else f"""'{{"serverUrl": "http://{host}:{PORT + 93}", "apiKey": "{key}", "enabled": true, "revision": "{rnd.randrange(10**8):08d}-0000-4000-8000-000000000000"}}'"""
        query(side, f"UPDATE users SET immich_preferences = {value} WHERE full_name = '{name}'")


count = {"days": 0, "pages": 0, "photos": 0, "empty": 0, "evidence": {}}


def search(name, filters, limit=None, follow=True):
    headers = {"Cookie": "gp_session=" + sessions[name]}
    body = {"query": filters, **({} if limit is None else {"limit": limit})}
    for side in SIDES:
        c.saved[side].pop("cursor", None)
    for page in range(40):
        answer = c.both("POST", "/timeline/search", body, headers, save={"cursor": lambda b: b["nextCursor"]})
        found = answer["body"]
        if answer["status"] != 200:
            return
        count["pages"] += 1
        count["days"] += len(found["days"])
        count["empty"] += not found["days"]
        for day in found["days"]:
            count["photos"] += day["counts"].get("photos") or 0
            for e in day["evidence"]:
                for matched in e["matched"] or ["-"]:
                    count["evidence"][f"{e['kind']} {matched}"] = count["evidence"].get(f"{e['kind']} {matched}", 0) + 1
        if "nextCursor" not in found or not follow:
            return
        body = {**body, "cursor": "{cursor}"}


def random_filters(name, n):
    begin = BEGIN.get(name, datetime(2025, 9, 25, tzinfo=timezone.utc))
    day = lambda: (begin + timedelta(days=rnd.randrange(-3, DAYS + 6))).strftime("%Y-%m-%d")
    base = 1000 * (n + 1)
    filters = {}
    some = lambda values: rnd.sample(values, rnd.randrange(1, 4))
    if rnd.random() < .3:
        filters["fromDate"] = day()
    if rnd.random() < .3:
        filters["toDate"] = day()
    if rnd.random() < .25:
        word = rnd.choice(WORDS + ["about", "%", "_", "\\", " ", "dinner", "no such thing", "ukraine"])
        filters["text"] = rnd.choice([word, word.upper(), " " + word + " ", word[:3]])
    if rnd.random() < .25:
        filters["places"] = [rnd.choice([{"type": "FAVORITE", "id": base + rnd.randrange(6)}, {"type": "GEOCODING", "id": 900 + rnd.randrange(7)},
                                         {"type": "CITY", "name": rnd.choice(["kyiv", "London", " Québec "]), "country": rnd.choice([None, "", "Canada", "ukraine"])},
                                         {"type": "COUNTRY", "name": rnd.choice(["Ukraine", "france"]), "country": "ignored"}]) for _ in range(rnd.randrange(3))]
    if rnd.random() < .15:
        filters["stay"] = {"minDurationSeconds": rnd.choice([None, 0, 500, 3601])}
    if rnd.random() < .2:
        filters["trip"] = {"types": rnd.choice([None, [], some(TYPES)]), "minDistanceMeters": rnd.choice([None, 10000]), "minDurationSeconds": rnd.choice([None, 60])}
    if rnd.random() < .15 and (ids := query("java", f"SELECT l.id FROM timeline_labels l JOIN users u ON u.id = user_id WHERE full_name = '{name}' ORDER BY 1")):
        filters["labelIds"] = [int(rnd.choice(ids)) for _ in range(rnd.randrange(3))]
    if rnd.random() < .2:
        filters["hasNote"] = rnd.choice([True, False, None])
    if rnd.random() < .3:
        low = rnd.choice([None, -2, 8.5])
        filters["weather"] = {"conditions": rnd.choice([None, [], some(["SUNNY", "PARTLY_CLOUDY", "CLOUDY", "RAIN", "SNOW"])]), "minTempC": low, "maxTempC": rnd.choice([None, 12, 25])}
    if rnd.random() < .2:
        filters["photos"] = rnd.choice([{}, {"hasPhotos": True}, {"hasPhotos": False}, {"text": rnd.choice(["a", "bb", "z"])}, {"text": "c", "hasPhotos": True}])
    return filters


everywhere("""INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('weather.enabled', 'true', 'BOOLEAN', 'weather', now()),
    ('weather.ongoing.enabled', 'false', 'BOOLEAN', 'weather', now()), ('weather.backfill.enabled', 'false', 'BOOLEAN', 'weather', now())
    ON CONFLICT (key) DO UPDATE SET value = excluded.value""")
connect("kyiv", "good")
connect("johns", "good")
connect("york", "plain")
connect("offset", "wrong")

anna = {"Cookie": "gp_session=" + sessions["kyiv"]}
for name in sessions:
    c.both("GET", "/timeline/search/capabilities", headers={"Cookie": "gp_session=" + sessions[name]})
for raw in ["", "null", "{}", "[]", "{", '"x"', '{"query":null}', '{"query":[]}', '{"query":{},"limit":null}', '{"query":{},"limit":"5"}', '{"query":{},"limit":5.0}', '{"query":{},"limit":true}',
            '{"query":{},"cursor":5}', '{"query":{},"cursor":""}', '{"query":{},"cursor":"e30"}', '{"query":{},"cursor":"bnVsbA"}', '{"query":{},"cursor":"%s"}' % ("a" * 1025),
            '{"query":{},"more":1}', '{"query":{"version":null}}', '{"query":{"version":"1"}}', '{"query":{"version":0}}',
            '{"query":{"text":null}}', '{"query":{"text":true}}', '{"query":{"text":"\\u0000"}}', '{"query":{"fromDate":""}}', '{"query":{"fromDate":"0000-01-01"}}', '{"query":{"fromDate":"0001-01-01"}}',
            '{"query":{"fromDate":"2025-02-30"}}', '{"query":{"toDate":"9999-12-31"}}', '{"query":{"toDate":20250101}}', '{"query":{"places":{}}}', '{"query":{"places":[null]}}', '{"query":{"places":[{}]}}',
            '{"query":{"places":[5]}}', '{"query":{"places":[{"type":""}]}}', '{"query":{"places":[{"type":"city","name":"x"}]}}', '{"query":{"places":[{"type":1,"name":"x"}]}}', '{"query":{"places":[{"type":"FAVORITE","id":"1000"}]}}',
            '{"query":{"places":[{"type":"FAVORITE","id":1000.5}]}}', '{"query":{"places":[{"type":"FAVORITE","id":2000}]}}', '{"query":{"places":[{"type":"GEOCODING","id":908}]}}', '{"query":{"places":[{"type":"CITY","name":5}]}}',
            '{"query":{"stay":[]}}', '{"query":{"stay":{"x":1}}}', '{"query":{"stay":{"minDurationSeconds":"1"}}}', '{"query":{"trip":{"types":"WALK"}}}', '{"query":{"trip":{"types":["walk"]}}}', '{"query":{"trip":{"types":[null]}}}',
            '{"query":{"trip":{"types":[%s]}}}' % ",".join(['"WALK"'] * 21), '{"query":{"trip":{"minDurationSeconds":-1,"minDistanceMeters":-1}}}', '{"query":{"labelIds":[null]}}', '{"query":{"labelIds":["1"]}}', '{"query":{"labelIds":[1,2]}}',
            '{"query":{"labelIds":5}}', '{"query":{"hasNote":1}}', '{"query":{"weather":{"minTempC":"5"}}}', '{"query":{"weather":{"minTempC":true}}}', '{"query":{"weather":{"conditions":[null]}}}',
            '{"query":{"weather":{"conditions":[""]}}}', '{"query":{"weather":{"minTempC":2,"maxTempC":1}}}', '{"query":{"photos":[]}}', '{"query":{"photos":{"text":""}}}', '{"query":{"photos":{"hasPhotos":0}}}',
            '{"query":{"photos":{"hasPhotos":false,"text":"x"}}}', '{"query":{"text":"%s"}}' % ("ä" * 200), '{"query":{"text":"%s"}}' % ("😀" * 201)]:
    c.both("POST", "/timeline/search", raw.encode(), anna)
c.both("POST", "/timeline/search", b'{"query":{}}')
c.both("POST", "/timeline/search", b'{"query":{}}', {**anna, "Content-Type": "text/plain"})
for value in ["", "text=", "text=%20", "text=x", "text=museum", "text=%25", "text=" + "x" * 201, "text=" + quote("  québec "), "text=a&text=b", "text=" + quote("\0")]:
    c.both("GET", "/timeline/search/text-match?" + value, headers=anna)
c.both("GET", "/timeline/search/text-match?text=x")
c.both("GET", "/timeline/search/capabilities")

for name in sessions:
    search(name, {})
    search(name, {}, 50)
for _ in range(int(sys.argv[2]) if len(sys.argv) > 2 else 250):
    n, name = rnd.choice(list(enumerate(ZONES)))
    search(name, random_filters(n=n, name=name), rnd.choice([None, 3, 10, 50]), follow=rnd.random() < .7)
for word in WORDS + ["about", "nothing", "dinner"]:
    for name in ZONES:
        c.both("GET", "/timeline/search/text-match?text=" + quote(word), headers={"Cookie": "gp_session=" + sessions[name]})
everywhere("UPDATE system_settings SET value = 'false' WHERE key = 'weather.enabled'")
c.both("GET", "/timeline/search/capabilities", headers=anna)
for filters in ({}, {"weather": {"conditions": ["RAIN"]}}, {"weather": {}}):
    search("kyiv", filters)

print(count, asked)
if min(count["days"], count["photos"], count["empty"], *asked.values()) == 0 or not {"STAY text", "STAY places", "STAY stay", "TRIP trip", "NOTE text", "NOTE hasNote", "LABEL labelIds", "LABEL text", "WEATHER weather", "PHOTO photos", "PHOTO -"} <= count["evidence"].keys():
    sys.exit("something was never found, so it was not compared")
c.finish()
