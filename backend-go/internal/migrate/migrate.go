// Package migrate creates and updates the database schema.
//
// It does what Flyway does for the Java backend, with the same files, the same history table (flyway_schema_history) and
// the same lock. Either backend can therefore start on a database the other one has migrated, even at the same moment.
package migrate

import (
	"context"
	"fmt"
	"hash/crc32"
	"io/fs"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// migration is a file like V36.104.0__Favorite_validity_periods.sql.
type migration struct {
	number      string // as in the name of the file
	version     version
	description string
	file        string
	checksum    int32
	sql         string
}

// script is the path under which the Java backend records the file.
func (m *migration) script() string { return "db/migration/" + m.file }

// version is compared number by number. Zeros at the end mean nothing, so they are left out: 1 is the same as 1.0.0.
type version []int

func parseVersion(text string) (version, error) {
	var v version
	for part := range strings.SplitSeq(text, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid version %q", text)
		}
		v = append(v, n)
	}
	for len(v) > 0 && v[len(v)-1] == 0 {
		v = v[:len(v)-1]
	}
	return v, nil
}

func (v version) compare(other version) int { return slices.Compare(v, other) }

// load reads the migrations of a directory, the oldest first.
func load(files fs.FS) ([]*migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	var all []*migration
	for _, entry := range entries {
		number, description, ok := strings.Cut(strings.TrimSuffix(entry.Name(), ".sql"), "__")
		if !ok || !strings.HasPrefix(number, "V") {
			return nil, fmt.Errorf("migration %s: the name must be like V1.2.0__Description.sql", entry.Name())
		}
		v, err := parseVersion(number[1:])
		if err != nil {
			return nil, fmt.Errorf("migration %s: %w", entry.Name(), err)
		}
		sql, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return nil, err
		}
		all = append(all, &migration{number[1:], v, strings.ReplaceAll(description, "_", " "), entry.Name(), checksum(string(sql)), string(sql)})
	}
	slices.SortFunc(all, func(a, b *migration) int { return a.version.compare(b.version) })
	for i := 1; i < len(all); i++ {
		if all[i].version.compare(all[i-1].version) == 0 {
			return nil, fmt.Errorf("migrations %s and %s have the same version", all[i-1].file, all[i].file)
		}
	}
	return all, nil
}

// checksum is Flyway's: a CRC32 of the lines without their ends, as a signed number.
func checksum(sql string) int32 {
	return int32(crc32.ChecksumIEEE([]byte(strings.NewReplacer("\r", "", "\n", "").Replace(sql))))
}

// Run applies the migrations the database does not have yet. It fails without changing anything when the history does not
// fit to them, for example because a newer release has migrated the database.
func Run(ctx context.Context, connection *pgx.ConnConfig) error {
	all, err := load(files())
	if err != nil {
		return err
	}
	// A connection of its own: the lock belongs to the connection, and scripts may leave settings behind.
	db, err := pgx.ConnectConfig(ctx, connection)
	if err != nil {
		return err
	}
	defer db.Close(context.WithoutCancel(ctx))
	return run(ctx, db, all)
}

func run(ctx context.Context, db *pgx.Conn, all []*migration) error {
	var schema string
	if err := db.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockKey(schema)); err != nil {
		return err
	}
	defer db.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, lockKey(schema))

	if err := createHistory(ctx, db, schema); err != nil {
		return err
	}
	applied, err := history(ctx, db)
	if err != nil {
		return err
	}
	pending, err := plan(all, applied)
	if err != nil {
		return err
	}
	for _, m := range pending {
		began := time.Now()
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Conn().PgConn().Exec(ctx, m.sql).ReadAll(); err != nil {
				return err
			}
			return record(ctx, tx, m.number, m.description, "SQL", m.script(), &m.checksum, time.Since(began))
		})
		if err != nil {
			return fmt.Errorf("migration %s: %w", m.file, err)
		}
		slog.Info("database migrated", "script", m.file, "took", time.Since(began).Round(time.Millisecond))
	}
	return nil
}
