"""Compares what administrators can do. Arguments: "users" (with tokens, invitations and the audit log), "settings", or "random" (all of it, and providers);
seed, random steps. The parts can run at the same time."""
import random
import sys
import time

from both import Comparison, everywhere, query, user

part = sys.argv[1]
seed, steps = (int(a) for a in (sys.argv[2:] + ["1", "200"][len(sys.argv) - 2:]))
rnd = random.Random(seed)
root, anna = ({"Cookie": "gp_session=" + user(name)} for name in ("root", "anna"))
names = ["ben", "carl", "dora", "emil"]
for name in names:
    user(name)
everywhere("UPDATE users SET role = 'ADMIN' WHERE full_name IN ('root', 'dora')")
for i, name in enumerate(["root", "anna", *names]):  # or the order is by chance
    everywhere(f"UPDATE users SET created_at = '2026-01-0{i + 1}', updated_at = '2026-02-0{i + 1}' WHERE full_name = '{name}'")
everywhere("""
    INSERT INTO gps_points (user_id, timestamp, coordinates, device_id, source_type, created_at)
        SELECT id, '2026-01-01T00:00:00Z'::timestamptz + make_interval(mins => n), ST_SetSRID(ST_MakePoint(24, 49), 4326), 'phone', 'OWNTRACKS', now()
        FROM users, generate_series(1, 5) n WHERE full_name IN ('anna', 'carl');
    INSERT INTO user_oidc_connections (user_id, provider_name, external_user_id, linked_at) SELECT id, 'fake', 'x' || full_name, now() FROM users WHERE full_name IN ('anna', 'ben')""")
# Why a value is refused is said in other words, and more often: "Invalid ..." is only the title of the error
TITLES = {"INVALID_ADMIN_SETTINGS", "INVALID_CUSTOM_GEOCODING_PROVIDER", "INVALID_INVITATION", "API_TOKEN_INVALID", "Validation failed"}


def same(a, b):
    if a is None or not isinstance(a, str) or not isinstance(b, str):
        return b == "TIME"  # Java does not write down when an account was changed
    return b == "TIME" and a.startswith("2026-02") or a in ("?", "Not Found") or a.startswith(("Invalid", "Setting ", "API token", "CA certificate", "Cannot set")) or local(a) == local(b)


def local(address):  # the fake servers have another address in the container of Java
    return address.replace("host.docker.internal", "127.0.0.1")


c = Comparison(TITLES, same)
c.IGNORED = c.IGNORED | {"parameters"}  # Go tells the name of the provider more often


def both(method, path, body=None, save=None, who=root):
    if method == "DELETE" and path.startswith("/admin/oidc-providers/") and not query("java", f"SELECT 1 FROM oidc_providers WHERE name = '{path.rpartition('/')[2]}'") and "fake" not in path:
        return  # Java says that a provider that does not exist is one of the environment
    if path.startswith(("/admin/geocoding/providers", "/admin/audit-logs")):  # Hibernate hands out IDs in another way, also for what is rolled back
        c.IGNORED = c.IGNORED | {"id"}
    c.both(method, path, body, who, save)
    c.IGNORED = c.IGNORED - {"id"}




def rows(after):
    c.state(after, lambda side: query(side, """
        SELECT email, role, is_active, password_hash IS NULL FROM users ORDER BY 1;
        SELECT user_email, status, phase FROM user_deletions ORDER BY 1;
        SELECT u.email, s.revoked_reason FROM user_sessions s JOIN users u ON u.id = s.user_id ORDER BY 1, 2;
        SELECT key, CASE WHEN encryption_key_id IS NULL THEN value END, value_type, category, description FROM system_settings ORDER BY 1;
        SELECT name, display_name, type, url, enabled, language, headers_json IS NULL, delay_ms FROM geocoding_provider_configs ORDER BY 1;
        SELECT name, display_name, enabled, client_id, discovery_url, icon, scopes, metadata_valid FROM oidc_providers ORDER BY 1;
        SELECT action_type, target_type, admin_email, regexp_replace(replace(details::text, 'host.docker.internal', '127.0.0.1'), '[0-9a-f]{8}-[0-9a-f-]{27}|20\\d\\d-[0-9T:.-]+Z?|gp_sa_[^"]*', '?', 'g')
            FROM audit_log ORDER BY 1, 2, 3, 4"""))


ids = {name: query("java", f"SELECT id FROM users WHERE full_name = '{name}'")[0] for name in ["root", "anna", *names]}
U = "/admin/users"
I, T, A = "/admin/invitations", "/admin/api-tokens", "/admin/audit-logs"
S, G, O = "/admin/settings", "/admin/geocoding/providers", "/admin/oidc-providers"

values = ["true", "false", "TRUE", "", "0", "1", "-1", "29", "60", "100", "101", "5", "6", "x", "https://example.com", "ftp://x", " http://y ", "2147483648", "OPEN_METEO", "pirate-weather", "valhalla", "miles", "Celsius",
          "warn", "inherit", "a" * 64, "nominatim", "photon", "mapbox", "mine", "en", "en-US"]


def compare_users():
    for query_text in ("", "?search=an", "?search=EXAMPLE", "?search=%25", "?search=_en", "?sortBy=email&sortDirection=asc", "?sortBy=email&sortDirection=x", "?sortBy=fullName", "?sortBy=active&search=root",
                       "?sortBy=role&search=root", "?sortBy=x", "?page=1&size=2", "?page=99", "?page=-1", "?size=0", "?size=201", "?size=x", "?sortBy=createdAt&sortDirection=DESC", "?sortBy=updatedAt"):
        both("GET", U + query_text)
        both("GET", U + query_text, who=anna)
    for name in ids:
        both("GET", f"{U}/{ids[name]}")
        both("GET", f"{U}/{ids[name]}/deletion")
    nobody = "00000000-0000-0000-0000-000000000001"
    for user_id in (nobody, "x", ids["root"]):
        for method, rest, body in (("GET", "", None), ("PUT", "/status", {"active": False}), ("PUT", "/status", {}), ("PUT", "/role", {"role": "USER"}), ("PUT", "/role", {"role": "x"}),  # not {}: Java stores no role at all then, finding 17
                                   ("DELETE", "", None), ("GET", "/deletion", None), ("POST", "/deletion/retries", None)):
            if (user_id != ids["root"] or body != {"role": "USER"}) and (user_id != "x" or body != {"role": "x"}):
                both(method, f"{U}/{user_id}{rest}", body)
                both(method, f"{U}/{user_id}{rest}", body, who=anna)
            rows(f"{method} {rest}")

    for body in ({}, {"expiresAt": None}, {"expiresAt": "2040-01-01T00:00:00Z"}, {"expiresAt": "2020-01-01T00:00:00Z"}, {"expiresAt": "x"}, None):
        both("POST", I, body, {"invitation": lambda b: b["id"], "token": lambda b: b["token"]})
        time.sleep(.01)
    both("GET", I + "/base-url")
    both("POST", "/registration-invitations/{token}/registrations", {"email": "invited@example.invalid", "password": "secret123", "fullName": "Invited"}, who={})
    both("DELETE", I + "/{invitation}")
    everywhere("UPDATE user_invitations SET expires_at = now() - interval '1 day' WHERE id = (SELECT id FROM user_invitations WHERE NOT used ORDER BY created_at LIMIT 1)")
    both("POST", I, {}, {"invitation": lambda b: b["id"]})
    both("DELETE", I + "/{invitation}")
    both("DELETE", I + "/{invitation}")
    both("DELETE", I + "/" + nobody)
    both("DELETE", I + "/x")
    for status in ("", "PENDING", "USED", "EXPIRED", "REVOKED", "x", "pending"):
        both("GET", f"{I}?status={status}&size=2")
    both("GET", I, who=anna)
    for scope in ("read", "all"):
        both("POST", "/api-tokens", {"name": scope, "scopes": [scope]}, {"apiToken": lambda b: b["apiToken"]["id"]}, anna)
        time.sleep(.01)
    for q in ("", "?status=ACTIVE", "?status=REVOKED", "?status=EXPIRED", "?status=x", f"?userId={ids['anna']}", f"?userId={ids['ben']}&status=ACTIVE", "?userId=x", "?size=1&page=1"):
        both("GET", T + q)
    for token in ("{apiToken}", "{apiToken}", nobody, "x"):
        both("DELETE", f"{T}/{token}")
    both("GET", T + "?status=REVOKED")
    rows("tokens and invitations")


def compare_settings():
    for category in ("auth", "geocoding", "weather", "poi", "map-matching", "panoramax", "ai", "gps", "export", "system", "backup", "x"):
        both("GET", f"{S}/categories/{category}")
    both("GET", S, who=anna)
    settings = [r["key"] for g in ("auth", "geocoding", "weather", "poi", "map-matching", "panoramax", "ai", "gps", "export", "system", "backup")
                for r in (c.send("java", "GET", f"{S}/categories/{g}", None, root, None)[1])]
    assert len(settings) > 150, settings
    for key in (*settings, "no.such.key"):
        for value in rnd.sample(values, 3):
            both("PUT", f"{S}/keys/{key}", {"value": value})
        if rnd.random() < .7:
            both("DELETE", f"{S}/keys/{key}")
    rows("changing settings")
    for g in ("geocoding", "weather", "system", "backup"):
        both("GET", f"{S}/categories/{g}")
    everywhere("DELETE FROM system_settings")


mine = {"name": "mine", "displayName": "Mine", "type": "photon", "url": "http://example.com/", "enabled": True, "headers": {"X-Key": "k"}, "language": "de", "delayMs": 5}
provider_changes = [{}, {"name": "Mine"}, {"name": "photon"}, {"name": "other", "displayName": "Other"}, {"name": None}, {"name": "-x"}, {"displayName": " "}, {"displayName": "x" * 51}, {"type": "x"}, {"type": "nominatim"}, {"url": "x"},
                    {"url": "ftp://x"}, {"url": "https://example.org//"}, {"enabled": False}, {"enabled": None}, {"headers": None}, {"headers": {}}, {"headers": {"a": " ", "b": " c "}}, {"language": " "}, {"delayMs": -1}, {"delayMs": None}]
oidc = {"name": "own", "displayName": "Own", "enabled": True, "clientId": "c", "clientSecret": "s", "discoveryUrl": "http://localhost:1/x", "icon": "pi pi-key", "scopes": "openid"}
oidc_changes = [{}, {"name": "fake"}, {"name": "Own"}, {"name": "o"}, {"name": None}, {"displayName": "x"}, {"displayName": None}, {"enabled": False}, {"clientId": ""}, {"clientSecret": ""}, {"clientSecret": None}, {"clientSecret": "new"},
                {"discoveryUrl": " "}, {"discoveryUrl": "x" * 501}, {"icon": None}, {"icon": "x" * 101}, {"scopes": "x" * 256}]
some = lambda: rnd.choice(("mine", "other", "photon", "nobody"))
groups = [["geocoding.primary-provider", "geocoding.fallback-provider", "geocoding.nominatim.enabled", "geocoding.photon.enabled", "geocoding.mapbox.enabled", "geocoding.mapbox.access-token", "geocoding.photon.language",
           "geocoding.proxy.enabled", "geocoding.proxy.host", "geocoding.proxy.port", "geocoding.proxy.username"],
          ["weather.enabled", "weather.primary-provider", "weather.secondary-provider", "weather.pirate.enabled", "weather.pirate.api-key", "weather.open-meteo.enabled", "weather.open-meteo.archive-url"]]
fitting = {"enabled": ["true", "false"], "provider": ["nominatim", "photon", "mapbox", "mine", "", "OPEN_METEO", "PIRATE_WEATHER"], "language": ["de", "xx", ""], "port": ["1080", "0", "x"], "host": ["proxy", "a b", ""],
           "api-key": ["k", ""], "access-token": ["k", "", "********"], "username": ["", "u"], "archive-url": ["", "https://x"]}


def bulk():
    keys = rnd.sample(rnd.choice(groups), rnd.randint(1, 5)) + rnd.choice([[], [], ["gps.x"], ["system.user.default-distance-unit"]])
    return {"settings": [{"key": k, "value": rnd.choice(next((v for end, v in fitting.items() if k.endswith(end)), values))} for k in keys]}


def step():
    kind = rnd.randrange(14)
    name = rnd.choice(names)
    if kind < 3:
        both("POST", S + "/bulk", bulk())
    elif kind == 3:
        both("POST", G, {**mine, **rnd.choice(provider_changes)})
    elif kind == 4:
        both("PUT", f"{G}/{some()}", {**mine, **rnd.choice(provider_changes)})
    elif kind == 5:
        both(*rnd.choice([("DELETE", f"{G}/{some()}"), ("GET", G)]))
    elif kind == 6:
        both("POST", O, {**oidc, **rnd.choice(oidc_changes)})
    elif kind == 7:
        both("PUT", f"{O}/{rnd.choice(('own', 'fake', 'nobody'))}", {k: v for k, v in {**oidc, **rnd.choice(oidc_changes)}.items() if k != "name"})
    elif kind == 8:
        both(*rnd.choice([("DELETE", f"{O}/{rnd.choice(('own', 'fake', 'nobody'))}"), ("POST", f"{O}/{rnd.choice(('own', 'fake', 'nobody'))}/reset"), ("GET", O), ("GET", O + "/own"), ("GET", O + "/fake")]))
    elif kind == 9:
        both("PUT", f"{U}/{ids[name]}/status", {"active": rnd.random() < .6})
    elif kind == 10:
        both("PUT", f"{U}/{ids[name]}/role", {"role": rnd.choice(("USER", "ADMIN"))})
    elif kind == 11:
        both("GET", f"{U}?sortBy=email")
    elif kind == 12:
        both("GET", f"{U}/{ids[name]}")
    elif rnd.random() < .15:
        both("DELETE", f"{U}/{ids[name]}")
        both("GET", f"{U}/{ids[name]}")
        both("GET", f"{U}/{ids[name]}/deletion")
        both("POST", f"{U}/{ids[name]}/deletion/retries")
    rows(f"step {kind}")


if part == "users":
    compare_users()
elif part == "settings":
    compare_settings()
else:
    for _ in range(steps):
        step()
for q in ("actionType=x", "targetType=x", "actionType=USER_DISABLED&size=3", "targetType=OIDC_PROVIDER&size=5", f"adminUserId={ids['root']}&actionType=USER_ROLE_CHANGED&size=1", "from=0&to=1", "from=x", "adminUserId=x", "size=0"):
    both("GET", f"{A}?{q}")
both("GET", "/admin/geocoding/cache/unused")
both("DELETE", "/admin/geocoding/cache/unused")
c.finish()
