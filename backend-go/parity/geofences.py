"""Compare geofences with Java: rules, templates, what is told when points arrive, events and their notifications: geofences.py [seed] [steps]"""
import random
import sys
import time
from datetime import datetime, timedelta, timezone

from both import SIDES, Comparison, everywhere, query, user


class GeofenceComparison(Comparison):
    def clean(self, value, key=None):
        if key in ("id", "ruleId", "eventId", "templateId", "pointId", "enterTemplateId", "leaveTemplateId", "objectRef") and value is not None:
            return "ROW"  # Hibernate gives other numbers
        if isinstance(value, list) and value and isinstance(value[0], dict) and "sendInApp" in value[0]:
            value = sorted(value, key=lambda t: t["name"])  # Java puts one that is no default any more before the new default
        return super().clean(value, key)


c = GeofenceComparison({"Resource not found", "Not Found"}, lambda a, b: (a, b) == ("?", None))
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
steps = int(sys.argv[2]) if len(sys.argv) > 2 else 220
for name in ("anna", "ben", "carl"):
    session = user(name)
    for side in SIDES:
        c.saved[side][name], c.saved[side][name + "_id"] = session, query(side, f"SELECT id FROM users WHERE full_name = '{name}'")[0]
everywhere("""INSERT INTO user_friends (user_id, friend_id, created_at) SELECT a.id, b.id, now() FROM users a, users b WHERE (a.full_name, b.full_name) IN (('anna', 'ben'), ('ben', 'anna'), ('anna', 'carl'), ('carl', 'anna'));
    INSERT INTO user_friend_permissions (user_id, friend_id, share_live_location, share_timeline) SELECT a.id, b.id, true, false FROM users a, users b WHERE (a.full_name, b.full_name) = ('ben', 'anna');
    UPDATE users SET timezone = 'Europe/Kyiv', ui_preferences = '{"dateFormat": "DMY", "timeFormat": "12h"}' WHERE full_name = 'anna';
    INSERT INTO notification_templates (user_id, name, destination, title_template, body_template, default_for_enter, default_for_leave) SELECT id, 'Default', '', 'T {{geofenceName}}',
        '{{subjectName}} {{eventVerb}} {{ geofenceName }} {{timestamp}} {{timestampUtc}} {{lat}} {{lon}} {{eventCode}}', true, true FROM users""")


def as_(who):
    return {"Cookie": "gp_session={" + who + "}"}


def ask(who, method, path, body=None, save=None):
    return c.both(method, "/geofences" + path, body, as_(who), save)


def state(side):
    return query(side, r"""SELECT concat_ws('|', 'rule', o.full_name, r.name, north_east_lat, east.v, south_west_lat, monitor_enter, monitor_leave, cooldown_seconds, r.status, e.name, l.name) FROM geofence_rules r
            JOIN users o ON o.id = r.owner_user_id LEFT JOIN notification_templates e ON e.id = r.enter_template_id LEFT JOIN notification_templates l ON l.id = r.leave_template_id CROSS JOIN LATERAL (SELECT north_east_lon AS v) east
        UNION ALL SELECT concat_ws('|', 'watches', r.name, u.full_name, s.current_inside, s.last_transition_at, s.last_notified_at, s.last_notified_inside, p.timestamp) FROM geofence_rule_subjects a JOIN geofence_rules r ON r.id = a.rule_id
            JOIN users u ON u.id = a.subject_user_id LEFT JOIN geofence_rule_state s ON s.rule_id = r.id AND s.subject_user_id = u.id LEFT JOIN gps_points p ON p.id = s.last_point_id
        UNION ALL SELECT concat_ws('|', 'event', r.name, e.subject_display_name, event_type, occurred_at, e.title, e.message, delivery_status, delivery_attempts, last_delivery_error, delivered_at IS NULL, seen_at IS NULL, t.name)
            FROM geofence_events e JOIN geofence_rules r ON r.id = e.rule_id LEFT JOIN notification_templates t ON t.id = e.template_id
        UNION ALL SELECT concat_ws('|', 'note', u.full_name, source, type, title, message, occurred_at, seen_at IS NULL, delivery_status, in_app_enabled, object_ref IS NULL, regexp_replace((metadata - 'ruleId')::text, '\.0([,}])', '\1', 'g')) FROM user_notifications n JOIN users u ON u.id = n.owner_user_id
        UNION ALL SELECT concat_ws('|', 'template', u.full_name, name, destination, external_routing_mode, apprise_config_key, apprise_tag, title_template, body_template, default_for_enter, default_for_leave, enabled, send_in_app)
            FROM notification_templates t JOIN users u ON u.id = t.user_id""")


RULE = {"name": "Office", "subjectUserIds": ["{anna_id}"], "northEastLat": 50.01, "northEastLon": 30.01, "southWestLat": 50, "southWestLon": 30, "monitorEnter": True, "monitorLeave": True, "cooldownSeconds": 0}
TEMPLATE = {"name": "Alert", "defaultForEnter": False, "defaultForLeave": False, "enabled": True, "sendInApp": True}
ask("anna", "POST", "/rules", RULE, {"rule": lambda a: a["id"]})
ask("anna", "POST", "/templates", TEMPLATE, {"template": lambda a: a["id"]})
nothing = object()
for change in ({"name": None}, {"name": " "}, {"name": "x" * 121}, {"name": " x "}, {"subjectUserIds": None}, {"subjectUserIds": []}, {"subjectUserIds": [None]}, {"subjectUserIds": ["x"]}, {"subjectUserIds": ["{ben_id}", "{anna_id}", "{ben_id}"]},
               {"subjectUserIds": ["{carl_id}"]}, {"subjectUserIds": ["00000000-0000-0000-0000-000000000001"]}, {"northEastLat": 91}, {"northEastLat": None}, {"southWestLon": -180.5}, {"northEastLat": 49}, {"northEastLon": 29},
               {"northEastLat": 50, "northEastLon": 30}, {"monitorEnter": None}, {"monitorEnter": False}, {"monitorEnter": False, "monitorLeave": False}, {"cooldownSeconds": -1}, {"cooldownSeconds": None}, {"cooldownSeconds": "5"},
               {"enterTemplateId": 999999}, {"enterTemplateId": "{template}"}, {"leaveTemplateId": "{template}", "enterTemplateId": None}, {"status": "PAUSED"}, {"status": "OFF"}, {}):
    ask("anna", "POST", "/rules", {**RULE, **change})
    ask("anna", "PATCH", "/rules/{rule}", change)
    c.state(change, state)
for change in ({"name": None}, {"name": " "}, {"name": "x" * 121}, {"enabled": None}, {"defaultForEnter": None}, {"destination": "tgram://a/b"}, {"destination": " tgram://a/b \n\n discord://c "}, {"destination": "a, b"}, {"destination": "mail"},
               {"destination": "tgram://a;b"}, {"titleTemplate": "{{x}}"}, {"titleTemplate": "{{lat}"}, {"titleTemplate": " {{ lat }} "}, {"titleTemplate": " "}, {"bodyTemplate": "}}"}, {"sendInApp": False}, {"sendInApp": False, "destination": "tgram://a"},
               {"externalRoutingMode": "KEY_TAG", "sendInApp": False}, {"externalRoutingMode": "KEY_TAG", "appriseConfigKey": " k ", "appriseTag": " ", "destination": "tgram://a"}, {"externalRoutingMode": "MAIL"}, {"appriseConfigKey": "k" * 256},
               {"externalRoutingMode": "KEY_TAG", "appriseConfigKey": "k" * 256}, {"externalRoutingMode": "URLS"}, {"defaultForEnter": True}, {"enabled": False, "sendInApp": False}, {}):
    ask("anna", "POST", "/templates", {**TEMPLATE, **change})
    ask("anna", "PATCH", "/templates/{template}", change)
    c.state(change, state)
for who, method, path in (("ben", "PATCH", "/rules/{rule}"), ("ben", "DELETE", "/rules/{rule}"), ("ben", "PATCH", "/templates/{template}"), ("ben", "DELETE", "/templates/{template}"), ("anna", "PATCH", "/rules/x"), ("anna", "DELETE", "/rules/999999"),
                          ("anna", "PATCH", "/events/1/read-status"), ("anna", "PATCH", "/events/x/read-status")):
    ask(who, method, path, {} if method == "PATCH" else None)
ask("anna", "GET", "/templates/capabilities")
for body in ({}, {"destination": "tgram://a"}, {"externalRoutingMode": "KEY_TAG"}, {"externalRoutingMode": "X"}):
    ask("anna", "POST", "/templates/connection-tests", body)
c.both("GET", "/geofences/rules")

# Points of anna and ben in and around several overlapping geofences, some of them late
everywhere("DELETE FROM geofence_rules; DELETE FROM notification_templates WHERE name <> 'Default'; UPDATE notification_templates SET default_for_enter = true, default_for_leave = true, enabled = true")
now = datetime(2026, 3, 1, tzinfo=timezone.utc)
rules, templates, clock = 0, [], 0
for step in range(steps):
    kind = rnd.choice(["rule", "change", "points", "points", "points", "points", "points", "template", "seen", "look", "permission", "delete"]) if rules else "rule"
    south, west = 50 + rnd.randrange(4) / 100, 30 + rnd.randrange(4) / 100
    fence = {"southWestLat": south, "southWestLon": west, "northEastLat": round(south + .02, 2), "northEastLon": round(west + .02, 2), "monitorEnter": rnd.random() < .8, "monitorLeave": rnd.random() < .8,
             "cooldownSeconds": rnd.choice([0, 0, 120, 900]), "subjectUserIds": rnd.choice([["{anna_id}"], ["{ben_id}"], ["{anna_id}", "{ben_id}"]])}
    for which in ("enterTemplateId", "leaveTemplateId"):
        if templates and rnd.random() < .5:
            fence[which] = "{t" + str(rnd.choice(templates)) + "}"
    if kind == "rule":
        if ask("anna", "POST", "/rules", {**fence, "name": f"Fence {step}"}, {f"r{rules}": lambda a: a["id"]})["status"] == 201:
            rules += 1
    elif kind == "change":
        ask("anna", "PATCH", "/rules/{r" + str(rnd.randrange(rules)) + "}", {**{k: v for k, v in fence.items() if rnd.random() < .4}, "status": rnd.choice(["ACTIVE", "ACTIVE", "PAUSED"])})
    elif kind == "delete":
        path = "/rules/{r" + str(rnd.randrange(rules)) + "}" if rnd.random() < .5 or not templates else "/templates/{t" + str(rnd.choice(templates)) + "}"
        ask("anna", "DELETE", path)
    elif kind == "template":
        if ask("anna", "POST", "/templates", {**TEMPLATE, "name": f"Template {step}", "enabled": rnd.random() < .8, "sendInApp": rnd.random() < .7, "destination": rnd.choice(["", "tgram://a/b"]), "defaultForEnter": rnd.random() < .3,
            "defaultForLeave": rnd.random() < .3, "titleTemplate": rnd.choice([None, "{{eventCode}} {{subjectName}}"]), "bodyTemplate": rnd.choice([None, "{{timestamp}} {{lat}} {{lon}} $1 \\"])}, {f"t{step}": lambda a: a["id"]})["status"] == 201:
            templates.append(step)
    elif kind == "permission":
        everywhere(f"UPDATE user_friend_permissions SET share_live_location = {rnd.random() < .7}")
    elif kind == "seen":
        ids = {side: query(side, "SELECT id FROM geofence_events ORDER BY occurred_at, rule_id, subject_user_id") for side in SIDES}
        if rnd.random() < .15 or not ids["java"] or len(ids["java"]) != len(ids["go"]):
            ask("anna", "PATCH", "/events/read-status")
        else:
            i = rnd.randrange(len(ids["java"]))
            for side in SIDES:
                c.saved[side]["event"] = ids[side][i]
            ask("anna", "PATCH", "/events/{event}/read-status")
        ask("anna", "GET", "/events/unread-count")
    elif kind == "points":
        points = []
        for _ in range(rnd.choice([1, 1, 3, 8])):
            clock += rnd.choice([1, 1, 5, 30])
            at = now + timedelta(minutes=clock - rnd.choice([0, 0, 0, 0, 40.5]))
            points.append({"timestamp": at.strftime("%Y-%m-%dT%H:%M:%SZ"), "coordinates": {"lat": rnd.choice([50, 50.005, 50.02, 50.035, 50.2]), "lng": rnd.choice([30, 30.005, 30.02, 30.035])}, "accuracy": 5, "battery": 50, "velocity": 1, "altitude": 100})
        c.both("POST", "/gps/points", {"points": points}, as_(rnd.choice(["anna", "ben"])))
    else:
        query_ = rnd.choice(["", "?size=3&page=1", "?eventTypes=LEAVE", "?unreadOnly=true", "?sortBy=time&sortDirection=asc", "?subjectUserIds={ben_id},{anna_id}", "?from=2026-03-01T05:00:00Z", "?to=2026-03-01T05:00:00Z", "?from=x", "?sortBy=x", "?eventTypes=x"])
        if query("java", "SELECT count(*) = count(DISTINCT occurred_at) FROM geofence_events") == ["t"] or "x" in query_:  # else the order of the IDs counts, which is any
            ask("anna", "GET", "/events" + query_)
        ask("anna", "GET", "/rules")
        ask("anna", "GET", "/templates")
    c.state((step, kind), state)
notifications = query("go", "SELECT count(*) FROM user_notifications")[0]  # events are deleted together with their rule, notifications stay
print(query("go", "SELECT count(*) FROM geofence_events")[0], "events,", notifications, "notifications")
assert int(notifications) > 5, "nothing was told, so nothing was compared"
c.finish()
