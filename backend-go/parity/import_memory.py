"""How much memory large archives need in Go. Needs some minutes. Run with GOGC=50, as in the image: GOGC=50 parity/stack.sh import_memory.py [LIMIT in MiB [CASE]], such as 400 points."""
import json
import subprocess
import sys
import tempfile
import threading
import time
import zipfile
from datetime import datetime, timedelta, timezone

from both import SIDES, query, user
from exports import request
from imports import upload

LIMIT = int(sys.argv[1]) if len(sys.argv) > 1 else 400  # an installation has 512 MiB
port = SIDES["go"][0].rsplit(":", 1)[1]
pid = subprocess.run(["lsof", "-ti", f"tcp:{port}", "-sTCP:LISTEN"], capture_output=True, text=True, check=True).stdout.split()[0]
begin = datetime(2015, 1, 1, tzinfo=timezone.utc)


def at(n):
    return (begin + timedelta(seconds=30 * n)).strftime("%Y-%m-%dT%H:%M:%SZ")


def resident():
    return int(subprocess.run(["ps", "-o", "rss=", "-p", pid], capture_output=True, text=True).stdout or 0) // 1024


def listed(archive, name, field, rows):
    """Writes an entry row by row, so that this script needs no memory either. Returns its size."""
    size = 0
    with archive.open(name, "w", force_zip64=True) as out:
        out.write(f'{{"{field}":['.encode())
        for i, row in enumerate(rows):
            text = ("," if i else "").encode() + (row if isinstance(row, bytes) else json.dumps(row).encode())
            size += len(text)
            out.write(text)
        out.write(b"]}")
    return size


# Every three hours somewhere else. A single stay of all these points needs 515 MiB for the timeline (NEXT.md).
points = 1_500_000
line = json.dumps([[[50 + i * 1e-5, 30 + i * 1e-5] for i in range(3000)]])
CASES = {
    "points with telemetry": (True, lambda a: listed(a, "raw-gps-data.json", "points", ({"id": n, "timestamp": at(n), "latitude": 50 + n // 400 % 2 * 0.05 + n % 7 * 1e-5, "longitude": 30.0, "accuracy": 5.0, "source": "OWNTRACKS", "deviceId": "phone"} for n in range(points)))
                              + listed(a, "raw-gps-telemetry.json", "points", ({"id": n, "timestamp": at(n), "telemetry": {"ignition": 1, "batt_v": 12.6, "n": n}} for n in range(points)))),
    "matched ways": (True, lambda a: listed(a, "map-matching.json", "pathMatches", ({"provider": "valhalla", "profile": "auto", "configHash": "c", "inputHash": str(n), "status": "MATCHED", "tripTimestamp": at(n), "matchedSegmentsJson": line} for n in range(3000)))),
    "weather and notes": (True, lambda a: listed(a, "weather-samples.json", "samples", ({"provider": "OPEN_METEO", "observedAt": at(n), "latitudeBucket": 1, "longitudeBucket": 1, "temperature": 1.5, "rawData": {"text": "x" * 1500}} for n in range(60_000)))
                          + listed(a, "notes.json", "notes", ({"contentMarkdown": "x" * 5000 + str(n), "eventTime": at(n)} for n in range(5_000)))),
    "favorites": (True, lambda a: listed(a, "favorites.json", "points", ({"id": n, "name": f"Place {n}", "latitude": n % 160 - 80 + n * 1e-6, "longitude": n % 340 - 170 + n * 1e-6} for n in range(4_000)))),
    "far too many favorites": (False, lambda a: listed(a, "favorites.json", "points", (b'{"name":"' + b"x" * 1_000_000 + b'"}' for _ in range(900)))),
    "one endless label": (False, lambda a: listed(a, "timeline-labels.json", "timelineLabels", endless())),
    "one endless point": (False, lambda a: listed(a, "raw-gps-data.json", "points", endless())),
}


def endless():
    yield b'{"timestamp":"2024-01-01T00:00:00Z","latitude":1,"longitude":1,"deviceId":"' + b"x" * 700_000_000 + b'"}'


if len(sys.argv) > 2:  # only those with this in their name
    CASES = {name: case for name, case in CASES.items() if sys.argv[2] in name}
failed = 0
print(f"at the start: {resident()} MiB")
for number, (name, (good, fill)) in enumerate(CASES.items()):
    with tempfile.TemporaryFile() as file:
        with zipfile.ZipFile(file, "w", zipfile.ZIP_DEFLATED, compresslevel=1) as archive:
            archive.writestr("metadata.json", '{"version":"1.2"}')
            size = fill(archive) >> 20
        file.seek(0)
        content = file.read()
    deadline = time.monotonic() + 60
    while resident() > 80 and time.monotonic() < deadline:
        time.sleep(1)  # it gives memory back when it is idle
    token, running, peaks = user(f"memory-{number}"), True, {}

    def watch():
        phase, asked = "upload", 0
        while running:
            if time.monotonic() - asked > 0.5:
                jobs = json.loads(request("go", token, "GET", "/imports")[1]).get("items")
                phase, asked = jobs[0]["phase"] if jobs else phase, time.monotonic()
            peaks[phase] = max(peaks.get(phase, 0), resident())
            time.sleep(0.05)

    watcher = threading.Thread(target=watch, daemon=True)
    watcher.start()
    begun = time.monotonic()
    status, body = upload("go", token, "a.zip", "geopulse", content, seconds=900)
    running = False
    watcher.join()
    ended = body.get("status") if isinstance(body, dict) else body
    most = max(peaks.values())
    ok = most <= LIMIT and (ended == "completed") == good
    failed += not ok
    print(f"{'ok ' if ok else 'BAD'} {name}: {size} MiB ({len(content) >> 20} MiB packed), {ended} in {time.monotonic() - begun:.0f} s, at most {peaks} MiB", "" if good else str(body.get("error"))[:150] if isinstance(body, dict) else body, flush=True)
print(f"{len(CASES)} archives, {failed} need more than {LIMIT} MiB or end in another way")
sys.exit(failed != 0 or not CASES)
