package coverage_test

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/coverage"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type fixture struct {
	*testkit.Backend
	*testkit.User
	t *testing.T
}

func start(t *testing.T, env ...testkit.Env) *fixture {
	t.Parallel()
	b := testkit.Start(t, env...)
	return &fixture{b, b.User("owner"), t}
}

func (f *fixture) as(name string) *fixture { return &fixture{f.Backend, f.Backend.User(name), f.t} }

func (f *fixture) want(what string, got, want any) {
	f.t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		f.t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

type point struct {
	at       time.Time
	lat, lon float64
	accuracy *float64
}

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return t
}

func (f *fixture) add(points ...point) {
	f.t.Helper()
	var times []time.Time
	var lats, lons []float64
	var accuracies []*float64
	for _, p := range points {
		times, lats, lons, accuracies = append(times, p.at), append(lats, p.lat), append(lons, p.lon), append(accuracies, p.accuracy)
	}
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(lon, lat), 4326), at, accuracy, 'OWNTRACKS', now()
		FROM unnest($2::timestamptz[], $3::float8[], $4::float8[], $5::float8[]) AS p(at, lat, lon, accuracy)`, f.ID, times, lats, lons, accuracies)
}

// history is a walk, a stay with a point at the same time as another and some inaccurate ones, a gap, a fast drive with a jump, and a walk.
func history(start string, lat, lon float64, seed int64) (points []point) {
	random := rand.New(rand.NewSource(seed))
	now, east, north := at(start), 0.0, 0.0
	add := func(seconds int, moveEast, moveNorth, off float64, accuracy *float64) {
		now, east, north = now.Add(time.Duration(seconds)*time.Second), east+moveEast, north+moveNorth
		points = append(points, point{now, lat + (north+random.NormFloat64()*off)/111_320, lon + (east+random.NormFloat64()*off)/(111_320*math.Cos(lat*math.Pi/180)), accuracy})
	}
	for i := range 120 {
		accuracy := new(5 + random.Float64()*20)
		if i%17 == 0 {
			accuracy = nil
		}
		add(10, 14+random.NormFloat64()*3, random.NormFloat64()*4, 0, accuracy)
	}
	for i := range 40 {
		add(30, 0, 0, 8, new([]float64{80, 12, 12, 12, 12, 12, 12, 12, 12}[i%9]))
	}
	add(600, 400, 0, 0, new(10.0))
	for i := range 80 {
		add(15, 250+random.NormFloat64()*30, 120+random.NormFloat64()*30, 0, new(10.0))
		if i == 40 {
			add(10, 5000, 0, 0, new(10.0))
			add(10, -5000, 0, 0, new(10.0))
		}
	}
	for range 60 {
		add(8, -10+random.NormFloat64()*3, -6+random.NormFloat64()*3, 0, new(6.0))
	}
	return points
}

// expected calculates all cells in the simplest way: every sample marks every cell around it.
const expected = `
	WITH points AS (
		SELECT timestamp, id, st_transform(coordinates, 3857) AS geom FROM gps_points WHERE user_id = $1 AND coordinates IS NOT NULL AND (accuracy IS NULL OR accuracy <= 50)
	), lines AS (
		SELECT geom, lead(geom) OVER ordered AS next, extract(epoch FROM lead(timestamp) OVER ordered - timestamp) AS seconds FROM points WINDOW ordered AS (ORDER BY timestamp, id)
	), samples AS (
		SELECT geom FROM points
		UNION ALL SELECT (st_dumppoints(st_segmentize(st_makeline(geom, next), 10))).geom FROM lines WHERE seconds > 0 AND seconds <= 300 AND st_distance(geom, next) / seconds <= 60
	)
	SELECT grid, x, y, count(*) AS count
	FROM samples CROSS JOIN unnest($2::int[]) AS grid
	CROSS JOIN LATERAL generate_series(floor((st_x(geom) - 20) / grid)::bigint, floor((st_x(geom) + 20) / grid)::bigint) AS x
	CROSS JOIN LATERAL generate_series(floor((st_y(geom) - 20) / grid)::bigint, floor((st_y(geom) + 20) / grid)::bigint) AS y
	GROUP BY 1, 2, 3`

func stored(table string) string {
	return `SELECT grid_m AS grid, (tile_x << 6) | (idx >> 6)::bigint AS x, (tile_y << 6) | (idx & 63)::bigint AS y, sum(count)::bigint AS count
		FROM ` + table + ` CROSS JOIN LATERAL unnest(cell_idx, cell_count) AS cells(idx, count) WHERE user_id = $1 AND $2::int[] IS NOT NULL GROUP BY 1, 2, 3`
}

var grids = []int{20, 50, 250, 1000, 5000, 20000, 40000}

// check compares the tiles of the months and of all time with a calculation from all points.
func (f *fixture) check(what string) (cells int) {
	f.t.Helper()
	for _, table := range []string{"coverage_tile_months", "coverage_tiles"} {
		differ := testkit.Value[int](f.Backend, `SELECT count(*) FROM (`+expected+`) e FULL JOIN (`+stored(table)+`) s USING (grid, x, y) WHERE e.count IS DISTINCT FROM s.count`, f.ID, grids)
		if differ != 0 {
			f.t.Errorf("%s: %d cells in %s are wrong", what, differ, table)
		}
	}
	cells = testkit.Value[int](f.Backend, `SELECT count(*) FROM (`+stored("coverage_tiles")+`) s WHERE grid = 20`, f.ID, grids)
	if cells == 0 {
		f.t.Errorf("%s: there are no cells to compare", what)
	}
	return cells
}

// marked are the months to be made again, and months those with tiles.
func (f *fixture) marked() string {
	return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(to_char(month, 'YYYY-MM'), ' ' ORDER BY month), '') FROM coverage_dirty_months WHERE user_id = $1`, f.ID)
}

func (f *fixture) months() string {
	return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(to_char(month, 'YYYY-MM'), ' ' ORDER BY month), '') FROM (SELECT DISTINCT month FROM coverage_tile_months WHERE user_id = $1) m`, f.ID)
}

// all is every tile in one text, to see whether something has changed.
func (f *fixture) all() string {
	return testkit.Value[string](f.Backend, `SELECT md5(coalesce((SELECT string_agg(t::text, '' ORDER BY month, grid_m, tile_x, tile_y) FROM coverage_tile_months t WHERE user_id = $1), '')
		|| coalesce((SELECT string_agg(t::text, '' ORDER BY grid_m, tile_x, tile_y) FROM coverage_tiles t WHERE user_id = $1), ''))`, f.ID)
}

// enable switches coverage on without starting a run.
func (f *fixture) enable() { f.Exec(`UPDATE users SET coverage_enabled = true WHERE id = $1`, f.ID) }

// run is the regular job.
func (f *fixture) run() {
	f.t.Helper()
	if err := f.App.Coverage.UpdateAll(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) set(on bool) M {
	f.t.Helper()
	return testkit.JSON[M](f.User.Put("/coverage/settings", M{"enabled": on}).Want(200))
}

// draw shows a status in a line: what runs or is left with months, then the last failure.
func draw(s M) string {
	text := "idle"
	if s["processing"].(bool) {
		text = "running"
	}
	for _, name := range []string{"progress", "lastFailure"} {
		p, ok := s[name].(M)
		if !ok {
			continue
		}
		if name == "lastFailure" {
			text += ", failed"
		}
		text += fmt.Sprint(" ", p["phase"])
		if left := p["monthsRemaining"]; left != nil {
			text += fmt.Sprint(" ", left)
		}
		if p["month"] != nil {
			text += " " + p["month"].(string)[:7]
		}
	}
	return text
}

// While points of a user are imported the regular job leaves them out: the import starts a run at its end.
func TestUsersWhoImportAreLeftOut(t *testing.T) {
	f := start(t)
	ben := f.as("ben")
	importing := map[string]bool{f.ID.String(): true, ben.ID.String(): true}
	f.App.Coverage.WaitFor(func(id uuid.UUID) bool { return importing[id.String()] })
	for _, u := range []*fixture{f, ben} {
		u.enable()
		u.walks()
	}
	covered := func() string { return f.months() + "/" + ben.months() }
	f.run()
	f.want("while both import", covered(), "/")
	delete(importing, ben.ID.String())
	f.run()
	f.want("while one imports", covered(), "/2026-01 2026-02 2026-03")
	delete(importing, f.ID.String())
	f.run()
	f.want("afterwards", covered(), "2026-01 2026-02 2026-03/2026-01 2026-02 2026-03")
}

func (f *fixture) status() string {
	f.t.Helper()
	return draw(testkit.JSON[M](f.User.Get("/coverage/status").Want(200)))
}

func (f *fixture) wait(status string) {
	f.t.Helper()
	f.Eventually(status, func() bool { return f.status() == status })
}

func TestCellsAreRight(t *testing.T) {
	// March and April with a segment across midnight, on both sides of the equator and of Greenwich.
	for name, c := range map[string]struct {
		lat, lon float64
		env      testkit.Env
	}{
		"north east":    {50.4501, 30.5234, nil},
		"south west":    {-33.8688, -70.6693, nil},
		"small batches": {50.4501, 30.5234, testkit.Env{"GEOPULSE_COVERAGE_PROCESSING_MONTH_CHUNK_POINTS": "37", "GEOPULSE_COVERAGE_PROCESSING_BATCH_SIZE": "37"}},
		"zero":          {0.0001, 0.0001, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t, c.env)
			points := history("2026-03-31T23:45:00Z", c.lat, c.lon, 1)
			f.enable()
			f.add(points[:100]...)
			f.run()
			f.check("complete build")
			f.want("months", f.months(), "2026-03 2026-04")
			f.add(points[100:]...)
			f.want("new points mark nothing", f.marked(), "")
			f.run()
			f.check("new points")
			f.want("status", f.status(), "idle")
			before := f.all()
			f.run()
			f.want("nothing new", f.all(), before)
		})
	}
}

func TestOnlyChangedMonths(t *testing.T) {
	f := start(t)
	f.enable()
	f.add(history("2026-02-10T08:00:00Z", 50.4501, 30.5234, 5)...)
	f.add(history("2026-03-31T23:45:00Z", 50.4501, 30.5234, 6)...)
	f.run()
	february := func() int64 {
		return testkit.Value[int64](f.Backend, `SELECT max(xmin::text::bigint) FROM coverage_tile_months WHERE user_id = $1 AND month = '2026-02-01'`, f.ID)
	}
	version := february()
	f.Exec(`DELETE FROM gps_points WHERE id IN ((SELECT id FROM gps_points WHERE user_id = $1 AND timestamp < '2026-04-01' ORDER BY timestamp DESC LIMIT 1), (SELECT id FROM gps_points WHERE user_id = $1 AND timestamp > '2026-04-01 00:06' ORDER BY timestamp LIMIT 1))`, f.ID)
	f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 0.001, 0.001) WHERE id = (SELECT id FROM gps_points WHERE user_id = $1 AND timestamp > '2026-03-31 23:50' ORDER BY timestamp LIMIT 1)`, f.ID)
	f.want("marked", f.marked(), "2026-03 2026-04 2026-05")
	f.run()
	f.check("edited")
	f.want("February was not touched", february(), version)

	f.add(history("2026-01-05T08:00:00Z", 50.46, 30.53, 7)...)
	f.want("an old recording", f.marked(), "2026-01 2026-02")
	f.run()
	f.check("old recording")

	f.Exec(`DELETE FROM gps_points WHERE user_id = $1 AND timestamp < '2026-02-01'`, f.ID)
	f.run()
	f.want("a month without points", f.months(), "2026-02 2026-03 2026-04")
	f.check("month deleted")

	// Points at the cursor: the last one goes, others come, and some change sides.
	f.Exec(`DELETE FROM gps_points WHERE id = (SELECT id FROM gps_points WHERE user_id = $1 ORDER BY timestamp DESC, id DESC LIMIT 1)`, f.ID)
	f.add(history("2026-04-01T10:00:00Z", 50.46, 30.53, 13)...)
	f.Exec(`UPDATE gps_points SET timestamp = '2026-05-06T12:00:00Z' WHERE id = (SELECT id FROM gps_points WHERE user_id = $1 ORDER BY timestamp, id LIMIT 1)`, f.ID)
	f.Exec(`UPDATE gps_points SET timestamp = '2026-02-10T07:30:00Z' WHERE id = (SELECT id FROM gps_points WHERE user_id = $1 AND timestamp > '2026-04-01T10:30:00Z' ORDER BY timestamp, id LIMIT 1)`, f.ID)
	f.run()
	f.check("around the cursor")

	f.Exec(`DELETE FROM gps_points WHERE user_id = $1`, f.ID)
	f.run()
	f.want("without points", f.months()+f.status(), "idle")
	f.want("tiles", testkit.Value[int](f.Backend, `SELECT count(*) FROM coverage_tiles`), 0)
}

func TestManyChangedMonths(t *testing.T) {
	f := start(t)
	f.enable()
	for month := range 14 {
		f.add(history(at("2025-01-10T08:00:00Z").AddDate(0, month, 0).Format(time.RFC3339), 50.45+float64(month)*0.01, 30.52, int64(month))...)
	}
	f.run()
	f.Exec(`DELETE FROM gps_points WHERE id IN (SELECT DISTINCT ON (date_trunc('month', timestamp)) id FROM gps_points WHERE user_id = $1 ORDER BY date_trunc('month', timestamp), timestamp)`, f.ID)
	release := f.hold("coverage_tile_months", "NEW.month = '2025-01-01'")
	f.set(true)
	f.wait("running REBUILDING 15 2025-01")
	f.want("the tiles of all time are made at the end", testkit.Value[bool](f.Backend, `SELECT rollup_rebuild_needed FROM coverage_state WHERE user_id = $1`, f.ID), true)
	f.User.Get("/coverage/summary").WantProblem(409, "COVERAGE_REBUILDING")
	release()
	f.wait("idle")
	f.check("many months")
}

// A line of exactly 300 seconds counts, one of 301 does not, also when the first of a month ends it.
func TestLongestGap(t *testing.T) {
	f := start(t)
	f.enable()
	add := func(when string, east float64) { f.add(point{at(when), 50.45, 30.52 + east/70_900, new(5.0)}) }
	for i := range 16 {
		add(at("2026-01-31T23:50:00Z").Add(time.Duration(30*i)*time.Second).Format(time.RFC3339), float64(20*i))
	}
	add("2026-02-01T00:02:30Z", 350)
	add("2026-02-01T00:07:31Z", 380)
	add("2026-02-01T00:08:00Z", 400)
	f.run()
	f.want("months", f.months(), "2026-01 2026-02")
	f.check("at the limit")
	f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 0, 0.0003) WHERE timestamp = '2026-01-31T23:57:30Z'`)
	f.run()
	f.check("moved")
	f.Exec(`DELETE FROM gps_points WHERE timestamp = '2026-02-01T00:02:30Z'`)
	f.run()
	f.check("deleted")
}

func TestRecalculation(t *testing.T) {
	f := start(t)
	f.add(history("2026-03-31T23:45:00Z", 50.4501, 30.5234, 11)...)
	f.User.Post("/coverage/recalculations", nil).WantProblem(403, "COVERAGE_DISABLED")
	f.set(true)
	f.wait("idle")
	cells := f.check("switched on")
	summary := testkit.JSON[M](f.User.Get("/coverage/summary?grid=20").Want(200))
	f.want("summary", fmt.Sprint(summary["totalCells"], " ", summary["areaSquareKm"]), fmt.Sprint(cells, " ", float64(cells)*400/1e6))
	f.Exec(`DELETE FROM coverage_tile_months WHERE month = '2026-04-01'`)
	f.Exec(`DELETE FROM coverage_tiles`)
	f.User.Post("/coverage/recalculations", nil).Want(200)
	f.wait("idle")
	f.check("recalculated")
}

// What the triggers of the database mark, for a user whose points up to March 15 are processed.
func TestMarking(t *testing.T) {
	f := start(t)
	f.Exec(`INSERT INTO coverage_state (user_id, tracking, last_processed, last_processed_point_id) VALUES ($1, true, '2026-03-15T00:00:00Z', 9223372036854775807)`, f.ID)
	id := func() int64 {
		return testkit.Value[int64](f.Backend, `SELECT id FROM gps_points WHERE user_id = $1 ORDER BY id DESC LIMIT 1`, f.ID)
	}
	add := func(when string, accuracy float64) int64 {
		f.add(point{at(when), 50, 30, &accuracy})
		return id()
	}
	marks := func(what, want string) {
		t.Helper()
		f.want(what, f.marked(), want)
		f.Exec(`DELETE FROM coverage_dirty_months`)
	}
	late := add("2026-03-20T00:00:00Z", 5)
	marks("after the cursor", "")
	first := add("2026-01-10T00:00:00Z", 5)
	marks("before the cursor", "2026-01 2026-02")
	add("2026-01-12T00:00:00Z", 80)
	marks("inaccurate", "")
	f.Exec(`UPDATE gps_points SET battery = 50, velocity = 3 WHERE id = $1`, first)
	marks("telemetry", "")
	f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 0.001, 0) WHERE id = $1`, first)
	marks("moved", "2026-01 2026-02")
	f.Exec(`UPDATE gps_points SET accuracy = 80 WHERE id = $1`, first)
	marks("inaccurate now", "2026-01 2026-02")
	f.Exec(`UPDATE gps_points SET accuracy = 5 WHERE id = $1`, first)
	marks("accurate again", "2026-01 2026-02")
	f.Exec(`UPDATE gps_points SET timestamp = '2026-03-01T10:00:00Z' WHERE id = $1`, first)
	marks("another month", "2026-01 2026-02 2026-03 2026-04")
	f.Exec(`UPDATE gps_points SET timestamp = '2026-02-10T00:00:00Z' WHERE id = $1`, late)
	marks("moved before the cursor", "2026-02 2026-03")
	f.Exec(`UPDATE gps_points SET timestamp = '2026-03-25T00:00:00Z' WHERE id = $1`, late)
	marks("moved after the cursor", "2026-02 2026-03")
	f.Exec(`DELETE FROM gps_points WHERE id = $1`, late)
	marks("deleted after the cursor", "")
	f.Exec(`DELETE FROM gps_points WHERE id = $1`, first)
	marks("deleted before the cursor", "2026-03 2026-04")

	never := f.as("never")
	never.add(point{at("2026-01-10T00:00:00Z"), 50, 30, nil})
	never.want("without coverage", never.marked(), "")
}

func TestPendingUsers(t *testing.T) {
	f := start(t)
	users := map[string]*fixture{}
	for _, name := range []string{"new point", "up to date", "marked", "requested", "outdated", "never built", "off", "inactive", "busy", "only inaccurate"} {
		u := f.as(name)
		users[name] = u
		u.enable()
		u.add(point{at("2026-01-10T00:00:00Z"), 50, 30, new(5.0)})
		u.run()
	}
	users["new point"].add(point{at("2026-01-11T00:00:00Z"), 50, 30, new(5.0)})
	users["only inaccurate"].add(point{at("2026-01-11T00:00:00Z"), 50, 30, new(500.0)})
	users["marked"].Exec(`DELETE FROM gps_points WHERE user_id = $1`, users["marked"].ID)
	for name, sql := range map[string]string{
		"requested":   `UPDATE coverage_state SET full_build_requested = true WHERE user_id = $1`,
		"outdated":    `UPDATE coverage_state SET rollup_rebuild_needed = true WHERE user_id = $1`,
		"never built": `DELETE FROM coverage_state WHERE user_id = $1`,
		"off":         `UPDATE users SET coverage_enabled = false WHERE id = $1`,
		"inactive":    `UPDATE users SET is_active = false WHERE id = $1`,
		"busy":        `UPDATE coverage_state SET processing = true WHERE user_id = $1`,
	} {
		f.Exec(sql, users[name].ID)
	}
	for _, name := range []string{"off", "inactive", "busy"} {
		users[name].add(point{at("2026-01-11T00:00:00Z"), 50, 30, new(5.0)})
	}
	f.Exec(`UPDATE coverage_state SET updated_at = '2000-01-01'`)
	f.run()
	f.want("who was processed", testkit.Value[string](f.Backend, `SELECT string_agg(full_name, ', ' ORDER BY full_name) FROM users u JOIN coverage_state c ON c.user_id = u.id WHERE c.updated_at > '2000-01-02'`),
		"marked, never built, new point, outdated, requested")
}

// hold lets inserts into a table wait until release is called.
func (f *fixture) hold(table, condition string) (release func()) {
	f.t.Helper()
	f.Exec(`CREATE OR REPLACE FUNCTION wait_here() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN PERFORM pg_advisory_xact_lock_shared(4711); RETURN NEW; END'`)
	f.Exec(fmt.Sprintf(`CREATE TRIGGER wait_here BEFORE INSERT ON %s FOR EACH ROW WHEN (NEW.user_id = '%s' AND %s) EXECUTE FUNCTION wait_here()`, table, f.ID, condition))
	tx, err := f.DB.Begin(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `SELECT pg_advisory_xact_lock(4711)`); err != nil {
		f.t.Fatal(err)
	}
	released := false
	release = func() {
		if !released {
			released = true
			_ = tx.Rollback(context.Background())
		}
	}
	f.t.Cleanup(release)
	return release
}

// reached waits until somebody waits in hold.
func (f *fixture) reached() {
	f.t.Helper()
	f.Eventually("the run waits", func() bool {
		return testkit.Value[bool](f.Backend, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND objid = 4711 AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`)
	})
}

// broken lets inserts into a table fail until repair is called.
func (f *fixture) broken(table, condition string) (repair func()) {
	f.t.Helper()
	f.Exec(`CREATE OR REPLACE FUNCTION fail_here() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''broken by the test''; END'`)
	f.Exec(fmt.Sprintf(`CREATE TRIGGER fail_here BEFORE INSERT ON %s FOR EACH ROW WHEN (NEW.user_id = '%s' AND %s) EXECUTE FUNCTION fail_here()`, table, f.ID, condition))
	return func() { f.Exec(`DROP TRIGGER fail_here ON ` + table) }
}

// walks are short walks in January, February and March.
func (f *fixture) walks() {
	f.t.Helper()
	for i, day := range []string{"2026-01-10T10:00:00Z", "2026-02-10T10:00:00Z", "2026-03-10T10:00:00Z"} {
		for j := range 20 {
			f.add(point{at(day).Add(time.Duration(20*j) * time.Second), 50.45 + float64(i)*0.01, 30.52 + float64(j)*0.0003, new(5.0)})
		}
	}
}

func (f *fixture) more() {
	f.t.Helper()
	for i := range 3 {
		f.add(point{at("2026-03-10T10:06:40Z").Add(time.Duration(20*i) * time.Second), 50.47, 30.526 + float64(i)*0.0003, new(5.0)})
	}
}

func TestFailures(t *testing.T) {
	f := start(t)
	f.walks()
	repair := f.broken("coverage_tile_months", "NEW.month = '2026-02-01'")
	f.set(true)
	f.wait("idle REBUILDING 2, failed REBUILDING 2026-02")
	f.want("what is done stays", f.months(), "2026-01")
	f.want("what is left", f.marked(), "2026-02 2026-03")
	repair()
	f.want("it does not try again by itself", f.status(), "idle REBUILDING 2, failed REBUILDING 2026-02")
	f.set(true)
	f.wait("idle")
	f.check("repaired")

	before, revision := f.all(), testkit.Value[int](f.Backend, `SELECT revision FROM coverage_state`)
	f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 0.001, 0) WHERE timestamp = '2026-02-10T10:02:00Z'`)
	repair = f.broken("coverage_tile_months", "NEW.month = '2026-02-01' AND NEW.grid_m = 1000") // the first pass is done by then
	f.run()
	f.want("a month", f.status(), "idle REBUILDING 2, failed REBUILDING 2026-02")
	f.want("the month is as it was", f.all(), before)
	f.want("revision", testkit.Value[int](f.Backend, `SELECT revision FROM coverage_state`), revision)
	repair()
	f.run()
	f.check("month repaired")

	f.more()
	before = f.all()
	repair = f.broken("coverage_tile_months", "NEW.grid_m = 1000")
	f.run()
	f.want("new points", f.status(), "idle, failed APPENDING")
	f.want("the tiles are as they were", f.all(), before)
	repair()
	f.run()
	f.check("new points repaired")

	before = testkit.Value[string](f.Backend, `SELECT md5(string_agg(t::text, '' ORDER BY grid_m, tile_x, tile_y)) FROM coverage_tiles t`)
	repair = f.broken("coverage_tiles", "true")
	f.User.Post("/coverage/recalculations", nil).Want(200)
	f.wait("idle UPDATING_MAP 0, failed UPDATING_MAP")
	f.want("the map is as it was", testkit.Value[string](f.Backend, `SELECT md5(string_agg(t::text, '' ORDER BY grid_m, tile_x, tile_y)) FROM coverage_tiles t`), before)
	repair()
	f.run()
	f.wait("idle")
	f.check("map repaired")
}

func TestSwitchingOffWhileItRuns(t *testing.T) {
	for name, c := range map[string]struct{ table, condition, running, stopped, months string }{
		"planning":     {"coverage_dirty_months", "true", "running PLANNING 0", "idle REBUILDING 3", ""},
		"a month":      {"coverage_tile_months", "NEW.month = '2026-01-01'", "running REBUILDING 3 2026-01", "idle REBUILDING 2", "2026-01"},
		"new points":   {"coverage_tile_months", "NEW.month = '2026-03-01'", "running APPENDING 0", "idle", "2026-01 2026-02 2026-03"},
		"updating map": {"coverage_tiles", "true", "running UPDATING_MAP 0", "idle", "2026-01 2026-02 2026-03"},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.walks()
			if name == "new points" {
				f.set(true)
				f.wait("idle")
				f.more()
			}
			release := f.hold(c.table, c.condition)
			f.set(true)
			f.reached()
			f.want("while it runs", f.status(), c.running)
			f.want("off", draw(f.set(false)), c.running)
			release()
			f.wait(c.stopped)
			f.want("done", f.months(), c.months)
			f.User.Get("/coverage/summary").WantProblem(403, "COVERAGE_DISABLED")
			f.set(true)
			f.wait("idle")
			f.check("on again")
		})
	}
}

func TestSwitchingOnAgainWhileItStops(t *testing.T) {
	f := start(t)
	f.walks()
	release := f.hold("coverage_tile_months", "NEW.month = '2026-01-01'")
	f.set(true)
	f.reached()
	f.set(false)
	f.set(true)
	release()
	f.wait("idle")
	f.check("it went on")
}

func TestChangesWhileItRuns(t *testing.T) {
	f := start(t)
	f.walks()
	release := f.hold("coverage_tile_months", "NEW.month = '2026-01-01'")
	f.set(true)
	f.reached()
	f.add(point{at("2026-01-10T10:05:30Z"), 50.45, 30.53, new(5.0)}) // in the month that is being made
	f.more()
	release()
	f.wait("idle")
	f.want("marked", f.marked(), "")
	f.run()
	f.check("with the changes")
}

func TestWaitingForASlot(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_COVERAGE_PROCESSING_MAX_CONCURRENT_TASKS": "1"})
	other := f.as("other")
	f.walks()
	other.walks()
	release := f.hold("coverage_tile_months", "NEW.month = '2026-01-01'")
	f.set(true)
	f.reached()
	other.set(true)
	other.wait("running WAITING 0")
	release()
	f.wait("idle")
	other.wait("idle")
	other.check("after waiting")
}

func TestRestart(t *testing.T) {
	f := start(t)
	f.walks()
	f.enable()
	f.run()
	f.Exec(`UPDATE coverage_state SET processing = true, processing_started_at = now(), processing_token = gen_random_uuid(), progress_phase = 'REBUILDING', progress_month = '2026-02-01'`)
	f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 0.001, 0) WHERE timestamp = '2026-02-10T10:02:00Z'`)
	f.want("as the server left it", f.status(), "running REBUILDING 2 2026-02")
	f.run()
	f.want("the job leaves it alone", f.status(), "running REBUILDING 2 2026-02")
	if err := f.App.Coverage.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.want("recovered", f.status(), "idle REBUILDING 2")
	f.run()
	f.want("continued", f.status(), "idle")
	f.check("continued")
}

// A run that has lost its token, as when the user is being deleted, changes nothing any more.
func TestLosingTheToken(t *testing.T) {
	f := start(t)
	f.walks()
	release := f.hold("coverage_tile_months", "NEW.month = '2026-02-01'")
	f.set(true)
	f.reached()
	f.Exec(`UPDATE coverage_state SET processing_token = NULL`)
	release()
	f.Eventually("the run ends", func() bool {
		return !testkit.Value[bool](f.Backend, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND state <> 'idle' AND pid <> pg_backend_pid())`)
	})
	f.want("months", f.months(), "2026-01")
	f.want("left", f.marked(), "2026-02 2026-03")
}

// Changing points in the app starts a run.
func TestEditingPoints(t *testing.T) {
	f := start(t)
	f.walks()
	id := func(when string) int64 {
		return testkit.Value[int64](f.Backend, `SELECT id FROM gps_points WHERE timestamp = $1::text::timestamptz`, when)
	}
	edit := func(when string, lat float64) M {
		return testkit.JSON[M](f.User.Put(fmt.Sprint("/gps/points/", id(when)), M{"coordinates": M{"lat": lat, "lng": 30.53}, "velocity": 1, "accuracy": 5}).Want(200))
	}
	f.want("without coverage", edit("2026-01-10T10:02:00Z", 50.45)["coverageRebuildScheduled"], false)
	f.set(true)
	f.wait("idle")
	f.want("with coverage", edit("2026-01-10T10:02:00Z", 50.46)["coverageRebuildScheduled"], true)
	f.wait("idle")
	f.want("marked", f.marked(), "")
	f.check("moved")
	f.want("deleted", testkit.JSON[M](f.User.Delete(fmt.Sprint("/gps/points/", id("2026-02-10T10:02:00Z"))).Want(200))["coverageRebuildScheduled"], true)
	f.wait("idle")
	f.check("deleted")
	f.set(false)
	f.User.Delete(fmt.Sprint("/gps/points/", id("2026-03-10T10:02:00Z"))).Want(200)
	f.want("marked while it is off", f.marked(), "2026-03 2026-04")
	f.set(true)
	f.wait("idle")
	f.check("on again")
	f.User.Post("/gps/points/bulk", M{"gpsPointIds": []any{id("2026-01-10T10:03:00Z"), id("2026-02-10T10:03:00Z")}}).Want(200)
	f.wait("idle")
	f.want("several", f.marked(), "")
	f.check("several deleted")
	f.User.Delete("/gps/points").Want(204)
	f.wait("idle")
	f.want("everything deleted", testkit.Value[int](f.Backend, `SELECT (SELECT count(*) FROM coverage_tiles) + (SELECT count(*) FROM coverage_tile_months)`), 0)
}

func TestReading(t *testing.T) {
	f := start(t)
	for _, path := range []string{"/coverage/cells?bbox=1,1,2,2", "/coverage/tiles/12/1206/1540?grid=1000", "/coverage/summary"} {
		f.User.Get(path).WantProblem(403, "COVERAGE_DISABLED")
		f.Anonymous().Get(path).Want(401)
	}
	f.want("off", testkit.JSON[M](f.User.Get("/coverage/status").Want(200)), M{"userEnabled": false, "processing": false, "hasCells": false, "lastProcessed": nil, "processingStartedAt": nil, "progress": nil, "revision": 0, "rebuilding": false, "lastFailure": nil})
	for _, body := range []any{nil, M{}, M{"enabled": nil}} {
		f.User.Put("/coverage/settings", body).WantProblem(400, "COVERAGE_ENABLED_REQUIRED")
	}
	f.enable()
	f.Exec(`INSERT INTO coverage_state (user_id, tracking) VALUES ($1, true)`, f.ID)
	f.Exec(`INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count) VALUES ($1, 1000, -129, 77, '{1192,1193,1256,1768,2408}', '{3,1,7,2,5}'), ($1, 1000, 0, 0, '{0}', '{9}'), ($1, 50, -2575, 1552, '{3043}', '{2}')`, f.ID)
	const newYork = "bbox=-74.1,40.6,-73.9,40.8"
	get := func(path string) string {
		a := testkit.JSON[M](f.User.Get("/coverage/" + path).Want(200))
		return fmt.Sprint(a["gridMeters"], " ", a["truncated"], " ", a["cells"])
	}
	f.want("cells", get("cells?grid=1000&"+newYork), "1000 false [[-8238 4968 3] [-8238 4969 1] [-8237 4968 7] [-8229 4968 2]]")
	f.want("corners the other way round", get("cells?grid=1000&bbox=-73.9,40.8,-74.1,40.6"), "1000 false [[-8238 4968 3] [-8238 4969 1] [-8237 4968 7] [-8229 4968 2]]")
	f.want("limit", get("cells?grid=1000&limit=2&"+newYork), "1000 true [[-8238 4968 3] [-8238 4969 1]]")
	f.want("exactly the limit", get("cells?grid=1000&limit=4&" + newYork)[:10], "1000 false")
	f.want("the usual grid", get("cells?" + newYork)[:9], "50 false ")
	f.want("the whole world", get("cells?grid=1000&bbox=-180,-90,180,90")[:12], "1000 false [")
	f.want("a tile has the cells it touches", get("tiles/12/1206/1540?grid=1000"), "1000 <nil> [[-8238 4968 3] [-8238 4969 1] [-8237 4968 7] [-8229 4968 2]]")
	f.want("so has the next one", get("tiles/12/1207/1540?grid=1000"), "1000 <nil> [[-8229 4968 2] [-8219 4968 5]]")
	f.want("the world on the coarsest grid", get("tiles/0/0/0?grid=40000"), "40000 <nil> []")
	for path, code := range map[string]string{
		"cells": "INVALID_BOUNDING_BOX", "cells?bbox=-74.1,40.6,-73.9": "INVALID_BOUNDING_BOX", "cells?bbox=-74.1,40.6,-73.9,nope": "INVALID_BOUNDING_BOX", "cells?bbox=-181,40.6,-73.9,40.8": "INVALID_BOUNDING_BOX",
		"cells?bbox=1,NaN,2,2": "INVALID_BOUNDING_BOX", "cells?grid=999&" + newYork: "UNSUPPORTED_COVERAGE_GRID", "summary?grid=999": "UNSUPPORTED_COVERAGE_GRID", "cells?limit=0&" + newYork: "VALIDATION_FAILED",
		"tiles/12/1206/1540": "UNSUPPORTED_COVERAGE_GRID", "tiles/12/1206/1540?grid=30": "UNSUPPORTED_COVERAGE_GRID", "tiles/11/603/770?grid=20": "INVALID_COVERAGE_TILE", "tiles/12/4096/0?grid=1000": "INVALID_COVERAGE_TILE",
		"tiles/25/0/0?grid=1000": "INVALID_COVERAGE_TILE", "tiles/3/-1/0?grid=40000": "INVALID_COVERAGE_TILE",
	} {
		f.User.Get("/coverage/"+path).WantProblem(400, code)
	}
	f.Exec(`UPDATE coverage_state SET full_build_requested = true, revision = 3`)
	f.want("requested", f.status(), "idle PLANNING 0")
	f.User.Get("/coverage/summary").WantProblem(409, "COVERAGE_REBUILDING")
	f.want("the map stays", get("tiles/12/1207/1540?grid=1000"), "1000 <nil> [[-8229 4968 2] [-8219 4968 5]]")
}

// Issue #553: a batch must not need more temporary files than the finest grid did when each grid had a statement of its own.
func TestTemporaryFiles(t *testing.T) {
	f := start(t)
	f.enable()
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(30 + n * 0.0002 + sin(n) * 0.0001, 50 + sin(n / 500.0) * 0.1), 4326), '2026-01-01'::timestamptz + n * interval '10 seconds', 5, 'OWNTRACKS', now() FROM generate_series(1, 20000) n`, f.ID)
	f.Exec(`ANALYZE gps_points`)
	written := func(workMem, sql string, args ...any) (blocks int64) {
		tx, err := f.DB.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(t.Context(), `SELECT set_config('work_mem', $1, true)`, workMem); err != nil {
			t.Fatal(err)
		}
		rows, _ := tx.Query(t.Context(), "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(lines, "\n"), "CTE samples") {
			t.Error("the samples are stored")
		}
		for _, line := range lines { // the first one is about the whole statement
			if _, temp, ok := strings.Cut(line, "temp "); ok && strings.Contains(line, "Buffers:") {
				for _, field := range strings.Fields(temp) {
					_, _ = fmt.Sscanf(field, "written=%d", &blocks)
				}
				return blocks
			}
		}
		return 0
	}
	last := testkit.Value[time.Time](f.Backend, `SELECT max(timestamp) FROM gps_points`)
	lastID := testkit.Value[int64](f.Backend, `SELECT id FROM gps_points ORDER BY timestamp DESC LIMIT 1`)
	for _, workMem := range []string{"1MB", "3MB"} {
		most := written(workMem, expected, f.ID, []int{20})
		if most == 0 {
			t.Fatalf("with %s nothing is written to compare with", workMem)
		}
		for i, pass := range coverage.Passes {
			if blocks := written(workMem, pass, pgx.NamedArgs{"user": f.ID, "after": nil, "afterID": nil, "last": last, "lastID": lastID}); blocks > most {
				t.Errorf("pass %d with %s writes %d blocks, more than %d", i, workMem, blocks, most)
			}
		}
	}
}
