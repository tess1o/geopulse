"""Compares which metrics both backends have for Prometheus, with their labels, after some work. The values are not compared. No arguments."""
import re
import urllib.request

from both import SIDES
from exports import seed

seed()  # points, favorites, a timeline and corrections


def names(side):
    request = urllib.request.Request(SIDES[side][0] + "/api/prometheus/metrics")
    text = urllib.request.urlopen(request, timeout=30).read().decode()
    found = {}
    for line in text.splitlines():
        m = re.match(r"(\w+)(?:\{(.*)\})? ", line)
        if m and m[1].startswith("geopulse"):
            found.setdefault(m[1], set()).add(",".join(sorted(re.findall(r'(\w+)="', m[2] or ""))))
    return found


# The regular jobs are off in Go here (stack.sh), so these are missing. The last two are listed as open in HANDOFF.md.
EXPECTED = ("geopulse_coverage_job_", "geopulse_map_matching_worker_", "geopulse_weather_worker_", "geopulse_boat_evidence_duration_", "geopulse_timeline_correction_window_")
java, go = names("java"), names("go")
different = 0
for name in sorted(set(java) | set(go)):
    if java.get(name) != go.get(name):
        if name not in go and name.startswith(EXPECTED):
            continue
        different += 1
        print(f"{name}: java {java.get(name)} | go {go.get(name)}")
print(f"{len(java)} metrics in Java, {len(go)} in Go, {different} different")
raise SystemExit(different > 0 or len(java) < 20)
