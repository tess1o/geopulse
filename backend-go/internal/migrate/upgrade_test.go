package migrate

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pgtest"
)

// Corrections had other tables before. These tests bring databases of old versions up to date that have rows no backend can read, and look at what is left.

type old struct {
	*pgx.Conn
	t *testing.T
}

// databaseOf returns a database as a certain version has left it, with one user.
func databaseOf(t *testing.T, text string) *old {
	t.Helper()
	t.Parallel()
	db := &old{open(t, pgtest.Empty(t)), t}
	db.exec(`SET TIME ZONE 'UTC'`)
	if err := db.to(text); err != nil {
		t.Fatal(err)
	}
	// Whatever a user must have in that version
	db.exec(`DO $$ DECLARE names text; contents text; BEGIN
		SELECT string_agg(quote_ident(column_name), ', '), string_agg(CASE WHEN column_name = 'id' THEN quote_literal(` + user + `) WHEN data_type = 'boolean' THEN 'false' WHEN data_type LIKE 'timestamp%' THEN 'now()'
			WHEN data_type LIKE 'json%' THEN quote_literal('{}') WHEN data_type LIKE '%int%' THEN '0' ELSE quote_literal('x') END, ', ') INTO names, contents
		FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'users' AND is_nullable = 'NO' AND (column_default IS NULL OR column_name = 'id');
		EXECUTE 'INSERT INTO users (' || names || ') VALUES (' || contents || ')'; END $$`)
	return db
}

// to applies the migrations up to a version, without some that did not exist at that time.
func (db *old) to(text string, without ...string) error {
	last, err := parseVersion(text)
	if err != nil {
		return err
	}
	all, err := load(files())
	if err != nil {
		return err
	}
	return run(db.t.Context(), db.Conn, slices.DeleteFunc(all, func(m *migration) bool { return m.version.compare(last) > 0 || slices.Contains(without, m.file) }))
}

func (db *old) exec(sql string) {
	db.t.Helper()
	if _, err := db.Exec(db.t.Context(), sql); err != nil {
		db.t.Fatalf("%v\n%s", err, sql)
	}
}

func (db *old) upgrade() {
	db.t.Helper()
	all, err := load(files())
	if err == nil {
		err = run(db.t.Context(), db.Conn, all)
	}
	if err != nil {
		db.t.Fatalf("the upgrade has failed: %v", err)
	}
	// What the backend needs to read a correction
	db.want(`SELECT count(*) FILTER (WHERE group_id IS NULL OR payload_version <> 1 OR jsonb_typeof(payload) <> 'object' OR before_values IS NOT NULL AND jsonb_typeof(before_values) <> 'object') FROM timeline_edits`, "0")
	// A visit name may be a number and the type of a stay unknown: the backend reads both, see TestOddCorrectionsOfOldVersions in package correction.
	for field, kind := range map[string]string{"movementType": "string", "latitude": "number", "longitude": "number", "waypoints": "array", "locationName": "string"} {
		db.want(`SELECT count(*) FROM timeline_edits WHERE jsonb_typeof(payload->'`+field+`') NOT IN ('`+kind+`', 'null')`, "0")
	}
	db.want(`SELECT count(*) FROM timeline_edits WHERE kind <> 'FORCE_STAY' AND payload->>'movementType' NOT IN ('WALK', 'BICYCLE', 'RUNNING', 'CAR', 'TRAIN', 'FLIGHT', 'BOAT', 'UNKNOWN')`, "0")
	db.want(`SELECT count(*) FROM pg_tables WHERE tablename LIKE 'timeline%overrides' OR tablename = 'timeline_edit_applications'`, "0")
}

func (db *old) want(query, want string) {
	db.t.Helper()
	var got string
	if err := db.QueryRow(db.t.Context(), `SELECT coalesce((`+query+`)::text, '')`).Scan(&got); err != nil || got != want {
		db.t.Errorf("%s\ngot %s, want %s, %v", query, got, want, err)
	}
}

const (
	user = `'00000000-0000-0000-0000-000000000001'`
	ends = `1000, 49.8, 24.0, 49.8, 24.2`
)

func day(clock string) string { return `'2026-09-15T` + clock + `:00Z'` }

func (db *old) split(more, moreValue, from, to, trip string, seconds int64, movement string) {
	db.exec(fmt.Sprintf(`INSERT INTO timeline_trip_stay_split_overrides (user_id, stay_start_time, stay_end_time, anchor_timestamp, stay_latitude, stay_longitude, stay_location_name,
		source_trip_timestamp, source_trip_duration_seconds, source_distance_meters, source_start_latitude, source_start_longitude, source_end_latitude, source_end_longitude, source_trip_movement_type%s)
		VALUES (%s, %s, %s, %s, 49.8, 24.1, 'Split stop', %s, %d, %s, %s%s)`, more, user, day(from), day(to), day(from), day(trip), seconds, ends, movement, moreValue))
}

func (db *old) movement(start string, seconds int64, kind string) {
	db.exec(fmt.Sprintf(`INSERT INTO timeline_trip_movement_overrides (user_id, movement_type, source_trip_timestamp, source_trip_duration_seconds, source_distance_meters,
		source_start_latitude, source_start_longitude, source_end_latitude, source_end_longitude) VALUES (%s, '%s', %s, %d, %s)`, user, kind, day(start), seconds, ends))
}

func (db *old) rest() {
	const forever = 9_000_000_000_000_000
	db.movement("16:00", 3600, "TRAIN")
	db.movement("17:00", 0, "TRAIN")
	db.movement("17:30", -60, "TRAIN")
	db.movement("18:00", forever, "BOAT")
	db.movement("20:00", 3600, "SPACESHIP")
	db.exec(`INSERT INTO timeline_data_gap_stay_overrides (user_id, location_strategy, source_gap_start_time, source_gap_end_time, source_gap_duration_seconds, source_before_latitude, source_before_longitude,
		source_after_latitude, source_after_longitude) VALUES (` + user + `, 'LATEST_POINT', ` + day("22:00") + `, ` + day("22:30") + `, 1800, 49.8, 24.1, 49.8, 24.2)`)
	for _, name := range [][3]string{{"20:30", "21:00", "Legacy name"}, {"21:00", "21:30", "   "}} {
		db.exec(fmt.Sprintf(`INSERT INTO timeline_stay_name_overrides (user_id, stay_start_time, stay_end_time, location_name) VALUES (%s, %s, %s, '%s')`, user, day(name[0]), day(name[1]), name[2]))
	}
}

func TestUpgradeFromAVersionWithBothKindsOfCorrections(t *testing.T) {
	db := databaseOf(t, "36.88.0")
	for i, e := range [][6]string{
		{"FORCE_STAY", "08:20", "08:30", `{"latitude":49.8,"longitude":24.1,"locationName":"Valid","locationNameCustom":null,"movementType":null}`, "", "ACTIVE"},
		{"SET_TIMES", "09:00", "10:00", `{"start":"2026-09-15T09:05:00Z","end":"2026-09-15T10:00:00Z"}`, `{"type":"STAY","start":"2026-09-15T09:00:00Z","end":"2026-09-15T10:00:00Z","prerequisiteSequences":[1]}`, "ACTIVE"},
		{"SET_TIMES", "10:00", "11:00", `{"start":"yesterday","end":"2026-09-15T11:00:00Z"}`, "", "ACTIVE"},
		{"REMOVE_EVENT", "11:00", "11:30", `{"resolution":"NUKE"}`, "", "ACTIVE"},
		{"REMOVE_EVENT", "11:30", "12:00", `{"resolution":"GAP"}`, `{"type":"WHATEVER","prerequisiteSequences":"x","start":"bad","latitude":{"a":1},"visitName":"kept"}`, "ACTIVE"},
		{"SET_MOVEMENT_TYPE", "12:00", "12:30", `{"movementType":"SPACESHIP"}`, "", "ACTIVE"},
		{"SET_VISIT_NAME", "12:30", "13:00", `{"visitName":123}`, "", "ACTIVE"},
		{"MERGE", "13:00", "13:30", `{"direction":"SIDEWAYS"}`, "", "ACTIVE"},
		{"FORCE_TRIP", "13:30", "14:00", `{"movementType":"WALK","waypoints":[{"latitude":"abc","longitude":24.1}],"activityCorrection":true}`, "", "ACTIVE"},
		{"FORCE_TRIP", "14:00", "14:30", `{"movementType":"WALK","startLatitude":49.8,"startLongitude":24.0,"endLatitude":49.8,"endLongitude":24.2,"waypoints":[{"latitude":49.8,"longitude":24.0},{"latitude":49.8,"longitude":24.2}],"activityCorrection":true}`, "", "ACTIVE"},
		{"SET_PLACE", "14:30", "15:00", `{"latitude":{"x":1},"longitude":24.1}`, "", "ACTIVE"},
		{"SPLIT_STAY", "15:00", "16:00", `{"splitAt":"2026-09-15T15:30:00Z","rightLocationName":"Right"}`, "", "ACTIVE"},
		{"SET_VISIT_NAME", "16:00", "16:30", `[]`, "", "ACTIVE"},
		{"SET_VISIT_NAME", "16:30", "17:00", `{"visitName":"Kept"}`, `"oops"`, "ACTIVE"},
		{"FORCE_STAY", "08:20", "08:30", `{"latitude":49.8,"longitude":24.1,"locationName":"Old"}`, "", "SUPERSEDED"},
		{"SET_VISIT_NAME", "17:00", "17:30", `{"visitName":null}`, "", "REVERTED"},
		{"SET_MOVEMENT_TYPE", "17:30", "18:00", `{}`, "", "ACTIVE"},
		{"SET_TIMES", "18:00", "18:30", `{"start":1789466400,"end":"2026-09-15T18:30:00Z"}`, "", "ACTIVE"},
	} {
		before := "null"
		if e[4] != "" {
			before = "'" + e[4] + "'"
		}
		db.exec(fmt.Sprintf(`INSERT INTO timeline_edits (user_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, before_values, status)
			VALUES (%s, %d, '%s', %s, %s, %s, %s, '%s', %s, '%s')`, user, i+1, e[0], day(e[1]), day(e[2]), day(e[1]), day(e[2]), e[3], before, e[5]))
	}
	db.exec(`UPDATE timeline_edits SET group_id = gen_random_uuid() WHERE seq IN (1, 2)`)
	db.exec(`UPDATE timeline_edits SET superseded_by = (SELECT id FROM timeline_edits WHERE seq = 1) WHERE seq = 15`)
	db.exec(`INSERT INTO timeline_edit_applications (edit_id, target_type, target_id) SELECT id, 'STAY', 42 FROM timeline_edits WHERE seq = 1`)
	const flag = ", migrated_to_timeline_edits"
	db.split(flag, ", true", "08:20", "08:30", "08:00", 3600, "'CAR'")
	db.split(flag, ", false", "10:20", "10:30", "10:00", 3600, "'WALK'")
	db.split(flag, ", false", "19:20", "19:30", "19:00", 9_000_000_000_000_000, "'HOVERCRAFT'")
	db.rest()

	db.upgrade()
	db.want(`SELECT string_agg(seq::text, ' ' ORDER BY seq) FROM timeline_edits WHERE seq <= 18`, "1 2 5 7 10 12 14 15 18") // the others said nothing that can be done
	db.want(`SELECT count(*) - count(DISTINCT seq) FROM timeline_edits`, "0")
	db.want(`SELECT before_values::text FROM timeline_edits WHERE seq = 5`, `{"visitName": "kept"}`)
	db.want(`SELECT before_values::text FROM timeline_edits WHERE seq = 14`, "")
	db.want(`SELECT before_values->'prerequisiteSequences'->>0 FROM timeline_edits WHERE seq = 2`, "1")
	const types = `SELECT string_agg(to_char(anchor_start AT TIME ZONE 'UTC', 'HH24:MI') || '+' || extract(epoch FROM anchor_end - anchor_start)::bigint, ' ' ORDER BY anchor_start) FROM timeline_edits WHERE kind = 'SET_MOVEMENT_TYPE' AND payload->>'movementType' = `
	db.want(types+`'TRAIN'`, "16:00+3600") // not those that take no time or less
	db.want(types+`'BOAT'`, "18:00+31536000")
	db.want(`SELECT string_agg(n::text, ' ' ORDER BY type) FROM (SELECT payload->>'movementType' AS type, count(*) AS n FROM timeline_edits WHERE kind = 'SET_MOVEMENT_TYPE' AND payload->>'movementType' IN ('CAR', 'WALK') GROUP BY 1) x`, "2 2")
	db.want(`SELECT count(*) FROM timeline_edits WHERE kind = 'FORCE_STAY' AND anchor_start = `+day("19:20"), "1")
	db.want(`SELECT string_agg(payload->>'visitName', ' ' ORDER BY anchor_start) FROM timeline_edits WHERE kind = 'SET_VISIT_NAME' AND anchor_start > `+day("17:00"), "Legacy name")
	db.want(`SELECT string_agg(target_type || ' ' || target_id, ' ') FROM timeline_correction_effects`, "STAY 42")
}

func TestUpgradeFromAVersionWithoutTheNewCorrections(t *testing.T) {
	db := databaseOf(t, "36.80.0")
	db.split("", "", "08:20", "08:30", "08:00", 3600, "'CAR'")
	db.split("", "", "10:20", "10:30", "10:00", 9_000_000_000_000_000, "'HOVERCRAFT'")
	db.split("", "", "12:00", "12:30", "12:00", 3600, "null")
	db.rest()
	db.upgrade()
	db.want(`SELECT string_agg(DISTINCT kind, ' ' ORDER BY kind) FROM timeline_edits WHERE kind IN ('FORCE_STAY', 'SET_MOVEMENT_TYPE', 'SET_VISIT_NAME')`, "FORCE_STAY SET_MOVEMENT_TYPE SET_VISIT_NAME")
	db.want(`SELECT count(*) FROM timeline_edits WHERE kind = 'FORCE_STAY'`, "4")
}

// Trips that take no time may be corrected since 36.87. What was there stays, and a new constraint that does not fit is refused.
func TestMigrationOfCorrectionsOfAMoment(t *testing.T) {
	db := &old{open(t, pgtest.Empty(t)), t}
	t.Parallel()
	kinds := []string{"SET_MOVEMENT_TYPE", "SET_TIMES", "REMOVE_EVENT", "SET_PLACE", "SET_VISIT_NAME", "SPLIT_STAY", "MERGE", "FORCE_STAY", "FORCE_TRIP"}
	db.exec(`CREATE TABLE timeline_edits (kind text NOT NULL, anchor_start timestamptz NOT NULL, anchor_end timestamptz NOT NULL, CONSTRAINT chk_timeline_edits_anchor CHECK (anchor_end > anchor_start))`)
	insert := func(kind string, minutes int) string {
		return fmt.Sprintf(`INSERT INTO timeline_edits VALUES ('%s', '2026-10-18T16:01Z', '2026-10-18T16:01Z'::timestamptz + %d * interval '1 minute')`, kind, minutes)
	}
	refused := func(sql string) {
		t.Helper()
		if _, err := db.Exec(t.Context(), sql); err == nil || !strings.Contains(err.Error(), "23514") {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, kind := range kinds {
		db.exec(insert(kind, 1))
	}
	refused(insert("SET_MOVEMENT_TYPE", 0))
	sql, err := embedded.ReadFile("sql/V36.87.0__Allow_zero_duration_trip_edit_anchors.sql")
	if err != nil {
		t.Fatal(err)
	}
	refused(strings.ReplaceAll(string(sql), "anchor_end > anchor_start OR (", "FALSE AND ("))
	db.exec(string(sql))
	db.want(`SELECT count(*) FROM timeline_edits`, fmt.Sprint(len(kinds)))
	for i, kind := range kinds {
		if refused(insert(kind, -1)); i < 3 {
			db.exec(insert(kind, 0))
		} else {
			refused(insert(kind, 0))
		}
	}
}

const (
	cleanup = "V36.98.1__Cleanup_orphaned_coverage.sql" // was added later, for upgrades that had failed
	orphan  = `'00000000-0000-0000-0000-000000000009'`
)

func (db *old) coverage(id string) {
	db.exec(`INSERT INTO coverage_cells (user_id, grid_m, cell_x, cell_y, first_seen, last_seen, seen_count) VALUES (` + id + `, 100, 1, 2, '2026-11-01', '2026-11-02', 7)`)
	db.exec(`INSERT INTO coverage_state (user_id, last_processed_point_id) VALUES (` + id + `, 42)`)
}

func (db *old) latest() {
	db.t.Helper()
	all, err := load(files())
	if err == nil {
		err = run(db.t.Context(), db.Conn, all)
	}
	if err != nil {
		db.t.Fatal(err)
	}
}

// Coverage of users who were gone made 36.99 fail. An installation where that has happened goes on with the version that removes it first.
func TestUpgradeAfterCoverageOfDeletedUsersStoppedIt(t *testing.T) {
	db := databaseOf(t, "36.98.0")
	db.exec(`ALTER TABLE coverage_cells DROP CONSTRAINT fk_coverage_cells_user`)
	db.exec(`ALTER TABLE coverage_state DROP CONSTRAINT fk_coverage_state_user`)
	db.coverage(user)
	db.coverage(orphan)
	if err := db.to("36.99.0", cleanup); err == nil || !strings.Contains(err.Error(), "fk_coverage_cells_user") {
		t.Fatalf("got %v", err)
	}
	if err := db.to("36.100.0"); err != nil {
		t.Fatal(err)
	}
	db.want(`SELECT string_agg(concat_ws(' ', user_id = `+user+`, grid_m, cell_x, cell_y, seen_count), ',') FROM coverage_cells`, "t 100 1 2 7")
	db.want(`SELECT string_agg(concat_ws(' ', user_id = `+user+`, last_processed_point_id), ',') FROM coverage_state`, "t 42")
	db.want(`SELECT (SELECT installed_rank FROM flyway_schema_history WHERE version = '36.98.1') < (SELECT installed_rank FROM flyway_schema_history WHERE version = '36.99.0')`, "true")
	db.exec(`DELETE FROM users`)
	db.want(`SELECT (SELECT count(*) FROM coverage_cells) + (SELECT count(*) FROM coverage_state)`, "0")
}

func TestUpgradeWithoutCoverageOfDeletedUsers(t *testing.T) {
	db := databaseOf(t, "36.80.0")
	if err := db.to("36.100.0", cleanup); err != nil {
		t.Fatal(err)
	}
	db.coverage(user)
	before := versions(t, db.Conn)
	if err := db.to("36.100.0"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimPrefix(versions(t, db.Conn), before); got != " 36.98.1" {
		t.Errorf("applied%s", got)
	}
	db.want(`SELECT concat_ws(' ', count(*), min(last_processed_point_id)) FROM coverage_state`, "1 42")
}

// The map of where somebody has been is made of tiles since 36.103. It is built again for those who have it switched on.
func TestUpgradeToCoverageTiles(t *testing.T) {
	db := databaseOf(t, "36.100.0")
	const other = `'00000000-0000-0000-0000-000000000002'`
	db.exec(`INSERT INTO users (id, email, emailverified, password_hash, role, is_active) VALUES (` + other + `, 'off@example.test', true, 'x', 'USER', true)`)
	db.coverage(user)
	db.exec(`UPDATE users SET coverage_enabled = id = ` + user)
	db.exec(`UPDATE coverage_state SET last_processed = now(), processing = true, processing_started_at = now()`)
	db.exec(`INSERT INTO coverage_state (user_id, last_processed_point_id) VALUES (` + other + `, 7)`)
	db.exec(`INSERT INTO user_deletions (user_id, user_email, status, phase) VALUES (` + other + `, 'off@example.test', 'RUNNING', 'COVERAGE_CELLS')`)
	db.latest()
	db.want(`SELECT to_regclass('coverage_cells') IS NULL`, "true")
	db.want(`SELECT string_agg(concat_ws(' ', last_processed IS NULL AND last_processed_point_id IS NULL, processing, full_build_requested, tracking), ', ' ORDER BY user_id) FROM coverage_state`, "t f t f, t f f f")
	db.want(`SELECT phase FROM user_deletions`, "COVERAGE_TILE_MONTHS") // which the backend knows
}
