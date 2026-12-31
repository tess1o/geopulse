#!/usr/bin/env bash
# Runs comparisons at the same time and prints the last line of each: parity/all.sh [SCRIPT...], such as parity/all.sh notes.py "labels.py 2 300".
# Without arguments all of them. The complete output is in $TMPDIR/parity-SCRIPT.txt,
# or parity-SCRIPT-ARGUMENTS.txt.
set -uo pipefail
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- coverage.py digest.py "trips.py 2" weather.py geofences.py trackers.py points.py sources.py geocoding.py timeline.py places.py favorites.py friends.py notes.py timeline_options.py notifications.py users.py labels.py statistics.py insights.py shares.py json_values.py search.py immich.py mapmatch.py memories.py dashboard.py exports.py imports.py # the longest first
running=() failed=0
output() { local name=${1/.py/}; echo "${TMPDIR:-/tmp}/parity-${name// /-}.txt"; }
for script in "$@"; do
  # shellcheck disable=SC2086
  parity/stack.sh $script > "$(output "$script")" 2>&1 & running+=($!)
done
i=0
for script in "$@"; do
  wait "${running[$i]}" || failed=1
  echo "$script: $(tail -1 "$(output "$script")")"; i=$((i + 1))
done
exit $failed
