package coverage_test

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// read is how many rows of a table PostgreSQL has looked at since the last call. A session that ends reports what it has done.
func (f *fixture) read(table string) int64 {
	f.t.Helper()
	conn, err := pgx.ConnectConfig(f.t.Context(), f.DB.Config().ConnConfig.Copy())
	if err != nil {
		f.t.Fatal(err)
	}
	defer conn.Close(f.t.Context())
	f.DB.Reset() // closes all others
	var rows int64
	f.Eventually("all others have ended", func() bool {
		return conn.QueryRow(f.t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`).Scan(&rows) == nil && rows == 0
	})
	if err := conn.QueryRow(f.t.Context(), `SELECT max(coalesce(t.seq_tup_read, 0)) + sum(coalesce(i.idx_tup_read, 0))::bigint FROM pg_stat_user_tables t JOIN pg_stat_user_indexes i USING (relid) WHERE t.relname = $1`, table).Scan(&rows); err != nil {
		f.t.Fatal(err)
	}
	if _, err := conn.Exec(f.t.Context(), `SELECT pg_stat_reset()`); err != nil {
		f.t.Fatal(err)
	}
	return rows
}

// However long a history is, each question reads only the part of the tables that it is about.
func TestQuestionsReadFewRows(t *testing.T) {
	f := start(t)
	f.enable()
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(30 + n * 0.0002, 50 + sin(n / 500.0) * 0.1), 4326), '2020-01-01'::timestamptz + n * interval '2 hours', 5, 'OWNTRACKS', now() FROM generate_series(1, 20000) n`, f.ID)
	f.Exec(`ANALYZE gps_points`)
	f.run()
	tiles := testkit.Value[int64](f.Backend, `SELECT count(*) FROM coverage_tiles`)
	if tiles < 1000 {
		t.Fatalf("only %d tiles", tiles)
	}
	f.read("coverage_tiles")

	few := func(what, table string, most int64, ask func()) {
		t.Helper()
		f.read(table)
		ask()
		n := f.read(table)
		t.Logf("%s: %d rows of %s", what, n, table)
		if n > most || n == 0 && most > 20 {
			t.Errorf("%s: %d rows of %s were read, want at most %d", what, n, table, most)
		}
	}
	few("a tile of the map", "coverage_tiles", tiles/10, func() { f.User.Get("/coverage/tiles/14/9557/5555?grid=20").Want(200) })
	few("cells of an area", "coverage_tiles", tiles/10, func() {
		f.User.Get("/coverage/cells?bbox=30.5,49.8,30.52,50.1&grid=20").Want(200)
	})
	few("who has new points, when nobody has", "gps_points", 20, f.run)
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at) SELECT $1, st_setsrid(st_makepoint(34.1 + n * 0.0002, 50.05), 4326), now() - interval '1 hour' + n * interval '1 minute', 5, 'OWNTRACKS', now()
		FROM generate_series(1, 10) n`, f.ID)
	few("ten new points", "gps_points", 500, f.run)
	few("months of the same tiles", "coverage_tile_months", 2000, func() {
		f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at) SELECT $1, st_setsrid(st_makepoint(30.5 + n * 0.0002, 50.05), 4326), now() - interval '30 minutes' + n * interval '1 minute', 5, 'OWNTRACKS', now()
			FROM generate_series(1, 10) n`, f.ID)
		f.run()
	})
	if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM coverage_dirty_months`); n != 0 {
		t.Errorf("%d months are left", n)
	}
	f.want("indexes", testkit.Value[string](f.Backend, `SELECT string_agg(indexname, ' ' ORDER BY indexname) FROM pg_indexes WHERE tablename IN ('coverage_tiles', 'coverage_tile_months')`),
		"idx_coverage_tile_months_tile pk_coverage_tile_months pk_coverage_tiles")
	f.want("compiling of statements, which takes longer than they do", testkit.Value[string](f.Backend, `SHOW jit`), "off")
	memory := fmt.Sprint(testkit.Value[string](f.Backend, `SELECT reset_val FROM pg_settings WHERE name = 'work_mem'`))
	f.want("memory of a session after a run", testkit.Value[string](f.Backend, `SELECT setting FROM pg_settings WHERE name = 'work_mem'`), memory)
}
