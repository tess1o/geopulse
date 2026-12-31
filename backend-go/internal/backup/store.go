package backup

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// server is the PostgreSQL server of the application. Backups do not use its connection pool: they need other databases and other
// rights, and work on while the pool is closed.
type server struct {
	app *pgx.ConnConfig
	cfg config.Backup
}

func (s *server) database() string { return s.app.Database }

// login returns the user of the application, or the one that may create and rename databases.
func (s *server) login(admin bool) (user, password string) {
	if admin && strings.TrimSpace(s.cfg.AdminUser) != "" {
		return s.cfg.AdminUser, s.cfg.AdminPassword
	}
	return s.app.User, s.app.Password
}

// session is one connection.
type session struct {
	conn *pgx.Conn
	db   pg.DB // the connection, or a transaction on it
}

func (s *server) open(ctx context.Context, database string, admin bool) (*session, error) {
	c := s.app.Copy()
	c.Database = database
	c.User, c.Password = s.login(admin)
	c.ConnectTimeout = 15 * time.Second
	c.RuntimeParams = map[string]string{"application_name": "GeoPulse-backup", "timezone": "UTC"}
	if at, ok := ctx.Deadline(); ok {
		c.RuntimeParams["statement_timeout"] = fmt.Sprint(max(1, time.Until(at).Milliseconds()))
	}
	conn, err := pgx.ConnectConfig(ctx, c)
	if err != nil {
		return nil, err
	}
	return &session{conn, conn}, nil
}

func (s *session) close() { s.conn.Close(context.Background()) }

// with runs work on a connection of its own.
func (s *server) with(ctx context.Context, database string, admin bool, work func(*session) error) error {
	c, err := s.open(ctx, database, admin)
	if err != nil {
		return err
	}
	defer c.close()
	return work(c)
}

// maintenance runs work on a connection to another database, from which databases can be created and renamed.
func (s *server) maintenance(ctx context.Context, work func(*session) error) error {
	return s.with(ctx, s.cfg.MaintenanceDatabase, true, work)
}

// in runs work in a transaction.
func (s *session) in(ctx context.Context, o pgx.TxOptions, work func(*session) error) error {
	return pgx.BeginTxFunc(ctx, s.conn, o, func(tx pgx.Tx) error { return work(&session{s.conn, tx}) })
}

func (s *session) exec(ctx context.Context, sql string, args ...any) error {
	_, err := s.db.Exec(ctx, sql, args...)
	return err
}

// value reads one value.
func value[T any](ctx context.Context, s *session, sql string, args ...any) (v T, err error) {
	err = s.db.QueryRow(ctx, sql, args...).Scan(&v)
	return v, err
}

// texts reads rows whose columns are all text.
func (s *session) texts(ctx context.Context, sql string, args ...any) ([][]*string, error) {
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]*string, error) {
		values := make([]*string, len(row.FieldDescriptions()))
		into := make([]any, len(values))
		for i := range values {
			into[i] = &values[i]
		}
		return values, row.Scan(into...)
	})
	if all == nil {
		all = [][]*string{} // [] in JSON
	}
	return all, err
}

func quote(names ...string) string { return pgx.Identifier(names).Sanitize() }

func literal(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

// oid returns the number of a database, or 0 when there is none with this name.
func (s *session) oid(ctx context.Context, database string) (uint32, error) {
	return value[uint32](ctx, s, `SELECT coalesce((SELECT oid FROM pg_database WHERE datname = $1), 0)`, database)
}

// lockKey is the same as in Java, which hashes the name of the database.
func (s *server) lockKey() int64 {
	var hash int32
	for _, unit := range utf16.Encode([]rune(s.database())) {
		hash = 31*hash + int32(unit)
	}
	return 0x4750420000000000 ^ int64(uint32(hash))
}
