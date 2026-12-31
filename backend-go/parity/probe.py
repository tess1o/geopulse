"""Shows what both backends answer to single requests: probe.py "GET /timeline?from=&to=" ..."""
import json
import sys

from both import SIDES, call, user

token = user("probe")
for line in sys.argv[1:]:
    method, path, *body = line.split(" ", 2)
    for side in SIDES:
        status, answer = call(side, token, method, path, json.loads(body[0]) if body else None)
        print(f"{line} | {side}: {status} {json.dumps(answer)[:200]}")
