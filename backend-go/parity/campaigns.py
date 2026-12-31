"""Compare the administration of regeneration campaigns with Java. The rebuilds themselves are compared by jobs.py."""
import random
import sys

from both import Comparison, everywhere, query, user

# Java answers some mistakes with the title of the error only; the code is the same.
c = Comparison({"Not Found", "Timeline regeneration campaign invalid", "Timeline regeneration campaign not found", "Forbidden", "User is not allowed to access this resource"}, lambda a, b: a == "?")  # "?" is the field of a body that is no object
rnd = random.Random(int(sys.argv[1]) if len(sys.argv) > 1 else 1)
people = {name: user(name) for name in ("admin", "anna", "ben")}
for side in c.saved:
    c.saved[side].update(people)
PATH = "/admin/timeline-regeneration-campaigns"
everywhere("""UPDATE users SET role = 'ADMIN' WHERE full_name = 'admin';
    UPDATE timeline_regeneration_campaigns SET status = 'CANCELLED', completed_at = NULL, updated_at = '2026-01-01';
    INSERT INTO gps_points (user_id, timestamp, coordinates, accuracy, created_at, source_type)
    SELECT id, CASE full_name WHEN 'anna' THEN '2035-07-12T12:00:00Z' ELSE '2035-07-11T23:59:59Z' END::timestamptz, st_setsrid(st_makepoint(30.5, 50.4), 4326), 5, now(), 'MANUAL'
    FROM users WHERE full_name <> 'admin';
    INSERT INTO user_api_tokens (id, user_id, name, token_hash, token_prefix, token_suffix, scopes)
    SELECT gen_random_uuid(), u.id, s, encode(sha256(('gp_sa_' || u.full_name || s)::bytea), 'hex'), 'gp_sa_', 'x', s FROM users u, unnest(ARRAY['all', 'read']) s;""")


def both(method, path, body=None, who="admin", **options):
    answer = c.both(method, path, body, headers={"Cookie": "gp_session={" + who + "}"} if who else None, **options)
    c.state(f"{method} {path} {body}", lambda side: query(side, """
        SELECT concat_ws(' ', 'campaign', campaign_key, affected_from, reason, source, status, total_users, completed_users, failed_users, completed_at IS NULL) FROM timeline_regeneration_campaigns
        UNION ALL SELECT concat_ws(' ', 'member', c.campaign_key, u.full_name, m.status, m.attempts, m.last_error, m.completed_at IS NULL)
            FROM timeline_regeneration_campaign_users m JOIN users u ON u.id = m.user_id JOIN timeline_regeneration_campaigns c ON c.id = m.campaign_id
        UNION ALL SELECT concat_ws(' ', 'message', u.full_name, n.title, n.message, n.metadata - 'campaignId') FROM user_notifications n JOIN users u ON u.id = n.owner_user_id
        UNION ALL SELECT concat_ws(' ', 'audit', admin_email, action_type, target_type, details) FROM audit_log ORDER BY 1"""))
    return answer


for who in ("anna", None):
    both("GET", PATH, who=who)
    both("POST", PATH, {}, who=who)
    both("POST", PATH + "/preview", {}, who=who)
    both("GET", PATH + "/x", who=who)
for token in ("adminall", "adminread", "annaall", "annaread"):
    c.both("GET", PATH, headers={"X-API-Key": "gp_sa_" + token})
UNKNOWN = "/00000000-0000-0000-0000-000000000000"
both("GET", PATH)
for id in (UNKNOWN, "/x"):
    both("GET", PATH + id)
    both("POST", PATH + id + "/retry-failed")
for body in ({}, b"null", b"[]", b"{", {"affectedFrom": "x"}, {"affectedFrom": None}, {"affectedFrom": "2035-07-12T00:00:00Z"}, {"affectedFrom": "2035-07-11T00:00:00+02:00"},
             {"affectedFrom": "2040-01-01T00:00:00Z", "other": 1}):
    both("POST", PATH + "/preview", body)
WHEN = "2035-07-12T00:00:00Z"
for body in ({}, b"null", {"campaignKey": "a"}, {"campaignKey": " ", "affectedFrom": WHEN, "reason": "x"}, {"campaignKey": "a", "affectedFrom": WHEN}, {"campaignKey": "a", "affectedFrom": WHEN, "reason": " "},
             {"campaignKey": "a", "reason": "x"}, {"campaignKey": "x" * 121, "affectedFrom": WHEN, "reason": "x"}, {"campaignKey": "x" * 120, "affectedFrom": "2040-01-01T00:00:00Z", "reason": "x"},
             {"campaignKey": "é" * 120, "affectedFrom": "2041-01-01T00:00:00Z", "reason": "x"}):
    both("POST", PATH, body)
keys = []
for i in range(25):
    key = f"key_{rnd.randint(0, 15)}"
    both("POST", PATH, {"campaignKey": rnd.choice([key, f" {key} "]), "affectedFrom": f"2035-07-{rnd.randint(9, 14):02}T{rnd.randint(0, 23):02}:00:00Z", "reason": rnd.choice(["Repair", " New detection "])},
         save={key: lambda b: b["id"]})
    keys.append(key)
    if rnd.random() < .5:
        everywhere(f"""UPDATE timeline_regeneration_campaign_users m SET status = '{rnd.choice(["FAILED", "FAILED", "RUNNING", "PENDING", "SKIPPED"])}', attempts = {rnd.randint(1, 5)}, last_error = 'broken'
            FROM timeline_regeneration_campaigns c WHERE c.id = m.campaign_id AND c.campaign_key = '{key}'""")
        if rnd.random() < .2:
            everywhere(f"UPDATE timeline_regeneration_campaigns SET status = 'CANCELLED' WHERE campaign_key = '{key}'")
    some = "{" + rnd.choice(keys) + "}"
    both("GET", f"{PATH}/{some}")
    if rnd.random() < .5:
        both("POST", f"{PATH}/{some}/retry-failed")
        both("GET", f"{PATH}/{some}")
both("GET", PATH)
c.finish()
