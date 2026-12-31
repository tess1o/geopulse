"""Compare digests, heatmaps, replays and their PDF with Java: digest.py [seed]. Three users move between home, places nearby and journeys at random."""
import math
import random
import subprocess
import sys
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo

from both import SIDES, Comparison, at_once, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
ZONES = {"kyiv": "Europe/Kyiv", "york": "America/New_York", "kolkata": "Asia/Kolkata"}
FORMATS = {"kyiv": '{"distanceUnit": "KILOMETERS", "dateFormat": "DMY_DOT"}', "york": '{"distanceUnit": "MILES"}', "kolkata": '{"distanceUnit": "KILOMETERS", "dateFormat": "YMD"}'}
TYPES = ["WALK", "BICYCLE", "RUNNING", "CAR", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN", None]
counts = {"digests": 0, "peak hours": 0, "busiest days": 0, "spots": 0, "chapters": 0, "journeys": 0, "planned": 0, "path points": 0, "pdf lines": 0}
END = datetime.now(timezone.utc).replace(microsecond=0)


class Digests(Comparison):
    skip = ()  # what Java chooses at random this time, because several are equal

    def clean(self, value, key=None):
        value = super().clean(value, key)
        if isinstance(value, dict):
            for name in self.skip:
                value.pop(name, None)
        if isinstance(value, list) and value and isinstance(value[0], dict) and "lng" in value[0]:
            value.sort(key=lambda v: (v.get("name") or "", -v["durationSeconds"], -v["visits"], round(v["lat"], 7), round(v["lng"], 7)))
        return value


c = Digests(accepted=lambda a, b: isinstance(a, (int, float)) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-6))


def text(value):
    return "NULL" if value is None else "'" + str(value).replace("'", "''") + "'"


def point(at):
    return f"st_setsrid(st_makepoint({at[1]}, {at[0]}), 4326)"


for number, (name, zone) in enumerate(ZONES.items()):
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
    base = {"kyiv": (50.45, 30.52), "york": (40.71, -74.0), "kolkata": (22.57, 88.36)}[name]
    who = f"(SELECT id FROM users WHERE full_name = '{name}')"
    rows = [f"UPDATE users SET timezone = '{zone}', ui_preferences = '{FORMATS[name]}' WHERE full_name = '{name}'"]
    places = []  # (column, id, name, position, is far)
    for i in range(24):
        far = i >= 8
        at = tuple(round(v + (rnd.choice([-1, 1]) * rnd.uniform(.6, 9) if far else rnd.uniform(-.05, .05)), 6) for v in base)
        label, city, key = rnd.choice(["Home", "Café \"x\"", "O'Hara", "Парк"]) + f" {i}", rnd.choice(["Kyiv", "Lviv", "Paris", None]), number * 100 + i + 100
        if i % 3 == 0:
            rows.append(f"INSERT INTO favorite_locations (id, user_id, name, city, type, geometry) VALUES ({key}, {who}, {text(label)}, {text(city)}, 'POINT', {point(at)})")
        elif i % 3 == 1:
            rows.append(f"INSERT INTO reverse_geocoding_location (id, user_id, display_name, city, provider_name, request_coordinates, created_at, last_accessed_at) VALUES ({key}, {who}, {text(label)}, {text(city)}, 'x', {point(at)}, now(), now())")
        places.append((("favorite_id", "geocoding_id", None)[i % 3], key, label, at, far))
    here, moment = places[0], END - timedelta(days=rnd.choice([200, 420]))
    away = 0
    while moment < END:
        seconds = int(rnd.choice([rnd.uniform(60, 7000), rnd.uniform(20000, 60000), rnd.uniform(60000, 300000) if rnd.random() < .2 else 9000]))
        column, key, label, at, _ = here
        at = tuple(round(v + rnd.uniform(-1e-4, 1e-4), 6) for v in at)
        rows.append(f"""INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location{', ' + column if column else ''}, created_at, last_updated)
            VALUES ({who}, '{moment.isoformat()}', {seconds}, {text(label)}, {point(at)}{f', {key}' if column else ''}, now(), now())""")
        moment += timedelta(seconds=seconds)
        if rnd.random() < .02:
            moment += timedelta(seconds=rnd.randrange(43200, 6 * 86400))  # nothing recorded
        if away:
            away -= 1
            there = rnd.choice(places[8:]) if away and rnd.random() < .5 else here if away else places[0]
        elif rnd.random() < .06:
            away, there = rnd.randrange(1, 7), rnd.choice(places[8:])
        else:
            there = rnd.choice([places[0], places[0], *places[:8]])
        length, kind = rnd.randrange(60, 9000), rnd.choice(TYPES)
        ends = at, (at if rnd.random() < .1 else there[3])
        drawn = "NULL" if rnd.random() < .95 else f"""'[{{"latitude": {at[0]}, "longitude": {at[1]}}}, {{"latitude": {at[0] + .1}, "longitude": {at[1]}}}, {{"latitude": {there[3][0]}, "longitude": {there[3][1]}}}]'"""
        rows.append(f"""INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, manual_route, created_at, last_updated)
            VALUES ({who}, '{moment.isoformat()}', {length}, {rnd.randrange(100, 300000)}, {text(kind)}, {point(ends[0])}, {point(ends[1])}, {drawn}, now(), now())""")
        if rnd.random() < .7:
            many = rnd.choice([2, 5, 20, 60]) if rnd.random() < .97 else 3000
            rows.append(f"""INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, altitude, source_type, created_at)
                SELECT {who}, st_setsrid(st_makepoint({at[1]} + ({there[3][1] - at[1]}) * n / {many} + sin(n) * .003, {at[0]} + ({there[3][0] - at[0]}) * n / {many} + cos(n * 1.7) * .003), 4326),
                    '{moment.isoformat()}'::timestamptz + n * interval '1 second' * {length / many}, 5 + n % 200, n, 'OWNTRACKS', now() FROM generate_series(0, {many}) n ON CONFLICT DO NOTHING""")
        moment += timedelta(seconds=length)
        here = there
    for i in range(6):
        begin = END - timedelta(seconds=rnd.randrange(15 * 86400, 200 * 86400))
        rows.append(f"""INSERT INTO trips (user_id, name, start_time, end_time, status, created_at, updated_at) VALUES ({who}, 'Plan {i}', '{begin.isoformat()}', '{(begin + timedelta(seconds=rnd.randrange(86400, 6 * 86400))).isoformat()}',
            '{rnd.choice(["COMPLETED", "COMPLETED", "CANCELLED"])}', now(), now())""")
    everywhere(";".join(rows))
everywhere("ANALYZE timeline_trips, timeline_stays, gps_points")


def period(zone, year, month=None):
    first = datetime(year, month or 1, 1, tzinfo=ZoneInfo(zone))
    return first, datetime(year + (not month or month == 12), (month or 0) % 12 + 1, 1, tzinfo=ZoneInfo(zone))


def digest(who, year, month=None):
    zone, (first, after) = ZONES[who], period(ZONES[who], year, month)
    rows = query("go", f"""SELECT extract(epoch FROM timestamp)::bigint FROM timeline_trips WHERE user_id = (SELECT id FROM users WHERE full_name = '{who}')
        AND timestamp < '{after.isoformat()}' AND timestamp + trip_duration * interval '1 second' > '{first.isoformat()}'""")
    begins = [datetime.fromtimestamp(int(r), ZoneInfo(zone)) for r in rows]
    hours, days = {}, {}
    for t in begins:
        hours[t.hour] = hours.get(t.hour, 0) + 1
        if t >= first:
            days[t.date()] = days.get(t.date(), 0) + 1
    order, top = sorted(hours.values(), reverse=True), sorted(days.values(), reverse=True)
    skip = set()
    if len(order) > 5 and order[4] == order[5]:
        skip.add("peakHours")
    if len(top) > 1 and top[0] == top[1]:
        skip.add("busiestDay")
    c.skip = skip
    answer = c.both("GET", f"/digests/{'monthly' if month else 'yearly'}?year={year}" + (f"&month={month}" if month else ""), headers={"Cookie": f"gp_session={{{who}}}"})
    c.skip = ()
    counts["digests"] += answer["body"]["metrics"]["tripCount"] > 0
    counts["peak hours"] += "peakHours" not in skip and bool(order)
    counts["busiest days"] += "busiestDay" not in skip and bool(top)
    return skip


def pdf(who, query_, skip):
    """Compares the texts of the PDFs, but not those that differ on purpose: more ways to move and the bars."""
    def lines(side):
        import urllib.request
        request = urllib.request.Request(SIDES[side][0] + "/api/v1/digests/pdf?" + query_, headers={"Cookie": "gp_session=" + c.saved[side][who]})
        with urllib.request.urlopen(request, timeout=60) as r:
            data, name = r.read(), r.headers["Content-Disposition"]
        out = subprocess.run(["pdftotext", "-raw", "-", "-"], input=data, capture_output=True, check=True).stdout.decode()
        first, _, second = out.partition("How you moved")
        kept = [line for line in first.splitlines() if not (skip and "trips ·" in line and line[0].isdigit() and "active days" not in line)]
        words = " ".join(kept + second[second.find("Places and milestones"):].splitlines()).split()
        return [name, *sorted(words)]
    java, go = at_once(lines).values()
    counts["pdf lines"] += len(java)
    if java != go:
        c.different += 1
        print(f"--- the PDF of {who} {query_}\n    java {[w for w in java if w not in go][:20]}\n    go   {[w for w in go if w not in java][:20]}")


now = END.year
for who in ZONES:
    cookie = {"Cookie": f"gp_session={{{who}}}"}
    get = lambda path: c.both("GET", path, headers=cookie)
    c.skip = {"busiestDay", "peakHours"}  # two may be equal, and then Java takes any of them
    for path in ("/digests/monthly", "/digests/yearly", "/digests/monthly-replay", "/digests/yearly-replay", "/digest-heatmaps/monthly", "/digest-heatmaps/yearly"):
        for parameters in ("", "?year=1999&month=1", "?year=2101&month=1", "?year=2026&month=0", "?year=2026&month=13", "?year=x&month=1", "?year=2026&month=x", "?year=2026", "?year=2030&month=2", "?year=99999999999&month=1", "?year=2000&month=1", "?year=2100&month=12"):
            if "heatmaps" in path or who == "kyiv":
                get(path + parameters)
    for parameters in ("", "?from=x&to=y", "?from=2026-01-01T00:00:00Z", "?from=+&to=+", "?from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z", "?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z", "?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z&layer=x"):
        get("/digest-heatmaps/range" + parameters)
    c.skip = ()
    for parameters in ("", "?viewMode=weekly&year=2026", "?viewMode=yearly", "?viewMode=yearly&year=1999", "?viewMode=monthly&year=2026", "?viewMode=monthly&year=2026&month=13", "?viewMode=monthly&year=2026&month=x"):
        get("/digests/pdf" + parameters)
    months = [((END - timedelta(days=30 * i)).year, (END - timedelta(days=30 * i)).month) for i in range(8)]
    for year, month in months:
        skip = digest(who, year, month)
        if rnd.random() < .5:
            pdf(who, f"viewMode=monthly&year={year}&month={month}", skip)
    for year in (now, now - 1):
        pdf(who, f"viewMode=yearly&year={year}", digest(who, year))
    for path in [f"yearly-replay?year={now}", f"yearly-replay?year={now - 1}", *[f"monthly-replay?year={y}&month={m}" for y, m in months]]:
        for chapter in get("/digests/" + path)["body"]["trips"]:
            counts["chapters"] += 1
            counts["journeys"] += chapter["kind"] == "JOURNEY" and "name" not in chapter
            counts["planned"] += "name" in chapter
            counts["path points"] += len(chapter["path"])
    for layer in ("", "stays", "TRIPS", "combined", "x", "+stays+"):
        year, month = rnd.choice(months)
        for path in (f"monthly?year={year}&month={month}&layer={layer}", f"yearly?year={year}&layer={layer}"):
            answer = get("/digest-heatmaps/" + path)
            counts["spots"] += len(answer["body"]) if answer["status"] == 200 else 0
        begin = END - timedelta(seconds=rnd.randrange(86400 * 190))
        get(f"/digest-heatmaps/range?from={begin.isoformat().replace('+00:00', 'Z')}&to={(begin + timedelta(seconds=rnd.randrange(86400 * 20))).isoformat().replace('+00:00', 'Z')}&layer={layer}")
c.both("GET", "/digests/monthly?year=2026&month=1")
print("compared:", counts)
if min(counts.values()) < 3:
    sys.exit("some things were not compared")
c.finish()
