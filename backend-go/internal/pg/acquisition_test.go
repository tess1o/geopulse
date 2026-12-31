package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestPoolAcquisitionTimeoutDoesNotLimitQueries(t *testing.T) {
	b := testkit.Start(t, testkit.Env{
		"GEOPULSE_DB_POOL_ACQUISITION_TIMEOUT":          "2s",
		"GEOPULSE_DATABASE_TRANSACTION_TIMEOUT_MINUTES": "12",
	})
	if got := testkit.Value[string](b, `SHOW transaction_timeout`); got != "12min" {
		t.Errorf("got transaction_timeout %q", got)
	}
	var held []*pgxpool.Conn
	defer func() {
		for _, conn := range held {
			conn.Release()
		}
	}()
	for range b.DB.Config().MaxConns {
		conn, err := b.DB.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, conn)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := b.DB.Exec(ctx, `SELECT 1`); !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Errorf("expected the pool deadline with a live request context, got %v (request %v)", err, ctx.Err())
	}
	held[0].Release()
	held = held[1:]
	if _, err := b.DB.Exec(ctx, `SELECT pg_sleep(2.2)`); err != nil {
		t.Errorf("query outliving its acquisition deadline failed: %v", err)
	}
}
