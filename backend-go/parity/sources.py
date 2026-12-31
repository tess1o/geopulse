"""Compares the settings of location sources and of the values trackers send. Arguments: seed, random steps."""
import random
import sys

from both import SIDES, Comparison, query, user

seed, steps = (int(a) for a in (sys.argv[1:] + ["1", "250"][len(sys.argv) - 1:]))
rnd = random.Random(seed)
signed_in = {"Cookie": "gp_session=" + user("owner")}
somebody = {"Cookie": "gp_session=" + user("somebody")}
c = Comparison({"INVALID_GPS_SOURCE", "INVALID_TELEMETRY_MAPPING", "Invalid GPS source", "Validation failed", "This request is not authenticated with an API token"},
               lambda a, b: a in ("?", "Bad Request") or a is None and isinstance(b, dict) and "sourceId" in b)
both = lambda method, path, body=None, save=None, who=signed_in: c.both(method, path, body, who, save)
S, T = "/gps/sources", "/gps/sources/telemetry"
TYPES = ["OWNTRACKS", "GPSLOGGER", "OVERLAND", "TRACCAR", "DAWARICH", "HOME_ASSISTANT", "COLOTA"]
keep = {"source": lambda b: b["id"]}


def rows(after):
    # Hashes and sealed secrets are always different; only whether there is one can be compared.
    c.state(after, lambda side: query(side, """
        SELECT source_type, connection_type, active, username, token, device_id, password_hash = '', password_hash IS NULL, payload_encryption_secret_encrypted IS NULL,
            payload_encryption_secret_key_id, api_token_id IS NULL, filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed, enable_duplicate_detection,
            duplicate_detection_threshold_minutes FROM gps_source_config ORDER BY 1, 2, 3, 4, 5, 6, 7;
        SELECT source_type, jsonb_strip_nulls(mapping) FROM gps_source_type_telemetry_config;
        SELECT name, scopes, revoked_at IS NULL, expires_at::date FROM user_api_tokens ORDER BY created_at;
        SELECT action_type, details->>'name', details->>'status' FROM audit_log ORDER BY id"""))


both("GET", S)
both("GET", S + "/defaults")
both("GET", S + "/owntracks/mqtt-config")
both("GET", S + "/current")
both("POST", "/api-tokens", {"name": "all", "scopes": ["all"]}, {"all": lambda b: b["token"], "allId": lambda b: b["apiToken"]["id"]})
both("POST", "/api-tokens", {"name": "read", "scopes": ["read"]}, {"read": lambda b: b["token"], "readId": lambda b: b["apiToken"]["id"]})
both("POST", "/api-tokens", {"name": "ingest", "scopes": ["gps:ingest", "write"]}, {"ingest": lambda b: b["token"], "ingestId": lambda b: b["apiToken"]["id"]})
valid = {"type": "OWNTRACKS", "connectionType": "HTTP", "username": "phone", "filterInaccurateData": True, "maxAllowedAccuracy": 50, "maxAllowedSpeed": 200,
         "enableDuplicateDetection": True, "duplicateDetectionThresholdMinutes": 3}
for body in (None, {}, b"null", b"[]", b"{", {**valid, "password": "secret"}, valid, {**valid, "type": "x"}, {**valid, "type": "owntracks"}, {**valid, "type": None}, {**valid, "username": "MQTT", "connectionType": "MQTT"},
             {**valid, "username": "a", "connectionType": "x"}, {**valid, "username": "b", "maxAllowedAccuracy": "x"}, {**valid, "username": "c", "maxAllowedAccuracy": -5, "maxAllowedSpeed": None},
             {**valid, "username": "d", "filterInaccurateData": None, "enableDuplicateDetection": None, "password": None}, {**valid, "username": "e", "payloadEncryptionSecret": "x" * 33},
             {**valid, "username": "f", "payloadEncryptionSecret": "é" * 16}, {**valid, "username": "g", "payloadEncryptionSecret": " "}, {**valid, "type": "GPSLOGGER", "payloadEncryptionSecret": "x"},
             {**valid, "type": "GPSLOGGER"}, {**valid, "type": "COLOTA"}, {**valid, "type": "COLOTA"}, {**valid, "type": "OVERLAND", "token": "t"}, {**valid, "type": "OVERLAND", "token": "t"}, {**valid, "type": "OVERLAND"},
             {**valid, "type": "OVERLAND"}, {**valid, "type": "TRACCAR", "token": "t", "deviceId": " Phone "}, {**valid, "type": "TRACCAR", "token": "t", "deviceId": "PHONE"},
             {**valid, "type": "TRACCAR", "token": "t"}, {**valid, "type": "TRACCAR", "token": "t", "deviceId": " "}, {**valid, "type": "DAWARICH", "token": "t"}, {**valid, "type": "DAWARICH", "token": "t"},
             {**valid, "type": "HOME_ASSISTANT", "token": "t"}, {**valid, "type": "HOME_ASSISTANT", "token": "t"}, {**valid, "type": "GPX"}, {**valid, "type": "MANUAL"},
             {**valid, "apiTokenId": "{ingestId}"}, {**valid, "type": "HOME_ASSISTANT", "apiTokenId": "{readId}"}, {**valid, "type": "HOME_ASSISTANT", "apiTokenId": "x"},
             {**valid, "type": "HOME_ASSISTANT", "apiTokenId": "00000000-0000-0000-0000-000000000000"}, {**valid, "type": "HOME_ASSISTANT", "apiTokenId": "{ingestId}", "newApiToken": {}},
             {**valid, "type": "HOME_ASSISTANT", "apiTokenId": "{ingestId}", "connectionType": "MQTT", "token": "ignored"}, {**valid, "type": "HOME_ASSISTANT", "apiTokenId": "{ingestId}"},
             {**valid, "type": "HOME_ASSISTANT", "newApiToken": {}}, {**valid, "type": "HOME_ASSISTANT", "newApiToken": {"name": " HA ", "expiresAt": "2040-01-01T00:00:00Z"}},
             {**valid, "type": "HOME_ASSISTANT", "newApiToken": {"name": "x", "expiresAt": "2020-01-01T00:00:00Z"}}):
    both("POST", S, body, keep)
    rows(f"POST {body}")
both("GET", S)
for name in ("all", "read", "ingest"):
    token = {"X-API-Key": "{" + name + "}"}
    both("GET", S, who=token)
    both("GET", S + "/current", who=token)
    both("GET", S + "/defaults", who=token)
    both("POST", S, {**valid, "username": "by " + name}, who=token)
    both("POST", S, {**valid, "type": "HOME_ASSISTANT", "newApiToken": {}}, who=token)
    both("DELETE", S + "/{source}?revokeApiToken=true", who=token)
    rows("requests with the token " + name)
both("POST", S, {**valid, "username": "changed"}, keep)
for body in (None, {}, b"null", b"[]", {**valid, "password": "new"}, {**valid, "password": ""}, {**valid, "connectionType": None}, {**valid, "connectionType": "x"}, {**valid, "payloadEncryptionSecret": "s"}, {**valid, "payloadEncryptionSecret": "s" * 40},
             {**valid, "clearPayloadEncryptionSecret": True, "payloadEncryptionSecret": "s"}, {**valid, "clearPayloadEncryptionSecret": True}, {**valid, "type": "TRACCAR", "userId": "x", "id": "y"}):
    both("PUT", S + "/{source}", body)
    rows(f"PUT {body}")
for body in (None, {}, b"null", {"status": True}, {"status": None}, {"status": "x"}):
    both("PATCH", S + "/{source}/status", body)
for path in ("/x", "/00000000-0000-0000-0000-000000000000"):
    both("PUT", S + path, valid)
    both("PATCH", S + path + "/status", {"status": True})
    both("DELETE", S + path)
both("PUT", S + "/{source}", valid, who=somebody)
both("DELETE", S + "/{source}", who=somebody)
both("DELETE", S + "/{source}")
both("DELETE", S + "/{source}")
field = {"key": "batt", "label": "Battery", "type": "number", "unit": "%", "enabled": True, "order": 1}
for t in ("OWNTRACKS", " gpslogger ".strip(), "Overland", "GPX", "x"):
    both("GET", f"{T}/{t}")
for body in (None, b"null", b"{}", [], [None], [field], [{}], [{"key": " "}], [{"key": " a ", "label": " ", "type": "PERCENTAGE", "unit": " ", "trueValues": [" ON ", "on", "", None], "falseValues": []}],
             [{**field, "order": None}, field, {**field, "key": "a"}, {**field, "key": "Z", "order": -1}], [{**field, "enabled": None, "showInGpsData": False, "order": "x"}], [{**field, "enabled": None, "showInCurrentPopup": "false"}], [5]):
    both("PUT", T + "/OWNTRACKS", body)
    both("GET", T + "/owntracks")
    rows(f"PUT telemetry {body}")
both("PUT", T + "/x", [field])
both("DELETE", T + "/x")
both("DELETE", T + "/OWNTRACKS")
both("DELETE", T + "/OWNTRACKS")
both("GET", T + "/OWNTRACKS")
for side in SIDES:
    c.saved[side].update({f"s{i}": f"00000000-0000-0000-0000-{i:012}" for i in range(12)})
for step in range(steps):
    kind = rnd.choice(("add", "add", "change", "change", "status", "delete", "list"))
    body = {"type": rnd.choice(TYPES), "connectionType": rnd.choice(("HTTP", "HTTP", "MQTT")), "username": rnd.choice(("u1", "u2", "u3")), "password": rnd.choice((None, "") * 8 + ("p",)),
            "token": rnd.choice((None, "", " ", "t1", "t2")), "deviceId": rnd.choice((None, " ", "D1", " d2 ")), "payloadEncryptionSecret": rnd.choice((None, None, "s")),
            "filterInaccurateData": rnd.random() < 0.5, "maxAllowedAccuracy": rnd.choice((None, 5)), "maxAllowedSpeed": rnd.choice((None, 5)), "enableDuplicateDetection": rnd.random() < 0.5,
            "duplicateDetectionThresholdMinutes": rnd.choice((None, 5)), "clearPayloadEncryptionSecret": rnd.random() < 0.3}
    if kind == "add":
        both("POST", S, body, {f"s{rnd.randrange(12)}": lambda b: b["id"]})
    elif kind == "change":
        both("PUT", f"{S}/{{s{rnd.randrange(12)}}}", body)
    elif kind == "status":
        both("PATCH", f"{S}/{{s{rnd.randrange(12)}}}/status", {"status": rnd.random() < 0.7})
    elif kind == "delete":
        both("DELETE", f"{S}/{{s{rnd.randrange(12)}}}" + rnd.choice(("", "?revokeApiToken=true")))
    else:
        both("GET", S)
    rows(f"{step} {kind} {body}")
c.finish()
