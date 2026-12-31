"""Sends the same requests to the Java and the Go backend. Used by the comparisons; parity/stack.sh starts the backends."""
import hashlib
import json
import os
import re
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime

SLOT = os.environ.get("PARITY_SLOT", "0")  # several comparisons can run at the same time, see stack.sh
PORT = 18000 + int(SLOT) * 100
SIDES = {"java": (f"http://localhost:{PORT + 90}", f"parity_java_{SLOT}"), "go": (f"http://localhost:{PORT + 91}", f"parity_go_{SLOT}")}


threads = ThreadPoolExecutor(len(SIDES))


def at_once(work):
    """Does the same for both sides, which do not depend on each other. Returns the results by side."""
    return dict(zip(SIDES, threads.map(work, SIDES)))


connections = {}


def query(side, statement):
    """Returns the rows of a query, each as the text psql prints. One psql stays open for each side."""
    if side not in connections:
        connections[side] = subprocess.Popen(["docker", "exec", "-i", "gp-go-test-postgres", "psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1", "-qAt", "-d", SIDES[side][1]],
                                             stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    psql = connections[side]
    psql.stdin.write(statement.rstrip().rstrip(";") + ";\n\\echo END OF ROWS\n")
    psql.stdin.flush()
    rows = []
    for line in psql.stdout:
        if line == "END OF ROWS\n":
            return rows
        rows.append(line.rstrip("\n"))
    raise RuntimeError(f"this failed in the database of {side}: {statement[:500]}")


sql = query  # for statements without rows


def user(name):
    """Creates the same signed-in user in both databases and returns their session."""
    token, user_id = "gp_bs_" + uuid.uuid4().hex, uuid.uuid4()
    for side in SIDES:
        sql(side, f"""
            INSERT INTO users (id, email, emailverified, full_name, role, is_active, created_at, updated_at)
                VALUES ('{user_id}', '{name}@example.invalid', true, '{name}', 'USER', true, now(), now());
            INSERT INTO user_sessions (id, user_id, client_type, auth_method, token_hash, created_at, last_seen_at, idle_expires_at, absolute_expires_at)
                VALUES ('{uuid.uuid4()}', '{user_id}', 'BROWSER', 'PASSWORD', '{hashlib.sha256(token.encode()).hexdigest()}',
                    now(), now(), now() + interval '1 day', now() + interval '1 day');""")
    return token


def call(side, token, method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(SIDES[side][0] + "/api/v1" + path, data, method=method,
                                     headers={"Content-Type": "application/json", "Cookie": "gp_session=" + token})
    try:
        with urllib.request.urlopen(request, timeout=60) as response:
            status, text = response.status, response.read()
    except urllib.error.HTTPError as e:
        status, text = e.code, e.read()
    try:
        return status, json.loads(text) if text else None
    except json.JSONDecodeError:
        return status, text.decode(errors="replace")


def everywhere(statement):
    for side in SIDES:
        sql(side, statement)


def compare(a, b, where="", accepted=lambda a, b: False):
    """Returns the differences between two answers, one per line."""
    if isinstance(a, dict) and isinstance(b, dict):
        return [d for k in sorted(a.keys() | b.keys()) for d in compare(a.get(k), b.get(k), f"{where}.{k}", accepted)]
    if isinstance(a, (list, tuple)) and isinstance(b, (list, tuple)) and len(a) == len(b):
        return [d for i, (x, y) in enumerate(zip(a, b)) for d in compare(x, y, f"{where}[{i}]", accepted)]
    return [] if a == b or accepted(a, b) else [f"{where}: java {str(a)[:200]} | go {str(b)[:200]}"]


class Comparison:
    """Sends requests to both backends and prints what is different. Values that differ every time are replaced. What a later
    request needs, such as an ID or a token, is saved for each side and used as {name} in paths, headers and bodies."""

    # English texts that say the same in other words. Codes and fields are always compared.
    TEXTS = {"HTTP 404 Not Found", "Invalid request", "Bad Request", "HTTP 400 Bad Request", "Unable to find matching target resource method"}
    IGNORED = {"errorId", "requestId"}
    VOLATILE = re.compile(r"^(gp_(bs|at|rt|sa)_)[\w-]{20,}$|^[0-9a-f]{8}-[0-9a-f-]{27}$")

    def __init__(self, texts=(), accepted=None):
        self.texts, self.also = self.TEXTS | set(texts), accepted or (lambda a, b: False)
        self.saved = {side: {} for side in SIDES}
        self.checked = self.different = 0
        self.faults = []  # requests Java answers with 500 and Go with a proper error

    def clean(self, v, key=None):
        if isinstance(v, dict):
            return {k: self.clean(x, k) for k, x in v.items() if k not in self.IGNORED and x is not None and not (k == "parameters" and not x)}
        if isinstance(v, list):
            v = [self.clean(x) for x in v]
            in_any_order = key == "violations" or v and isinstance(v[0], dict) and "hasPayloadEncryptionSecret" in v[0]  # Java does not sort the sources of points
            return sorted(v, key=lambda x: json.dumps(x, sort_keys=True)) if in_any_order else v
        if isinstance(v, str):
            if v.endswith("Z") and v[4:5] == "-":
                return "TIME" if abs((datetime.fromisoformat(v) - datetime.now().astimezone()).total_seconds()) < 600 else v[:19]
            if key in ("authorizationUrl", "idpLogoutUrl"):
                address, _, query = v.partition("?")
                return address, sorted((k, "RANDOM" if k in ("state", "nonce") else x) for k, x in urllib.parse.parse_qsl(query))
            if key == "state" and len(v) > 20:
                return "STATE"
            if key in ("lastUsedIp", "ipAddress"):  # Docker puts itself between the script and Java
                return "IP"
            if key == "token" and len(v) == 64 or key == "temporaryPassword":
                return "SECRET"
            if key == "preview":
                return v[:9]
            if key == "code" and len(v) == 24:
                return "CODE"
            return self.VOLATILE.sub(r"\1...", re.sub(r"[0-9a-f]{8}-[0-9a-f-]{27}", "ID", v))
        return v

    def fill(self, side, text):
        return re.sub(r"\{(\w+)\}", lambda m: self.saved[side].get(m[1], m[0]), text)

    def send(self, side, method, path, body, headers, form):
        data, headers = None, {k: self.fill(side, v) for k, v in (headers or {}).items()}
        if isinstance(form, tuple):
            content_type, content = form
            data = b'--x\r\nContent-Disposition: form-data; name="file"; filename="a"\r\nContent-Type: ' + content_type.encode() + b"\r\n\r\n" + content + b"\r\n--x--\r\n"
            headers["Content-Type"] = "multipart/form-data; boundary=x"
        elif form is not None:
            data, headers["Content-Type"] = urllib.parse.urlencode(form).encode(), "application/x-www-form-urlencoded"
        elif body is not None:
            data = body if isinstance(body, bytes) else self.fill(side, json.dumps(body)).encode()
            headers.setdefault("Content-Type", "application/json")
        request = urllib.request.Request(SIDES[side][0] + "/api/v1" + self.fill(side, path), data, method=method, headers=headers)
        try:
            with urllib.request.urlopen(request, timeout=60) as r:
                status, text, answer = r.status, r.read(), r.headers
        except urllib.error.HTTPError as e:
            status, text, answer = e.code, e.read(), e.headers
        try:
            parsed = json.loads(text) if text else None
        except ValueError:
            is_table = (answer["Content-Type"] or "").startswith("text/csv")
            parsed = text.decode().splitlines() if is_table else f"{len(text)} bytes of {answer['Content-Type']}"
        cookies = {}
        for c in answer.get_all("Set-Cookie") or []:
            name, _, rest = c.partition("=")
            value, *attributes = rest.split(";")
            if value:  # after signing out, the old cookie is still sent
                self.saved[side]["cookie_" + name] = value
            cookies[name] = {"value": "set" if value else "", **{a.strip().lower().partition("=")[0]: a.partition("=")[2] for a in attributes
                                                                 if not a.strip().lower().startswith(("expires", "version"))}}
        kept = {h: answer[h] for h in ("WWW-Authenticate", "Cache-Control", "Content-Disposition", "X-GeoPulse-Required-Scope") if answer[h]}
        return status, parsed, cookies, kept

    def both(self, method, path, body=None, headers=None, save=None, form=None):
        """Returns the cleaned answer of Java."""
        answers = {}
        for side, (status, parsed, cookies, kept) in at_once(lambda side: self.send(side, method, path, body, headers, form)).items():
            for name, take in (save or {}).items():
                try:
                    self.saved[side][name] = str(take(parsed))
                except (KeyError, TypeError, IndexError):
                    pass
            answers[side] = {"status": status, "body": self.clean(parsed), "cookies": cookies, "headers": kept}
            if status == 401:  # Java answers these before it knows the endpoint: with another instance and without the cookie
                answers[side]["cookies"].pop("csrf-token", None)
                (answers[side]["body"] or {}).pop("instance", None)
            if status == 403 and (answers[side]["body"] or {}).get("code") == "ACCESS_DENIED":  # the same for roles: without the cookie
                answers[side]["cookies"].pop("csrf-token", None)
        self.checked += 1
        found = compare(answers["java"], answers["go"], "", self.accepted)
        call = f"{method} {path} {str(form or body or '')[:160]}"
        if found and answers["java"]["status"] == 500 and answers["go"]["status"] != 500:
            self.faults.append(f"{call} -> {answers['go']['status']} {answers['go']['body'].get('code') if isinstance(answers['go']['body'], dict) else ''}")
        elif found:
            self.different += 1
            print(f"--- {call} {headers or ''}", *(d[:400] for d in found[:8]), sep="\n    ")
        return answers["java"]

    def accepted(self, a, b):
        return isinstance(a, str) and isinstance(b, str) and a in self.texts or self.also(a, b)

    def state(self, after, rows):
        """Compares what rows(side) returns. Differences that were there before are not reported again."""
        java, go = at_once(rows).values()
        only = {f"java {r}" for r in java if r not in go} | {f"go   {r}" for r in go if r not in java}
        if new := sorted(only - getattr(self, "known", set())):
            self.different += 1
            print(f"--- the database after {str(after)[:300]}", *(n[:400] for n in new[:8]), sep="\n    ")
        self.known = only

    def finish(self):
        if self.faults:
            print(f"Java answers 500 to {len(self.faults)} requests, Go does not:", *self.faults, sep="\n    ")
        print(f"{self.checked} requests, {self.different} different")
        sys.exit(self.different > 0)
