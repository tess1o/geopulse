#!/usr/bin/env bash
# Runs the tests: ./test.sh [flags of go test] [packages], all packages if none is named.
#
# On a Mac they run in a container beside PostgreSQL. The tests send very many small statements, and from macOS each has to go into the virtual
# machine of Docker and back: that took more time than the statements, and most of all when many tests ran at once. "go test ./..." does the same slowly.
set -euo pipefail
cd "$(dirname "$0")"
flags=() packages=()
for argument in "$@"; do
  case $argument in ./*) packages+=("$argument") ;; *) flags+=("$argument") ;; esac
done
[ ${#packages[@]} -gt 0 ] || packages=(./...)
# Without data for debuggers all test binaries are linked in half the time. Each package runs as many tests at once as there are processors. With as many
# packages, as Go does it, that is slower, and tests fail because they wait too long. A flag that is given wins: ./test.sh -p 1
processors=$(getconf _NPROCESSORS_ONLN)
flags=(-ldflags=-w -p $(( (processors + 2) / 3 )) ${flags[@]+"${flags[@]}"})

if [ "$(uname)" != Darwin ] || [ -n "${GEOPULSE_TEST_POSTGRES_URL:-}" ]; then
  exec go test "${flags[@]}" "${packages[@]}"
fi

server=gp-go-test-postgres runner=gp-go-test-runner-$$
docker port $server 5432/tcp >/dev/null 2>&1 || go test -count=1 -run '^TestWaitingEnds$' ./internal/pg # starts it
repository=$(git rev-parse --show-toplevel)
binaries=$(mktemp -d)
binaries=$(cd "$binaries" && pwd -P)
trap 'docker rm -f $runner >/dev/null 2>&1 || true; rm -rf "$binaries"' EXIT
docker run -d --rm --name $runner --network container:$server -v "$repository:$repository" --tmpfs /tmp:exec \
  -e UPDATE -e GEOPULSE_TEST_POSTGRES_URL=postgres://postgres:test@127.0.0.1:5432/postgres -e GEOPULSE_TEST_POSTGRES_BINARIES=/usr/local/bin \
  --entrypoint sleep "$(docker inspect --format '{{.Config.Image}}' $server)" infinity >/dev/null

# Tests that start containers themselves have to stay outside.
outside=() inside=()
while read -r package directory; do
  if grep -qs 'testkit\.StartBroker' "$directory"/*_test.go; then outside+=("$package"); else inside+=("$package"); fi
done < <(go list -f '{{.ImportPath}} {{.Dir}}' "${packages[@]}")

status=0
if [ ${#outside[@]} -gt 0 ]; then
  go test "${flags[@]}" "${outside[@]}" &
fi
if [ ${#inside[@]} -gt 0 ]; then
  cat > "$binaries/run" <<END
#!/bin/sh
# The program goes in through a pipe: in a shared directory the container sometimes sees only a part of a file that was just written.
program=\$1
shift
exec docker exec -i -w "\$PWD" $runner sh -c 'f=/tmp/program-\$\$; cat > \$f && chmod +x \$f || exit 1; \$f "\$@"; status=\$?; rm \$f; exit \$status' sh "\$@" < "\$program"
END
  chmod +x "$binaries/run"
  GOTMPDIR=$binaries GOOS=linux CGO_ENABLED=0 go test -exec "$binaries/run" "${flags[@]}" "${inside[@]}" || status=1
fi
[ ${#outside[@]} -eq 0 ] || wait $! || status=1
exit $status
