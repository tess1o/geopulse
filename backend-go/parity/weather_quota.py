"""What Java and Go make of a weather server that answers "too many requests" (429). See the findings in HANDOFF.md."""
import time

from both import PORT, SIDES, Comparison, at_once, everywhere, query, user

c = Comparison()
session = user("admin")
everywhere("UPDATE users SET role = 'ADMIN'")
for side, host in (("java", "host.docker.internal"), ("go", "127.0.0.1")):
    c.saved[side]["admin"] = session
    for key, value in (("enabled", "true"), ("ongoing.enabled", "false"), ("open-meteo.forecast-url", f"http://{host}:{PORT + 99}/weather/quota"), ("open-meteo.archive-url", f"http://{host}:{PORT + 99}/weather/quota")):
        query(side, f"INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('weather.{key}', '{value}', 'STRING', 'weather', now()) ON CONFLICT (key) DO UPDATE SET value = excluded.value")
everywhere("""INSERT INTO weather_sample_targets (user_id, provider, latitude, longitude, latitude_bucket, longitude_bucket, target_at, source, priority)
    SELECT id, 'OPEN_METEO', -58, 1, -58, 1, '2026-02-01', 'HISTORICAL_BACKFILL', 70 FROM users""")
at_once(lambda side: c.send(side, "POST", "/admin/weather/process-now", None, {"Cookie": "gp_session={admin}"}, None))
time.sleep(3)
for side in SIDES:
    print(side, *query(side, "SELECT concat_ws(' | ', status, last_error_code, circuit_open_until - now(), left(last_error_message, 200)) FROM external_integration_health"))
