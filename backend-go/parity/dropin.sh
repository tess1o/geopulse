#!/usr/bin/env bash
# Does what a user does who tries the Go backend: starts the docker-compose.yml of the repository with the released Java image,
# creates an account, changes only the tag of the backend, and logs in.
#   parity/dropin.sh GO_IMAGE [JAVA_IMAGE]
# With JAVA_IMAGE it begins with that one and also goes back to it. It must have the same migrations as the Go image: Flyway refuses a
# database with newer ones, so a released image does not start again once Go has added some.
set -euo pipefail
cd "$(dirname "$0")/../.."
go_image=${1:?usage: parity/dropin.sh GO_IMAGE [JAVA_IMAGE]}
version=$(sed -n 's/^GEOPULSE_VERSION=//p' .env.example)
java_image=${2:-tess1o/geopulse-backend:$version-native}
dir=$(mktemp -d)
cp docker-compose.yml "$dir/" && cp .env.example "$dir/.env"
# Only what would get in the way of another installation on this machine. The healthcheck, volumes and settings stay as they are.
cat > "$dir/dropin.yml" <<'Y'
services:
  geopulse-keygen: { container_name: !reset null }
  geopulse-backend: { container_name: !reset null, image: "${BACKEND_IMAGE}" }
  geopulse-ui: { container_name: !reset null, ports: !reset [] }
  geopulse-postgres: { container_name: !reset null }
Y
# The image that docker-compose.yml names for ARM; the usual one would be emulated.
case $(uname -m) in arm64 | aarch64) sed -i.bak 's|image: postgis/postgis:.*|image: imresamu/postgis:18-3.6-alpine|' "$dir/docker-compose.yml" ;; esac
export BACKEND_IMAGE
compose() { docker compose -p "gp-go-dropin-$$" --project-directory "$dir" -f "$dir/docker-compose.yml" -f "$dir/dropin.yml" "$@"; }
cleanup() { compose down -v --timeout 5 >/dev/null 2>&1 || true; rm -rf "$dir" 2>/dev/null || true; }
trap cleanup EXIT
start() { BACKEND_IMAGE=$1; compose up -d --wait --wait-timeout 120 --quiet-pull 2>"$dir/up.log" || {
  tail -1 "$dir/up.log"; docker inspect "$(compose ps -aq geopulse-backend)" --format 'healthcheck: {{with .State.Health}}{{range .Log}}{{.Output}}{{end}}{{end}}' | tail -2; return 1; }; }
# Through the web server of the frontend, as a browser does
post() { compose exec -T geopulse-ui curl -sS -w '\n%{http_code}' -H 'Content-Type: application/json' -d "$2" "http://localhost/api/v1$1"; }
ok() { [[ ${1##*$'\n'} == 20? ]]; }
expect() { ok "$2" || { echo "FAILED: $1 answered $2"; exit 1; }; echo "ok: $1"; }
registration='{"email":"dropin@example.com","password":"dropin-password","fullName":"Drop In","timezone":"UTC"}'
login='{"email":"dropin@example.com","password":"dropin-password"}'
new_login='{"email":"dropin@example.com","password":"another-password"}'

start "$java_image" || { echo "FAILED: $java_image does not become healthy"; exit 1; }
answer=$(post /registrations "$registration"); expect "register with $java_image" "$answer"
start "$go_image" || { echo "FAILED: $go_image does not become healthy"; compose logs --tail 15 --no-log-prefix geopulse-backend; exit 1; }
answer=$(post /auth/sessions "$login"); expect "login with $go_image" "$answer"
compose exec -T geopulse-backend geopulse admin reset-password --email dropin@example.com --password another-password >/dev/null
echo "ok: geopulse admin reset-password"
[ $# -lt 2 ] || {
  start "$java_image" || { echo "FAILED: $java_image does not start again"; compose logs --tail 15 --no-log-prefix geopulse-backend; exit 1; }
  answer=$(post /auth/sessions "$new_login"); expect "back to $java_image" "$answer"
}
