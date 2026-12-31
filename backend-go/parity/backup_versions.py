"""Restores a backup of PostgreSQL 17 on 18, and tries it the other way round. Runs two databases and two backends in containers of its own, with the image
gp-go-e2e-go that parity/e2e.sh builds, or the one that is named as an argument."""
import base64
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import uuid
from concurrent.futures import ThreadPoolExecutor

IMAGE = sys.argv[1] if len(sys.argv) > 1 else "gp-go-e2e-go"
NAME, PASSWORD = "gp-go-bench-versions", "backup password kept outside"
PORTS = {17: 18977, 18: 18978}
TOKEN = "gp_bs_" + uuid.uuid4().hex


def docker(*args, check=True, text=None):
    return subprocess.run(["docker", *args], check=check, input=text, capture_output=True, text=True).stdout


def sql(version, statement):
    return docker("exec", "-i", f"{NAME}-db{version}", "psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1", "-qAt", "geopulse", text=statement).strip()


def call(version, method, path, body=None, content=None, kind="application/json"):
    data = content if content is not None else json.dumps(body).encode() if body is not None else None
    cookie, headers = "gp_session=" + TOKEN, {"Content-Type": kind}
    if content is not None:  # a form needs the CSRF token
        answer = urllib.request.urlopen(urllib.request.Request(f"http://127.0.0.1:{PORTS[version]}/api/v1/users/me", headers={"Cookie": cookie}), timeout=30)
        csrf = next(v.split(";")[0].partition("=")[2] for v in answer.headers.get_all("Set-Cookie") if v.startswith("csrf-token="))
        cookie, headers["X-CSRF-Token"] = cookie + "; csrf-token=" + csrf, csrf
    request = urllib.request.Request(f"http://127.0.0.1:{PORTS[version]}/api/v1{path}", data, {**headers, "Cookie": cookie}, method=method)
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as err:
        return err.code, err.read()


def until(what, done, seconds=90):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        try:
            if result := done():
                return result
        except (OSError, subprocess.CalledProcessError, ValueError):
            pass
        time.sleep(0.3)
    raise SystemExit("this did not happen: " + what)


def healthy(version):
    until(f"the backend on {version} answers", lambda: call(version, "GET", "/system/health")[0] == 200)


def upload(version, content):
    form = f'--x\r\nContent-Disposition: form-data; name="password"\r\n\r\n{PASSWORD}\r\n--x\r\nContent-Disposition: form-data; name="file"; filename="other.gpb"\r\n\r\n'.encode() + content + b"\r\n--x--\r\n"
    return call(version, "POST", "/admin/backups/restore/upload", content=form, kind="multipart/form-data; boundary=x")


def backup(version):
    status, answer = call(version, "PUT", "/admin/backups/password", {"password": PASSWORD})
    if status != 200:
        raise SystemExit(f"no password on {version}: {answer[:300]}\n" + docker("logs", "--tail", "5", f"{NAME}-go{version}"))
    status, content = call(version, "GET", "/admin/backups/download")
    if status != 200 or len(content) < 10_000:
        raise SystemExit(f"no backup on {version}: {status} {content[:300]}")
    print(f"PostgreSQL {version} has made a backup of {len(content)} bytes")
    return content


def clean():
    docker("rm", "-f", "-v", *(f"{NAME}-{kind}{v}" for kind in ("go", "db") for v in PORTS), check=False)
    docker("network", "rm", NAME, check=False)


clean()
keys = tempfile.mkdtemp()  # each backend has a key of its own, as two installations have
for version in PORTS:
    with open(f"{keys}/key{version}", "wb") as file:
        file.write(base64.b64encode(os.urandom(32)))
    os.chmod(f"{keys}/key{version}", 0o644)
os.chmod(keys, 0o755)
try:
    docker("network", "create", NAME)
    for version, image in ((17, "postgis/postgis:17-3.5"), (18, "postgis/postgis:18-3.6")):
        docker("run", "-d", "--name", f"{NAME}-db{version}", "--network", NAME, "-e", "POSTGRES_PASSWORD=test", "-e", "POSTGRES_DB=geopulse", image)
    def install(version):
        port = PORTS[version]
        until(f"PostgreSQL {version} is ready", lambda: sql(version, "SELECT postgis_version()"), 180)
        docker("run", "-d", "--name", f"{NAME}-go{version}", "--network", NAME, "-p", f"127.0.0.1:{port}:8080", "-e", f"GEOPULSE_POSTGRES_URL=jdbc:postgresql://{NAME}-db{version}:5432/geopulse",
               "-e", f"GEOPULSE_POSTGRES_HOST={NAME}-db{version}", "-e", "GEOPULSE_POSTGRES_PORT=5432", "-e", "GEOPULSE_POSTGRES_DB=geopulse", "-e", "GEOPULSE_POSTGRES_USERNAME=postgres", "-e", "GEOPULSE_POSTGRES_PASSWORD=test",
               "-v", f"{keys}:/app/keys:ro", "-e", f"GEOPULSE_AI_ENCRYPTION_KEY_LOCATION=file:/app/keys/key{version}", "-e", "GEOPULSE_GEONAMES_IMPORT_ENABLED=false", "-e", "GEOPULSE_GEONAMES_COUNTRY_IMPORT_ENABLED=false", "-e", "GEOPULSE_MQTT_ENABLED=false", "-e", "GEOPULSE_WEATHER_ENABLED=false", IMAGE)
        healthy(version)
        user = uuid.uuid4()
        sql(version, f"""INSERT INTO users (id, password_hash, email, emailverified, full_name, role, is_active, created_at, updated_at) VALUES ('{user}', 'x', 'admin{version}@example.invalid', true, 'admin{version}', 'ADMIN', true, now(), now());
            INSERT INTO user_sessions (id, user_id, client_type, auth_method, token_hash, created_at, last_seen_at, idle_expires_at, absolute_expires_at)
                VALUES ('{uuid.uuid4()}', '{user}', 'BROWSER', 'PASSWORD', '{hashlib.sha256(TOKEN.encode()).hexdigest()}', now(), now(), now() + interval '1 day', now() + interval '1 day');
            INSERT INTO gps_points (user_id, timestamp, coordinates, source_type, created_at) VALUES ('{user}', '2026-01-01', st_setsrid(st_makepoint(30.5, 50.{version}), 4326), 'OWNTRACKS', now());""")
        call(version, "PUT", "/admin/settings/keys/weather.pirate.api-key", {"value": f"key of {version}"})

    with ThreadPoolExecutor() as both:
        list(both.map(install, PORTS))
        older, newer = both.map(backup, PORTS)
    failed = 0

    # The new one refuses nothing, the old one does.
    status, answer = upload(17, newer)
    until("17 has refused the backup of 18", lambda: status >= 400 or json.loads(call(17, "GET", "/admin/backups/status")[1])["state"] == "PREPARATION_FAILED")
    text = answer.decode() if status >= 400 else str(json.loads(call(17, "GET", "/admin/backups/status")[1])["error"])
    refused = "newer PostgreSQL" in text and sql(17, "SELECT count(*) FROM pg_database WHERE datname LIKE 'gp_restore%'") == "0" and sql(17, "SELECT email FROM users") == "admin17@example.invalid"
    failed += not refused
    print(f"17 refuses the backup of 18 and keeps its data: {refused}", "" if refused else text[:500])

    status, answer = upload(18, older)
    if status != 202:
        raise SystemExit(f"18 does not take the backup of 17: {status} {answer[:500]}")
    def ended():
        if docker("inspect", "-f", "{{.State.Running}}", f"{NAME}-go18").strip() == "false":
            return True
        state = json.loads(call(18, "GET", "/admin/backups/status")[1])
        if state.get("state") in ("PREPARATION_FAILED", "ACTIVATION_RETRYABLE", "ACTIVATION_FAILED"):
            raise SystemExit(f"18 does not restore the backup of 17: {state['state']} {state['error']}\n" + docker("logs", "--tail", "4", f"{NAME}-go18"))

    until("the backend has ended after the restore", ended)
    docker("start", f"{NAME}-go18")
    healthy(18)
    found = sql(18, """SELECT concat_ws(' ', (SELECT email FROM users), (SELECT st_astext(coordinates) FROM gps_points), nextval('gps_points_id_seq') > (SELECT max(id) FROM gps_points), current_setting('server_version_num')::int / 10000,
        (SELECT extversion FROM pg_extension WHERE extname = 'postgis') = (SELECT default_version FROM pg_available_extensions WHERE name = 'postgis'))""")
    restored = found == "admin17@example.invalid POINT(30.5 50.17) t 18 t"
    failed += not restored
    print(f"18 has the data of 17: {restored}", found)
    print(f"2 restores, {failed} wrong")
    sys.exit(failed > 0)
finally:
    if len(sys.argv) > 2:
        print(docker("logs", "--tail", "15", f"{NAME}-go18", check=False))
    clean()
