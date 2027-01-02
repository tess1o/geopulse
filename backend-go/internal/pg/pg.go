// Package pg holds small helpers for reading PostgreSQL rows into structs.
package pg

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB runs statements: a connection pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Args are the named parameters of a statement: @name in the SQL.
type Args = pgx.NamedArgs

// List reads all rows. Columns are matched to fields by name: stay_duration goes to StayDuration.
func List[T any](ctx context.Context, db DB, sql string, args Args) ([]T, error) {
	rows, err := db.Query(ctx, sql, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}

// Refs is like List, for values that are changed or shared.
func Refs[T any](ctx context.Context, db DB, sql string, args Args) ([]*T, error) {
	rows, err := db.Query(ctx, sql, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[T])
}

// One reads the first row, or returns nil when there is none.
func One[T any](ctx context.Context, db DB, sql string, args Args) (*T, error) {
	rows, err := db.Query(ctx, sql, args)
	if err != nil {
		return nil, err
	}
	v, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[T])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

// Float is a float8 that may be NULL. Unlike *float64 it needs no allocation, which counts for GPS points.
type Float struct {
	V     float64
	Valid bool
}

func (f *Float) ScanFloat64(v pgtype.Float8) error {
	f.V, f.Valid = v.Float64, v.Valid
	return nil
}

// SchemaOf tells package openapi what it looks like.
func (Float) SchemaOf() any { return (*float64)(nil) }

func (f Float) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !f.Valid {
		return enc.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(enc, f.V)
}

// Pool is where transactions begin. Services hold it; stores only see a DB.
type Pool = pgxpool.Pool

// InTx runs work in a transaction, which is committed unless work returns an error. Everything that belongs to the change
// gets the DB: the stores of the package, and what other packages offer to be done in the transaction of the caller.
func InTx(ctx context.Context, pool *Pool, work func(DB) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return work(tx) })
}

// InView is like InTx for reading only: everything is seen as it was at the beginning.
func InView(ctx context.Context, pool *Pool, work func(DB) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error { return work(tx) })
}

// Try runs work in a transaction so that the transaction can go on when it fails.
func Try(ctx context.Context, tx DB, work func(DB) error) error {
	return pgx.BeginFunc(ctx, tx.(pgx.Tx), func(inner pgx.Tx) error { return work(inner) })
}

// Copy inserts many rows at once. It is for transactions only.
func Copy(ctx context.Context, tx DB, table string, columns []string, rows pgx.CopyFromSource) (int64, error) {
	return tx.(pgx.Tx).CopyFrom(ctx, pgx.Identifier{table}, columns, rows)
}

// CopyFrom sends data in the format of PostgreSQL's COPY as it is. It is for transactions only.
func CopyFrom(ctx context.Context, tx DB, statement string, data io.Reader) error {
	_, err := tx.(pgx.Tx).Conn().PgConn().CopyFrom(ctx, data, statement)
	return err
}

// IsLockConflict tells whether a statement waited for a lock longer than allowed, or was given up to end a deadlock.
func IsLockConflict(err error) bool {
	e, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (e.Code == "55P03" || e.Code == "40P01")
}
