#!/usr/bin/env bash
# Runs browser tests against the Go backend: parity/e2e.sh [--all-go] [playwright arguments, such as favorites-management].
# Without --all-go, what is not in parity/e2e/routes.conf goes to the Java backend, which also runs the regular jobs. With it, Java is not started.
# See parity/e2e/docker-compose.yml and go-alone.yml.
set -euo pipefail
export GO_DIR; GO_DIR=$(cd "$(dirname "$0")/.." && pwd)
export REPORTS=${REPORTS:-$(mktemp -d)}
lock=/tmp/gp-e2e-run.lock # shared by everybody who runs browser tests on this machine
until mkdir $lock 2>/dev/null; do echo "waiting for another run of the browser tests"; sleep 5; done
routes=$GO_DIR/parity/e2e/routes.conf
compose() { docker compose -p gp-go-e2e -f "$GO_DIR/../tests/docker-compose.e2e.yml" -f "$GO_DIR/parity/e2e/docker-compose.yml" ${alone:+-f "$alone"} "$@"; }
cleanup() {
  compose logs --no-color > "$REPORTS/backends.log" 2>&1 || true
  compose down -v --remove-orphans >/dev/null 2>&1 || true
  rmdir $lock
  echo "reports: $REPORTS"
}
trap cleanup EXIT
[ "${1:-}" = --all-go ] && { shift; alone=$GO_DIR/parity/e2e/go-alone.yml; echo "location ~ ^/ { proxy_pass http://go:8080; }" > "$REPORTS/routes.conf"; routes=$REPORTS/routes.conf; }
export ROUTES=$routes
compose down -v --remove-orphans >/dev/null 2>&1 || true
compose build --quiet go geopulse-ui-e2e geopulse-demo-integrations-e2e playwright-tests
compose up -d --wait geopulse-ui-e2e geopulse-demo-integrations-e2e
compose run --rm -T --use-aliases playwright-tests npx playwright test -c playwright.go.config.mjs "$@"
