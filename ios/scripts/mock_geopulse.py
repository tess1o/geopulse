"""Minimal stand-in for the GeoPulse API, for the simulator smoke test.

POST /api/v1/gps/points (token "smoke-token") appends each body as a JSON line to the file given as the
second argument. The read endpoints the Timeline uses (session token "smoke-session") answer with a sample
day and are logged as {"get": path}.
Usage: python3 -I mock_geopulse.py <port> <requests.jsonl>
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = int(sys.argv[1])
OUT = sys.argv[2]


def sample_day(query):
    day = query.get("from", ["2026-12-22T00:00:00Z"])[0][:10]
    return {
        "stays": [
            {"id": 1, "timestamp": f"{day}T00:00:00Z", "locationName": "Home", "city": "Lviv", "country": "Ukraine",
             "stayDuration": 28800, "latitude": 49.8419, "longitude": 24.0315},
            {"id": 2, "timestamp": f"{day}T08:30:00.123456Z", "locationName": "Office", "city": "Lviv",
             "country": "Ukraine", "stayDuration": 30600, "latitude": 49.8600, "longitude": 24.0315},
        ],
        "trips": [
            {"id": 3, "timestamp": f"{day}T08:00:00Z", "latitude": 49.8419, "longitude": 24.0315,
             "endLatitude": 49.8600, "endLongitude": 24.0315, "tripDuration": 1800, "distanceMeters": 2100,
             "movementType": "WALK"},
        ],
        "dataGaps": [],
    }


def sample_path(query):
    day = query.get("from", ["2026-12-22T00:00:00Z"])[0][:10]
    points = [{"latitude": 49.8419 + i * 0.0009, "longitude": 24.0315, "timestamp": f"{day}T08:{i:02d}:00Z"}
              for i in range(0, 21)]
    return {"pointCount": len(points), "segments": [points]}


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        from urllib.parse import urlparse, parse_qs
        url = urlparse(self.path)
        if self.headers.get("Authorization") != "Bearer smoke-session":
            return self.reply(401, {"code": "UNAUTHORIZED"})
        routes = {
            "/api/v1/users/me": lambda q: {"email": "smoke@example.com", "timezone": "Europe/Kyiv"},
            "/api/v1/timeline": sample_day,
            "/api/v1/gps/points/path": sample_path,
            "/api/v1/weather/samples": lambda q: {"enabled": True, "configured": True, "samples": [
                {"latitude": 49.8419, "longitude": 24.0315, "weatherCode": 3, "temperature": 2.4,
                 "observedAt": q.get("from", ["2026-12-22T00:00:00Z"])[0][:10] + "T07:00:00Z"}]},
        }
        if url.path not in routes:
            return self.reply(404, {"code": "NOT_FOUND"})
        with open(OUT, "a") as f:
            f.write(json.dumps({"get": url.path}) + "\n")
        self.reply(200, routes[url.path](parse_qs(url.query)))

    def reply(self, status, body):
        data = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if self.path != "/api/v1/gps/points":
            self.send_response(404)
            self.end_headers()
            return
        if self.headers.get("Authorization") != "Bearer smoke-token":
            self.send_response(401)
            self.end_headers()
            return
        with open(OUT, "a") as f:
            f.write(json.dumps({"device": self.headers.get("X-Device-Id"), "body": json.loads(body)}) + "\n")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"status":"success"}')

    def log_message(self, *args):
        pass


ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
