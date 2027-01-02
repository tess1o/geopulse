"""Compare the AI chat and MCP with Java: assistant.py [seed]. A fake model asks for the tool that is named in the question, and answers with what the tool said.
So each tool is used through the chat and through MCP with random arguments, for users in several time zones and their friends. What the model gets is compared as well."""
import json
import math
import random
import re
import sys
import threading
import urllib.error
import urllib.request
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from both import PORT, SIDES, Comparison, at_once, compare, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
ZONES = {"anna": "Europe/Kyiv", "ben": "America/New_York", "carl": "Asia/Kolkata", "AnnaTwo": "UTC", "dora": "UTC"}
CITIES = [("Kyiv", "Ukraine"), ("Lviv", "Ukraine"), ("London", "Canada"), ("London", "United Kingdom"), ("Québec/x", None), (None, "France")]
TYPES = ["WALK", "BICYCLE", "RUNNING", "CAR", "CAR", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN", None]
END = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(minutes=3)
BEGIN = END - timedelta(days=420)
text = lambda s: "NULL" if s is None else "'" + str(s).replace("'", "''") + "'"
iso = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")
photos, seen = [], {side: [] for side in SIDES}


class Fakes(BaseHTTPRequestHandler):
    """The model at /java/v1 and /go/v1, and Immich."""

    def answer(self, status, value):
        body = value.encode() if isinstance(value, str) else json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.answer(200, {"data": [{"id": "b"}, {"id": "a", "extra": 1}]} if self.path.endswith("/models") else {"id": "me"}) if self.headers["Authorization"] != "Bearer wrong" else self.answer(401, {"error": {}})

    def do_POST(self):
        asked = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.path.startswith("/api/search"):
            found = [p for p in photos if asked.get("takenAfter", "") <= p["fileCreatedAt"] < asked.get("takenBefore", "9")]
            page, size = asked.get("page") or 1, asked.get("size") or 40
            items = found[(page - 1) * size:page * size]
            return self.answer(200, {"assets": {"total": len(found), "count": len(items), "items": items, "nextPage": str(page + 1) if page * size < len(found) else None}})
        seen[self.path.split("/")[1]].append((self.headers["Authorization"], asked))
        last = asked["messages"][-1]
        said, reason = {"role": "assistant", "content": last.get("content")}, "stop"
        if last["role"] == "user" and (m := re.match(r"FAIL (\d+) (.*)", last["content"])):
            return self.answer(int(m[1]), m[2])
        if last["role"] == "user" and (m := re.match(r"USE (\w+) (.*)", last["content"], re.S)):
            said = {"role": "assistant", "content": None, "tool_calls": [{"id": "call_1", "type": "function", "function": {"name": m[1], "arguments": m[2]}}]}
            reason = "tool_calls"
        elif last.get("content") == "TOO LONG":
            reason = "length"
        self.answer(200, {"id": "x", "object": "x", "created": 1, "model": "m", "choices": [{"index": 0, "message": said, "finish_reason": reason}], "usage": {"prompt_tokens": 1, "completion_tokens": 2, "total_tokens": 3}})

    def log_message(self, *_):
        pass


threading.Thread(target=ThreadingHTTPServer(("0.0.0.0", PORT + 95), Fakes).serve_forever, daemon=True).start()
HOST = {"java": f"http://host.docker.internal:{PORT + 95}", "go": f"http://127.0.0.1:{PORT + 95}"}


def near(a, b):
    return isinstance(a, (int, float)) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-6)


# Go tells the model which argument is wrong where Java has an exception of its own, and numbers of an error are always numbers.
texts = {"HTTP Error", "places contains an unknown place", "Friend exists but has not granted live location access.", "LIVE_PERMISSION_DENIED: Friend exists but has not granted live location access."}
c = Comparison(texts, accepted=lambda a, b: near(a, b) or isinstance(a, str) and isinstance(b, str) and a.replace("host.docker.internal", "127.0.0.1").replace("/java/v1", "/go/v1") == b)
sessions = {name: user(name) for name in ZONES}
everywhere("""INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('weather.ongoing.enabled', 'false', 'BOOLEAN', 'weather', now()), ('weather.backfill.enabled', 'false', 'BOOLEAN', 'weather', now()),
    ('weather.enabled', 'true', 'BOOLEAN', 'weather', now()), ('ai.tool-result.max-length', '20000000', 'INTEGER', 'ai', now())
    ON CONFLICT (key) DO UPDATE SET value = excluded.value""")
for side in SIDES:
    c.saved[side] |= sessions | {"host": HOST[side], "side": side}
for n, (name, zone) in enumerate(ZONES.items()):
    me, base = f"(SELECT id FROM users WHERE full_name = '{name}')", 1000 * (n + 1)
    rows = [f"UPDATE users SET timezone = '{zone}' WHERE id = {me}"]
    names = {}
    for i in range(12):
        city, country = CITIES[i % 6]
        names[base + i] = rnd.choice(["Home", "Café \"x\"", "O'Hara", "Парк"]) + f" {i % 9}"
        if i % 2:
            rows.append(f"INSERT INTO favorite_locations (id, user_id, name, city, country, type, geometry) VALUES ({base + i}, {me}, {text(names[base + i])}, {text(city)}, {text(country)}, 'POINT', st_setsrid(st_makepoint({i}, 50), 4326))")
        else:
            rows.append(f"INSERT INTO reverse_geocoding_location (id, user_id, display_name, city, country, provider_name, request_coordinates, result_coordinates, created_at, last_accessed_at) VALUES ({base + i}, {me}, {text(names[base + i])}, {text(city)}, {text(country)}, 'x', st_setsrid(st_makepoint({i}, 50), 4326), st_setsrid(st_makepoint({i}, 50), 4326), now(), now())")
    moment, number = BEGIN, base * 100
    while moment < END and name != "dora":
        number += 1
        i, seconds = base + rnd.randrange(12), rnd.choice([400, 3600, 20000, 40000, 150000]) + rnd.randrange(300)
        rows.append(f"""INSERT INTO timeline_stays (id, user_id, timestamp, stay_duration, location, location_name, {"favorite_id" if i % 2 else "geocoding_id"}, location_source, created_at, last_updated)
            VALUES ({number}, {me}, '{iso(moment)}', {seconds}, st_setsrid(st_makepoint({i - base}, 50), 4326), {text(names[i])}, {i}, {"'FAVORITE'" if i % 2 else "'GEOCODING'"}, now(), now())""")
        if rnd.random() < .3:
            rows.append(f"INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location) VALUES ({me}, 'Note {number}', {text('x' * rnd.choice([5, 300]))}, {text('é' * rnd.choice([5, 300]))}, '{iso(moment)}', st_setsrid(st_makepoint({i - base}, 50), 4326))")
        moment += timedelta(seconds=seconds)
        if rnd.random() < .1:
            moment += timedelta(hours=30)
        length = rnd.randrange(100, 9000)
        rows.append(f"""INSERT INTO timeline_trips (id, user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
            VALUES ({number}, {me}, '{iso(moment)}', {length}, {rnd.randrange(50, 90000)}, {text(rnd.choice(TYPES if name == "carl" else TYPES[:-1]))}, st_setsrid(st_makepoint(1, 2), 4326), st_setsrid(st_makepoint(1, 3), 4326), now(), now())""")
        moment += timedelta(seconds=length)
        if rnd.random() < .5:
            photos.append({"id": f"{name}-{number}", "ownerId": "me", "originalFileName": "a.jpg", "fileCreatedAt": iso(moment), "type": "IMAGE", "exifInfo": {"latitude": 50.0, "longitude": 3.0, "city": "Kyiv", "country": "Ukraine"}})
    if name != "dora":
        rows.append(f"INSERT INTO gps_points (user_id, device_id, timestamp, coordinates, accuracy, altitude, velocity, battery, source_type, created_at) SELECT {me}, 'phone', '{iso(END)}'::timestamptz - n * interval '6 hours', st_setsrid(st_makepoint(3, 50), 4326), 5, 100, 3, 80, 'OWNTRACKS', now() FROM generate_series({rnd.randrange(2)}, 1500) n")
        for d in range(0, 420):
            at = BEGIN + timedelta(days=d, hours=rnd.randrange(24))
            rows.append(f"INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, temperature, weather_code, rain) VALUES ({me}, 'OPEN_METEO', 'ONGOING', {rnd.choice([50, -33.5])}, {rnd.choice([3, -74])}, 50, {d}, '{iso(at)}', {rnd.randrange(-5, 30)}, {rnd.choice([0, 1, 3, 61])}, 0)")
        for i in range(8):
            at = BEGIN + timedelta(days=rnd.randrange(400))
            rows.append(f"INSERT INTO timeline_labels (user_id, name, start_time, end_time) VALUES ({me}, 'Label {i}', '{iso(at)}', '{iso(at + timedelta(hours=rnd.randrange(5, 200)))}')")
            rows.append(f"INSERT INTO trips (id, user_id, name, start_time, end_time, status, created_at, updated_at) VALUES ({base + i}, {me}, 'Plan {i}', '{iso(at)}', '{iso(at + timedelta(days=5))}', '{rnd.choice(['COMPLETED', 'CANCELLED', 'UPCOMING'])}', now(), now())")
            rows.append(f"INSERT INTO trip_plan_items (trip_id, title, latitude, longitude, order_index, created_at, updated_at) SELECT {base + i}, 'Stop ' || n, 50, n, n, now(), now() FROM generate_series(1, {rnd.randrange(4)}) n")
        rows.append(f"INSERT INTO geofence_rules (id, owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds, status) VALUES ({base}, {me}, 'Rule', 2, 2, 1, 1, true, true, 0, 'ACTIVE')")
        for i in range(40):
            rows.append(f"INSERT INTO geofence_events (owner_user_id, rule_id, subject_user_id, subject_display_name, event_type, occurred_at, title, message, delivery_status, seen_at) VALUES ({me}, {base}, {me}, 'S', '{rnd.choice(['ENTER', 'LEAVE'])}', '{iso(BEGIN + timedelta(days=i * 10, minutes=rnd.randrange(900)))}', 'T{i}', 'M', 'SKIPPED', {rnd.choice(['NULL', 'now()'])})")
    everywhere(";".join(rows))
friends = lambda a, b, live, line: f"""INSERT INTO user_friends (user_id, friend_id, created_at) SELECT a.id, b.id, now() FROM users a, users b WHERE (a.full_name, b.full_name) IN (('{a}', '{b}'), ('{b}', '{a}'));
    INSERT INTO user_friend_permissions (user_id, friend_id, share_live_location, share_timeline) SELECT b.id, a.id, {live}, {line} FROM users a, users b WHERE (a.full_name, b.full_name) = ('{a}', '{b}')"""
everywhere(";".join([friends("anna", "ben", "true", "true"), friends("anna", "carl", "false", "false"), friends("anna", "AnnaTwo", "true", "true"), friends("ben", "carl", "true", "true")]))
everywhere("ANALYZE")
cookie = lambda name: {"Cookie": f"gp_session={{{name}}}"}
json_headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}


def configure(name, **more):
    c.both("PUT", "/integrations/ai", {"enabled": True, "openaiApiUrl": "{host}/{side}/v1", "openaiModel": "m", "openaiApiKey": "secret", "apiKeyRequired": True} | more, cookie(name))


# 1. the settings
c.both("GET", "/integrations/ai", headers=cookie("dora"))
c.both("POST", "/ai/chat-completions", {"message": "hi"}, cookie("dora"))
for body in ({}, {"enabled": True}, {"enabled": True, "apiKeyRequired": True, "openaiApiUrl": "http://169.254.169.254/v1"}, {"openaiApiUrl": "ftp://x"}, {"enabled": True, "apiKeyRequired": True, "openaiModel": None}, {"enabled": "x"}, None,
             {"enabled": True, "apiKeyRequired": False, "openaiApiUrl": "{host}/{side}/v1", "reasoningEffort": " low ", "customSystemMessage": "Be short"}):
    c.both("PUT", "/integrations/ai", body, cookie("dora"))
    c.both("GET", "/integrations/ai", headers=cookie("dora"))
    if (body or {}).get("openaiApiUrl", "").startswith("{host}"):
        c.both("POST", "/ai/chat-completions", {"message": "hi"}, cookie("dora"))
configure("dora", reasoningEffort="none", customSystemMessage="  ")
c.both("GET", "/integrations/ai", headers=cookie("dora"))
c.both("PUT", "/integrations/ai", {"enabled": True, "openaiApiUrl": "{host}/{side}/v1", "apiKeyRequired": True}, cookie("dora"))  # keeps the key
for message in ("hi", "TOO LONG", 'FAIL 400 {"error": {"message": "x"}}', "FAIL 401 {}", "FAIL 429 x", 'FAIL 400 {"error": {"code": "context_length_exceeded"}}', "FAIL 500 x", "FAIL 404 nothing", ""):
    c.both("POST", "/ai/chat-completions", {"message": message}, cookie("dora"))
configure("dora")
for message in ('FAIL 404 {"error": {"code": "model_not_found"}}', "FAIL 400 Bad Request"):
    c.both("POST", "/ai/chat-completions", {"message": message}, cookie("dora"))
for body in ({"openaiApiUrl": "{host}/{side}/v1", "isApiKeyNeeded": True}, {"openaiApiUrl": "{host}/{side}/v1", "openaiApiKey": "wrong", "isApiKeyNeeded": True}, {"openaiApiUrl": "", "isApiKeyNeeded": False}, {"openaiApiUrl": "{host}/{side}/v1", "isApiKeyNeeded": False}, {"openaiApiUrl": "file:///x"}, {}):
    c.both("POST", "/integrations/ai/connection-tests", body, cookie("dora"))
for path in ("/ai/system-messages/default", "/ai/system-messages/builtin"):
    c.both("GET", path, headers=cookie("dora"))
    c.both("GET", path)
# both can read what the other has stored
for a, b in (("java", "go"), ("go", "java")):
    sealed = query(a, "SELECT ai_settings_encrypted FROM users WHERE full_name = 'dora'")[0]
    query(b, f"UPDATE users SET ai_settings_encrypted = '{sealed}' WHERE full_name = 'anna'")
    query(b, "UPDATE users SET ai_settings_key_id = 'v1' WHERE full_name = 'anna'")
swapped = at_once(lambda side: c.send(side, "GET", "/integrations/ai", None, cookie("anna"), None)[1])
if any(s["openaiModel"] != "m" or not s["openaiApiKeyConfigured"] for s in swapped.values()):
    c.different += 1
    print("--- settings of the other backend", swapped)

# 2. the tools
for name in ("anna", "ben", "carl", "AnnaTwo"):
    configure(name)
c.both("PUT", "/integrations/immich", {"serverUrl": "{host}", "apiKey": "k", "enabled": True}, cookie("anna"))
mcp_session, used, items = {}, {}, 0


def mcp(side, name, method, params):
    def send(body, session=None):
        headers = {**json_headers, "Cookie": "gp_session=" + sessions[name]} | ({"Mcp-Session-Id": session} if session else {})
        with urllib.request.urlopen(urllib.request.Request(SIDES[side][0] + "/mcp", json.dumps(body).encode(), headers), timeout=60) as r:
            return r.headers.get("Mcp-Session-Id"), json.loads(r.read() or "null")
    if (side, name) not in mcp_session:
        mcp_session[side, name] = send({"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": {"protocolVersion": "2025-11-25", "capabilities": {}, "clientInfo": {"name": "x", "version": "1"}}})[0]
        send({"jsonrpc": "2.0", "method": "notifications/initialized"}, mcp_session[side, name])
    return send({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, mcp_session[side, name])[1]


def parse(v):
    try:
        return json.loads(v)
    except (TypeError, ValueError):
        return v


def order(v):  # Java does not sort what is equal
    if isinstance(v, dict):
        v = {k: order(x) for k, x in v.items() if k not in ("lastUpdated", "secondsAgo", "ageSeconds")}
        if "mostCommonRoute" in v:  # any of the most frequent ones
            v["mostCommonRoute"] = (v["mostCommonRoute"] or {}).get("count")
        v.pop("mostActiveDay", None)  # finding 15
        for where in ("highlights", "geographic"):
            (v.get(where) or {}).pop("busiestDay", None)  # any of the days with the most trips, see digest.py
        if isinstance(v.get("geographic"), dict):
            v["geographic"] = {k: sorted(x, key=str) if isinstance(x, list) else x for k, x in v["geographic"].items()}
        if "badges" in v:
            v["badges"] = sorted(v["badges"], key=lambda b: b["id"])
        if "stayDuration" in str(v.get("items"))[:400]:
            v["items"] = sorted(v["items"], key=lambda i: (i["stayDuration"], i["id"]))
        if v.get("cityName") == "London":
            v.pop("country", None)  # of a city in several countries: any in Java, the most frequent one in Go
        if "code" in v and "message" in v:
            v.pop("targetUser", None)
        if "candidates" in v:
            v["candidates"] = sorted(v["candidates"], key=lambda f: f["email"])
        return v
    if isinstance(v, list) and v and isinstance(v[0], dict) and ("groupKey" in v[0] or "totalDuration" in v[0] or "visits" in v[0]):
        return sorted((order(x) for x in v), key=lambda x: str([x.get(k) for k in ("groupKey", "cityName", "countryName", "name", "country")]))
    if isinstance(v, list) and v and isinstance(v[0], dict) and "showAsPreset" in v[0]:
        return sorted(v, key=lambda x: (x["startTime"], x["id"]))
    return [order(x) for x in v] if isinstance(v, list) else v


WRONG = {"TOOL_EXECUTION_ERROR", "INVALID_ARGUMENT", "INVALID_TARGET_SCOPE"}


def is_mistake(v):
    """Java: an exception, or a sentence. Go: always INVALID_ARGUMENT."""
    if isinstance(v, dict):
        return isinstance(v.get("error"), dict) and v["error"].get("code") in WRONG or v.get("error") == "mcp"
    return isinstance(v, str) and v.startswith(("INVALID_ARGUMENT", "INVALID_TARGET_SCOPE", "Missing required argument", "Invalid argument"))


def tool(who, name, /, **arguments):
    global items
    used[name] = used.get(name, 0) + 1
    chat = at_once(lambda side: c.send(side, "POST", "/ai/chat-completions", {"message": f"USE {name} {json.dumps(arguments)}"}, cookie(who), None))
    results = {side: parse(a[1]["response"]) if a[0] == 200 else (a[0], a[1]) for side, a in chat.items()}

    def by_mcp(side):
        answer = mcp(side, who, "tools/call", {"name": name, "arguments": arguments})
        if "error" in answer:
            return {"error": "mcp"}
        r = answer["result"]
        things = [parse(x["text"]) for x in r["content"]]
        return things[0] if len(things) == 1 else things
    for how, answers in (("chat", results), ("mcp", at_once(by_mcp))):
        c.checked += 1
        java, go = (c.clean(order(answers[side])) for side in ("java", "go"))
        if how == "chat" and not is_mistake(go):
            items += len(go) if isinstance(go, list) else 1
        two_mistakes = arguments.get("limit") in (0, 21) and all("INVALID_TIMELINE_REQUEST" in str(v) for v in (java, go))  # either may be told
        if is_mistake(java) and is_mistake(go) or two_mistakes:
            continue
        if is_mistake(java) and name == "getJourneyInsights" and who == "carl":  # finding 18: a trip without a type
            continue
        if found := compare(java, go, "", c.accepted):
            c.different += 1
            print(f"--- {how} {who} {name} {arguments}", *(f[:400] for f in found[:6]), sep="\n    ")


YEAR = END.year if END.timetuple().tm_yday > 10 else END.year - 1  # in the first days of January the year before, which ends before finding 31 begins
NEW_YEAR, YEAR_END = ((datetime(YEAR, *day, tzinfo=timezone.utc) - BEGIN).days for day in ((1, 5), (12, 26)))


def days(short=False, first=-5):
    a, b = sorted(BEGIN + timedelta(days=rnd.randrange(first, min(423, YEAR_END) if first == NEW_YEAR else 423)) for _ in "ab")
    if short:
        b = a + timedelta(days=rnd.choice([0, 1, 6]))
    return {"startDate": a.strftime("%Y-%m-%d"), "endDate": b.strftime("%Y-%m-%d")}


ids = lambda table, name: [int(i) for i in query("go", f"SELECT id FROM {table} WHERE user_id = (SELECT id FROM users WHERE full_name = '{name}') ORDER BY id")]
targets = [{}, {}, {"targetScope": "SELF"}, {"targetScope": "FRIEND", "targetUser": "ben"}, {"targetScope": "friend", "targetUser": " BEN@example.invalid "}, {"targetScope": "FRIEND"}, {"targetScope": "FRIEND", "targetUser": "carl"}, {"targetScope": "FRIEND", "targetUser": "nn"},
           {"targetScope": "FRIEND", "targetUser": "example"}, {"targetScope": "FRIEND", "targetUser": "ben and carl"}, {"targetScope": "FRIEND", "targetUser": "dora@example.invalid"}, {"targetScope": "FRIEND", "targetUser": "zoe"}, {"targetScope": "X"}]
for who in ("anna", "ben", "carl", "AnnaTwo"):
    for target in targets if who == "anna" else rnd.sample(targets, 4):
        tool(who, "queryTimeline", **days(True), **target)
    for name in ("getVisitedLocations", "getTripMovements", "getRoutePatterns"):
        tool(who, name, **days(rnd.random() < .5), **rnd.choice(targets))
        tool(who, name, **days())
    for group in ("LOCATION_NAME", "CITY", "COUNTRY", "DAY", "WEEK", "MONTH"):
        tool(who, "getStayStats", **days(first=NEW_YEAR if group == "MONTH" else -5), groupBy=group)  # finding 31: the last days of a year
    for group in ("MOVEMENT_TYPE", "ORIGIN_LOCATION_NAME", "DESTINATION_LOCATION_NAME", "DAY", "WEEK", "MONTH"):
        tool(who, "getTripStats", **days(first=NEW_YEAR if group == "MONTH" else -5), groupBy=group, **rnd.choice(targets[:3]))
    for name in ("getTodayDate", "listAccessibleTimelineFriends", "listAccessibleLiveFriends", "getCurrentStatus", "listFavoritePlaces", "getJourneyInsights", "getCoverageSummary", "getGpsStatus", "listVisitedCities", "listVisitedCountries", "listTrips", "listTimelineLabels", "searchNotes", "listGeofenceEvents"):
        tool(who, name)
    for target in ("", "ben", "carl", "nn", "zoe", "a,b", "anna"):
        tool(who, "getFriendLiveLocation", targetUser=target)
    for limit in (1, 0, 3, "2", 5000):
        tool(who, "listVisitedCities", limit=limit)
        tool(who, "listVisitedCountries", limit=limit)
    for words in ({"query": "Home"}, {"query": "ky", "type": "CITY"}, {"query": "x"}, {"query": "ukr", "type": "country"}, {"query": "a", "type": "NO"}, {"query": "Home", "type": "NO"}):
        tool(who, "searchVisitedPlaces", **words)
    for name in ("Kyiv", "London", "Québec/x", "Nowhere", "", " Lviv "):
        tool(who, "getCityDetails", name=name)
        tool(who, "getCountryDetails", name={"Kyiv": "Ukraine", "London": "Canada"}.get(name, name))
    favorite, geocoded = rnd.choice(ids("favorite_locations", who)), rnd.choice(ids("reverse_geocoding_location", who))
    for place in ({"type": "favorite", "id": favorite}, {"type": "GEOCODING", "id": geocoded}, {"type": "favorite", "id": 5}, {"type": "x", "id": 5}, {"type": "favorite"}, {"type": "favorite", "id": "x"}):
        tool(who, "getPlaceDetails", **place)
        tool(who, "getPlaceVisits", **place)
        tool(who, "getPlaceVisits", **place, page=rnd.randrange(3), size=rnd.choice([1, 5, 999]), sortBy="STAYDURATION", sortDirection=rnd.choice(["ASC", "desc"]))
    tool(who, "getPlaceVisits", type="favorite", id=favorite, page=-1)
    for when in ({"year": END.year}, {"year": END.year, "month": rnd.randrange(1, 13)}, {"year": BEGIN.year, "month": 12}, {"year": END.year, "month": 13}, {"year": 1999}, {}, {"year": "2026", "month": "3"}):
        tool(who, "getPeriodDigest", **when)
    for _ in range(4):
        tool(who, "getStatistics", **days())
        tool(who, "listTimelineLabels", **days(True))
        tool(who, "searchNotes", **days(), **rnd.choice([{}, {"limit": 3}, {"latitude": 50, "longitude": rnd.randrange(12), "radiusMeters": 5000}, {"latitude": 50}, {"latitude": 95, "longitude": 1, "radiusMeters": 1}]))
        tool(who, "searchPhotos", **days(), **rnd.choice([{}, {"limit": 3}, {"city": "Kyiv"}, {"country": "x"}, {"latitude": 50, "longitude": 3, "radiusMeters": 500}]))
        tool(who, "getWeather", **days(), **rnd.choice([{}, {"limit": 1}, {"limit": 7}, {"latitude": 50, "longitude": 3, "radiusKm": 100}, {"latitude": 50.5, "longitude": 3, "radiusKm": 0}, {"radiusKm": "x"}]))
        tool(who, "listGeofenceEvents", **days(), **rnd.choice([{}, {"eventType": "enter"}, {"eventType": "X"}, {"unreadOnly": True}, {"unreadOnly": "true", "limit": 2}]))
    for wrong in ({"startDate": "2026-05-01", "endDate": "2026-04-01"}, {"startDate": "2026-05-01"}, {"startDate": "1.5.2026", "endDate": "2026-05-02"}, {}):
        for name in ("getStatistics", "listTimelineLabels", "searchNotes", "getWeather", "searchPhotos", "listGeofenceEvents"):
            tool(who, name, **wrong)
    for status in ("COMPLETED", "upcoming", "X"):
        tool(who, "listTrips", status=status)
    for trip in (rnd.choice(ids("trips", who)), 5, "x"):
        tool(who, "getTripDetails", tripId=trip)
    for kind, table in (("STAY", "timeline_stays"), ("trip", "timeline_trips"), ("DATA_GAP", "timeline_stays"), ("X", "timeline_stays")):
        tool(who, "explainTimelineEvent", kind=kind, id=rnd.choice(ids(table, who)))
    period = lambda: {"fromDate": days()["startDate"]}
    for q in ({}, period(), {"text": "Home"}, {"trip": {"types": ["WALK"], "minDistanceMeters": 100}}, {"places": [{"type": "CITY", "name": "Kyiv"}]}, {"weather": {"conditions": ["RAIN"]}}, {"hasNote": True}, {"photos": {"hasPhotos": True}},
              {"weather": {"rain": True}}, {"weather": {"conditions": ["HAIL"]}}, {"places": [{"type": "FAVORITE", "id": 5}]}, {"text": 5}, None):
        for more in rnd.choice([({},), ({"limit": 20}, {"limit": 21}), ({"limit": 1}, {"limit": 0}), ({"limit": "5"}, {"other": 1})]):
            tool(who, "searchTimeline", query=q, **more)

# 3. what the model got
for i, (java, go) in enumerate(zip(seen["java"], seen["go"])):
    slim = lambda r: (r[0], {k: v for k, v in r[1].items() if k != "messages"} | {"system": r[1]["messages"][0]})
    if found := compare(slim(java), slim(go)):
        c.different += 1
        print(f"--- request {i} to the model", *(f[:300] for f in found[:5]), sep="\n    ")
        break
tools_of = {side: mcp(side, "anna", "tools/list", {})["result"]["tools"] for side in SIDES}
for side in SIDES:
    tools_of[side].sort(key=lambda t: t["name"])
if found := compare(tools_of["java"], tools_of["go"]):
    c.different += 1
    print("--- tools/list", *(f[:300] for f in found[:5]), sep="\n    ")
missing = {t["name"] for t in tools_of["java"]} - set(used)
print(f"{len(used)} tools, {items} things returned, {len(seen['java'])} and {len(seen['go'])} requests to the model")
if missing or items < 1000:
    sys.exit(f"too little was compared: {missing or items}")
c.finish()
