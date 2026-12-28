#!/usr/bin/env bash
# Builds the app and runs its unit tests (GeoPulseTests) on an iPhone simulator. CI runs it as is.
#
#   ios/scripts/test-app.sh                     # the first available iPhone simulator
#   SIMULATOR_ID=<udid> ios/scripts/test-app.sh # a chosen one
#
# Unsigned (CODE_SIGNING_ALLOWED=NO): the tests use their own fake server and Keychain.
set -euo pipefail

IOS_DIR="$(cd "$(dirname "$0")/.." && pwd)"
DERIVED="${DERIVED_DATA:-$IOS_DIR/build/DerivedData-tests}"
PACKAGES="${SOURCE_PACKAGES:-$IOS_DIR/build/SourcePackages}"
RESULT="${RESULT_BUNDLE:-$IOS_DIR/build/GeoPulseTests.xcresult}"

DEVICE="${SIMULATOR_ID:-$(xcrun simctl list devices available | grep -E '^\s+iPhone' | head -1 | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/')}"
if [ -z "$DEVICE" ]; then
  echo "No iPhone simulator available (xcrun simctl list devices available)." >&2
  exit 1
fi
echo "Simulator: $DEVICE"

rm -rf "$RESULT"
xcodebuild test \
  -project "$IOS_DIR/GeoPulse.xcodeproj" \
  -scheme GeoPulse \
  -destination "platform=iOS Simulator,id=$DEVICE" \
  -derivedDataPath "$DERIVED" \
  -clonedSourcePackagesDirPath "$PACKAGES" \
  -resultBundlePath "$RESULT" \
  -test-timeouts-enabled YES \
  -default-test-execution-time-allowance 60 \
  CODE_SIGNING_ALLOWED=NO \
  -quiet
