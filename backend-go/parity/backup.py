"""Exchanges full backups: each backend restores the file of the other. Also compares the endpoints of backups. No arguments."""
import json
import os
import subprocess
import time
import urllib.error
import urllib.request

from both import SIDES, SLOT, Comparison, everywhere, query, user

PASSWORD = "backup password kept outside"
root = {"Cookie": "gp_session=" + user("root")}
everywhere("UPDATE users SET role = 'ADMIN', password_hash = 'x'")
c = Comparison({"INVALID_BACKUP_REQUEST", "Validation failed", "Conflict"}, lambda a, b: isinstance(a, str) and (a.startswith(("Invalid backup", "Restore operation", "Backup operation", "/data/geopulse", "geopulse-full-backup-"))
                                                                                                     or a == "?") or isinstance(a, int) and isinstance(b, int) and a > 10_000)
both = lambda method, path, body=None: c.both(method, path, body, root)
B = "/admin/backups"
for side in SIDES:  # something of each side, to see which one is there later, with secrets of the old key
    c.send(side, "PUT", "/admin/settings/keys/weather.pirate.api-key", {"value": "key of " + side}, root, None)
    c.send(side, "POST", "/favorites/points", {"name": "of " + side, "lat": 49, "lon": 24}, root, None)
both("GET", "/system/maintenance")
both("GET", B + "/status")
both("GET", B + "/files")
both("POST", B + "/run-now")
both("POST", B + "/restore/retry")
both("POST", B + "/restore/discard")
config = {"scheduledEnabled": False, "scheduledCron": "0 0 3 * * ?", "localPath": "/tmp/gp-parity-backups", "retentionCount": 7, "operationTimeoutMinutes": 120, "healthMaxAgeDays": 2}
for change in ({"scheduledCron": ""}, {"localPath": None}, {"retentionCount": 0}, {"retentionCount": "x"}, {"operationTimeoutMinutes": 0}, {"healthMaxAgeDays": 366}, {"healthAppriseEnabled": True},
               {"healthAppriseRoutingMode": "x"}, {"scheduledEnabled": True}, {"scheduledEnabled": True, "scheduledCron": "x", "password": PASSWORD}, {"password": "short"}):
    both("PUT", B + "/config", {**config, **change})
for password in (None, "", "short", PASSWORD):
    both("PUT", B + "/password", {"password": password})
both("GET", B + "/config")
for path in ("/files/x", "/files/geopulse-full-backup-1798574642000-0b9ff0e2-5a6b-4f6c-8f1a-2f3e4d5c6b7a.gpb"):
    both("GET", B + path)
    both("DELETE", B + path)
for body in ({}, {"fileName": "x", "password": "y"}):
    both("POST", B + "/restore/local", body)
both("POST", B + "/run-now")
both("GET", B + "/status")

files = {}
for side in SIDES:
    request = urllib.request.Request(SIDES[side][0] + "/api/v1" + B + "/download", headers=root)
    files[side] = urllib.request.urlopen(request, timeout=60).read()
    print(f"{side} has made a backup of {len(files[side])} bytes")


def upload(side, content):
    head = f'--x\r\nContent-Disposition: form-data; name="password"\r\n\r\n{PASSWORD}\r\n--x\r\nContent-Disposition: form-data; name="file"; filename="other.gpb"\r\n\r\n'.encode()
    csrf = urllib.request.urlopen(urllib.request.Request(SIDES[side][0] + "/api/v1/users/me", headers=root)).headers.get_all("Set-Cookie")
    token = next(v.split(";")[0].partition("=")[2] for v in csrf if v.startswith("csrf-token="))
    headers = {"Cookie": root["Cookie"] + "; csrf-token=" + token, "X-CSRF-Token": token, "Content-Type": "multipart/form-data; boundary=x"}
    return json.load(urllib.request.urlopen(urllib.request.Request(SIDES[side][0] + "/api/v1" + B + "/restore/upload", head + content + b"\r\n--x--\r\n", headers), timeout=60))


def ended(side):
    """Waits until the backend has stopped, which it does when the database was replaced."""
    for _ in range(300):
        try:
            state = json.load(urllib.request.urlopen(SIDES[side][0] + "/api/v1/system/maintenance", timeout=5))
            if state["state"] == "PREPARATION_FAILED":
                raise SystemExit(f"{side} could not restore the backup of the other: {c.send(side, 'GET', B + '/status', None, root, None)[1]}")
        except (urllib.error.URLError, ConnectionError, TimeoutError):
            return
        time.sleep(.1)
    raise SystemExit(f"{side} does not stop")


begun = {side: upload(side, files[other]) for side, other in (("java", "go"), ("go", "java"))}
for side in SIDES:
    ended(side)
import both as connections  # psql was thrown out of both databases
for psql in connections.connections.values():
    psql.kill()
connections.connections.clear()
for side, other in (("java", "go"), ("go", "java")):
    names = query(side, "SELECT name FROM favorite_locations")
    secret = query(side, "SELECT encryption_key_id || length(value) FROM system_settings WHERE key = 'weather.pirate.api-key'")
    ok = names == ["of " + other] and len(secret) == 1
    c.checked += 1
    c.different += not ok
    print(f"{side} has the data of {other}: {ok} {names} {secret}")
    suffix = begun[side]["operationId"].replace("-", "")
    subprocess.run(["docker", "exec", "gp-go-test-postgres", "psql", "-U", "postgres", "-qc", f'DROP DATABASE "gp_previous_{suffix}"'], check=True)
c.finish()
