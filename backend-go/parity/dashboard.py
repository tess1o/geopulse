"""Compares GET /admin/dashboard while the installation changes. Arguments: seed, random steps."""
import random
import sys

from both import Comparison, everywhere, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "60"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
names = ["root", "anna", "ben", "carl"]
sessions = {name: {"Cookie": "gp_session=" + user(name)} for name in names}
everywhere("UPDATE users SET role = 'ADMIN' WHERE full_name = 'root'")
c = Comparison()
clean = c.clean
# Go runs without its regular jobs here, so its worker has not run.
c.clean = lambda v, key=None: None if key in ("trigger", "startedAt", "lastWorkerCycleCompletedAt") else clean(v, key)
seen = set()


def look():
    answer = c.both("GET", "/admin/dashboard", headers=sessions["root"])
    if answer["status"] == 200:
        seen.add(str(answer["body"]))


def points():
    age, n = rnd.choice(("1 minute", "5 hours", "23 hours 58 minutes", "25 hours", "9 days")), rnd.randrange(1, 200)
    received = rnd.choice(("now()", "now() - interval '3 days'", "now() - interval '30 minutes'"))
    everywhere(f"""INSERT INTO gps_points (user_id, timestamp, coordinates, device_id, source_type, created_at)
        SELECT u.id, date_trunc('hour', now()) - interval '{age}' - make_interval(secs => n + {rnd.randrange(100000)} / 1000.0), st_setsrid(st_makepoint(24, 49), 4326), 'phone', 'OWNTRACKS', {received}
        FROM users u, generate_series(1, {n}) n WHERE full_name = '{rnd.choice(names)}' ON CONFLICT DO NOTHING""")


def health():
    kind, key = rnd.choice((("GEOCODING", "nominatim"), ("GEOCODING", "photon"), ("GEOCODING", "googlemaps"), ("MAP_MATCHING", "valhalla"), ("WEATHER", "OPEN_METEO"), ("WEATHER", "PIRATE_WEATHER")))
    status = rnd.choice(("HEALTHY", "DEGRADED", "CIRCUIT_OPEN", "CONFIG_ERROR", "PROVIDER_UNAVAILABLE", "INTERNAL_QUOTA_EXCEEDED", "PROVIDER_QUOTA_EXCEEDED"))
    time = lambda: rnd.choice(("NULL", "now() - interval '2 hours'", "now() + interval '2 hours'", "timestamptz '2026-03-01T10:00:00Z'"))
    values = f"'{status}', {time()}, {time()}, {time()}, {rnd.choice(('NULL', chr(39) + 'HTTP_500' + chr(39)))}, {rnd.choice(('NULL', chr(39) + 'down' + chr(39)))}, now(), now()"
    for name in {key, {"nominatim": "Nominatim", "photon": "Photon", "googlemaps": "GoogleMaps"}.get(key, key)}:  # Java reads another name than it writes (finding 33)
        everywhere(f"""DELETE FROM external_integration_health WHERE integration_type = '{kind}' AND provider_key = '{name}';
            INSERT INTO external_integration_health (integration_type, provider_key, status, circuit_open_until, last_failure_at, last_success_at, last_error_code, last_error_message, created_at, updated_at)
            VALUES ('{kind}', '{name}', {values})""")


def setting():
    key, values = rnd.choice((("backup.scheduled.enabled", ("true", "false")), ("backup.health.max-age-days", ("1", "7")), ("geocoding.primary-provider", ("photon", "nominatim")),
                              ("geocoding.fallback-provider", ("photon", "")), ("geocoding.photon.enabled", ("true", "false")), ("map-matching.enabled", ("true", "false")),
                              ("map-matching.valhalla.base-url", ("http://127.0.0.1:1", "")), ("auth.registration.enabled", ("true", "false")), ("auth.password-registration.enabled", ("true", "false"))))
    c.both("PUT", f"/admin/settings/keys/{key}", {"value": rnd.choice(values)}, sessions["root"])


def person():
    everywhere(rnd.choice((f"UPDATE users SET is_active = NOT is_active WHERE full_name = '{rnd.choice(names[1:])}'", f"UPDATE users SET role = 'ADMIN' WHERE full_name = '{rnd.choice(names[1:])}'")))


# The dashboard asks for the weather. No real server may be asked.
for key in ("weather.ongoing.enabled", "weather.backfill.enabled"):
    c.both("PUT", f"/admin/settings/keys/{key}", {"value": "false"}, sessions["root"])
look()
c.both("GET", "/admin/dashboard", headers=sessions["anna"])
c.both("GET", "/admin/dashboard")
for step in range(steps):
    rnd.choice((points, points, health, health, setting, setting, setting, person))()
    look()
print(f"compared: {len(seen)} different dashboards")
if len(seen) < steps // 3:  # some steps change nothing that it shows
    print("too little was compared")
    c.different += 1
c.finish()
