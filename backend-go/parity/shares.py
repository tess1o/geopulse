"""Compare shared links with Java: shares.py [seed]. First invalid requests, then random links that are changed and visited."""
import random
import sys
from datetime import datetime, timedelta, timezone

from both import SIDES, Comparison, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
NOW = datetime.now(timezone.utc).replace(microsecond=0)
counts = {"visited": 0, "timelines": 0, "stays": 0, "points": 0, "notes": 0, "positions": 0, "tokens of the other backend": 0}


class Shares(Comparison):
    def clean(self, value, key=None):
        value = super().clean(value, key)
        if key in ("custom_map_tile_url", "custom_map_style_url") and isinstance(value, str):
            return value.strip()  # Java stores the spaces
        if key == "access_token":
            return "TOKEN"  # they are compared by using them
        if key == "links":
            value.sort(key=lambda link: link["name"])  # those made in the same second
        return value


c = Shares({"Too Many Requests"}, accepted=lambda a, b: a is None and b == [])  # the path of a link has no segments in Java
for name in ("owner", "other"):
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
owner, other = {"Cookie": "gp_session={owner}"}, {"Cookie": "gp_session={other}"}


def at(hours):
    return (NOW + timedelta(hours=hours)).isoformat().replace("+00:00", "Z")


rows = ["""UPDATE users SET timeline_display_preferences = '{"pathWidth": 7, "colorScheme": "RED_GREEN_SAFE", "customMapTileUrl": "https://private.example/{z}/{x}/{y}?key=1"}' WHERE full_name = 'owner'"""]
who = "(SELECT id FROM users WHERE full_name = 'owner')"
begin = NOW - timedelta(minutes=6000)  # stays and trips take turns, with gaps between them
for i in range(150):
    seconds = rnd.randrange(60, 4000)
    place = f"st_setsrid(st_makepoint({rnd.uniform(29, 31)}, {rnd.uniform(49, 51)}), 4326)"
    if i % 2 == 0:
        rows.append(f"INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated) VALUES ({who}, '{begin.isoformat()}', {seconds}, 'Stay {i}', {place}, now(), now())")
    else:
        rows.append(f"INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated) VALUES ({who}, '{begin.isoformat()}', {seconds}, 5000, 'CAR', {place}, {place}, now(), now())")
    if i % 3 == 0:
        rows.append(f"INSERT INTO timeline_notes (user_id, title, content_markdown, event_time, anchor_type, created_at, updated_at) VALUES ({who}, 'Note {i}', 'Text **{i}**', '{(begin + timedelta(seconds=rnd.randrange(1, 5000))).isoformat()}', 'TIMESTAMP', now(), now())")
    begin += timedelta(seconds=seconds + rnd.choice([1, 1, 900]))
rows.append(f"""INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, altitude, velocity, source_type, created_at)
    SELECT {who}, st_setsrid(st_makepoint(30 + sin(n) / 50, 50 + n / 2000.0), 4326), '{NOW.isoformat()}'::timestamptz - n * interval '7 minutes', CASE WHEN n % 5 = 0 THEN NULL ELSE n % 300 END, 100, 1, 'OWNTRACKS', now() FROM generate_series(0, 900) n""")
everywhere(";".join(rows))


def stored(side):
    return query(side, """SELECT concat_ws('|', u.full_name, name, date_trunc('second', expires_at), password IS NOT NULL, show_history, history_hours, share_type, date_trunc('second', start_date), date_trunc('second', end_date),
        show_current_location, show_photos, show_notes, immich_album_id, trim(custom_map_tile_url), trim(custom_map_style_url), map_render_mode, view_count) FROM shared_link l JOIN users u ON u.id = user_id ORDER BY 1""")


def link(**changes):
    return {"name": "Link", "expires_at": at(5), "show_history": True, "history_hours": 24, "share_type": "LIVE_LOCATION", **changes}


period = {"share_type": "TIMELINE", "start_date": at(-20), "end_date": at(3)}
first = dict(save={"first": lambda a: a["id"]})
c.both("GET", "/share-links", headers=owner)
c.both("POST", "/share-links", link(password="secret1"), owner, **first)
invalid = [None, {}, {"name": ""}, {"name": "  "}, {"name": None}, link(name="x" * 256), link(name=5), link(expires_at=at(-1)), link(expires_at="tomorrow"), link(password="short"), link(password="x" * 101), link(share_type="X"),
           link(share_type=""), link(share_type="live_location"), link(share_type="TIMELINE"), link(share_type="TIMELINE", start_date=at(1)), link(**{**period, "end_date": at(-30)}), link(map_render_mode="X"), link(map_render_mode="VECTOR"), link(history_hours="x"),
           link(history_hours="5"), link(history_hours=-5), link(show_history=None), link(immich_album_id="x" * 256), link(show_photos=None, show_notes=None, show_current_location=None), link(unknown=1)]
for tiles in ("https://a.example/{z}/{x}/{y}", " https://a.example/{z}/{x}/{y}", "HTTPS://a.example/{z}/{x}/{y}", "ftp://a/{z}/{x}/{y}", "https://a/{z}/{x}", "https://a/../{z}/{x}/{y}", "https://a/{z}/{x}/{y}?javascript:", "", "   ", "https://a/{z}/{x}/{y}" + "a" * 1000):
    invalid.append(link(custom_map_tile_url=tiles))
for style in ("https://a.example/style.json", "https://a.example/styles/bright", "https://a.example/map", "file:///style.json", "https://a/{z}/style.json", "https://a/../style.json", "", " ", "https://a b/style.json", "https://a.example/x.json?key=1"):
    invalid.append(link(custom_map_style_url=style))
for body in invalid:
    if body is not None:
        c.both("PUT", "/share-links/{first}", body, owner)
        c.state(body, stored)
    c.both("POST", "/share-links", body if body is not None else b"", owner)
    c.state(body, stored)
    everywhere("DELETE FROM shared_link WHERE id NOT IN (SELECT id FROM shared_link WHERE name IS NOT NULL ORDER BY created_at LIMIT 1)")
for path in ("/share-links/x", "/share-links/00000000-0000-0000-0000-000000000001", "/share-links/{first}"):
    c.both("PUT", path, link(), other)
    c.both("DELETE", path, headers=other)
c.both("PUT", "/share-links/{first}", link(password="secret1"), owner)
for path in ("", "/access-tokens", "/location", "/timeline", "/path", "/notes", "/current-location"):
    for which in ("x", "00000000-0000-0000-0000-000000000001", "{first}"):
        for headers in ({}, {"Authorization": "Bearer x"}, {"Authorization": "Basic x"}, {"Authorization": "Bearer "}):
            if path == "/access-tokens":
                c.both("POST", f"/public/share-links/{which}{path}", {"password": "wrong"}, headers)
            else:
                c.both("GET", f"/public/share-links/{which}{path}", headers=headers)
for body in (b"", {}, {"password": None}, {"password": 5}, {"password": ""}, {"password": "secret1"}):
    c.both("POST", "/public/share-links/{first}/access-tokens", body)
c.both("GET", "/share-links")
c.both("POST", "/share-links", link())

for number in range(24):
    kind = period if rnd.random() < .7 else {}
    start = rnd.randrange(-80, 5)
    if kind:
        kind = {**period, "start_date": at(start), "end_date": at(start + rnd.choice([0, 5, 50, 100]))}
    password = rnd.choice([None, "secret1", "pässwörd ✓"])
    body = link(name=f"Link {number:02}", show_history=rnd.random() < .5, history_hours=rnd.choice([0, 1, 24, 100]), show_notes=rnd.random() < .6, show_photos=False, show_current_location=rnd.random() < .7, **kind)
    if rnd.random() < .3:
        body.pop("expires_at")
    if password:
        body["password"] = password
    made = c.both("POST", "/share-links", body, owner, save={"link": lambda a: a["id"]})
    if rnd.random() < .4:
        password = rnd.choice([None, "other password"])
        change = {"show_history": rnd.random() < .5, "history_hours": 48, **({"password": password} if password else {}), **({"name": f"Changed {number:02}"} if rnd.random() < .5 else {}), **({"expires_at": at(rnd.randrange(1, 90))} if rnd.random() < .3 else {}),
                  **(rnd.choice([{}, {"start_date": at(-90)}, {"end_date": at(200)}, {**period}]) if kind else rnd.choice([{}, {**period}]))}
        c.both("PUT", "/share-links/{link}", change, owner)
    c.state(body, stored)
    if made["status"] != 201:
        c.both("GET", "/share-links", headers=owner)
        everywhere("DELETE FROM shared_link WHERE name LIKE 'Link%' OR name LIKE 'Changed%'")
        continue
    counts["visited"] += c.both("GET", "/public/share-links/{link}")["status"] == 200
    c.both("POST", "/public/share-links/{link}/access-tokens", {"password": password} if password else {}, save={"token": lambda a: a["access_token"]})
    if rnd.random() < .5:  # both have the same key, but each its own ID of the link
        for side, brother in (("java", "go"), ("go", "java")):
            status = c.send(side, "GET", "/public/share-links/{link}/location", None, {"Authorization": "Bearer " + c.saved[brother]["token"]}, None)[0]
            if status != 403:
                c.different += 1
                print(f"--- a token for another link is accepted by {side}: {status}")
    guest = {"Authorization": "Bearer {token}"}
    answer = c.both("GET", "/public/share-links/{link}/location", headers=guest)
    counts["positions"] += len((answer["body"] or {}).get("history", ()))
    c.both("GET", "/public/share-links/{link}/current-location", headers=guest)
    for part in ("", f"?from={at(start + 1)}", f"?to={at(start + 3)}", f"?from={at(start + 1)}&to={at(start + 2)}", f"?from={at(start + 2)}&to={at(start + 2)}", f"?from={at(-200)}", f"?to={at(300)}", f"?from={at(2)}&to={at(1)}", "?from=x", "?to=x", "?from=&to="):
        for what in ("timeline", "path", "notes"):
            answer = c.both("GET", f"/public/share-links/{{link}}/{what}{part}", headers=guest)
            if answer["status"] == 200:
                counts["timelines"] += what == "timeline"
                counts["stays"] += answer["body"].get("staysCount", 0)
                counts["points"] += answer["body"].get("pointCount", 0)
                counts["notes"] += answer["body"].get("totalCount", 0)
    c.state("visits", stored)
    if rnd.random() < .3:
        c.both("DELETE", "/share-links/{link}", headers=owner)
        c.both("GET", "/public/share-links/{link}/location", headers=guest)
    c.both("GET", "/share-links", headers=owner)

c.both("POST", "/share-links", link(**period), owner, save={"link": lambda a: a["id"]})
c.both("PUT", "/share-links/{link}", link(), owner)  # Java fails, because the dates are still there

# A link with the same ID in both: a token of one backend is good for the other.
everywhere(f"INSERT INTO shared_link (id, user_id, name, share_type, created_at, view_count, show_history, history_hours) VALUES ('11111111-2222-3333-4444-555555555555', {who}, 'Same', 'LIVE_LOCATION', now(), 0, true, 2)")
c.both("POST", "/public/share-links/11111111-2222-3333-4444-555555555555/access-tokens", {}, save={"token": lambda a: a["access_token"]})
for side, brother in (("java", "go"), ("go", "java")):
    status = c.send(side, "GET", "/public/share-links/11111111-2222-3333-4444-555555555555/location", None, {"Authorization": "Bearer " + c.saved[brother]["token"]}, None)[0]
    counts["tokens of the other backend"] += status == 200
print("compared:", counts)
if min(counts.values()) < 2 or counts["tokens of the other backend"] != 2:
    sys.exit("some things were not compared, or the tokens of one backend do not work in the other")
c.finish()
