"""Compares timeline labels and the trips that were made from them. Arguments: seed, random steps."""
import random
import sys
from datetime import datetime, timedelta, timezone

from both import SIDES, Comparison, everywhere, query, sql, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "150"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
signed_in = {"Cookie": "gp_session=" + user("labels")}
# Labels that begin at the same moment, and overlapping ones, come in any order from Java.
clean = Comparison.clean
Comparison.clean = lambda self, v, key=None: clean(self, sorted(v, key=lambda x: x["id"]) if isinstance(v, list) and v and "startTime" in v[0] and "id" in v[0] else v, key)
c = Comparison({"from must not be after to", "from and to must be valid ISO-8601 instants", "startTime and endTime must be valid ISO-8601 timestamps",
                "startTime and endTime are required"}, lambda a, b: a == "?")
both = lambda method, path, body=None, save=None: c.both(method, path, body, signed_in, save)
L = "/timeline-labels"
today = datetime.now(timezone.utc).replace(microsecond=0, second=0)
at = lambda days: (today + timedelta(days=days)).strftime("%Y-%m-%dT%H:%M:%SZ")
valid = {"name": "Label", "startTime": at(-10), "endTime": at(-3)}
keep = {"label": lambda b: b["id"]}
both("GET", L)
both("GET", L + "/active")
both("POST", L, valid, keep)
for body in ({}, b"[]", b"{", {**valid, "name": ""}, {**valid, "name": "x" * 101}, {**valid, "startTime": None}, {**valid, "endTime": None}, {**valid, "endTime": at(-10)},
             {**valid, "endTime": at(-11)}, {**valid, "startTime": "1969-12-31T23:59:59Z"}, {**valid, "color": "red"}, {**valid, "color": ""}, {**valid, "color": "#abcdef"},
             {**valid, "showAsPreset": False}, {**valid, "startTime": "x"}, {**valid, "showAsPreset": "x"}):
    both("POST", L, body, keep)
    both("PUT", L + "/{label}", body)
for path in ("/999999", "/x"):
    both("PUT", L + path, valid)
    both("DELETE", L + path)
for query_ in ("?from=x", "?to=x", "?from=x&to=y", f"?from={at(1)}&to={at(0)}", "?from=&to="):
    both("GET", L + query_)
for query_ in ("", f"?startTime={at(0)}", f"?startTime={at(0)}&endTime={at(0)}", f"?startTime=x&endTime=y", f"?startTime={at(0)}&endTime={at(1)}&excludeId=x"):
    both("GET", L + "/check-overlaps" + query_)
both("DELETE", L + "/{label}?mode=x")
both("DELETE", L + "/{label}?mode=")
for step in range(steps):
    a, length = rnd.randrange(-60, 60), rnd.randrange(1, 30)
    body = {"name": f"L{step}", "startTime": at(a), "endTime": at(a + length), "color": rnd.choice((None, "#112233")), "showAsPreset": rnd.choice((None, True, False))}
    kind = rnd.choice(("create", "create", "change", "delete", "range", "overlaps", "trip", "record"))
    if kind == "create":
        both("POST", L, body, keep)
    elif kind == "change":
        both("PUT", L + "/{label}", body)
    elif kind == "delete":
        both("DELETE", L + "/{label}" + rnd.choice(("", "?mode=unlink_only", "?mode=delete_both")))
    elif kind == "range":
        both("GET", f"{L}?from={at(a)}&to={at(a + length)}")
    elif kind == "overlaps":
        both("GET", f"{L}/check-overlaps?startTime={at(a)}&endTime={at(a + length)}" + rnd.choice(("", "&excludeId={label}")))
    elif kind == "trip":
        for side in SIDES:
            if label := c.saved[side].get("label"):
                sql(side, f"""INSERT INTO trips (user_id, timeline_label_id, name, start_time, end_time, status)
                    SELECT user_id, id, name, start_time, end_time, 'UPCOMING' FROM timeline_labels WHERE id = {label} AND end_time IS NOT NULL ON CONFLICT DO NOTHING""")
    else:
        everywhere(f"UPDATE timeline_labels SET is_active = false; UPDATE timeline_labels SET is_active = true, source = 'owntracks', end_time = NULL WHERE id = (SELECT max(id) FROM timeline_labels WHERE {step} % 2 = 0)")
        both("GET", L + "/active")
    trips = {side: query(side, "SELECT name, start_time, end_time, status, color, timeline_label_id FROM trips ORDER BY id") for side in SIDES}
    if trips["java"] != trips["go"]:
        c.different += 1
        print(f"--- trips after step {step} {kind}\n    java {trips['java']}\n    go   {trips['go']}")
both("GET", L)
c.finish()
