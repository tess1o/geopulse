package system_test

import (
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/system"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// With millions of points the overview of the administrators must neither count nor read them all.
func TestOverviewOfManyPoints(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin, ben := b.Admin("root"), b.User("ben")
	points := func() (count, received any) {
		t.Helper()
		var c int64
		var r *time.Time
		if err := b.DB.QueryRow(t.Context(), `SELECT points, latest_received FROM (`+system.ActivitySQL+`) a`).Scan(&c, &r); err != nil {
			t.Fatal(err)
		}
		if r == nil {
			return c, nil
		}
		return c, r.UTC().Format(time.DateTime)
	}
	want := func(what string, least, most int64, latest any) {
		t.Helper()
		if n, r := points(); n.(int64) < least || n.(int64) > most || r != latest {
			t.Errorf("%s: %v points, the latest of %v", what, n, r)
		}
	}
	add := func(u *testkit.User, n int, from string) {
		b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, created_at) SELECT $1, 'x', st_setsrid(st_makepoint(30, 50), 4326), $3::text::timestamptz + n * interval '10 seconds', $3::text::timestamptz + n * interval '10 seconds'
			FROM generate_series(1, $2) n`, u.ID, n, from)
	}
	b.Exec(`ALTER TABLE gps_points SET (autovacuum_enabled = false)`)
	want("none", 0, 0, nil)
	add(admin, 1000, "2025-01-01T00:00Z")
	b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, created_at) VALUES ($1, 'x', st_setsrid(st_makepoint(30, 50), 4326), '2025-06-01', NULL)`, ben.ID) // nobody knows when
	want("some, which are counted", 1001, 1001, "2025-01-01 02:46:40")

	add(admin, 210_000, "2025-01-02T00:00Z")
	add(ben, 10_000, "2025-02-01T00:00Z")
	b.Exec(`ANALYZE gps_points`)
	want("many", 210_000, 232_000, "2025-02-02 03:46:40")
	add(ben, 40_000, "2025-03-01T00:00Z") // the statistics are old now, but the table is larger
	want("more", 248_000, 274_000, "2025-03-05 15:06:40")

	var plan []string
	rows, err := b.DB.Query(t.Context(), `EXPLAIN (ANALYZE, COSTS off, TIMING off, SUMMARY off) `+system.ActivitySQL)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	for _, line := range plan {
		if strings.Contains(line, "Seq Scan on gps_points") && !strings.Contains(line, "never executed") {
			t.Errorf("all points are read:\n%s", strings.Join(plan, "\n"))
		}
	}
}
