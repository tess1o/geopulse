"""Saves the definitions of the tools of the assistant as the Java backend sends them, to a model and to MCP clients. Argument: the directory. The files are embedded in internal/assistant."""
import http.server
import json
import sys
import threading
import urllib.request

from both import PORT, SIDES, call, everywhere, user

token = user("anna")
seen = []


class Model(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        seen.append(json.loads(self.rfile.read(int(self.headers["Content-Length"]))))
        body = json.dumps({"id": "x", "object": "x", "created": 1, "model": "m", "choices": [{"index": 0, "message": {"role": "assistant", "content": "hello"}, "finish_reason": "stop"}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


server = http.server.ThreadingHTTPServer(("0.0.0.0", PORT + 95), Model)
threading.Thread(target=server.serve_forever, daemon=True).start()
print(call("java", token, "PUT", "/integrations/ai", {"enabled": True, "openaiApiUrl": f"http://host.docker.internal:{PORT + 95}/v1", "openaiModel": "m", "apiKeyRequired": False}))
print(call("java", token, "POST", "/ai/chat-completions", {"message": "hi"}))
session = None


def mcp(method, params=None, id=1):
    global session
    body = {"jsonrpc": "2.0", "method": method}
    if params is not None:
        body["params"] = params
    if id:
        body["id"] = id
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "Cookie": "gp_session=" + token}
    if session:
        headers["Mcp-Session-Id"] = session
    with urllib.request.urlopen(urllib.request.Request(SIDES["java"][0] + "/mcp", json.dumps(body).encode(), headers), timeout=30) as r:
        session = r.headers.get("Mcp-Session-Id") or session
        text = r.read().decode()
        return r.status, dict(r.headers), text


print(mcp("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "x", "version": "1"}}))
print(mcp("notifications/initialized", id=None))
status, headers, text = mcp("tools/list", {}, 2)
print(status, headers, text[:300])
data = json.loads(text if text.startswith("{") else next(line[5:] for line in text.splitlines() if line.startswith("data:")))
json.dump(seen[0]["tools"], open(sys.argv[1] + "/chat-tools.json", "w"), indent=1, ensure_ascii=False)
json.dump(sorted(data["result"]["tools"], key=lambda t: t["name"]), open(sys.argv[1] + "/mcp-tools.json", "w"), indent=1, ensure_ascii=False)
print({k: v for k, v in seen[0].items() if k != "tools"}["messages"][1:], len(seen[0]["tools"]), len(data["result"]["tools"]), data["result"].keys())
for name, arguments in (("getTodayDate", {}), ("listAccessibleTimelineFriends", {}), ("listFavoritePlaces", {}), ("getVisitedLocations", {"startDate": "2026-01-01", "endDate": "2026-01-02"}), ("getVisitedLocations", {"startDate": "x"}),
                        ("getPlaceDetails", {"type": "favorite", "id": 5}), ("nope", {}), ("getCurrentStatus", {}), ("getCityDetails", {"name": "x"}), ("getGpsStatus", {"a": 1})):
    print(name, mcp("tools/call", {"name": name, "arguments": arguments}, 3)[2][:700])
for method, params in (("ping", {}), ("resources/list", {}), ("prompts/list", {}), ("x/y", {})):
    print(method, mcp(method, params, 4)[2][:300])
