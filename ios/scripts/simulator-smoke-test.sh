#!/usr/bin/env bash
# End-to-end smoke test in the iOS simulator: Core Location → policy → SQLite queue → uploader → HTTP.
# Uses a local mock of POST /api/v1/gps/points (the backend side is covered by ApiTokenScopeTest).
#
#   ios/scripts/simulator-smoke-test.sh                  # ~4 minutes, on a new simulator that is deleted afterwards
#   SIMULATOR_ID=<udid> ios/scripts/simulator-smoke-test.sh   # on an existing one (GeoPulse is reinstalled there)
#
# Stationary for ~2.5 min (expects: moving → stationary after 1 min, heartbeats every minute),
# then a simulated drive (expects: departure + moving points). Prints what the mock server received
# and the app's event log, then checks the outcome: it fails when the app stopped, when the mock received no
# points, or when no heartbeat or no moving point was recorded and uploaded.
set -euo pipefail

IOS_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BUNDLE=org.github.tess1o.geopulse.ios
PORT=18765
WORK="$(mktemp -d)"
REQUESTS="$WORK/requests.jsonl"
DERIVED="$IOS_DIR/build/DerivedData"

if [ -n "${SIMULATOR_ID:-}" ]; then
  DEVICE="$SIMULATOR_ID"
  CREATED=""
else
  # A fresh device: nothing of the user's simulators is touched, and no state of an earlier run is left.
  # The newest iOS runtime, and the type of an iPhone that runtime already has.
  read -r TYPE RUNTIME < <(xcrun simctl list devices available --json | python3 -I -c '
import json, sys
devices = json.load(sys.stdin)["devices"]
def version(key): return [int(p) for p in key.rsplit("iOS-", 1)[-1].split("-") if p.isdigit()]
ios = sorted((k for k in devices if ".iOS-" in k and any(d["name"].startswith("iPhone") for d in devices[k])), key=version)
if not ios: sys.exit("no iOS simulator runtime with an iPhone")
phone = next(d for d in devices[ios[-1]] if d["name"].startswith("iPhone"))
print(phone["deviceTypeIdentifier"], ios[-1])')
  DEVICE="$(xcrun simctl create "GeoPulse smoke test" "$TYPE" "$RUNTIME")"
  CREATED="$DEVICE"
fi
echo "Simulator: $DEVICE"

xcodebuild -project "$IOS_DIR/GeoPulse.xcodeproj" -scheme GeoPulse -destination 'generic/platform=iOS Simulator' \
  -derivedDataPath "$DERIVED" CODE_SIGN_IDENTITY=- build -quiet   # signed locally: the Keychain needs entitlements

xcrun simctl boot "$DEVICE" 2>/dev/null || true
xcrun simctl terminate "$DEVICE" "$BUNDLE" 2>/dev/null || true
xcrun simctl uninstall "$DEVICE" "$BUNDLE" 2>/dev/null || true
xcrun simctl install "$DEVICE" "$DERIVED/Build/Products/Debug-iphonesimulator/GeoPulse.app"
xcrun simctl privacy "$DEVICE" grant location-always "$BUNDLE"
xcrun simctl location "$DEVICE" set 49.8419,24.0315

python3 -I "$IOS_DIR/scripts/mock_geopulse.py" "$PORT" "$REQUESTS" &
MOCK_PID=$!
cleanup() {
  kill "$MOCK_PID" 2>/dev/null || true
  xcrun simctl location "$DEVICE" clear 2>/dev/null || true
  if [ -n "$CREATED" ]; then
    xcrun simctl shutdown "$CREATED" 2>/dev/null || true
    xcrun simctl delete "$CREATED" 2>/dev/null || true
  fi
}
trap cleanup EXIT

# Fast settings: stationary after 1 min, a heartbeat every minute, upload every point.
SETTINGS='{"preset":"custom","movingAccuracy":"best","movingDistanceMeters":25,"movingMaxIntervalSeconds":30,
"stationaryIntervalMinutes":1,"heartbeatAccuracyTargetMeters":30,"heartbeatTimeoutSeconds":10,
"stationaryRadiusMeters":150,"stationaryTimeMinutes":1,"uploadMode":"immediately","uploadEveryMinutes":1,
"uploadEveryPoints":1,"uploadOnHeartbeat":true,"allowCellular":true,"lowPowerBehavior":"keepSettings",
"showsBackgroundIndicator":true}'

xcrun simctl launch "$DEVICE" "$BUNDLE" -debugServer "http://127.0.0.1:$PORT" -debugToken smoke-token \
  -debugSettings "$(echo "$SETTINGS" | tr -d '\n')" -debugRecord YES -debugSession smoke-session >/dev/null
echo "Stationary for 150 s…"
sleep 150

echo "Driving north for 60 s…"
xcrun simctl location "$DEVICE" start --speed=15 49.8419,24.0315 49.8600,24.0315 >/dev/null
sleep 60

# Not `| grep -q`: with pipefail, grep exiting early makes launchctl fail with SIGPIPE.
RUNNING="$(xcrun simctl spawn "$DEVICE" launchctl list)"
if [[ "$RUNNING" == *"$BUNDLE"* ]]; then APP_RUNNING=1; echo "App still running: yes"; else APP_RUNNING=0; echo "App still running: NO (crashed?)"; fi
DB="$(xcrun simctl get_app_container "$DEVICE" "$BUNDLE" data)/Library/Application Support/GeoPulse/points.sqlite"
echo
echo "== Requests received by the mock server"
touch "$REQUESTS"
python3 -I - "$REQUESTS" <<'EOF'
import json, sys
total = 0
reads = {}
for line in open(sys.argv[1]):
    r = json.loads(line)
    if "get" in r:
        reads[r["get"]] = reads.get(r["get"], 0) + 1
        continue
    pts = r["body"]["points"]
    total += len(pts)
    print(f'{len(pts):3} point(s), device={r["device"]}, first={pts[0]["timestamp"]}, acc={pts[0]["accuracy"]}')
print(f"total points uploaded: {total}")
print(f"timeline reads: {reads}")
EOF
echo
echo "== Points on the device (trigger, count, uploaded)"
sqlite3 "$DB" "SELECT trig, COUNT(*), SUM(uploaded_at IS NOT NULL) FROM point GROUP BY trig"
echo
echo "== App log"
sqlite3 "$DB" "SELECT datetime(ts, 'unixepoch', 'localtime'), message FROM event ORDER BY id"

echo
echo "== Checks"
FAILED=0
check() {
  if [ "$2" -ge "$3" ]; then echo "ok    $1 ($2)"; else echo "FAIL  $1 ($2, expected at least $3)"; FAILED=1; fi
}
UPLOADED="$(python3 -I -c 'import json,sys; print(sum(len(json.loads(l)["body"]["points"]) for l in open(sys.argv[1]) if "body" in json.loads(l)))' "$REQUESTS")"
HEARTBEATS="$(sqlite3 "$DB" "SELECT COUNT(*) FROM point WHERE trig = 'heartbeat' AND uploaded_at IS NOT NULL")"
MOVING="$(sqlite3 "$DB" "SELECT COUNT(*) FROM point WHERE trig IN ('moving', 'departure') AND uploaded_at IS NOT NULL")"
check "app still running" "$APP_RUNNING" 1
check "points the mock server received" "$UPLOADED" 1
check "heartbeats recorded and uploaded while stationary" "$HEARTBEATS" 1
check "moving points recorded and uploaded on the drive" "$MOVING" 1
exit "$FAILED"
