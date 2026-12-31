package generation_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// After an import PostgreSQL does not know yet how many points the user has. It must still look only at those of the period, and not at all of the user.
func TestPointsOfAPeriodAreFoundByIndex(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	known, imported := b.User("known"), b.User("imported")
	b.Exec(`ALTER TABLE gps_points SET (autovacuum_enabled = false)`)
	history := func(u *testkit.User) {
		b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, created_at) SELECT $1, 'x', st_setsrid(st_makepoint(30, 50), 4326), '2025-01-01'::timestamptz + n * interval '10 seconds', now() FROM generate_series(1, 20000) n`, u.ID)
	}
	history(known)
	b.Exec(`ANALYZE gps_points`)
	history(imported)
	from := time.Date(2025, 1, 1, 0, 10, 0, 0, time.UTC)
	tx, err := b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(t.Context(), generation.SortingOff); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(t.Context(), `EXPLAIN (ANALYZE, COSTS off, TIMING off, SUMMARY off) `+generation.BetweenSQL, pg.Args{"user": imported.ID, "from": from, "to": from.Add(10 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	text := strings.Join(plan, "\n")
	bounded := false
	for _, line := range plan {
		bounded = bounded || strings.Contains(line, "Index Cond") && strings.Contains(line, "user_id") && strings.Contains(line, `"timestamp" >=`) && strings.Contains(line, `"timestamp" <=`)
	}
	if !bounded || strings.Contains(text, "Rows Removed by Filter") {
		t.Errorf("more is read than the period:\n%s", text)
	}
}
