"""Compare place details and location analytics with Java: places.py [seed]. The data is random; so are most requests."""
import json
import math
import random
import sys
from urllib.parse import quote, unquote, urlencode

from both import SIDES, Comparison, everywhere, query, user


class PlaceComparison(Comparison):
    def clean(self, value, key=None):
        value = super().clean(value, key)
        if key == "instance":
            return unquote(value)  # Java encodes fewer characters
        if isinstance(value, list) and value and isinstance(value[0], dict) and "visitCount" in value[0] and "lastVisit" not in value[0]:
            value.sort(key=lambda v: (-v["visitCount"], json.dumps(v)))  # Java has no order among places with equally many visits
        return value


# On purpose: Java shows "Paris, null" for a city without a country.
c = PlaceComparison({"Invalid value for page", "Invalid value for size", "Invalid value for radiusMeters", "Resource not found"},
                    lambda a, b: isinstance(a, (int, float)) and isinstance(b, (int, float)) and math.isclose(a, b, rel_tol=1e-9, abs_tol=1e-6)
                    or isinstance(a, str) and a.endswith(", null") and a.removesuffix(", null") == b)
for name in ("owner", "other"):
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)


def text(value):
    return "NULL" if value is None else "'" + value.replace("'", "''") + "'"


cities = [("Kyiv", "Ukraine"), ("Lviv", "Ukraine"), ("São Paulo", "Brazil"), ("O'Fallon, IL", "USA"), ("Nowhere", None), (None, "Fiji"), (None, None)]
favorites, addresses, statements = range(100, 112), range(5000, 5012), []
positions = {}
for i in favorites:
    city, country = rnd.choice(cities)
    lat, lon = round(rnd.uniform(-60, 60), 6), round(rnd.choice([rnd.uniform(-180, 180), 179.9, -179.9]), 6)
    positions[i] = lat, lon
    shape = f"st_makepoint({lon}, {lat})" if rnd.random() < .6 else f"st_makeenvelope({lon}, {lat}, {lon + .002}, {lat + .001})"
    kind = "POINT" if "point" in shape else "AREA"
    ended = rnd.choice(["NULL", "'2026-02-01'"])
    statements.append(f"""INSERT INTO favorite_locations (id, user_id, name, type, city, country, geometry, valid_until) SELECT {i}, id, {text(rnd.choice(['Home', 'Café "x", y', 'Work']) + f' {i}')},
        '{kind}', {text(city)}, {text(country)}, st_setsrid({shape}, 4326), {ended} FROM users WHERE full_name = '{'other' if i % 6 == 5 else 'owner'}'""")
for i in addresses:
    city, country = rnd.choice(cities)
    near = positions[rnd.choice(favorites)]
    lat, lon = near[0] + rnd.choice([.0003, .0011, 1]), max(-180, min(180, near[1] + rnd.choice([.0002, .0021])))
    positions[i] = lat, lon
    owner = rnd.choice(["owner", "nobody", "nobody", "other"])
    result = rnd.choice(["NULL", f"st_setsrid(st_makepoint({lon}, {lat}), 4326)"])
    box = rnd.choice(["NULL", f"st_makeenvelope({lon - .001}, {lat - .001}, {lon + .001}, {lat + .001}, 4326)"])
    statements.append(f"""INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, city, country, request_coordinates, result_coordinates, bounding_box, created_at, last_accessed_at)
        VALUES ({i}, (SELECT id FROM users WHERE full_name = '{owner}'), 'Street {i}', 'Photon', {text(city)}, {text(country)}, st_setsrid(st_makepoint({lon}, {lat}), 4326), {result}, {box}, now(), now() - {i} * interval '1 minute')""")
moment = 0
for visits, i in enumerate(rnd.sample([*favorites, *addresses], 20)):  # each place has another number of visits, some have none
    column, who = ("favorite_id", "other" if i % 6 == 5 else "owner") if i < 1000 else ("geocoding_id", rnd.choice(["owner", "owner", "other"]))
    for _ in range(visits):
        moment += 1
        lat, lon = positions[i]
        statements.append(f"""INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, {column}, created_at, last_updated)
            SELECT id, date_trunc('day', now()) - {moment} * interval '{rnd.choice([5, 29, 53])} hours' + {moment} * interval '1 second', {rnd.randrange(30, 200000)}, st_setsrid(st_makepoint({lon}, {lat}), 4326), 'Stay at {i}', {i}, now(), now()
            FROM users WHERE full_name = '{who}'""")
everywhere("""UPDATE users SET timezone = 'America/New_York' WHERE full_name = 'owner';
    INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES (1, 'Kyiv', 50.45, 30.52, 'UA', 'Europe/Kyiv'), (2, 'Suva', -18.1, 178.4, 'FJ', 'Pacific/Fiji');""" + ";".join(statements))


def get(path, who="owner", **parameters):
    return c.both("GET", path + ("?" + urlencode(parameters) if parameters else ""), headers={"Cookie": "gp_session={" + who + "}"})


for who in ("owner", "other"):
    for i in (*favorites, *addresses, 1):
        kind = "favorite" if i < 1000 else "geocoding"
        for path in ("", "/photo-search-window", "/visits", "/visits/export"):
            get(f"/places/{kind}/{i}{path}", who)
    for path in ("cities", "countries", "map/places", "search?q=st", "search?q=home&type=place", "search?q=ukr"):
        get("/location-analytics/" + path, who)
    for city, country in cities:
        for kind, name in (("cities", city), ("countries", country)):
            for path in ("", "/visits", "/visits/export", *(["/cities"] if kind == "countries" else [])):
                get(f"/location-analytics/{kind}/{quote(name or 'Atlantis', safe='')}{path}", who)
for path in ("/places/restaurant/1", "/places/FAVORITE/100", "/places/favorite/x", "/places/restaurant/1/visits", "/places/favorite/100/visits?page=-1", "/places/favorite/100/visits?page=x",
             "/places/favorite/100/visits?size=0", "/places/favorite/100/visits?size=500", "/places/favorite/100/photo-search-window?radiusMeters=0", "/places/favorite/100/photo-search-window?radiusMeters=5000.1",
             "/places/favorite/100/photo-search-window?radiusMeters=x", "/location-analytics/search", "/location-analytics/search?q=a", "/location-analytics/search?q=+a+", "/location-analytics/search?q=home&at=x",
             "/location-analytics/search?q=home&type=planet", "/location-analytics/search?q=%25_", "/location-analytics/map/places?from=x", "/location-analytics/map/places?from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z",
             "/location-analytics/map/places?minLat=1", "/location-analytics/map/places?minLat=-91&maxLat=1&minLon=1&maxLon=2", "/location-analytics/map/places?minLat=2&maxLat=1&minLon=1&maxLon=2",
             "/location-analytics/map/places?minLat=NaN&maxLat=1&minLon=1&maxLon=2", "/location-analytics/map/places?minVisits=0&limit=0", "/location-analytics/map/places?limit=x", "/location-analytics/cities/Kyiv/visits?page=-1"):
    get(path)
for path in ("/places/favorite/100", "/location-analytics/cities"):
    c.both("GET", path)
for _ in range(80):
    place = rnd.choice([f"/places/favorite/{rnd.choice(favorites)}", f"/places/geocoding/{rnd.choice(addresses)}",
                        "/location-analytics/cities/" + quote(rnd.choice(cities)[0] or "x"), "/location-analytics/countries/" + (rnd.choice(cities)[1] or "x")])
    order = {"sortBy": rnd.choice(["timestamp", "stayDuration", "other"]), "sortDirection": rnd.choice(["asc", "desc", "ASC"])}
    get(place + "/visits", page=rnd.randrange(4), size=rnd.choice([1, 3, 7]), includeLocationTimezones=rnd.choice(["true", "false"]), **order)
    get(place + "/visits/export", **order)
    if place.startswith("/places"):
        get(place + "/photo-search-window", radiusMeters=rnd.choice([1, 50, 200, 5000]))
        get(place, includeLocationTimezones="true")
    west = rnd.uniform(-400, 300)
    south = rnd.uniform(-90, 80)
    view = {"minLat": south, "maxLat": rnd.uniform(south, 90), "minLon": west, "maxLon": west + rnd.choice([20, 100, 250, 400])}
    get("/location-analytics/map/places", minVisits=rnd.choice([1, 2, 9]), limit=rnd.choice([1, 5, 100]), **(view if rnd.random() < .8 else {}),
        **({"from": f"2026-{rnd.randrange(1, 13):02}-01T00:00:00Z"} if rnd.random() < .3 else {}))
    get("/location-analytics/search", q=rnd.choice(["home", "caf", "st", "or", "a", "ukr", "10", "50"]), at=rnd.choice(["2026-01-15T00:00:00Z", "2026-03-01T00:00:00Z"]))


def names(side):
    return query(side, "SELECT concat_ws('|', f.id, f.name, f.city, f.country, h.revision, s.location_name) FROM favorite_locations f JOIN favorite_history h ON h.id = f.history_id LEFT JOIN timeline_stays s ON s.favorite_id = f.id")


cookie = {"Cookie": "gp_session={owner}"}
for i, body in [(100, None), (100, {}), (100, {"name": None}), (100, {"name": " "}), (105, {"name": "x"}), (1, {"name": "x"}), (100, {"name": "x", "expectedRevision": 99}), (100, {"name": 5}), (100, {"name": " New "}),
                *[(rnd.choice(favorites), {"name": rnd.choice(["A", "B", "Café"]), **({"expectedRevision": rnd.randrange(4)} if rnd.random() < .5 else {})}) for _ in range(20)]]:
    c.both("PUT", f"/places/favorite/{i}", body, cookie)
    c.state((i, body), names)
for i in (5000, 5001):
    c.both("PUT", f"/places/geocoding/{i}", {"name": "x"}, cookie)
c.both("PUT", "/places/favorite/x", {"name": "x"}, cookie)
c.finish()
