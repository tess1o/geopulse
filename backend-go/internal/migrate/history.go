package migrate

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// entry is a row of flyway_schema_history.
type entry struct {
	Version     *string
	Description string
	Type        string
	Checksum    *int32
	Success     bool
}

// plan returns the migrations to apply, also those older than the latest applied one. The rules are those of the Java
// backend: every applied migration must be known here and unchanged.
func plan(all []*migration, applied []entry) ([]*migration, error) {
	byVersion := map[string]*migration{}
	for _, m := range all {
		byVersion[fmt.Sprint(m.version)] = m
	}
	var problems []error
	var baseline version
	done := map[*migration]bool{}
	for _, e := range applied {
		if e.Version == nil {
			problems = append(problems, fmt.Errorf("%s has no version", e.Description))
			continue
		}
		v, err := parseVersion(*e.Version)
		if err != nil {
			return nil, err
		}
		m := byVersion[fmt.Sprint(v)]
		switch {
		case !e.Success:
			problems = append(problems, fmt.Errorf("%s failed before and must be repaired", *e.Version))
		case e.Type == "BASELINE":
			baseline = v
		case m == nil:
			problems = append(problems, fmt.Errorf("%s is unknown here; the database belongs to a newer release", *e.Version))
		case e.Checksum == nil || *e.Checksum != m.checksum || e.Description != m.description:
			problems = append(problems, fmt.Errorf("%s was changed after it had been applied", *e.Version))
		default:
			done[m] = true
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("the database does not fit to this version of GeoPulse: %w", errors.Join(problems...))
	}
	var pending []*migration
	for _, m := range all {
		if !done[m] && m.version.compare(baseline) > 0 {
			pending = append(pending, m)
		}
	}
	return pending, nil
}

func history(ctx context.Context, db pg.DB) ([]entry, error) {
	return pg.List[entry](ctx, db, `SELECT version, description, type, checksum, success FROM flyway_schema_history
		WHERE type <> 'SCHEMA' ORDER BY installed_rank`, nil)
}

func record(ctx context.Context, tx pgx.Tx, version, description, kind, script string, checksum *int32, took time.Duration) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO flyway_schema_history (installed_rank, version, description, type, script, checksum, installed_by, execution_time, success)
		SELECT coalesce(max(installed_rank), 0) + 1, @version, @description, @type, @script, @checksum, current_user, @took, true
		FROM flyway_schema_history`, pg.Args{"version": version, "description": description, "type": kind, "script": script,
		"checksum": checksum, "took": took.Milliseconds()})
	return err
}

// createHistory makes the history table if there is none. When the schema has other tables already, they are taken for
// version 1, as Flyway does with baseline-on-migrate.
func createHistory(ctx context.Context, db *pgx.Conn, schema string) error {
	var exists, empty bool
	err := db.QueryRow(ctx, `SELECT to_regclass('flyway_schema_history') IS NOT NULL, NOT EXISTS (
		SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'S')
		  AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype = 'e'))`, schema).Scan(&exists, &empty)
	if err != nil || exists {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// The table is part of what the Java backend compares when it restores a backup, so it must be Flyway's.
		if _, err := tx.Exec(ctx, `
			CREATE TABLE flyway_schema_history (
				installed_rank INT NOT NULL CONSTRAINT flyway_schema_history_pk PRIMARY KEY,
				version        VARCHAR(50),
				description    VARCHAR(200) NOT NULL,
				type           VARCHAR(20) NOT NULL,
				script         VARCHAR(1000) NOT NULL,
				checksum       INTEGER,
				installed_by   VARCHAR(100) NOT NULL,
				installed_on   TIMESTAMP NOT NULL DEFAULT now(),
				execution_time INTEGER NOT NULL,
				success        BOOLEAN NOT NULL)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE INDEX flyway_schema_history_s_idx ON flyway_schema_history (success)`); err != nil {
			return err
		}
		if empty {
			return nil
		}
		const baseline = "<< Flyway Baseline >>"
		return record(ctx, tx, "1", baseline, "BASELINE", baseline, nil, 0)
	})
}

// lockKey is the advisory lock Flyway takes for a history table: a constant plus Java's hash code of the table's name.
func lockKey(schema string) int64 {
	var hash int32
	for _, c := range `"` + schema + `"."flyway_schema_history"` {
		hash = hash*31 + int32(c)
	}
	return 77431708279161 + int64(hash)
}
