#!/usr/bin/env bash
# Compares our migrations with the real Flyway 12, which the Java backend uses: the same schema and the same history,
# each accepts a database of the other, and both can start at the same moment. Needs the test database (go test starts it).
set -euo pipefail
cd "$(dirname "$0")/.."
server=gp-go-test-postgres
address=$(docker port $server 5432/tcp | head -1)
sql() { docker exec -i $server psql -U postgres -v ON_ERROR_STOP=1 -qAt "$@"; }
flyway() { # database, command
  docker run --rm --network container:$server -v "$PWD/internal/migrate/sql:/flyway/sql/db/migration:ro" flyway/flyway:12.0.0 \
    -url="jdbc:postgresql://127.0.0.1:5432/$1" -user=postgres -password=test -locations=filesystem:/flyway/sql \
    -baselineOnMigrate=true -outOfOrder=true -ignoreMigrationPatterns= "$2" 2>&1 | grep -E 'ERROR|Success|up to date|Message|fail' || true
}
ours() { GEOPULSE_POSTGRES_URL="jdbc:postgresql://$address/$1" GEOPULSE_POSTGRES_USERNAME=postgres GEOPULSE_POSTGRES_PASSWORD=test \
  go run ./cmd/geopulse migrate; }
cleanup() { for d in flyway_theirs flyway_ours flyway_both; do sql -c "DROP DATABASE IF EXISTS $d WITH (FORCE)" 2>/dev/null; done; }
trap cleanup EXIT; cleanup
for d in flyway_theirs flyway_ours flyway_both; do sql -c "CREATE DATABASE $d TEMPLATE template_postgis"; done

echo "== each migrates an empty database"; flyway flyway_theirs migrate; ours flyway_ours 2>&1 | tail -1
echo "== each checks the database of the other"; flyway flyway_ours validate; flyway flyway_ours migrate; ours flyway_theirs
for d in flyway_theirs flyway_ours; do
  docker exec $server pg_dump -U postgres --schema-only --restrict-key=x $d > /tmp/$d.schema
  sql -d $d -c "SELECT installed_rank, version, description, type, regexp_replace(script, '.*/', ''), checksum, installed_by, success
    FROM flyway_schema_history ORDER BY 1" > /tmp/$d.history
  [ -s /tmp/$d.schema ] && [ -s /tmp/$d.history ]
done
diff /tmp/flyway_theirs.schema /tmp/flyway_ours.schema && echo "schema identical: $(wc -l < /tmp/flyway_ours.schema) lines"
diff /tmp/flyway_theirs.history /tmp/flyway_ours.history && echo "history identical: $(wc -l < /tmp/flyway_ours.history) rows"
echo "== both at the same moment"
ours flyway_both > /tmp/flyway_both.log 2>&1 & flyway flyway_both migrate; wait $!; echo "ours applied $(grep -c migrated /tmp/flyway_both.log || true)"
sql -d flyway_both -c "SELECT count(*) || ' rows, ' || count(DISTINCT version) || ' versions' FROM flyway_schema_history"
