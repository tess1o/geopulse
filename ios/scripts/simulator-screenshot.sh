#!/usr/bin/env bash
# Screenshot the Timeline in the simulator against a GeoPulse server, for UI review (debug builds only).
#
#   ios/scripts/simulator-screenshot.sh <server-url> <email> <password> <out.png> [extra app arguments...]
#   e.g. ... http://localhost:8080 me@example.com secret /tmp/timeline.png -debugDay 2026-03-16 -debugSelect 1
# Signs in with POST /api/v1/auth/api-sessions and hands the session to the app.
set -euo pipefail

IOS_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BUNDLE=org.github.tess1o.geopulse.ios
DERIVED="$IOS_DIR/build/DerivedData"
SERVER="$1"; EMAIL="$2"; PASSWORD="$3"; OUT="$4"; shift 4
DEVICE="${SIMULATOR_ID:-$(xcrun simctl list devices available | grep -E 'iPhone' | head -1 | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/')}"

if [ "${SKIP_BUILD:-}" != "1" ]; then
  xcodebuild -project "$IOS_DIR/GeoPulse.xcodeproj" -scheme GeoPulse -destination 'generic/platform=iOS Simulator' \
    -derivedDataPath "$DERIVED" CODE_SIGN_IDENTITY=- build -quiet
fi
xcrun simctl boot "$DEVICE" 2>/dev/null || true
xcrun simctl terminate "$DEVICE" "$BUNDLE" 2>/dev/null || true
xcrun simctl install "$DEVICE" "$DERIVED/Build/Products/Debug-iphonesimulator/GeoPulse.app"
SESSION="$(curl -s -X POST "$SERVER/api/v1/auth/api-sessions" -H 'Content-Type: application/json' \
  -d "$(python3 -I -c 'import json,sys; print(json.dumps({"email": sys.argv[1], "password": sys.argv[2]}))' "$EMAIL" "$PASSWORD")")"
read -r ACCESS REFRESH < <(python3 -I -c 'import json,sys; d=json.load(sys.stdin); print(d["accessToken"], d["refreshToken"])' <<<"$SESSION")
xcrun simctl launch "$DEVICE" "$BUNDLE" -debugServer "$SERVER" -debugToken unused -debugSession "$ACCESS" \
  -debugRefresh "$REFRESH" "$@" >/dev/null
sleep "${WAIT_SECONDS:-8}"
xcrun simctl io "$DEVICE" screenshot "$OUT" >/dev/null
echo "$OUT"
