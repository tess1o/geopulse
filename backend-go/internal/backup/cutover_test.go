package backup_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// Without the prepared database nothing is renamed, and the server goes on with the one it has. (Both databases are renamed in one transaction, so there is nothing between the renames.)
func TestThePreparedDatabaseIsGone(t *testing.T) {
	f := start(t)
	f.setPassword()
	name, server := f.make(), f.server()
	database := f.DB.Config().ConnConfig.Database
	oid := func() (id int) {
		t.Helper()
		if err := server.QueryRow(t.Context(), `SELECT oid::int FROM pg_database WHERE datname = $1`, database).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	original := oid()
	if _, err := server.Exec(t.Context(), `SELECT pg_advisory_lock_shared($1)`, f.lockKey()); err != nil { // so that it stops before the renames
		t.Fatal(err)
	}
	f.restore(name, password).Want(202)
	f.wait("ACTIVATION_RETRYABLE")
	prepared := f.others()
	if len(prepared) != 1 {
		t.Fatalf("got %v", prepared)
	}
	if _, err := server.Exec(t.Context(), `DROP DATABASE `+pgx.Identifier{prepared[0]}.Sanitize()+` WITH (FORCE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Exec(t.Context(), `SELECT pg_advisory_unlock_all()`); err != nil {
		t.Fatal(err)
	}
	if st := testkit.JSON[M](f.admin.Post("/admin/backups/restore/retry", nil).Want(202)); st["state"] != "ACTIVATING" && st["state"] != "ACTIVATION_RETRYABLE" {
		t.Errorf("got %v", st)
	}
	if st := f.wait("ACTIVATION_RETRYABLE"); st["phase"] != "activation-rolled-back" {
		t.Errorf("got %v", st)
	}
	f.admin.Get("/users/me").Want(200)
	f.admin.Post("/admin/backups/restore/discard", nil).Want(200)
	if now := oid(); now != original {
		t.Errorf("the database is %d, was %d", now, original)
	}
	if rest := f.others(); len(rest) != 0 {
		t.Errorf("these databases are left: %v", rest)
	}
}

// Another backend that waits for the lock keeps this one from taking its share again. Nobody knows then who works on the database, so requests stay blocked.
func TestTheSharedLockIsLostWhileARestoreBegins(t *testing.T) {
	f := start(t)
	f.setPassword()
	name, other, third := f.make(), f.server(), f.server()
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_lock_shared($1)`, f.lockKey()); err != nil {
		t.Fatal(err)
	}
	waiting := make(chan error, 1)
	go func() {
		_, err := third.Exec(t.Context(), `SELECT pg_advisory_lock($1)`, f.lockKey())
		waiting <- err
	}()
	f.Eventually("the third one waits", func() bool {
		var n int
		_ = other.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND mode = 'ExclusiveLock' AND (classid::bigint << 32 | objid::bigint) = $1`, f.lockKey()).Scan(&n)
		return n == 1
	})
	f.restore(name, password).Want(202)
	f.wait("ACTIVATION_FAILED")
	if r := f.admin.Get("/users/me"); r.Status != 503 {
		t.Errorf("got %d %s", r.Status, r.Body)
	}
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_unlock_all()`); err != nil {
		t.Fatal(err)
	}
	if err := <-waiting; err != nil {
		t.Error(err)
	}
}
