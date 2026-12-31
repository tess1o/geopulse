"""A Nominatim server that knows one address: everything is in Kyiv. At the south pole it is broken, and so is a search for "broken"; other searches find
three places. A Valhalla server whose roads go around corners. And an OpenID Connect provider that only says where it would be."""
import http.server
import json
import sys
from datetime import datetime, timedelta
from urllib.parse import parse_qs, urlparse


def encode(points):
    shape, last = "", (0, 0)
    for p in points:
        now = tuple(round(v * 1e6) for v in p)
        for d in (now[0] - last[0], now[1] - last[1]):
            bits = ~(d << 1) if d < 0 else d << 1
            while bits >= 0x20:
                shape, bits = shape + chr((0x20 | bits & 0x1f) + 63), bits >> 5
            shape += chr(bits + 63)
        last = now
    return shape


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/oidc":
            self.answer({"issuer": "https://idp.invalid", **{name: "https://idp.invalid/" + name for name in (
                "authorization_endpoint", "token_endpoint", "userinfo_endpoint", "jwks_uri", "end_session_endpoint")}})
            return
        q = parse_qs(urlparse(self.path).query)
        if self.path.startswith("/weather/"):
            self.weather(q)
            return
        if self.path.startswith("/search"):
            text = q["q"][0]
            if "broken" in text:
                self.send_error(500)
                return
            places = [] if "nothing" in text else [
                {"lat": str(50.45 + i / 1000), "lon": str(30.52 + len(text) / 100), "display_name": name, "address": {"city": "Kyiv", "country": "Ukraine"}}
                for i, name in enumerate((f"{text} square", f"New {text}", text))]
            self.answer(places[:int(q.get("limit", ["3"])[0])])
            return
        if float(q["lat"][0]) < -85:
            self.send_error(500)
            return
        self.answer({"lat": q["lat"][0], "lon": q["lon"][0], "display_name": "Kyiv, Ukraine", "address": {"city": "Kyiv", "country": "Ukraine"}})

    def weather(self, q):
        """Open-Meteo and Pirate Weather. What it answers depends on the place, so that both backends get the same: it fails in the far south, and has nothing for some."""
        pirate = "/forecast/" in self.path and "latitude" not in q
        lat = float(self.path.split("/")[4].split(",")[0] if pirate else q["latitude"][0])
        if lat < -50 and not pirate:
            self.send_error(429 if "quota" in self.path else 500)
            return
        if pirate:
            start = int(self.path.split(",")[2].split("?")[0]) // 86400 * 86400 if self.path.count(",") > 1 else 0
            icons = ["rain", "snow", "clear-day", "partly-cloudy-night", "fog", "sleet", "none"]
            self.answer({"latitude": round(lat, 1), "longitude": 7.5, "timezone": "UTC", "hourly": {"data": [{"time": start + h * 3600, "temperature": h + .5, "icon": icons[h % 7], "precipType": icons[h % 3],
                "precipIntensity": h / 10, "humidity": h / 30, "cloudCover": h / 40} for h in range(24)]}, "currently": {"time": 0, "temperature": 1}})
            return
        first, last = (datetime.fromisoformat(q[a][0] if a in q else q[b][0] + end) for a, b, end in (("start_hour", "start_date", "T00:00"), ("end_hour", "end_date", "T23:00"))) if "hourly" in q else (datetime(2026, 1, 1),) * 2
        hours = [first + timedelta(hours=h) for h in range(int((last - first).total_seconds() // 3600) + 1)]
        if int(lat) % 5 == 0:
            hours = [h for h in hours if h.hour < 12]
        self.answer({"latitude": round(lat, 1), "longitude": 7.5, "timezone": "GMT", "hourly": {"time": [h.strftime("%Y-%m-%dT%H:%M") for h in hours], "temperature_2m": [h.hour + .25 for h in hours],
            "weather_code": [h.hour for h in hours], "rain": [None if h.hour % 2 else 1.5 for h in hours], "pressure_msl": [1000.5] * (len(hours) // 2)}, "current": {"time": "2026-01-01T00:00", "temperature_2m": 1}})

    def do_POST(self):
        """/route of Valhalla: there is no way over 300 km, and the server fails in the south."""
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        a, b = ((p["lat"], p["lon"]) for p in request["locations"])
        if a[0] < 0:
            self.send_error(503)
        elif abs(a[0] - b[0]) + abs(a[1] - b[1]) > 3 or request["costing"] == "bicycle" and b[1] > 30.6:
            self.send_response(400)
            self.end_headers()
        else:
            corner = (a[0], b[1])
            points = [a, ((a[0] + corner[0]) / 2 + 1e-6, (a[1] + corner[1]) / 2), corner, b]
            self.answer({"trip": {"legs": [{"shape": encode(points), "summary": {"length": 1.2345, "time": 678.9}}]}})

    def answer(self, content):
        body = json.dumps(content).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("0.0.0.0", int(sys.argv[1])), Handler).serve_forever()
