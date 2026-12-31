"""Compares the inbox and the preferences for notifications. Arguments: seed, random steps."""
import random
import sys

from both import SIDES, Comparison, everywhere, query, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "300"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
signed_in = {"Cookie": "gp_session=" + user("inbox")}
user("somebody")
c = Comparison({"must be greater than or equal to 0", "Notification not found", "Not Found", "HTTP 404 Not Found", "Invalid value for id", "A parameter has an invalid value"},
               # Java names no field for numbers that are too large, and "?" for a body that is no object.
               lambda a, b: a == "?" or a is None and b == "gpsSilenceMinutes")
both = lambda method, path, body=None: c.both(method, path, body, signed_in)
N, P = "/notifications", "/notifications/preferences"
SOURCES = {"GEOFENCE": "GEOFENCE_ENTER", "TIMELINE": "TIMELINE_REGENERATION_REQUIRED", "IMPORT": "IMPORT_FAILED", "GPS_HEALTH": "GPS_HEALTH_INCIDENT_OPENED", "MEMORIES": "MEMORIES_READY"}
everywhere("""INSERT INTO geofence_rules (owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds,
    status, created_at, updated_at) SELECT id, 'Home', 50, 30, 49, 29, true, true, 120, 'ACTIVE', now(), now() FROM users WHERE full_name = 'inbox'""")


def add(step):
    source = rnd.choice(sorted(SOURCES))
    ref = rnd.choice(("'x'", "NULL", "' 3 '", "(SELECT max(id)::text FROM geofence_events)", "'99999'"))
    everywhere(f"""INSERT INTO geofence_events (owner_user_id, subject_user_id, rule_id, event_type, occurred_at, title, message, subject_display_name)
        SELECT u.id, u.id, r.id, 'ENTER', now(), 'T', 'M', 'S' FROM users u, geofence_rules r WHERE u.full_name = 'inbox';
        INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, seen_at, delivery_status, object_ref, metadata, in_app_enabled, dedupe_key)
        SELECT id, '{source}', '{SOURCES[source]}', {rnd.choice(("NULL", "'Title'"))}, 'Message {step}', timestamptz '2026-03-01T10:00:00Z' + interval '{rnd.randrange(30)} hours',
            {rnd.choice(("NULL", "NULL", "timestamptz '2026-03-05T10:00:00.123456Z'"))}, {rnd.choice(("NULL", "'SENT'"))}, {ref},
            {rnd.choice(("NULL", """'{"a": null, "b": [1.50, {"c": "é"}], "n": 5}'"""))}, {rnd.random() < 0.9}, {rnd.choice(("NULL", f"'key-{step}'"))}
        FROM users WHERE full_name = '{rnd.choice(("inbox", "inbox", "inbox", "somebody"))}'""")


def state(after):
    rows = {side: query(side, """SELECT 'n', id, seen_at IS NOT NULL FROM user_notifications UNION ALL SELECT 'e', id, seen_at IS NOT NULL FROM geofence_events ORDER BY 1, 2;
        SELECT 'p', notification_preferences - 'gpsMonitoringStartedAt', notification_preferences->'gpsMonitoringStartedAt' IS NOT NULL FROM users ORDER BY full_name""") for side in SIDES}
    if rows["java"] != rows["go"]:
        c.different += 1
        print(f"--- the database after {after}", *(f"    java {a}\n    go   {b}" for a, b in zip(rows["java"], rows["go"]) if a != b), sep="\n")


channel = {"inAppEnabled": True, "appriseEnabled": True, "routingMode": "URLS", "destination": "tgram://a/b", "appriseConfigKey": None, "appriseTag": None}
valid = {"gpsHealthEnabled": True, "gpsSilenceMinutes": 60, "gpsHealth": channel, "rewindEnabled": True, "rewind": channel, "memoriesEnabled": False, "memories": channel, "whatsNewEnabled": True}
both("GET", P)
both("GET", N)
both("GET", N + "/unread-count")
both("POST", N + "/release/current", {})
for body in ({}, b"[]", b"{", b"5", valid, {**valid, "gpsHealthEnabled": False}, valid, *({**valid, "gpsSilenceMinutes": v} for v in (0, 1, -1, 10080, 10081, 5.9, "7", "", "x", None, 2**31, True)),
             *({**valid, "whatsNewEnabled": v} for v in (None, "true", "x", 0, 5, [])),
             *({**valid, "rewind": v} for v in (None, {}, [], "x", {"appriseEnabled": True}, {**channel, "destination": ""}, {**channel, "destination": " x "}, {**channel, "routingMode": "KEY_TAG"},
                                                {**channel, "routingMode": "KEY_TAG", "appriseConfigKey": " k ", "appriseTag": " "}, {**channel, "routingMode": "key_tag"}, {**channel, "routingMode": None},
                                                {**channel, "routingMode": ""}, {**channel, "inAppEnabled": None}, {**channel, "unknown": 1}, {**channel, "destination": 5}))):
    both("PUT", P, body)
    both("GET", P)
    state(f"PUT {body}")
for q in ("page=-1", "size=0", "size=101", "page=-1&size=101", "page=x", "size=1.5", "page=2147483647&size=100", "page=2147483648", "seen=x", "seen=TRUE", "seen=", "source=x", "source=timeline",
          "source=", "type=x", "type=REWIND_READY&source=x", "page=&size="):
    both("GET", f"{N}?{q}")
for path in ("/x/read-status", "/0/read-status", "/99999999999999999999/read-status", "/999999/read-status"):
    both("PATCH", N + path, {})
for step in range(steps):
    kind = rnd.choice(("add", "add", "list", "list", "seen", "seen", "all", "count", "preferences"))
    if kind == "all" and rnd.random() < 0.7:
        continue
    if kind == "add":
        add(step)
    elif kind == "list":
        parts = [rnd.choice(("", f"page={rnd.randrange(4)}")), rnd.choice(("", f"size={rnd.randrange(1, 12)}")), rnd.choice(("", "seen=true", "seen=false")),
                 rnd.choice(("", "source=" + rnd.choice(sorted(SOURCES)))), rnd.choice(("", "", "type=" + rnd.choice(sorted(SOURCES.values()))))]
        both("GET", f"{N}?{'&'.join(p for p in parts if p)}")
    elif kind == "seen":
        ids = query("java", "SELECT id FROM user_notifications") or ["1"]
        both("PATCH", f"{N}/{rnd.choice(ids)}/read-status", {})
    elif kind == "all":
        both("PATCH", N + "/read-status", {})
    elif kind == "count":
        both("GET", N + "/unread-count")
    else:
        both("PUT", P, {**valid, "gpsHealthEnabled": rnd.random() < 0.5, "gpsSilenceMinutes": rnd.randrange(-1, 20), "whatsNewEnabled": rnd.random() < 0.5,
                        "memories": {k: v for k, v in channel.items() if rnd.random() < 0.7}})
    state(kind)
c.finish()
