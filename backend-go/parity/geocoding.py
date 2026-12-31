"""Compare geocoding management and GPS location timezone responses with Java."""
import random
import sys
from urllib.parse import urlencode

from both import SIDES, Comparison, everywhere, query, user


class GeocodingComparison(Comparison):
    def clean(self, value, key=None):
        if key == "id" and isinstance(value, int):
            return "ROW_ID"  # Hibernate and Go allocate new IDs differently
        return super().clean(value, key)


c = GeocodingComparison({"Invalid path parameter", "Geocoding result not found"})
for name in ("owner", "other"):
    session = user(name)
    for side in SIDES:
        c.saved[side][name] = session
owner, other = ({"Cookie": "gp_session={" + name + "}"} for name in ("owner", "other"))
base = "/geocoding"
everywhere("""
    UPDATE users SET timezone = 'Europe/Kyiv' WHERE full_name = 'owner';
    INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES
        (1, 'Kyiv', 50.45, 30.52, 'UA', 'Europe/Kiev'), (2, 'Paris', 48.85, 2.35, 'FR', 'Europe/Paris');
    INSERT INTO gps_points (user_id, coordinates, timestamp, created_at, source_type)
    SELECT id, st_setsrid(st_makepoint(30.52, 50.45), 4326), '2026-02-01', now(), 'MANUAL'
        FROM users WHERE full_name = 'owner';
    INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, user_id,
        display_name, provider_name, city, country, created_at, last_accessed_at)
    SELECT n + 5000, st_setsrid(st_makepoint(n, n), 4326), st_setsrid(st_makepoint(n, n), 4326),
        CASE WHEN n <= 30 THEN (SELECT id FROM users WHERE full_name = 'owner')
             WHEN n = 32 THEN (SELECT id FROM users WHERE full_name = 'other') END,
        'Place ' || lpad(n::text, 3, '0'), CASE WHEN n % 2 = 0 THEN 'Photon' ELSE 'Nominatim' END,
        CASE WHEN n <> 32 THEN 'City ' || n END, 'Country ' || n,
        now() + n * interval '1 millisecond', now() + n * interval '1 millisecond'
    FROM generate_series(1, 33) n;
    INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
    SELECT id, '2026-01-01', 120, st_setsrid(st_makepoint(31, 31), 4326), 'Place 031', 5031, now(), now()
    FROM users WHERE full_name IN ('owner', 'other')
""")


def request(method, path="", body=None, headers=owner, save=None):
    return c.both(method, base + path, body, headers, save=save)


def rows(side):
    return query(side, """
        SELECT concat_ws('|', u.full_name, st_astext(g.request_coordinates), g.display_name, g.provider_name, g.city, g.country)
        FROM reverse_geocoding_location g LEFT JOIN users u ON u.id = g.user_id
        UNION ALL
        SELECT concat_ws('|', u.full_name, st_astext(s.location), s.location_name, g.display_name, g.city, g.country)
        FROM timeline_stays s JOIN users u ON u.id = s.user_id JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
        UNION ALL
        SELECT concat_ws('|', u.full_name, r.rule_type, r.source_city, r.source_country, r.target_city, r.target_country)
        FROM user_location_normalization_rules r JOIN users u ON u.id = r.user_id
    """)


for path in ("", "/providers", "/providers/available", "/distinct-values", "/5031", "/5032", "/5033", "/999999",
             "?page=0", "?limit=0", "?page=x", "?searchText=%25", "?sortField=x&sortDirection=asc"):
    request("GET", path)
for path in ("", "/5031", "/5001", "/5032", "/5033"):
    request("GET", path, headers=other)
for path in ("", "/providers"):
    request("GET", path, headers={})
for headers in (owner, other):
    c.both("GET", "/location-timezones/status", headers=headers)
    c.both("GET", "/gps/points?includeLocationTimezones=true", headers=headers)
c.both("GET", "/gps/points/1/location?includeLocationTimezones=true", headers=owner)
for path, patch in (("/5032", {"displayName": "Wrong owner"}), ("/5001", {"displayName": " "}),
                    ("/5002", {"displayName": "Own change", "city": "Updated city"}),
                    ("/5031", {"displayName": "Private change", "country": "Updated country"})):
    request("PUT", path, patch, save={"private": lambda data: data["id"]} if path == "/5031" else None)
    c.state(path, rows)
request("GET", "/{private}")
for q in ({}, {"geocodingIds": [5001]}, {"geocodingIds": [5001, 5032], "updateCity": True, "city": " New City "},
          {"geocodingIds": [5032], "updateCity": True, "city": "New City"}):
    request("PATCH", "/bulk-update", q)
    c.state(q, rows)
for q in ({}, {"ruleType": "CITY"}, {"ruleType": "UNKNOWN"}, {"ruleType": "CITY", "sourceCity": "Ｋиев", "targetCity": "Kyiv"}):
    request("POST", "/normalization-rules", q, save={"rule": lambda data: data["id"]})
    c.state(q, rows)
request("GET", "/normalization-rules")
request("POST", "/normalization-rules", {"ruleType": "CITY", "sourceCity": "kиев", "targetCity": "Other"})
request("PUT", "/normalization-rules/{rule}", {"ruleType": "COUNTRY", "sourceCountry": "France", "targetCountry": "FR"})
c.state("rule update", rows)
request("DELETE", "/normalization-rules/{rule}", headers=other)
request("DELETE", "/normalization-rules/{rule}")
request("DELETE", "/normalization-rules/{rule}")
c.state("rule delete", rows)
request("GET", "/reconcile/jobs/not-a-uuid")
request("POST", "/reconcile/single", {"providerName": "Nominatim", "geocodingIds": []})
request("POST", "/reconcile/single", {"providerName": "Nominatim", "geocodingIds": [5001, 5032, 99999]})
c.state("reconcile", rows)
request("POST", "/5001/reconciliation-candidates", {"providerName": "Nominatim"}, save={"preview": lambda data: data["previewId"]})
request("POST", "/5001/reconciliation-selection", {"previewId": "{preview}", "candidateId": 0})
c.state("provider candidate selected", rows)

rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
for i in range(75):
    if rnd.randrange(4) == 0:
        request("PUT", f"/{5001 + rnd.randrange(33)}", {"displayName": f"Edit {i}", "city": f"New City {i}", "country": f"New Country {i}"})
        c.state(f"edit {i}", rows)
        continue
    request("GET", "?" + urlencode({
        "page": rnd.randrange(1, 5), "limit": rnd.randrange(2, 21),
        "providerName": rnd.choice(["Nominatim", "Photon", "", "Unknown"]),
        "searchText": rnd.choice(["Place", "City", "Country", str(rnd.randrange(100))]),
        "sortField": rnd.choice(["displayName", "city", "country", "createdAt", "lastAccessedAt"]),
        "sortDirection": rnd.choice(["asc", "desc"]),
    }))
c.finish()
