#!/usr/bin/env bash
# Starts the Java and the Go backend, each on an empty database of its own, and runs a comparison:
#   parity/stack.sh favorites.py [arguments]
# The databases are copies of the migrated template of the Go tests, so Java checks the migrations but does not repeat them (flyway.sh
# compares those). JAVA_IMAGE is the Java backend. Everything is removed at the end; the database server is the one of the tests ("go test" starts it). Up to four comparisons can run at the same time: each takes a free slot with
# databases, ports and a container of its own. parity/all.sh runs all of them.
set -euo pipefail
cd "$(dirname "$0")/.."
image=${JAVA_IMAGE:-gp-go-java:memory-weeks} # docker build -f backend/Dockerfile -t ... in the root of the repository
server=gp-go-test-postgres
lock=
while [ -z "$lock" ]; do
  for slot in 0 1 2 3; do mkdir "${TMPDIR:-/tmp}/gp-parity-$slot.lock" 2>/dev/null && lock=${TMPDIR:-/tmp}/gp-parity-$slot.lock && break; done
  [ -n "$lock" ] || sleep 1
done
java=gp-parity-java-$slot; export PARITY_SLOT=$slot # see both.py
port_java=$((18090 + slot * 100)) port_go=$((18091 + slot * 100)) port_fakes=$((18099 + slot * 100)) db_java=parity_java_$slot db_go=parity_go_$slot
work=$(mktemp -d)
sql() { docker exec -i -e PGOPTIONS="-c client_min_messages=warning" $server psql -U postgres -v ON_ERROR_STOP=1 -qAt "$@"; }
cleanup() {
  kill ${go_pid:-} ${geocoder_pid:-} 2>/dev/null || true; wait 2>/dev/null || true
  docker logs $java > "${TMPDIR:-/tmp}/parity-java-$slot.log" 2>&1 || true
  docker rm -f $java >/dev/null 2>&1 || true
  for d in $db_java $db_go; do sql -c "DROP DATABASE IF EXISTS $d WITH (FORCE)"; done
  rm -rf "$work"; rmdir "$lock"
}
trap cleanup EXIT
template=$(sql -c "SELECT datname FROM pg_database WHERE datname LIKE 'gp\_schema\_%' AND datname NOT LIKE '%\_new' ORDER BY oid DESC LIMIT 1")
for d in $db_java $db_go; do sql -c "DROP DATABASE IF EXISTS $d WITH (FORCE)" -c "CREATE DATABASE $d TEMPLATE ${template:-template_postgis}"; done
openssl rand -base64 32 > "$work/ai-encryption-key.txt"; chmod -R a+rX "$work"
python3 parity/geocoder.py $port_fakes & geocoder_pid=$!
settings=(GEOPULSE_POSTGRES_USERNAME=postgres GEOPULSE_POSTGRES_PASSWORD=test GEOPULSE_GEOCODING_FALLBACK_PROVIDER=nominatim
  GEOPULSE_GEONAMES_IMPORT_ENABLED=false GEOPULSE_GEONAMES_COUNTRY_IMPORT_ENABLED=false GEOPULSE_MQTT_ENABLED=false
  GEOPULSE_OIDC_PROVIDER_FAKE_ENABLED=true GEOPULSE_OIDC_PROVIDER_FAKE_NAME=Fake GEOPULSE_OIDC_PROVIDER_FAKE_CLIENT_ID=geopulse
  GEOPULSE_OIDC_PROVIDER_FAKE_CLIENT_SECRET=secret GEOPULSE_WEATHER_ENABLED=false GEOPULSE_TIMELINE_JOB_DELAY=60m GEOPULSE_GEOCODING_DELAY_MS=0
  GEOPULSE_PROMETHEUS_ENABLED=true GEOPULSE_SETTINGS_CACHE_ENABLED=false) # some comparisons change settings in the database
docker run -d --name $java --memory 1g --link $server:db --add-host host.docker.internal:host-gateway -p 127.0.0.1:$port_java:8080 \
  -v "$work:/app/keys:ro" $(printf -- '-e %s ' "${settings[@]}") -e GEOPULSE_POSTGRES_URL=jdbc:postgresql://db:5432/$db_java \
  -e GEOPULSE_POSTGRES_HOST=db -e GEOPULSE_POSTGRES_PORT=5432 -e GEOPULSE_POSTGRES_DB=$db_java \
  -e GEOPULSE_GEOCODING_NOMINATIM_URL=http://host.docker.internal:$port_fakes \
  -e GEOPULSE_OIDC_PROVIDER_FAKE_DISCOVERY_URL=http://host.docker.internal:$port_fakes/oidc "$image" >/dev/null
go build -ldflags "-X main.version=2.6.1" -o "$work/geopulse" ./cmd/geopulse # as the Java code: it announces its release
# "backup.py" restores backups, for which the client programs of the server's version are needed
for bin in /opt/homebrew/opt/libpq@18/bin /usr/libexec/postgresql18 /usr/lib/postgresql/18/bin; do [ ! -d "$bin" ] || break; done
env "${settings[@]}" GEOPULSE_SCHEDULER_ENABLED=false GEOPULSE_EXPORT_TEMP_DIR="$work/exports" GEOPULSE_BACKUP_LOCAL_PATH="$work/backups" GEOPULSE_BACKUP_WORK_PATH="$work/backup-work" GEOPULSE_BACKUP_BINARY_DIRECTORY="$bin" PORT=$port_go GEOPULSE_POSTGRES_URL="jdbc:postgresql://$(docker port $server 5432/tcp | head -1)/$db_go" \
  GEOPULSE_GEOCODING_NOMINATIM_URL=http://127.0.0.1:$port_fakes GEOPULSE_OIDC_PROVIDER_FAKE_DISCOVERY_URL=http://127.0.0.1:$port_fakes/oidc GEOPULSE_AI_ENCRYPTION_KEY_LOCATION="file:$work/ai-encryption-key.txt" \
  "$work/geopulse" > "${TMPDIR:-/tmp}/parity-go-$slot.log" 2>&1 & go_pid=$!
for port in $port_java $port_go; do
  for _ in $(seq 120); do curl -fsS "localhost:$port/api/v1/system/health" >/dev/null 2>&1 && continue 2; sleep .5; done
  echo "the backend on port $port does not start"; docker logs $java 2>&1 | tail -5; exit 1
done
script=$1; shift
export PARITY_GO_BACKUPS="$work/backups"
python3 "parity/$script" "$@"
