"""Compares what both make of the messages of trackers. Arguments: seed, random steps."""
import base64
import random
import sys
from datetime import datetime, timedelta, timezone

from both import SIDES, Comparison, query, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "400"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
signed_in = {"Cookie": "gp_session=" + user("owner")}
places = {"Cookie": "gp_session=" + user("places")}
other = {"Cookie": "gp_session=" + user("other")}
c = Comparison({"Authentication required", "The content-type header value did not match the value in @Consumes", "Too many locations in one request", "The Home Assistant location source is disabled in GeoPulse"}, lambda a, b: a == "?")
I = "/gps/ingest"
basic = lambda name, password="secret": {"Authorization": "Basic " + base64.b64encode(f"{name}:{password}".encode()).decode()}
bearer = lambda token: {"Authorization": "Bearer " + token}
LIMITS = {"filterInaccurateData": True, "maxAllowedAccuracy": 50, "maxAllowedSpeed": 200}
for kind in ("OWNTRACKS", "GPSLOGGER", "COLOTA"):
    c.both("POST", "/gps/sources", {"type": kind, "connectionType": "HTTP", "username": "plain", "password": "secret"}, signed_in)
    c.both("POST", "/gps/sources", {"type": kind, "connectionType": "HTTP", "username": "limits", "password": "secret", **LIMITS}, signed_in)
    c.both("POST", "/gps/sources", {"type": kind, "connectionType": "HTTP", "username": "near", "password": "secret", "enableDuplicateDetection": True, "duplicateDetectionThresholdMinutes": 3}, signed_in)
for kind in ("OVERLAND", "TRACCAR", "DAWARICH", "HOME_ASSISTANT"):
    k = kind[0].lower()
    c.both("POST", "/gps/sources", {"type": kind, "connectionType": "HTTP", "token": k + "plain"}, signed_in)
    c.both("POST", "/gps/sources", {"type": kind, "connectionType": "HTTP", "token": k + "limits", **LIMITS}, signed_in)
    c.both("POST", "/gps/sources", {"type": kind, "connectionType": "HTTP", "token": k + "near", "enableDuplicateDetection": True}, signed_in)
c.both("POST", "/gps/sources", {"type": "OWNTRACKS", "connectionType": "HTTP", "username": "places", "password": "secret"}, places)
c.both("POST", "/gps/sources", {"type": "TRACCAR", "connectionType": "HTTP", "token": "tplain", "deviceId": "Phone-A"}, signed_in)
c.both("POST", "/gps/sources", {"type": "TRACCAR", "connectionType": "HTTP", "token": "tplain", "deviceId": "phone-a"}, other)
c.both("POST", "/gps/sources", {"type": "HOME_ASSISTANT", "connectionType": "HTTP", "newApiToken": {}}, signed_in, {"api": lambda b: b["apiTokenSecret"], "ha": lambda b: b["id"]})
c.both("POST", "/api-tokens", {"name": "read", "scopes": ["read"]}, signed_in, {"read": lambda b: b["token"]})
c.both("POST", "/api-tokens", {"name": "alone", "scopes": ["gps:ingest"]}, signed_in, {"alone": lambda b: b["token"]})

base = datetime(2026, 3, 1, tzinfo=timezone.utc)
iso = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")


def rows(side):
    return query(side, """
        SELECT u.full_name, p.device_id, st_astext(p.coordinates), CASE WHEN p.timestamp > now() - interval '1 hour' THEN 'NOW' ELSE p.timestamp::text END, round(p.accuracy::numeric, 6),
            round(p.battery::numeric, 6), round(p.velocity::numeric, 6), round(p.altitude::numeric, 6), p.source_type, p.telemetry
            FROM gps_points p JOIN users u ON u.id = p.user_id ORDER BY p.id;
        SELECT s.source_type, s.username, s.token, i.last_received_at IS NULL, i.last_saved_at IS NULL, i.last_saved_point_timestamp < now() - interval '1 hour', i.last_rejected_at IS NULL,
            i.last_rejection_code, (i.last_rejection_params::jsonb->>'accuracy')::float, (i.last_rejection_params::jsonb->>'speed')::float, (i.last_rejection_params::jsonb->>'threshold')::float, i.last_auth_failure_code FROM gps_source_config s JOIN gps_source_ingest_status i ON i.source_config_id = s.id ORDER BY 1, 2, 3, s.device_id;
        SELECT name, start_time, end_time, source, is_active, color, show_as_preset FROM timeline_labels ORDER BY id;
        SELECT name, city, country, st_astext(geometry), type FROM favorite_locations ORDER BY id;
        SELECT u.full_name, rebuild_from FROM timeline_rebuild_requests r JOIN users u ON u.id = r.user_id
            WHERE full_name <> 'places' ORDER BY 1""")  # a new place is a job in Go that runs at once


def send(path, body, headers, form=None):
    c.both("POST", I + path, body, headers, form=form)
    c.state(f"{path} {body} {headers}", rows)


ot = {"_type": "location", "lat": 49.84, "lon": 24.03, "tst": int(base.timestamp()), "acc": 10, "batt": 80, "vel": 20, "alt": 300}
minute = [0]


def at(step=10):
    minute[0] += step
    return base + timedelta(minutes=minute[0])


for path, name in (("/owntracks", "plain"), ("/gpslogger", "plain"), ("/colota", "plain")):
    for headers in ({}, {"Authorization": "x"}, basic("nobody"), basic(name, "wrong"), basic(name, ""), bearer("x")):
        send(path, ot, headers)
    for change in ({}, {}, {"acc": None}, {"acc": -1}, {"vel": None, "alt": None, "batt": None}, {"ext": {}}, {"ext": {"ignition": True, "batt_v": 12.5, "a": {"b": [1]}}}, {"topic": "owntracks/u/pixel"},
                   {"topic": "a/b"}, {"lat": "49.85", "tst": str(int(at().timestamp())), "acc": "5"}, {"tst": ot["tst"] + 0.9 + 6000}, {"lat": 49.123456789012, "lon": 24.987654321098},
                   {"lat": None}, {"tst": None}, {"tst": "x"}, {"_type": "lwt"}, {"_type": None}, {"_type": 5}, {"_type": "encrypted"}, {"_type": "encrypted", "data": "eA=="}, {"t": "p"}, {"unknown": [1]}):
        body = {**ot, "tst": int(at().timestamp()), **change} if change else ot
        send(path, body, basic(name))
    for body in (None, b"", b"null", b"[]", b"5", b"{", b"{}"):
        send(path, body, basic(name))
    send(path, {**ot, "tst": int(at().timestamp())}, {**basic(name), "X-Limit-D": "phone"})
    send(path, {**ot, "tst": int(at().timestamp())}, {**basic("limits"), "X-Limit-D": "phone"})
    for change in ({"acc": 51}, {"acc": 50}, {"acc": 123.456}, {"vel": 201}, {"vel": 200}, {"vel": 60}, {"acc": None, "vel": None}, {"acc": 60, "vel": 300}):
        send(path, {**ot, "tst": int(at().timestamp()), **change}, basic("limits"))
    first = at(100)
    for minutes, lat in ((0, 0), (0, 0), (3, 0), (-3, 0), (4, 0), (2, 0.00005), (8, 0.00005), (8, 0.0002)):
        send(path, {**ot, "tst": int((first + timedelta(minutes=minutes)).timestamp()), "lat": 49.84 + lat, "acc": 5}, basic("near"))
for tag in ("a", "a", " b ", "", None, "c", "c"):
    send("/owntracks", {**ot, "tst": int(at().timestamp()), "tag": tag}, basic("plain"))
send("/owntracks", {**ot, "tst": int(at().timestamp())}, basic("plain"))
for poi, lat in (("Home", 49.8), ("Home", 49.8), (" Work ", 49.80001), (" ", 49.8), ("Far", 49.9)):
    send("/owntracks", {**ot, "tst": int(at().timestamp()), "lat": lat, "poi": poi}, basic("places"))
send("/owntracks", {**ot, "tst": int(at().timestamp())}, {**basic("plain"), "Content-Type": "text/plain"})


def feature(time=None, lon=24.03, lat=49.84, **properties):
    return {"type": "Feature", "geometry": {"type": "Point", "coordinates": [lon, lat]},
            "properties": {"timestamp": time or iso(at()), "device_id": "phone", "horizontal_accuracy": 8.4, "battery_level": 0.5, "speed": 2, "altitude": 245, **properties}}


for path, k in (("/overland", "o"), ("/dawarich/points", "d")):
    for headers in ({}, {"Authorization": "x"}, bearer("x"), basic(k + "plain"), {"Authorization": k + "plain"}):
        send(path, {"locations": [feature("2026-02-01T00:00:00Z")]}, headers)
    same = feature()
    for locations in ([], [same], [same], [same, feature()], [feature(speed=-1)], [feature(speed=None, altitude=None)], [feature(horizontal_accuracy=None, battery_level=None)], [feature(altitude=245.6)],
                      [feature(altitude="12")], [feature(device_id=None)], [feature(horizontal_accuracy=-1)], [feature("2026-03-05T10:00:00+02:00")], [feature(1772800000)],
                      [feature("1772800100")], [feature("2026-03-05T10:00:00.123456Z")], [feature("x")], [feature(wifi="x", motion=["walking"], course=5)]):
        send(path, {"locations": locations}, bearer(k + "plain"))
    for body in ({}, None, b"null", b"[]", {"locations": None}, {"locations": "x"}):
        send(path, body, bearer(k + "plain"))
    send(path, {"locations": [feature(horizontal_accuracy=None), feature(horizontal_accuracy=51), feature(speed=60), feature()]}, bearer(k + "limits"))
    near = iso(at(100))
    send(path, {"locations": [feature(near), feature(near, lat=49.84005), feature(near, lat=49.85)]}, bearer(k + "near"))
send("/overland", {"locations": [{"type": None, "geometry": None, "properties": None}, feature(), {}]}, bearer("oplain"))
c.both("GET", I + "/dawarich/health")
c.both("GET", I + "/dawarich/health", headers=bearer("dplain"))
c.both("GET", I + "/dawarich/stats")
c.both("GET", I + "/dawarich/stats?api_key=x")
c.both("GET", I + "/dawarich/stats?api_key=dplain")

ha = lambda time=None, **location: {"device_id": "ha", "timestamp": time or iso(at()), "location": {"latitude": 49.84, "longitude": 24.03, "accuracy": 5, **location}, "battery": {"level": 70}}
for headers in ({}, bearer("x"), {"X-API-Key": "hplain"}, {"X-API-Key": "{api}"}, bearer("{api}"), bearer("{read}"), bearer("{alone}"), {"X-API-Key": "gp_sa_x"}, {**bearer("hplain"), "X-API-Key": "{api}"}):
    send("/home-assistant", ha(), headers)
    send("/home-assistant/batch", [ha(), ha()], headers)
once = ha()
for body in (once, once, ha(speed=10, altitude=10.6), ha(speed=-1, altitude=-10.5), ha(accuracy=None), ha(latitude=None), {**ha(), "battery": None}, {**ha(), "battery": {"level": 5.5}}, {**ha(), "battery": {}},
             {**ha(), "timestamp": None}, {**ha(), "location": None}, {**ha(), "device_id": None}, {**ha(), "timestamp": "x"}, {}, None, b"null", b"[]"):
    send("/home-assistant", body, bearer("hplain"))
for body in ([], [None], [once, ha(), ha("2026-02-02T00:00:00Z"), {**ha(), "timestamp": None}, ha(latitude=None)], None, b"null", b"{}", [once] * 1001):
    send("/home-assistant/batch", body, bearer("hplain"))
send("/home-assistant/batch", [ha(accuracy=60), ha(speed=100), ha()], bearer("hlimits"))
c.both("PATCH", "/gps/sources/{ha}/status", {"status": False}, signed_in)
send("/home-assistant", ha(), bearer("{api}"))

position = lambda **change: {"latitude": 49.84, "longitude": 24.03, "fixTime": iso(at()), "accuracy": 5, "altitude": 100.5, "speed": 10, "deviceId": 7, **change}
for headers in ({}, bearer("x"), {"Authorization": "Token tplain"}):
    send("/traccar", {"position": position()}, headers)
for device in (None, {}, {"uniqueId": " PHONE-A "}, {"uniqueId": "other"}, {"uniqueId": " ", "name": "n", "id": 3}, {"id": 3}, {"name": " "}):
    send("/traccar", {"position": position(), "device": device}, bearer("tplain"))
for change in ({"latitude": None}, {"fixTime": None}, {"fixTime": None, "deviceTime": "2026-03-07 10:00:00"}, {"fixTime": "x", "serverTime": "2026-03-07T10:00:01.123+00:00"}, {"fixTime": 1772900000}, {"fixTime": 1772900000123},
               {"fixTime": "1772900100"}, {"fixTime": "2026-03-07T10:10:00+0200"}, {"fixTime": "2026-03-07 10:20:00+02"}, {"fixTime": "2026-03-07T10:30:00.5"}, {"fixTime": "2026-03-07T10:40"}, {"fixTime": " "}, {"fixTime": True},
               {"attributes": {"batteryLevel": 95}}, {"attributes": {"battery": 40}}, {"attributes": {"battery": 4000}}, {"attributes": {"batteryLevel": "x", "battery": "12.5"}}, {"attributes": {}}, {"speed": None, "deviceId": None}):
    send("/traccar", {"position": position(**change)}, bearer("tplain"))
for body in ({}, None, b"null", b"[]"):
    send("/traccar", body, bearer("tplain"))
send("/traccar", {"position": position(speed=110)}, bearer("tlimits"))
moment = iso(at(50))
for lat in (0, 0.00001, 0.001):
    send("/traccar", {"position": position(fixTime=moment, latitude=49.84 + lat)}, bearer("tnear"))

app = lambda time=None, **change: {"timestamp": time or iso(at()), "coordinates": {"lat": 49.84, "lng": 24.03}, "accuracy": 5, "battery": 50, "velocity": 3, "altitude": 100.4, **change}
again = app()
for body in ({"points": []}, {}, {"points": None}, None, b"[]", {"points": [again]}, {"points": [again, app()]}, {"points": [app(timestamp=None), app()]}, {"points": [app(velocity=None, battery=None)]}, {"points": [app(accuracy=-3)]},
             {"points": [app(accuracy=500, velocity=500)]}, {"points": [app(coordinates={})]}, {"points": [app("2026-02-03T00:00:00Z")]}):
    c.both("POST", "/gps/points", body, signed_in)
    c.state(f"app {body}", rows)
c.both("POST", "/gps/points", {"points": [app()]}, {**signed_in, "X-Device-Id": "pixel"})
c.both("POST", "/gps/points", {"points": [app()]})

for step in range(steps):
    spot = {"lat": round(49.84 + rnd.randrange(4) * 0.00006, 6), "lon": 24.03}
    time = base + timedelta(minutes=5000 + rnd.randrange(400))
    acc, speed = rnd.choice((None, -1, 5, 49.96, 50, 50.04, 99)), rnd.choice((None, -1, 0, 10, 55.6, 120, 250))
    who = rnd.choice(("plain", "limits", "near"))
    kind = rnd.choice(("/owntracks", "/gpslogger", "/colota", "/overland", "/dawarich/points", "/home-assistant", "/home-assistant/batch", "/traccar"))
    if kind in ("/owntracks", "/gpslogger", "/colota"):
        send(kind, {"_type": "location", **spot, "tst": int(time.timestamp()), "acc": acc, "vel": speed, "tag": rnd.choice(("", "", "x", "y"))}, basic(who))
    elif kind in ("/overland", "/dawarich/points"):
        send(kind, {"locations": [feature(iso(time + timedelta(minutes=i)), lat=spot["lat"], horizontal_accuracy=acc, speed=speed if speed is not None else 0) for i in range(rnd.randrange(1, 4))]},
             bearer(("o" if kind == "/overland" else "d") + who))
    elif kind == "/home-assistant":
        send(kind, ha(iso(time), latitude=spot["lat"], accuracy=acc, speed=speed), bearer("h" + who))
    elif kind == "/home-assistant/batch":
        send(kind, [ha(iso(time - timedelta(minutes=i)), latitude=spot["lat"], accuracy=acc, speed=speed) for i in range(3)], bearer("h" + who))
    else:
        send(kind, {"position": position(fixTime=iso(time), latitude=spot["lat"], accuracy=acc, speed=speed)}, bearer("t" + who))
c.both("GET", "/gps/sources", headers=signed_in)
c.finish()
