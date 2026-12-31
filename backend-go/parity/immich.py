"""Compares the photos of Immich, with one fake server for both backends. Arguments: seed, random steps."""
import http.server
import json
import random
import sys
import threading

from both import PORT, SIDES, Comparison, everywhere, query, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "250"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
ALBUMS = [f"a{n:07d}-0000-4000-8000-000000000000" for n in range(3)]
KYIV, LVIV = (50.4501, 30.5234), (49.8397, 24.0297)
mode = "well"  # or a way to be broken
asked = 0


def asset(n):
    where = rnd.choice((KYIV, KYIV, LVIV, None))
    day, second = rnd.randrange(1, 11), rnd.randrange(86400)
    a = {"id": f"c{n:07d}-0000-4000-8000-000000000000", "ownerId": rnd.choice(("me", "me", "me", "friend")), "type": rnd.choice(("IMAGE", "IMAGE", "IMAGE", "VIDEO")),
         "originalFileName": rnd.choice((f"IMG_{n}.jpg", None)), "isFavorite": rnd.choice((True, False, None)), "isArchived": rnd.random() < 0.05, "isTrashed": rnd.random() < 0.05,
         "fileCreatedAt": f"2026-03-{day:02d}T{second // 3600:02d}:{second // 60 % 60:02d}:{second % 60:02d}.{rnd.choice(('000', '123'))}Z",
         "visibility": rnd.choice(("timeline", "timeline", "timeline", "archive", "hidden", "locked")), "albums": rnd.sample(ALBUMS, rnd.randrange(3))}
    if rnd.random() < 0.3:
        a |= {"width": 4000, "height": 3000}
    if rnd.random() < 0.95:
        spread = rnd.choice((0, 0.00004, 0.001, 0.02))
        a["exifInfo"] = {"exifImageWidth": rnd.choice((1600, None)), "exifImageHeight": rnd.choice((1200, None)), "rating": rnd.choice((None, 0, 3, 5, -1)),
                         "city": None if where is None else "Kyiv" if where == KYIV else "Lviv", "country": where and "Ukraine",
                         "latitude": where and where[0] + rnd.uniform(-spread, spread), "longitude": where and where[1] + rnd.uniform(-spread, spread)}
    return a


PHOTOS = sorted((asset(n) for n in range(400)), key=lambda a: a["fileCreatedAt"], reverse=True)


class Immich(http.server.BaseHTTPRequestHandler):
    def reply(self, status, content, kind="application/json"):
        body = content if isinstance(content, bytes) else json.dumps(content).encode()
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def answer(self):
        global asked
        asked += 1
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        path = self.path.partition("?")[0]
        if self.headers.get("x-api-key") != "key":
            return self.reply(401, {"message": "Invalid API key"})
        if mode != "well":
            return self.reply(*{"down": (500, {}), "html": (200, b"<html>", "text/html"), "empty": (200, b""), "array": (200, []), "missing": (404, {})}[mode])
        if path == "/api/users/me":
            return self.reply(200, {"id": "me"})
        if path == "/api/albums":
            return self.reply(200, [{"id": a, "albumName": name, "assetCount": count} for a, name, count in zip(ALBUMS, ("Summer", None, ""), (4, 0, None))])
        if path.startswith("/api/assets/"):
            known = any(p["id"] in path for p in PHOTOS)
            return self.reply(200 if known else 404, b"a picture" if known else {}, "image/jpeg" if known else "application/json")
        if path == "/api/search/metadata":
            q = json.loads(body)
            found = [p for p in PHOTOS if p["type"] == q.get("type", p["type"]) and q.get("takenAfter", "") <= p["fileCreatedAt"] <= q.get("takenBefore", "9")
                     and all((p.get("exifInfo") or {}).get(k) == q[k] for k in ("city", "country") if q.get(k)) and all(a in p["albums"] for a in q.get("albumIds") or ())]
            size, page = q.get("size") or 100, q.get("page") or 1
            items = [{k: v for k, v in p.items() if k != "albums"} for p in found[(page - 1) * size:page * size]]
            return self.reply(200, {"assets": {"total": len(items), "count": len(items), "items": items, "nextPage": str(page + 1) if len(found) > page * size else None}})
        self.reply(404, {})

    do_GET = do_POST = answer

    def log_message(self, *_):
        pass


class Server(http.server.ThreadingHTTPServer):
    request_queue_size = 100


threading.Thread(target=Server(("0.0.0.0", PORT + 94), Immich).serve_forever, daemon=True).start()
signed_in = {"Cookie": "gp_session=" + user("photos")}
# Java names "?" as the field of a body that is no object, and says in other words what was wrong with an answer of Immich.
c = Comparison({"HTTP 404 Not Found"}, lambda a, b: a == "?" or "Could not read photos from Immich: " in str(a) and str(a).split("Immich: ")[0] == str(b).split("Immich: ")[0])
c.saved = {"java": {"immich": f"http://host.docker.internal:{PORT + 94}"}, "go": {"immich": f"http://127.0.0.1:{PORT + 94}"}}
clean = c.clean
c.clean = lambda v, key=None: clean(v.replace("host.docker.internal", "127.0.0.1") if isinstance(v, str) else v, key)
found = {"photos": 0, "markers": 0, "stays": 0}


def both(method, path, body=None):
    a = c.both(method, "/integrations/immich" + path, body, signed_in)
    b = a["body"]
    if a["status"] == 200 and isinstance(b, (dict, list)):
        found["photos"] += len(b.get("photos") or ()) if isinstance(b, dict) else 0
        found["markers"] += len(b) if isinstance(b, list) and "markers" in path else len(b.get("markers") or ()) if isinstance(b, dict) else 0
        if "timeline-imports" in path:
            found["stays"] += sum(len(v) for v in b.values() if isinstance(v, list)) if isinstance(b, dict) else len(b)
    return b


settings = {"serverUrl": "{immich}", "apiKey": "key", "enabled": True}
MARCH = "from=2026-03-01T00:00:00Z&to=2026-03-12T00:00:00Z"
both("GET", "")
for path in ("/albums", f"/photos/search?{MARCH}", f"/photos/{PHOTOS[0]['id']}/thumbnail", f"/timeline-imports/preview?{MARCH}"):
    both("GET", path)  # not connected yet
for body in ({}, b"[]", b"{", {**settings, "serverUrl": " "}, {**settings, "apiKey": ""}, {**settings, "enabled": None}, {**settings, "serverUrl": "ftp://x"},
             {**settings, "serverUrl": "http://169.254.169.254"}, {**settings, "enabled": False}, {**settings, "serverUrl": " {immich}/ "}, settings):
    both("PUT", "", body)
    both("GET", "")
for body in ({}, {"serverUrl": "{immich}"}, {"serverUrl": "{immich}", "apiKey": "wrong"}, {"serverUrl": "{immich}", "apiKey": "key"}, {"serverUrl": "{immich}/"}, {"serverUrl": "x"},
             {"serverUrl": "http://169.254.169.254", "apiKey": "key"}):
    both("POST", "/connection-tests", body)
both("GET", "/albums")
for q in ("", "from=x&to=y", "from=2026-03-01T00:00:00Z", MARCH + "&latitude=x", MARCH + "&limit=x", MARCH + "&limit=-1", MARCH + "&limit=0", MARCH + "&radiusMeters=x", MARCH + "&radiusMeters=-5&latitude=50&longitude=30",
          MARCH + "&latitude=99&longitude=30", MARCH + "&latitude=50.45", "from=2026-03-12T00:00:00Z&to=2026-03-01T00:00:00Z", MARCH + "&city=&country="):
    for kind in ("search", "map-markers", "by-marker"):
        both("GET", f"/photos/{kind}?{q}" + ("&markerLatitude=50.4501&markerLongitude=30.5234" if kind == "by-marker" else ""))
for q in ("markerLatitude=50", "markerLatitude=x&markerLongitude=1", "coordinatePrecision=x&markerLatitude=50&markerLongitude=1"):
    both("GET", f"/photos/by-marker?{MARCH}&{q}")
for photo in (PHOTOS[0]["id"], "c9999999-0000-4000-8000-000000000000", "x"):
    for size in ("thumbnail", "preview", "download"):
        both("GET", f"/photos/{photo}/{size}")
for step in range(steps):
    if rnd.random() < 0.06:
        mode = rnd.choice(("down", "html", "empty", "array", "missing"))
    first, last = sorted(rnd.sample(range(1, 13), 2))
    q = f"from=2026-03-{first:02d}T{rnd.randrange(24):02d}:00:00Z&to=2026-03-{last:02d}T{rnd.randrange(24):02d}:59:59{rnd.choice(('', '.999'))}Z"
    lat, lon = rnd.choice((KYIV, LVIV))
    if rnd.random() < 0.4:
        q += f"&latitude={lat}&longitude={lon}" + rnd.choice(("", "&radiusMeters=5", "&radiusMeters=150.5", "&radiusMeters=3000"))
    q += rnd.choice(("", "", "", "&city=Kyiv", "&country=Ukraine", "&city=Lviv&country=Ukraine"))
    kind = rnd.choice(("search", "map-markers", "by-marker", "plan", "plan"))
    if kind == "plan":
        both("GET", f"/timeline-imports/preview?{q}" + rnd.choice(("", f"&albumId={rnd.choice(ALBUMS)}", "&minimumPhotos=3", "&timezone=Europe/Kyiv")))
    else:
        q += rnd.choice(("", "&limit=3", "&limit=50"))
        q += rnd.choice(("", "&coordinatePrecision=3", "&coordinatePrecision=5", "&coordinatePrecision=9")) if kind != "search" else ""
        both("GET", f"/photos/{kind}?{q}" + (f"&markerLatitude={round(lat, 4)}&markerLongitude={round(lon, 4)}" if kind == "by-marker" else ""))
    mode = "well"
both("PUT", "", {**settings, "enabled": False})
both("GET", f"/photos/search?{MARCH}")
c.state("the settings", lambda side: query(side, "SELECT immich_preferences - 'serverUrl' - 'apiKey' - 'revision' FROM users"))
print("compared:", found, f"and {asked} requests to Immich")
if min(found.values()) < steps // 4 or asked < steps:
    print("too little was compared")
    c.different += 1
c.finish()
