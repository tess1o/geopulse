package correction_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Until version 2.3 there was a table for each kind of correction. These tests put rows of that time into a schema of their own, let the migrations run on
// them, and look at what becomes of the timeline.

const oldTables = `
	CREATE SCHEMA before;
	SET LOCAL search_path TO before, public;
	CREATE TABLE timeline_edits (LIKE public.timeline_edits INCLUDING DEFAULTS);
	ALTER TABLE timeline_edits ALTER COLUMN group_id DROP NOT NULL;
	ALTER TABLE timeline_edits DROP COLUMN payload_version;
	CREATE TABLE timeline_trip_stay_split_overrides (id bigint, user_id uuid, created_at timestamptz DEFAULT now(), migrated_to_timeline_edits boolean,
		stay_start_time timestamptz, stay_end_time timestamptz, stay_latitude float8, stay_longitude float8, stay_location_name text, stay_location_name_custom boolean,
		favorite_id bigint, geocoding_id bigint, source_trip_timestamp timestamptz, source_trip_duration_seconds bigint, source_trip_movement_type text,
		source_start_latitude float8, source_start_longitude float8, source_end_latitude float8, source_end_longitude float8);
	CREATE TABLE timeline_trip_movement_overrides (id bigint, user_id uuid, created_at timestamptz DEFAULT now(), migrated_to_timeline_edits boolean,
		source_trip_timestamp timestamptz, source_trip_duration_seconds bigint, movement_type text,
		source_start_latitude float8, source_start_longitude float8, source_end_latitude float8, source_end_longitude float8);
	CREATE TABLE timeline_data_gap_stay_overrides (id bigint, user_id uuid, created_at timestamptz DEFAULT now(), migrated_to_timeline_edits boolean,
		source_gap_start_time timestamptz, source_gap_end_time timestamptz, location_strategy text, selected_latitude float8, selected_longitude float8,
		source_before_latitude float8, source_before_longitude float8, selected_location_name text, selected_favorite_id bigint, selected_geocoding_id bigint);
	CREATE TABLE timeline_stay_name_overrides (id bigint, user_id uuid, created_at timestamptz DEFAULT now(), migrated_to_timeline_edits boolean,
		stay_start_time timestamptz, stay_end_time timestamptz, location_name text);
	CREATE TABLE timeline_edit_applications (edit_id bigint CONSTRAINT timeline_edit_applications_pkey PRIMARY KEY, target_type varchar(20)
		CONSTRAINT chk_timeline_edit_applications_type CHECK (target_type IN ('STAY', 'TRIP', 'DATA_GAP')), target_id bigint, applied_at timestamptz DEFAULT now());
	CREATE INDEX idx_timeline_edit_applications_target ON timeline_edit_applications (target_type, target_id);`

// migrate runs the migrations after the rows were inserted, and then look, all in one transaction. It is kept only when look returns true.
func (f *fixture) migrate(rows string, look func(tx pgx.Tx) (keep bool), migrations ...string) {
	f.t.Helper()
	tx, err := f.DB.Begin(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	run := func(sql string) {
		f.t.Helper()
		if _, err := tx.Conn().PgConn().Exec(f.t.Context(), sql).ReadAll(); err != nil {
			f.t.Fatal(err)
		}
	}
	run(oldTables)
	run(strings.ReplaceAll(rows, "USER", "'"+f.u.ID.String()+"'"))
	for _, name := range migrations {
		sql, err := os.ReadFile("../migrate/sql/" + name + ".sql")
		if err != nil {
			f.t.Fatal(err)
		}
		run(string(sql))
	}
	if look(tx) {
		if err := tx.Commit(f.t.Context()); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestCorrectionsFromTheTablesOfOldVersions(t *testing.T) {
	t.Parallel()
	f := empty(t)
	const place = `49.8, 24.1`
	const ends = `49.8, 24.0, 49.8, 24.2`
	f.migrate(`
		INSERT INTO timeline_trip_stay_split_overrides VALUES
			(1, USER, now(), true, '2026-09-15 08:20Z', '2026-09-15 08:30Z', `+place+`, 'Stop', false, null, null, '2026-09-15 08:00Z', 3600, 'CAR', `+ends+`),
			(2, USER, now(), false, '2026-09-15 10:20Z', '2026-09-15 10:30Z', `+place+`, 'Later', false, null, null, '2026-09-15 10:00Z', 3600, 'WALK', `+ends+`),
			(3, USER, now(), true, '2026-09-15 18:20Z', '2026-09-15 18:30Z', `+place+`, 'Undone', false, null, null, '2026-09-15 18:00Z', 3600, 'RUNNING', `+ends+`),
			(4, USER, now(), true, '2026-09-15 20:20Z', '2026-09-15 20:30Z', `+place+`, 'Kept', false, null, null, '2026-09-15 20:00Z', 3600, 'RUNNING', `+ends+`);
		INSERT INTO timeline_trip_movement_overrides VALUES (1, USER, now(), false, '2026-09-15 16:00Z', 3600, 'TRAIN', `+ends+`);
		INSERT INTO timeline_data_gap_stay_overrides VALUES (1, USER, now(), true, '2026-09-15 12:00Z', '2026-09-15 13:00Z', 'LATEST_POINT', null, null, `+place+`, null, null, null);
		INSERT INTO timeline_stay_name_overrides VALUES (1, USER, now(), false, '2026-09-15 14:00Z', '2026-09-15 15:00Z', 'Lunch');
		INSERT INTO timeline_edits (user_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, status) VALUES
			(USER, 1, 'FORCE_STAY', '2026-09-15 08:20Z', '2026-09-15 08:30Z', '2026-09-15 08:00Z', '2026-09-15 09:00Z', '{"latitude":49.8,"longitude":24.1,"locationName":"Stop","movementType":"CAR"}', 'ACTIVE'),
			(USER, 2, 'FORCE_STAY', '2026-09-15 12:00Z', '2026-09-15 13:00Z', '2026-09-15 12:00Z', '2026-09-15 13:00Z', '{"latitude":49.8,"longitude":24.1}', 'ACTIVE'),
			(USER, 3, 'FORCE_STAY', '2026-09-15 18:20Z', '2026-09-15 18:30Z', '2026-09-15 18:00Z', '2026-09-15 19:00Z', '{"latitude":49.8,"longitude":24.1,"locationName":"Undone"}', 'REVERTED'),
			(USER, 4, 'FORCE_STAY', '2026-09-15 20:20Z', '2026-09-15 20:30Z', '2026-09-15 20:00Z', '2026-09-15 21:00Z', '{"latitude":49.8,"longitude":24.1,"locationName":"Kept"}', 'ACTIVE'),
			(USER, 5, 'SET_MOVEMENT_TYPE', '2026-09-15 20:31Z', '2026-09-15 21:00Z', '2026-09-15 20:31Z', '2026-09-15 21:00Z', '{"movementType":"BICYCLE"}', 'ACTIVE');
		INSERT INTO timeline_edit_applications (edit_id, target_type, target_id) SELECT id, 'STAY', 42 FROM timeline_edits WHERE seq = 1;`,
		func(tx pgx.Tx) bool {
			for query, want := range map[string]string{
				`SELECT concat_ws(' ', count(*), count(DISTINCT seq), count(group_id), min(payload_version), max(payload_version)) FROM timeline_edits`: "13 13 13 1 1",
				`SELECT count(*)::text FROM timeline_edits WHERE kind = 'SET_MOVEMENT_TYPE' AND payload->>'movementType' IN ('CAR', 'WALK')`:            "4",
				// The split that was undone gets no types, and the type the user has chosen later stays
				`SELECT string_agg(to_char(anchor_start AT TIME ZONE 'UTC', 'HH24:MI'), ' ') FROM timeline_edits WHERE kind = 'SET_MOVEMENT_TYPE' AND payload->>'movementType' = 'RUNNING'`: "20:00",
				`SELECT payload->>'resolveLocationName' FROM timeline_edits WHERE seq = 2`:                                                                                                  "true",
				`SELECT string_agg(target_type || ' ' || target_id, ' ') FROM timeline_correction_effects`:                                                                                  "STAY 42",
				`SELECT count(*)::text FROM pg_tables WHERE schemaname = 'before' AND tablename LIKE '%overrides'`:                                                                          "0",
			} {
				var got string
				if err := tx.QueryRow(t.Context(), query).Scan(&got); err != nil || got != want {
					t.Errorf("%s\ngot %q, want %q (%v)", query, got, want, err)
				}
			}
			return false
		},
		"V36.89.0__Finish_timeline_correction_migration", "V36.90.0__Add_set_route_kind", "V36.91.0__Timeline_correction_effects", "V36.92.0__Drop_legacy_timeline_overrides",
		"V36.93.0__Require_correction_groups", "V36.94.0__Type_correction_payloads", "V36.95.0__Track_all_correction_effects")
}

func TestTimelineWithCorrectionsOfOldVersions(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.migrate(`
		INSERT INTO timeline_trip_stay_split_overrides VALUES (1, USER, now(), false, '2026-09-15 08:16Z', '2026-09-15 08:20Z', 49.8385, 24.053, 'Bakery', false, null, null,
			'2026-09-15 08:02Z', 2640, 'TRAIN', 49.842, 24.031, 49.835, 24.075);
		INSERT INTO timeline_stay_name_overrides VALUES (1, USER, now(), false, '2026-09-15 08:46Z', '2026-09-15 12:01Z', 'Desk');`,
		func(tx pgx.Tx) bool {
			const columns = `user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, payload_version, place_favorite_id, place_geocoding_id,
				place_latitude, place_longitude, place_name, status, created_at, updated_at`
			if _, err := tx.Exec(t.Context(), `INSERT INTO public.timeline_edits (`+columns+`) SELECT `+columns+` FROM timeline_edits`); err != nil {
				t.Fatal(err)
			}
			_, err := tx.Exec(t.Context(), `DROP SCHEMA before CASCADE`)
			return err == nil
		},
		"V36.89.0__Finish_timeline_correction_migration", "V36.93.0__Require_correction_groups", "V36.94.0__Type_correction_payloads")
	f.u.Rebuild()
	f.want("stay 06:00-08:01 Home, trip 08:02-08:16 TRAIN!, stay 08:16-08:20 Bakery, trip 08:20-08:46 TRAIN!, stay 08:46-12:01 Office (Desk), trip 12:02-12:46 CAR, stay 12:46-18:00 Home")
	all := f.all()
	for _, c := range all {
		if !c.Applied {
			t.Errorf("%s %d has no effect", c.Op, c.Seq)
		}
	}
	if len(all) != 4 {
		t.Errorf("%d corrections", len(all))
	}
}

// Only three kinds of corrections can be about a moment, namely a trip that takes no time.
func TestCorrectionsOfAMoment(t *testing.T) {
	t.Parallel()
	f := empty(t)
	from := clock("10:00")
	save := func(kind string, minutes int) string {
		_, err := f.DB.Exec(t.Context(), `INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, status, created_at, updated_at)
			VALUES ($1, gen_random_uuid(), (SELECT coalesce(max(seq), 0) + 1 FROM timeline_edits), $2, $3, $4, $5, $6, '{}', 'ACTIVE', now(), now())`,
			f.u.ID, kind, from, from.Add(time.Duration(minutes)*time.Minute), from.Add(-time.Hour), from.Add(time.Hour))
		if e, ok := err.(*pgconn.PgError); ok {
			return e.ConstraintName
		}
		return ""
	}
	for _, kind := range []string{"SET_MOVEMENT_TYPE", "SET_TIMES", "REMOVE_EVENT", "SET_PLACE", "SET_VISIT_NAME", "SPLIT_STAY", "MERGE", "FORCE_STAY", "FORCE_TRIP", "SET_ROUTE"} {
		moment := ""
		if kind != "SET_MOVEMENT_TYPE" && kind != "SET_TIMES" && kind != "REMOVE_EVENT" {
			moment = "chk_timeline_edits_anchor"
		}
		for minutes, want := range map[int]string{1: "", 0: moment, -1: "chk_timeline_edits_anchor"} {
			if got := save(kind, minutes); got != want {
				t.Errorf("%s of %d minutes: got %q, want %q", kind, minutes, got, want)
			}
		}
	}
}

// The migrations leave some corrections that nobody would write today, because the Java backend can read them. One that cannot be read would stop every
// rebuild of the user.
func TestOddCorrectionsOfOldVersions(t *testing.T) {
	t.Parallel()
	f := commute(t)
	for i, e := range [][5]string{
		{"SET_VISIT_NAME", "08:46", "12:01", `{"visitName": 123}`, `{"visitName": "kept"}`},
		{"SET_TIMES", "06:00", "08:01", `{"start": 1789452300, "end": "2026-09-15T08:01:00Z"}`, `{"type": "STAY", "start": "2026-09-15T06:00:00Z", "end": "2026-09-15T08:01:00Z", "prerequisiteSequences": [1]}`},
		{"FORCE_STAY", "08:16", "08:20", `{"latitude": 49.8385, "longitude": 24.053, "locationName": "Bakery", "locationNameCustom": null, "movementType": "HOVERCRAFT"}`, ""},
	} {
		var before any
		if e[4] != "" {
			before = e[4]
		}
		f.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, before_values, status, created_at, updated_at)
			VALUES ($1, gen_random_uuid(), $2, $3, $4, $5, $4, $5, $6::text::jsonb, $7::text::jsonb, 'ACTIVE', now(), now())`, f.u.ID, i+1, e[0], clock(e[1]), clock(e[2]), e[3], before)
	}
	f.u.Rebuild()
	f.want("stay 06:05-08:01 Home, trip 08:01-08:16 CAR, stay 08:16-08:20 Bakery, trip 08:20-08:46 CAR, stay 08:46-12:01 Office (123), trip 12:02-12:46 CAR, stay 12:46-18:00 Home")
	for _, c := range f.all() {
		if !c.Applied {
			t.Errorf("%s %d has no effect", c.Op, c.Seq)
		}
	}
	if n := len(f.all()); n != 3 {
		t.Errorf("%d corrections", n)
	}
}
