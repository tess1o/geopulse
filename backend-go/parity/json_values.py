"""Compares how both read values of another JSON type than expected: numbers and booleans as text, numbers with a fraction, and so on.
Prints what each makes of every value, and marks what is different."""
import json
import sys

from both import SIDES, call, user

token = user("values")
SPAN = {"op": "RESIZE", "anchorStart": "2026-10-07T17:11:23Z", "anchorEnd": "2026-10-08T01:00:07Z"}


def number(side, value):  # a whole number, optional
    status, b = call(side, token, "POST", "/timeline/corrections/preview", {**SPAN, "op": "PLACE_STAY", "payload": {"favoriteId": value}})
    return "missing" if "coordinates" in b.get("detail", "") else "read" if "not found" in b.get("detail", "") else b.get("code")


def setting(name):
    def read(side, value):
        status, b = call(side, token, "PUT", "/preferences/timeline", {name: value})
        return f"{status} {b.get('code')}" if status >= 400 else call(side, token, "GET", "/timeline/preferences")[1].get(name)
    return read


def favorite(field):
    def read(side, value):
        status, b = call(side, token, "POST", "/favorites/points", {"name": "A", "lat": 1, "lon": 2, field: value})
        if status >= 400:
            return f"{status} {b.get('code')}"
        return b["histories"][0]["versions"][0][{"lat": "latitude"}.get(field, field)]
    return read


numbers = ["1", " 11 ", "11.0", "11.5", "011", "+11", "-1", "1e1", "", " ", "x", "null", "NaN", "Infinity", "0x1", "99999999999999999999", 11.0, 11.5, 99999999999999999999,
           True, None, [], [11], {}]
booleans = ["true", "false", "True", "TRUE", "tRue", " true ", "yes", "", " ", "x", "null", "1", 0, 1, 1.0, None, [], {}]
texts = [1, 1.50, True, [], {}, ["x"], None]
different = 0
for title, read, values in (("long", number, numbers), ("integer", setting("staypointMinDurationMinutes"), numbers), ("double", setting("carMinAvgSpeed"), numbers),
                            ("latitude", favorite("lat"), numbers), ("boolean", setting("isMergeEnabled"), booleans), ("text", favorite("name"), texts)):
    for value in values:
        java, go = (read(side, value) for side in SIDES)
        accepted = value in ("NaN", "Infinity") and str(java)[:3] == str(go)[:3] == "400"  # Go refuses them as malformed, not as out of range
        different += java != go and not accepted
        print(f"{'  ' if java == go or accepted else '!!'} {title} {json.dumps(value)}: java {java!r}" + ("" if java == go else f" | go {go!r}"))
print(different, "different")
sys.exit(different > 0)
