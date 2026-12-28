#!/usr/bin/env bash
# Builds GeoPulse in Release, installs it on a connected iPhone and starts it without a debugger
# (an attached debugger stops iOS from suspending or terminating the app, which hides background bugs).
#
#   ios/scripts/install-on-iphone.sh                 # the only connected physical iPhone
#   ios/scripts/install-on-iphone.sh "Tess's iPhone" # a device name or identifier from `xcrun devicectl list devices`
#
# Needs a signing team (picked in Xcode, or DEVELOPMENT_TEAM in Config/Local.xcconfig), your Apple ID
# signed in under Xcode → Settings → Accounts, and Developer Mode on the iPhone.
set -euo pipefail

IOS_DIR="$(cd "$(dirname "$0")/.." && pwd)"
DERIVED="$IOS_DIR/build/DerivedData"
PROJECT="$IOS_DIR/GeoPulse.xcodeproj"

TEAM="$(xcodebuild -project "$PROJECT" -scheme GeoPulse -configuration Release -showBuildSettings 2>/dev/null \
  | awk -F' = ' '/ DEVELOPMENT_TEAM = / {print $2; exit}')"
if [ -z "$TEAM" ]; then
  echo "No signing team. Pick one in Xcode (GeoPulse target → Signing & Capabilities → Team)," >&2
  echo "or set DEVELOPMENT_TEAM in ios/Config/Local.xcconfig (copy Config/Local.xcconfig.example)." >&2
  exit 1
fi
echo "Team: $TEAM"

# Resolve the phone: devicectl needs its identifier, xcodebuild its UDID.
LIST="$(mktemp)"
xcrun devicectl list devices --json-output "$LIST" >/dev/null
read -r DEVICE UDID NAME < <(python3 -I - "$LIST" "${1:-}" <<'EOF'
import json, sys
devices = json.load(open(sys.argv[1]))["result"]["devices"]
wanted = sys.argv[2]
phones = [d for d in devices
          # Simulators say "simulated"; Xcode 27.3 leaves the field out for a connected iPhone.
          if d.get("hardwareProperties", {}).get("reality", "physical") == "physical"
          and d.get("hardwareProperties", {}).get("platform") == "iOS"]
if wanted:
    phones = [d for d in phones if wanted in (d.get("identifier"), d.get("deviceProperties", {}).get("name"),
                                              d.get("hardwareProperties", {}).get("udid"))]
if len(phones) != 1:
    names = ", ".join(d.get("deviceProperties", {}).get("name", "?") for d in phones) or "none"
    sys.exit(f"Expected exactly one matching physical iPhone, found: {names}. Pass its name as the first argument.")
d = phones[0]
print(d["identifier"], d["hardwareProperties"]["udid"], d.get("deviceProperties", {}).get("name", "").replace(" ", "_"))
EOF
)
echo "Device: ${NAME//_/ } ($UDID)"

# Building for this exact phone lets Xcode register it in the team's provisioning profile on first use.
xcodebuild -project "$PROJECT" -scheme GeoPulse -configuration Release \
  -destination "platform=iOS,id=$UDID" -derivedDataPath "$DERIVED" \
  -allowProvisioningUpdates -allowProvisioningDeviceRegistration build -quiet

APP="$DERIVED/Build/Products/Release-iphoneos/GeoPulse.app"
BUNDLE="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$APP/Info.plist")"

xcrun devicectl device install app --device "$DEVICE" "$APP"
xcrun devicectl device process launch --device "$DEVICE" "$BUNDLE" || \
  echo "Installed. Open GeoPulse on the phone (a free Apple ID needs the developer trusted first, see ios/README.md)."
