"""Compares favorites: favorites.py [SEED] [STEPS]. Fixed requests, most of them invalid, then random changes.

Favorites are known by their names here, because the IDs differ: a request that fails may use up an ID on one side only."""
import json
import random
import sys
import time
from datetime import datetime, timedelta, timezone

from both import SIDES, call, compare, user

seed, steps = int(sys.argv[1]) if len(sys.argv) > 1 else 1, int(sys.argv[2]) if len(sys.argv) > 2 else 250
rnd = random.Random(seed)
owner, other = user(f"owner{seed}"), user(f"other{seed}")
IGNORED = {"errorId", "requestId", "jobId", "queued", "userId", "startTime", "endTime", "durationMs"}
differences = checked = 0


class Side:
    def __init__(self, name):
        self.name = name

    def load(self):
        self.ids, self.history_of, self.revisions = {}, {}, {}
        for token in (other, owner):
            _, favorites = call(self.name, token, "GET", "/favorites")
            for f in favorites["points"] + favorites["areas"]:
                self.ids[f["name"]] = f["id"]
                self.history_of[f["name"]], self.revisions[f["name"]] = f["historyId"], f["historyRevision"]
        self.names = {i: n for n, i in self.ids.items()}

    def resolve(self, v):
        """Replaces @name by an ID, #name by a history and ~name by a revision."""
        if isinstance(v, dict):
            return {self.resolve(k): self.resolve(x) for k, x in v.items()}
        if isinstance(v, list):
            return [self.resolve(x) for x in v]
        if isinstance(v, str) and v[:1] in "@#~" and len(v) > 1:
            if v[1:] not in self.ids:
                return 999999999 if v[0] != "#" else "00000000-0000-0000-0000-000000000000"
            if v[0] == "@":
                return self.ids[v[1:]]
            return self.history_of[v[1:]] if v[0] == "#" else self.revisions[v[1:]]
        return v

    def send(self, token, method, path, body):
        self.load()
        parts = [str(self.resolve(p)) for p in path.split("|")]
        status, answer = call(self.name, token, method, "".join(parts), self.resolve(body))
        before = dict(self.names)
        self.load()
        self.names = before | self.names
        return status, self.clean(answer)

    def clean(self, v, key=None):
        if isinstance(v, dict):
            return {k: self.clean(x, k) for k, x in v.items() if k not in IGNORED and x not in (None, {}, [])}
        if isinstance(v, list):
            v = [self.clean(x, key) for x in v]
            return sorted(v, key=lambda x: json.dumps(x, sort_keys=True)) if key in ("violations", "histories") else v
        if key in ("id", "favoriteId", "otherFavoriteId", "predecessorId", "successorId", "createdFavoriteIds") and isinstance(v, int):
            return self.names.get(v, "?")
        if key in ("historyId",) or key == "id" and isinstance(v, str):
            return "history"
        if key == "instance":
            return "/".join("ID" if p.isdigit() or len(p) == 36 else p for p in v.split("/"))
        if key == "field":
            return v.replace(".<list element>", "")
        if isinstance(v, str) and v.endswith("Z") and v[4:5] == "-":
            return datetime.fromisoformat(v).isoformat()
        return round(v, 9) if isinstance(v, float) else v


sides = [Side(n) for n in SIDES]


# Texts where Go says it differently on purpose: it always gives the reason.
ACCEPTED = {"Only a point favorite takes a position, with both coordinates", "Can only update geometry for area favorites",
            "All four area bounds must be provided together", "HTTP 404 Not Found"}
REASONS = ({"reason": "INCOMPLETE_POSITION"}, {"reason": "WRONG_LOCATION_KIND"})


def differing(a, b, where):
    return compare(a, b, where, lambda x, y: isinstance(x, str) and x in ACCEPTED or y in REASONS)


def both(method, path, body=None, token=owner):
    global differences, checked
    answers = [s.send(token, method, path, body) for s in sides]
    lists = [s.clean(call(s.name, owner, "GET", "/favorites")[1]) for s in sides]
    checked += 1
    found = differing(*answers, "answer") + differing(*lists, "list")
    if found:
        differences += 1
        print(f"--- {method} {path} {str(body)[:200]}", *found[:6], sep="\n    ")
    return answers[0][0]


def poly(*ring, close=True):
    return {"type": "Polygon", "coordinates": [[list(p) for p in ring] + ([list(ring[0])] if close else [])]}


T0 = datetime(2026, 9, 1, tzinfo=timezone.utc)
iso = lambda hours: (T0 + timedelta(hours=hours)).isoformat().replace("+00:00", "Z")
rect = {"northEastLat": 50.5, "northEastLon": 30.6, "southWestLat": 50.4, "southWestLon": 30.4}

P, A = "/favorites/points", "/favorites/areas"
both("POST", P, {"name": "foreign", "lat": 1, "lon": 2}, other)
both("POST", P, {"name": "home", "lat": 50.123456789123, "lon": 30.5})
both("POST", A, {"name": "park", **rect})
for body in ({}, {"name": " ", "lat": 91, "lon": -181}, {"name": "x" * 101, "lat": 1, "lon": 1}, {"name": "zero"}, {"name": "x", "lat": "abc", "lon": 1},
             {"name": "never", "lat": 1, "lon": 1, "validFrom": iso(2), "validUntil": iso(1)}, {"name": "x", "lat": 1, "lon": 1, "validFrom": "soon"}):
    both("POST", P, body)
for shape in ({}, {**rect, "geometry": poly((1, 1), (2, 1), (2, 2))}, {**rect, "northEastLat": 50.3}, {"northEastLat": 5}, {"northEastLat": 95},
              {"geometry": poly((30, 50), (31, 51), (30, 51), (31, 50))}, {"geometry": poly((1, 1), (2, 1), (2, 2), close=False)},
              {"geometry": poly((1, 1), (1, 1), (2, 2), (3, 1))}, {"geometry": poly((-179, 1), (179, 1), (179, 2))}, {"geometry": {"type": "Point"}},
              {"geometry": poly((1, 1), (2, 91), (2, 2))}, {"geometry": poly((1, 1), (2, 2), (3, 3))}, {"geometry": poly((1, 1), (2, 1))}):
    both("POST", A, {"name": "shape", **shape})
for body in ({"name": "home2"}, {"name": "home", "city": "c" * 201}, {"name": "home", "latitude": 5}, {"name": "home", "latitude": 5, "longitude": 6},
             {"name": "home", **rect}, {}, {"name": "home", "expectedRevision": 0}):
    both("PUT", "/favorites/|@home2|", body) if body.get("name") == "home" else both("PUT", "/favorites/|@home|", body)
both("PUT", "/favorites/|@park|", {"name": "park", "latitude": 5, "longitude": 6})
both("PUT", "/favorites/|@foreign|", {"name": "mine"})
both("PUT", "/favorites/abc", {"name": "x"})
both("DELETE", "/favorites/|@nobody|")
both("GET", "/favorites/histories/|#foreign|")
both("GET", "/favorites/histories/xyz")
both("GET", "/favorites/reconcile/jobs/xyz")
for action, body in (("period", {}), ("period", {"validFrom": None, "expectedRevision": 0}), ("period", {"validFrom": iso(2), "validUntil": iso(1), "expectedRevision": "~park"}),
                     ("split", {}), ("split", {"name": "a", "effectiveFrom": iso(1), "expectedRevision": 77}),
                     ("split", {"name": "a", "effectiveFrom": iso(1), "expectedRevision": "~park", "latitude": 1, "longitude": 1}),
                     ("resume", {}), ("resume", {"at": iso(1), "expectedRevision": "~park"}), ("undo-change", {}), ("undo-change", {"expectedRevision": "~park"})):
    both("PUT" if action == "period" else "POST", f"/favorites/|@park|/{action}", body)
B = "/favorites/bulk-apply"
for body in ({}, {"deleteIds": ["@foreign"]}, {"deleteIds": ["@nobody"]}, {"deleteIds": ["@park", "@park"]}, {"deleteIds": [0]},
             {"updates": [{"favoriteId": "@park", "changes": {"name": "p", "northEastLat": 3}}]}, {"updates": [{"favoriteId": "@park"}]},
             {"operations": [{"type": "OTHER", "favoriteId": "@park"}]}, {"operations": [{"type": "RESUME", "favoriteId": "@park", "at": iso(1)}]},
             {"operations": [{"type": "PERIOD", "favoriteId": "@park", "validFrom": None}], "historyRevisions": {"#park": "~park"}}):
    both("POST", B, body)
for body in ({}, {"points": [], "areas": []}, {"points": [{"name": "late", "lat": 1, "lon": 1, "validFrom": iso(2), "validUntil": iso(1)}, {"name": "ok", "lat": 1, "lon": 1}], "areas": []},
             {"points": [{"lat": 1, "lon": 1}], "areas": [{"name": "x"}]}):
    both("POST", "/favorites/bulk", body)
for body in ({}, {"favoriteIds": [], "updateCity": True, "city": "x"}, {"favoriteIds": ["@ok"], "updateCity": True}, {"favoriteIds": ["@ok"]},
             {"favoriteIds": ["@ok", "@foreign", "@nobody"], "updateCity": True, "city": " Odesa ", "updateCountry": True, "country": "UA"},
             {"favoriteIds": ["@foreign"], "updateCity": True, "city": "x"}):
    both("PATCH", "/favorites/bulk-update", body)
both("POST", "/favorites/reconcile/bulk", {"providerName": "", "favoriteIds": None})
both("GET", "/favorites/distinct-values")


def finished(side, answer):
    """Waits for the end of a job and returns it."""
    for _ in range(100):
        _, job = call(side.name, owner, "GET", "/favorites/reconcile/jobs/" + answer["jobId"])
        if job["terminal"]:
            time.sleep(.3)  # Java says so before it commits
            return side.clean(job)
        time.sleep(.1)
    raise SystemExit(f"{side.name}: the job does not end")


both("PUT", "/favorites/|@home|", {"name": "home", "city": "Somewhere", "country": "Else"})
def reconcile(request):
    global differences, checked
    checked += 1
    jobs = [finished(s, call(s.name, owner, "POST", "/favorites/reconcile/bulk", s.resolve({"providerName": "Photon", **request}))[1]) for s in sides]
    for difference in differing(*jobs, "job"):
        differences += 1
        print("--- reconcile", request, difference)
    both("GET", "/favorites")


reconcile({"favoriteIds": ["@home"]})
reconcile({"favoriteIds": [], "reconcileAll": True, "filterByType": "AREA"})
reconcile({"favoriteIds": [], "reconcileAll": True, "filterBySearchText": "KYIV"})
print(f"fixed: {checked} requests, {differences} different")

counter = 0
seen = {}
for step in range(steps):
    live = sorted(sides[0].ids.keys() - {"foreign"})
    pick = lambda: "@" + rnd.choice(live) if live else "@nobody"
    counter += 1
    name, when = f"f{counter}", iso(rnd.randrange(0, 480))
    until = rnd.choice([None, iso(rnd.randrange(0, 480))])
    place = rnd.choice([{}, {}, {"latitude": rnd.uniform(50, 51), "longitude": 30.1}, {"geometry": poly((30, 50), (30.1 + rnd.random(), 50), (30, 50.1))}])
    v = pick()

    def operation():
        t, o = rnd.choice(["PERIOD", "SPLIT", "SPLIT", "RESUME", "UNDO_CHANGE"]), pick()
        at = iso(rnd.randrange(0, 480))
        return {"PERIOD": {"validFrom": rnd.choice([None, at]), "validUntil": until}, "SPLIT": {"at": at, "name": f"{name}{rnd.randrange(10**6)}", **place},
                "RESUME": {"at": at}, "UNDO_CHANGE": {}}[t] | {"type": t, "favoriteId": o}

    kind = rnd.choices(["point", "area", "update", "period", "split", "resume", "undo", "delete", "batch"], [2, 1, 2, 2, 5, 3, 2, 1, 5])[0]
    revision = {"expectedRevision": "~" + v[1:]}
    if kind == "point":
        status = both("POST", P, {"name": name, "lat": rnd.uniform(-80, 80), "lon": rnd.uniform(-180, 180), "validFrom": when, "validUntil": until})
    elif kind == "area":
        status = both("POST", A, {"name": name, "geometry": poly(*[(rnd.uniform(30, 31), rnd.uniform(50, 51)) for _ in range(rnd.randrange(3, 6))])})
    elif kind == "update":
        status = both("PUT", f"/favorites/|{v}|", {"name": name, "city": rnd.choice([None, "Lviv"]), **place})
    elif kind == "period":
        status = both("PUT", f"/favorites/|{v}|/period", {"validFrom": rnd.choice([None, when]), "validUntil": until, **revision})
    elif kind == "split":
        status = both("POST", f"/favorites/|{v}|/split", {"effectiveFrom": when, "name": name, **place, **revision})
    elif kind == "resume":
        status = both("POST", f"/favorites/|{v}|/resume", {"at": when, **revision})
    elif kind == "undo":
        status = both("POST", f"/favorites/|{v}|/undo-change", revision)
    elif kind == "delete":
        status = both("DELETE", f"/favorites/|{v}|")
    else:
        operations = [operation() for _ in range(rnd.randrange(0, 4))]
        body = {"operations": operations, "historyRevisions": {"#" + n: "~" + n for n in live}}
        if rnd.random() < .3:
            body["points"] = [{"name": name + "p", "lat": 1, "lon": 1}]
        if rnd.random() < .3:
            body["updates"] = [{"favoriteId": pick(), "changes": {"name": name + "u", **place}}]
        if rnd.random() < .2:
            body["deleteIds"] = [pick()]
        status = both("POST", B, body)
    seen[(kind, status)] = seen.get((kind, status), 0) + 1

print(f"all: {checked} requests, {differences} different; random ones by status:", dict(sorted(seen.items())))
sys.exit(differences > 0)
