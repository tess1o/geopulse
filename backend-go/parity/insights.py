"""Compare journey insights and badges with Java: insights.py [seed]. The timelines, points and weather samples of the users are random."""
import itertools
import math
import random
import sys
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo

from both import SIDES, Comparison, everywhere, query, user

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
TYPES = ["WALK", "BICYCLE", "RUNNING", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "TRAIN", "FLIGHT", "BOAT", "UNKNOWN"]
numbers = itertools.count(1)  # of the places, so that each has another ID
NOW = datetime.now(timezone.utc).replace(microsecond=0)
counts = {"badges": 0, "earned": 0, "patterns": 0, "weather samples": 0, "cities": 0}


class Insights(Comparison):
    skip = ()  # patterns for which several values are equally frequent

    def clean(self, value, key=None):
        value = super().clean(value, key)
        if isinstance(value, dict):
            for name in self.skip:
                value.pop(name, None)
        if key in ("countries", "cities"):  # Java has no order among those with equally many visits
            value.sort(key=lambda v: (-v.get("visits", 0), v["name"]))
        if key == "badges":
            value.sort(key=lambda v: v["id"])
            for badge in value:
                if badge["id"].startswith("target_trip_distance") and badge["current"] == 0:
                    badge.pop("target")  # Java shows meters to users without a trip
        return value


c = Insights(accepted=lambda a, b: isinstance(a, (int, float)) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9))
everywhere("""INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('weather.enabled', 'true', 'BOOLEAN', 'weather', now()) ON CONFLICT (key) DO UPDATE SET value = 'true'""")


def rows_for(who, zone, size):
    """A timeline with about size stays and trips each, from some cities, with points on some days."""
    owner, rows = f"(SELECT id FROM users WHERE full_name = '{who}')", []
    first = NOW - timedelta(days=rnd.choice([5, 40, 400]))
    cities, countries = rnd.choice([2, 5, 15, 60]), rnd.choice([1, 3, 12])
    number = next(numbers) * 1000
    places = []
    for i in range(min(size, rnd.choice([3, 20, 80]))):
        city, country = f"'City {rnd.randrange(cities)}'" if rnd.random() < .9 else "NULL", f"'Country {rnd.randrange(countries)}'" if rnd.random() < .9 else "NULL"
        at = f"st_setsrid(st_makepoint({i / 10}, 50), 4326)"
        if i % 2:
            rows.append(f"INSERT INTO favorite_locations (id, user_id, name, city, country, type, geometry) VALUES ({number + i}, {owner}, 'Place {i}', {city}, {country}, 'POINT', {at})")
        else:
            rows.append(f"INSERT INTO reverse_geocoding_location (id, user_id, display_name, city, country, provider_name, request_coordinates, created_at, last_accessed_at) VALUES ({number + i}, {owner}, 'Place {i}', {city}, {country}, 'x', {at}, now(), now())")
        places.append(("favorite_id" if i % 2 else "geocoding_id", number + i, at))
    every_day = rnd.random() < .5
    for i in range(size):
        at = first + timedelta(days=i % max(1, (NOW - first).days) if every_day else 0, seconds=rnd.randrange(86400) if every_day else rnd.randrange(int((NOW - first).total_seconds())))
        if places and at < NOW:
            column, key, where = rnd.choice(places)
            if rnd.random() < .1:
                column, key, where = "favorite_id", "NULL", f"st_setsrid(st_makepoint({rnd.randrange(9)}, 10), 4326)"
            rows.append(f"INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, {column}, created_at, last_updated) VALUES ({owner}, '{at.isoformat()}', 600, 'x', {where}, {key}, now(), now())")
        at += timedelta(seconds=rnd.randrange(30000))
        if at < NOW:
            rows.append(f"""INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
                VALUES ({owner}, '{at.isoformat()}', {rnd.randrange(60, rnd.choice([3000, 20000]))}, {rnd.randrange(100, rnd.choice([5000, 60000, 700000]))}, '{rnd.choice(TYPES)}', st_setsrid(st_makepoint(1, 50), 4326), st_setsrid(st_makepoint(1, 50), 4326), now(), now())""")
    for day in range(rnd.choice([0, 6, 9, 31, 60])):
        if rnd.random() < .93:
            speed = rnd.choice([3, 30, 90, 155, 180, 205, 230]) / 3.6 * rnd.uniform(.9, 1)
            step = rnd.choice([2, 5, 10, 60, 130])
            begin = (NOW - timedelta(days=70 - day)).replace(minute=0, second=0)
            rows.append(f"""INSERT INTO gps_points (user_id, coordinates, timestamp, source_type, created_at) SELECT {owner}, st_setsrid(st_makepoint(30, 50 + n * {speed * step / 111195}), 4326),
                '{begin.isoformat()}'::timestamptz + n * interval '{step} seconds', 'OWNTRACKS', now() FROM generate_series(0, 8) n ON CONFLICT DO NOTHING""")
    warm = rnd.choice([-10, 5, 20])
    for i in range(rnd.choice([0, 3, 40, 200])):
        at = NOW - timedelta(seconds=rnd.randrange(400 * 86400))
        value = lambda text, likely=.85: text if rnd.random() < likely else "NULL"
        rows.append(f"""INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, weather_code, temperature, precipitation, snowfall, wind_speed)
            VALUES ({owner}, 'OPEN_METEO', 'CURRENT', {rnd.uniform(40, 50)}, 30, {i}, 30, '{at.isoformat()}', {value(rnd.choice([0, 1, 2, 3, 45, 51, 61, 63, 71, 80, 85, 95, 4, 100]))}, {value(round(warm + rnd.uniform(-12, 14), rnd.choice([0, 1, 5])))},
                {value(round(max(0, rnd.uniform(-3, 5)), 1))}, {value(max(0, rnd.randrange(-5, 3)))}, {value(rnd.randrange(60))}) ON CONFLICT DO NOTHING""")
        counts["weather samples"] += 1
    return rows


def ties(who):
    """The patterns Java chooses at random."""
    begun = f"""(SELECT timestamp AT TIME ZONE 'UTC' AS at FROM timeline_stays WHERE user_id = (SELECT id FROM users WHERE full_name = '{who}')
        UNION ALL SELECT timestamp AT TIME ZONE 'UTC' FROM timeline_trips WHERE user_id = (SELECT id FROM users WHERE full_name = '{who}')) begun"""
    skip = set()
    for part, names in (("date_trunc('month', at)", ["mostActiveYearMonth", "monthlyComparison"]), ("extract(dow FROM at)", ["busiestDayOfWeek", "dayInsight"]), ("extract(hour FROM at)", ["mostActiveHour", "timeInsight"])):
        top = query("go", f"SELECT count(*) FROM {begun} GROUP BY {part} ORDER BY 1 DESC LIMIT 2")
        if len(top) == 2 and top[0] == top[1]:
            skip |= set(names)
        else:
            counts["patterns"] += len(top) > 0
    return skip


def stored(side):
    return query(side, """SELECT concat_ws('|', u.full_name, badge_id, title, b.description, b.icon, earned, earned_date AT TIME ZONE 'UTC', progress, current_value, CASE WHEN badge_id LIKE 'target_trip%' AND current_value = 0 THEN 0 ELSE target_value END)
        FROM user_badges b JOIN users u ON u.id = b.user_id ORDER BY 1""")


for i in range(14):
    who, zone = f"user{i}", rnd.choice(["Europe/Kyiv", "America/New_York", "Asia/Kolkata", "UTC"])
    session = user(who)
    for side in SIDES:
        c.saved[side][who] = session
    everywhere(";".join([f"UPDATE users SET timezone = '{zone}' WHERE full_name = '{who}'", *rows_for(who, zone, [0, 5, 40, 120, 500][i % 5])]))
    for again in range(2):
        c.skip = ties(who)
        body = c.both("GET", "/journey-insights", headers={"Cookie": f"gp_session={{{who}}}"})["body"]
        c.state(f"the insights of {who}", stored)
        counts["badges"] += len(body["achievements"]["badges"])
        counts["earned"] += sum(b["earned"] for b in body["achievements"]["badges"])
        counts["cities"] += len(body["geographic"]["cities"])
        if not again:  # more data does not change badges until they are calculated again
            everywhere(";".join([*rows_for(who, zone, 10), "SELECT 1"]).removesuffix(";SELECT 1"))
            if i % 2:
                everywhere(f"DELETE FROM user_badges WHERE user_id = (SELECT id FROM users WHERE full_name = '{who}')")
everywhere("UPDATE system_settings SET value = 'false' WHERE key = 'weather.enabled'")
c.skip = ties("user1")
c.both("GET", "/journey-insights", headers={"Cookie": "gp_session={user1}"})
c.both("GET", "/journey-insights")
print("compared:", counts)
if min(counts.values()) < 20:
    sys.exit("some things were not compared")
c.finish()
