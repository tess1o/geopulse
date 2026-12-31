"""Compare statistics with Java: statistics.py [seed]. The timelines and most periods are random."""
import math
import random
import sys
from datetime import datetime, timedelta, timezone
from urllib.parse import quote
from zoneinfo import ZoneInfo

from both import SIDES, Comparison, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
ZONES = {"kyiv": "Europe/Kyiv", "york": "America/New_York", "offset": "+05:30", "wrong": "Not/AZone", "single": "Asia/Kolkata"}
NAMES = ["Home", "Office", "Café \"x\"", "O'Hara", "Gym", "Shop", "Park", "Station"]
TYPES = ["WALK", "BICYCLE", "RUNNING", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN", "", None]
now = datetime.now(timezone.utc).replace(microsecond=0)
begins = {}
counts = {"days": 0, "routes": 0, "kilometers": 0}


class Statistics(Comparison):
    """Two values are compared with the database instead of Java: the most active day, which Java gets wrong when it has several stays, and
    the most common route, for which Java takes any of those that are equally frequent."""

    def clean(self, value, key=None):
        value = super().clean(value, key)
        if isinstance(value, dict) and "mostCommonRoute" in value:
            value["mostCommonRoute"].pop("name")
        return value


c = Statistics(accepted=lambda a, b: isinstance(a, (int, float)) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9))
for name, zone in ZONES.items():
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
    everywhere(f"UPDATE users SET timezone = '{zone}' WHERE full_name = '{name}'")
    rows, moment, day = [], now - timedelta(days=rnd.choice([60, 400])), None
    begins[name] = moment
    while moment < now + timedelta(days=2):
        text, place = moment.isoformat(), rnd.randrange(len(NAMES))
        seconds = rnd.randrange(60, 90000)
        local = moment.astimezone(ZoneInfo("Asia/Kolkata")).date()
        if (rnd.random() < .5) if name != "single" else local != day:  # "single" has at most one stay a day
            day = local
            label = NAMES[place].replace("'", "''")
            rows.append(f"""INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
                SELECT id, '{text}', {seconds}, '{label}', st_setsrid(st_makepoint({place + rnd.random() / 100}, {50 + rnd.random() / 100}), 4326), now(), now() FROM users WHERE full_name = '{name}'""")
        else:
            kind = rnd.choice(TYPES)
            rows.append(f"""INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
                SELECT id, '{text}', {rnd.choice([0, seconds])}, {rnd.randrange(300000)}, {"NULL" if kind is None else f"'{kind}'"}, st_setsrid(st_makepoint(1, 50), 4326), st_setsrid(st_makepoint(1, 50), 4326), now(), now()
                FROM users WHERE full_name = '{name}'""")
        moment += timedelta(seconds=rnd.randrange(600, 80000))
    everywhere(";".join(rows))
if query("java", "SELECT md5(string_agg(t::text, '' ORDER BY timestamp)) FROM (SELECT timestamp, distance_meters, movement_type FROM timeline_trips) t") != \
        query("go", "SELECT md5(string_agg(t::text, '' ORDER BY timestamp)) FROM (SELECT timestamp, distance_meters, movement_type FROM timeline_trips) t"):
    sys.exit("the two databases have different trips")


def check(who, begin, end):
    path = f"/statistics?from={quote(begin.isoformat())}&to={quote(end.isoformat())}"
    cookie = {"Cookie": f"gp_session={{{who}}}"}
    java = c.both("GET", path, headers=cookie)["body"]
    counts["kilometers"] += java["totalDistanceMeters"] / 1000
    _, go, _, _ = c.send("go", "GET", path, None, cookie, None)
    try:
        zone = ZoneInfo(ZONES[who])
    except Exception:
        zone = timezone(timedelta(hours=5.5)) if who == "offset" else timezone.utc
    owner = f"user_id = (SELECT id FROM users WHERE full_name = '{who}')"
    period = f"{owner} AND timestamp BETWEEN '{begin.isoformat()}' AND '{end.isoformat()}'"
    trips, stays = {}, {}
    for row in query("go", f"SELECT extract(epoch FROM timestamp)::bigint, distance_meters, trip_duration FROM timeline_trips WHERE {period}"):
        at, meters, seconds = map(int, row.split("|"))
        total = trips.setdefault(datetime.fromtimestamp(at, zone).date(), [0, 0])
        total[0], total[1] = total[0] + meters, total[1] + seconds
    for row in query("go", f"SELECT extract(epoch FROM timestamp)::bigint, location_name FROM timeline_stays WHERE {owner}"):
        at, _, label = row.partition("|")
        stays.setdefault(datetime.fromtimestamp(int(at), zone).date(), set()).add(label)
    expected = None
    if trips:
        day = min(trips, key=lambda d: (-trips[d][0], d))
        expected = [day.strftime("%m/%d"), day.strftime("%A"), trips[day][0] / 1000, trips[day][1], len(stays.get(day, ()))]
        counts["days"] += 1
    got = go["mostActiveDay"] and list(go["mostActiveDay"].values())
    order = [r.partition("|")[2] for r in query("go", f"SELECT timestamp, location_name FROM timeline_stays WHERE {period} ORDER BY timestamp")]
    pairs = [f"{a} -> {b}" for a, b in zip(order, order[1:])]
    common = go["routes"]["mostCommonRoute"]
    counts["routes"] += bool(pairs)
    if got != expected or common["count"] != (pairs.count(common["name"]) if pairs else 0) or common["count"] != max(map(pairs.count, pairs), default=0):
        c.different += 1
        print(f"--- {path} for {who}: most active day {got}, expected {expected}; route {common}")


def without_active_day(answer):
    if isinstance(answer, dict):
        answer.pop("mostActiveDay", None)
    return answer


# Java is right about the most active day only when that has at most one stay.
plain = c.clean
c.clean = lambda value, key=None: without_active_day(plain(value, key))
for who in ZONES:
    if who == "single":
        c.clean = plain
    cookie = {"Cookie": f"gp_session={{{who}}}"}
    for path in ("", "/weekly", "/monthly", "?from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z", "?from=x", "?to=x", "?from=", "?to=2020-01-01T00:00:00Z", "?from=2026-01-01", "?from=2026-01-01T00:00:00%2B02:00"):
        c.both("GET", "/statistics" + path, headers=cookie)
    for _ in range(30):
        begin = begins[who] + (now - begins[who]) * rnd.uniform(-.05, 1)
        check(who, begin, begin + timedelta(seconds=rnd.choice([0, 86400, 863999, 864000, rnd.randrange(40 * 86400), rnd.randrange(400 * 86400)])))
c.both("GET", "/statistics")
print("compared:", counts)
if counts["days"] < 50 or counts["routes"] < 50 or not counts["kilometers"]:
    sys.exit("this has compared nothing")
c.finish()
