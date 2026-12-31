"""Compares friends, invitations and what friends share. Arguments: seed, random steps."""
import random
import sys

from both import SIDES, Comparison, everywhere, query, sql, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "200"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
names = ["fanna", "fben", "fcleo", "fdora"]
sessions = {n: {"Cookie": "gp_session=" + user(n)} for n in names}
everywhere("UPDATE users SET full_name = 'Ben B', avatar = '/avatars/avatar2.png' WHERE full_name = 'fben'")
mail = lambda n: f"{n}@example.invalid"
# Lists come in any order from Java.
clean = Comparison.clean
order = lambda x: str(sorted((k, str(v)) for k, v in x.items() if k in ("id", "friendId", "email")))
Comparison.clean = lambda self, v, key=None: clean(self, sorted(v, key=order) if isinstance(v, list) and v and isinstance(v[0], dict) and ("friendId" in v[0] or "email" in v[0]) else v, key)
near = lambda a, b: isinstance(a, float) and isinstance(b, (int, float)) and abs(a - b) < 1e-9
c = Comparison({"Bad Request", "Not Found", "Forbidden", "Conflict"}, lambda a, b: a == "?" or near(a, b))
for side in SIDES:
    c.saved[side].update({n: query(side, f"SELECT id FROM users WHERE email = '{mail(n)}'")[0] for n in names})
both = lambda who, method, path, body=None, save=None: c.both(method, path, body, sessions[who], save)
F, I = "/friends", "/friend-invitations"
keep = {"invitation": lambda b: b["id"]}

for body in ({}, b"[]", b"{", {"receiverEmail": ""}, {"receiverEmail": "x"}, {"receiverEmail": mail("nobody")}, {"receiverEmail": mail("fanna")}, {"receiverEmail": mail("FBEN")},
             {"receiverEmail": mail("fben")}):
    both("fanna", "POST", I, body, keep)
both("fben", "POST", I, {"receiverEmail": mail("fanna")})
for who, method, path in (("fcleo", "POST", "/accept"), ("fanna", "POST", "/accept"), ("fben", "DELETE", ""), ("fben", "POST", "/accept"), ("fben", "POST", "/accept"), ("fanna", "DELETE", "")):
    both(who, method, I + "/{invitation}" + path)
for path in ("/999999/accept", "/x/accept"):
    both("fanna", "POST", I + path)
both("fanna", "POST", I, {"receiverEmail": mail("fben")})
for who in names:
    both(who, "GET", F)
    both(who, "GET", F + "/permissions")
for friend in ("x", "{fben}", "{fcleo}", "{fanna}", "00000000-0000-0000-0000-000000000000"):
    for path in ("/permissions", "/location"):
        both("fanna", "GET", f"{F}/{friend}{path}")
    for body in ({}, {"shareTimeline": True}, {"shareTimeline": None}, {"shareTimeline": "x"}, {"shareLiveLocation": True}):
        both("fanna", "PUT", f"{F}/{friend}/permissions", body)
        both("fanna", "PUT", f"{F}/{friend}/permissions/live", body)
    if friend not in ("{fben}",):
        both("fanna", "DELETE", f"{F}/{friend}")
for q in ("", "?minutes=0", "?minutes=1441", "?minutes=x", "?minutes=5", "?minutes="):
    both("fben", "GET", F + "/trails" + q)
for q in ("?q=f", "?q=BEN", "?q=nobody", "?q=ben%20b"):
    both("fanna", "GET", F + "/candidates" + q)

for step in range(steps):
    a, b = rnd.sample(names, 2)
    kind = rnd.choice(("invite", "accept", "reject", "cancel", "share", "share", "live", "live", "remove", "point", "event", "favorite", "look", "look"))
    if kind == "invite":
        both(a, "POST", I, {"receiverEmail": mail(b)}, keep)
    elif kind in ("accept", "reject"):
        both(a, "POST", I + "/{invitation}/" + kind)
        both(b, "POST", I + "/{invitation}/" + kind)
    elif kind == "cancel":
        both(a, "DELETE", I + "/{invitation}")
    elif kind == "share":
        both(a, "PUT", f"{F}/{{{b}}}/permissions", {"shareTimeline": rnd.random() < 0.7})
    elif kind == "live":
        both(a, "PUT", f"{F}/{{{b}}}/permissions/live", {"shareLiveLocation": rnd.random() < 0.7})
    elif kind == "remove":
        both(a, "DELETE", f"{F}/{{{b}}}")
        # Java keeps the permissions, although its documentation says that they are removed.
        sql("java", "DELETE FROM user_friend_permissions p WHERE NOT EXISTS (SELECT 1 FROM user_friends f WHERE f.user_id = p.user_id AND f.friend_id = p.friend_id)")
    elif kind == "point":
        everywhere(f"""INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, battery, velocity, altitude, source_type, created_at)
            SELECT id, 'x', st_setsrid(st_makepoint({24 + rnd.randrange(5) / 100}, 49.8), 4326), date_trunc('day', now()) - interval '{rnd.randrange(300)} minutes', {rnd.choice(('NULL', '5', '12.5'))},
                {rnd.choice(('NULL', '80'))}, {rnd.choice(('NULL', '3'))}, {rnd.choice(('NULL', '100'))}, 'OWNTRACKS', now() FROM users WHERE email = '{mail(a)}'""")
    elif kind == "event":
        table, column, more, values = rnd.choice((("stays", "stay_duration", "location, location_name", "st_setsrid(st_makepoint(24, 49.8), 4326), 'x'"),
                                                  ("trips", "trip_duration", "distance_meters, start_point, end_point", "5, st_setsrid(st_makepoint(24, 49.8), 4326), st_setsrid(st_makepoint(24, 49.8), 4326)")))
        everywhere(f"""INSERT INTO timeline_{table} (user_id, timestamp, {column}, {more}, created_at, last_updated)
            SELECT id, date_trunc('day', now()) - interval '{rnd.randrange(3000)} minutes', {rnd.randrange(5000)}, {values}, now(), now() FROM users WHERE email = '{mail(a)}'""")
    elif kind == "favorite":
        everywhere(f"""INSERT INTO favorite_locations (user_id, name, type, geometry) SELECT id, 'Place {step}', 'POINT', st_setsrid(st_makepoint({24 + rnd.randrange(5) / 100}, 49.8), 4326)
            FROM users WHERE email = '{mail(a)}'""")
    else:
        for path in (F, F + "/permissions", F + "/trails?minutes=" + str(rnd.choice((10, 60, 1440))), f"{F}/{{{b}}}/location", I + "/sent", I + "/received", F + "/candidates?q=f"):
            both(a, "GET", path)
c.finish()
