"""Compares notes, also those on a Memos server, which this script plays. Arguments: seed, random steps."""
import http.server
import json
import random
import re
import sys
import threading
from datetime import datetime, timedelta, timezone

from both import PORT, SIDES, Comparison, everywhere, sql, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "120"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
day = datetime(2025, 6, 10, tzinfo=timezone.utc)
at = lambda minutes: (day + timedelta(minutes=minutes)).strftime("%Y-%m-%dT%H:%M:%SZ")
memos, old, asked = [], False, {"java": [], "go": []}


class Memos(http.server.BaseHTTPRequestHandler):
    def reply(self, status, content):
        body = json.dumps(content).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def handle_request(self, body=None):
        _, side, rest = self.path.split("/", 2)
        asked[side].append((self.command, re.sub(r"%\w\w|\+", "~", rest.split("?")[0]), sorted(self.path.partition("?")[2].split("&")), body))
        if self.headers["Authorization"] != "Bearer secret":
            self.reply(401, {})
        elif old and rest.startswith("api/memos"):
            self.reply(404, {})
        elif body is not None:
            self.reply(200, {"name": "memos/new", "uid": "new", "content": body["content"], "createTime": body["createTime"]})
        else:
            page = 1 if "pageToken=2" in self.path else 0
            period = [int(t) for t in re.findall(r"timestamp%28(\d+)%29", self.path)] or [0, 1 << 40]
            found = [m for m in memos if period[0] <= datetime.fromisoformat(m["createTime"]).timestamp() <= period[1]]
            self.reply(200, {"memos": found[page::2], "nextPageToken": "" if page else "2"})

    do_GET = handle_request

    def do_POST(self):
        self.handle_request(json.loads(self.rfile.read(int(self.headers["Content-Length"]))))

    def log_message(self, *args):
        pass


server = http.server.ThreadingHTTPServer(("0.0.0.0", PORT + 98), Memos)
threading.Thread(target=server.serve_forever, daemon=True).start()

token = user("notes")
signed_in = {"Cookie": "gp_session=" + token}
# English texts of failed connections are different, and coordinates in the last digits.
near = lambda a, b: isinstance(a, float) and isinstance(b, (int, float)) and abs(a - b) < 1e-9
c = Comparison({"Not Found", "Use ISO-8601 time format"}, accepted=lambda a, b: a == "?" or near(a, b) or str(a).startswith("Unable to") or str(a) in ("Invalid note request", "HTTP 404 Not Found"))
for side, host in {"java": "host.docker.internal", "go": "127.0.0.1"}.items():
    c.saved[side].update(memos=f"http://{host}:{PORT + 98}/{side}")
clean = c.clean
c.clean = lambda v, key=None: re.sub(r"http://[\w.]+:\d+/\w+", "MEMOS", clean(v, key)) if isinstance(v, str) else clean(v, key)
both = lambda method, path, body=None, save=None: c.both(method, path, body, signed_in, save)
CONFIG = "/integrations/memos"


def same_requests(what):
    a, b = asked["java"][:], asked["go"][:]
    asked["java"].clear(), asked["go"].clear()
    c.checked += 1
    if a != b:
        c.different += 1
        print(f"--- {what} asks Memos\n    java {str(a)[:600]}\n    go   {str(b)[:600]}")


# A day with stays, trips, points and gaps, with the same IDs in both databases.
places = [(49.80 + i * 0.03, 24.0 + i * 0.05) for i in range(5)]
items, minute = [], 60
for i in range(12):
    length = rnd.randrange(20, 90)
    (lat, lon), (lat2, lon2) = places[i % 5], places[(i + 1) % 5]
    kind = "STAY" if i % 2 == 0 else "TRIP"
    items.append((kind, 100 + i, minute, length))
    who = "(SELECT id FROM users WHERE email = 'notes@example.invalid')"
    if kind == "STAY":
        everywhere(f"""INSERT INTO timeline_stays (id, user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
            VALUES ({100 + i}, {who}, '{at(minute)}', {length * 60}, st_setsrid(st_makepoint({lon}, {lat}), 4326), 'Place {i}', now(), now())""")
    else:
        everywhere(f"""INSERT INTO timeline_trips (id, user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
            VALUES ({100 + i}, {who}, '{at(minute)}', {length * 60}, 1000, st_setsrid(st_makepoint({lon}, {lat}), 4326), st_setsrid(st_makepoint({lon2}, {lat2}), 4326), 'CAR', now(), now())""")
        for m in sorted(rnd.sample(range(length), rnd.choice((0, 1, 5)))):
            everywhere(f"""INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, created_at)
                VALUES ({who}, 'x', st_setsrid(st_makepoint({lon + 0.001 * m}, {lat}), 4326), '{at(minute + m)}', now())""")
    minute += length + rnd.choice((0, 0, 45))
end = minute + 60

keep = {"note": lambda b: b["id"]}
range_ = lambda a, b: f"?from={at(a)}&to={at(b)}"
for body in ({}, {"contentMarkdown": " "}, b"[]", b"{", {"contentMarkdown": "x", "title": "x" * 256}, {"contentMarkdown": "x", "anchorType": "PLACE"},
             {"contentMarkdown": "x", "eventTime": "yesterday"}, {"contentMarkdown": "x", "destination": "x"}, {"contentMarkdown": "x", "visibility": "x"},
             {"contentMarkdown": "x", "anchorType": "STAY", "anchorId": 999}, {"contentMarkdown": "x", "anchorType": "TRIP", "anchorId": 100},
             {"contentMarkdown": "x", "anchorType": "STAY"}, {"contentMarkdown": "x", "anchorId": 100, "eventTime": at(5)},
             {"contentMarkdown": "x", "eventTime": at(3), "latitude": 1}, {"contentMarkdown": "x", "destination": "MEMOS"},
             {"contentMarkdown": "# T\n**b** [a](b) `c`\n```\nx\n```\n> q", "title": " t ", "eventTime": at(1), "latitude": 1.5, "longitude": -2.5}):
    both("POST", "/notes", body, keep)
for body in ({}, {"contentMarkdown": ""}, {"contentMarkdown": "changed " * 100}, {"contentMarkdown": "y", "title": "", "latitude": 3}, {"contentMarkdown": "y", "title": "z", "latitude": 3, "longitude": 4, "eventTime": at(2)}):
    both("PATCH", "/notes/{note}", body)
for path in ("/notes/999999", "/notes/x"):
    both("PATCH", path, {"contentMarkdown": "y"})
    both("DELETE", path)
both("DELETE", "/notes/{note}")
both("DELETE", "/notes/{note}")
for query in ("?from=x", "?from=&to=", f"?from={at(9)}&to={at(1)}", range_(0, end) + "&limit=x", range_(0, end) + "&limit=-1", range_(0, end) + "&latitude=x", range_(0, end) + "&includeExternal=x"):
    both("GET", "/notes/search" + query)
    both("GET", "/notes/map-markers" + query)

both("GET", CONFIG)
for body in ({}, {"enabled": True}, {"enabled": True, "serverUrl": "{memos}"}, {"enabled": False, "serverUrl": "x"}, {"enabled": False, "serverUrl": "ftp://x"},
             {"enabled": False, "serverUrl": "http://169.254.169.254"}, {"enabled": False, "defaultVisibility": "x"}, {"enabled": False},
             {"enabled": True, "serverUrl": "{memos}/", "apiKey": "wrong", "includeTags": [" #a ", "a", "##", None, "b"], "maxNotesPerRequest": 0, "maxContentBytes": -5}):
    both("PUT", CONFIG, body)
    both("GET", CONFIG)
for body in ({}, {"serverUrl": "{memos}"}, {"serverUrl": "{memos}", "apiKey": "secret"}, {"serverUrl": "{memos}/", "apiKey": "********"}, {"serverUrl": "nowhere", "apiKey": "x"},
             {"serverUrl": "http://169.254.169.254", "apiKey": "x"}):
    both("POST", CONFIG + "/connection-tests", body)
same_requests("testing")
both("GET", "/notes/search" + range_(0, end))
asked["java"].clear(), asked["go"].clear()

words = ["#work", "**bold**", "walk", "Київ", "😀", "[x](y)", "\n", "`c`", "long " * 120]
for step in range(steps):
    kind = rnd.choice(("create", "create", "search", "search", "markers", "change", "delete", "memos", "config"))
    text = " ".join(rnd.choices(words, k=rnd.randint(1, 12))) + "."
    if kind == "create":
        body = {"contentMarkdown": text, "eventTime": at(rnd.randrange(end))}
        if rnd.random() < 0.4:
            item = rnd.choice(items)
            body.update(anchorType=item[0], anchorId=item[1])
            if rnd.random() < 0.7:
                body.pop("eventTime")
        if rnd.random() < 0.3:
            body.update(latitude=round(rnd.uniform(49, 50), 5), longitude=round(rnd.uniform(24, 25), 5))
        if rnd.random() < 0.3:
            body.update(destination=rnd.choice(("MEMOS", "GEOPULSE")), visibility=rnd.choice(("PRIVATE", "PUBLIC")))
        both("POST", "/notes", body, keep)
        same_requests(body)
    elif kind in ("search", "markers"):
        a, b = sorted(rnd.sample(range(end), 2))
        query = range_(a, b) if rnd.random() < 0.5 else range_(0, end)
        if kind == "markers":
            both("GET", "/notes/map-markers" + query + rnd.choice(("", "&coordinatePrecision=1", "&coordinatePrecision=9")))
        else:
            both("GET", "/notes/search" + query + rnd.choice(("", "", "&limit=3", "&latitude=49.83&longitude=24.05&radiusMeters=3000", "&includeExternal=false")))
        same_requests(query)
    elif kind == "change":
        both("PATCH", "/notes/{note}", {"contentMarkdown": text, "title": rnd.choice((None, "T")), "eventTime": rnd.choice((None, at(rnd.randrange(end))))})
    elif kind == "delete":
        both("DELETE", "/notes/{note}")
    elif kind == "memos":
        old = rnd.random() < 0.3
        memos.append({"name": f"memos/{step}", "content": text, "createTime": at(rnd.randrange(end)), "updateTime": at(end), "tags": rnd.sample(("a", "b", "#c"), rnd.randrange(3))})
        if rnd.random() < 0.4:
            memos[-1].update(uid=f"u{step}", snippet=rnd.choice((" given ", "")), location={"latitude": 49.8, "longitude": 24.1, "placeholder": "x"})
    else:
        both("PUT", CONFIG, {"enabled": rnd.random() < 0.8, "serverUrl": "{memos}", "apiKey": "secret", "searchCacheEnabled": False, "defaultSaveDestination": rnd.choice((None, "MEMOS", "GEOPULSE")),
                             "excludeTags": rnd.choice(([], ["c"], None)), "includeTags": rnd.choice(([], ["a", 'b"']), ), "maxNotesPerRequest": rnd.choice((None, 3)), "maxContentBytes": rnd.choice((None, 100))})
        both("GET", CONFIG)
both("GET", "/notes/search" + range_(0, end))
c.finish()
