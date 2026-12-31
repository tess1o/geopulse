package pg

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Wait returns when the database accepts connections, which it may not do yet when both start together. An error that
// waiting does not help against, such as a wrong password, is returned at once, and any other one after some time.
func Wait(ctx context.Context, database *pgx.ConnConfig, most time.Duration) error {
	const pause = 500 * time.Millisecond
	for deadline, told := time.Now().Add(most), false; ; told = true {
		db, err := pgx.ConnectConfig(ctx, database)
		if err == nil {
			return db.Close(ctx)
		}
		if !mayStillStart(err) || time.Now().After(deadline) {
			return err
		}
		if !told {
			slog.Info("waiting for the database", "error", err)
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
	}
}

// mayStillStart is also true when the server cannot be found: its container may not have a name yet.
func mayStillStart(err error) bool {
	const startingUp = "57P03"
	refused, answered := errors.AsType[*pgconn.PgError](err)
	return !answered || refused.Code == startingUp
}
