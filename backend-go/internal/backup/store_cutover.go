package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// refresh copies the settings of backups again: they may have been changed while the other database was filled.
func (e *engine) refresh(ctx context.Context, r *Restore) error {
	var settings string
	if err := e.server.with(ctx, e.server.database(), false, func(s *session) (err error) {
		settings, err = s.backupSettings(ctx)
		return err
	}); err != nil {
		return err
	}
	return e.server.with(ctx, *r.StagingDatabase, false, func(s *session) error {
		return s.in(ctx, pgx.TxOptions{}, func(s *session) error { return s.keepSettings(ctx, settings) })
	})
}

// which tells whether the database of the application is the original or the restored one, or neither.
func (e *engine) which(ctx context.Context, r *Restore) (original, restored bool, err error) {
	return original, restored, e.server.maintenance(ctx, func(s *session) error {
		oid, err := s.oid(ctx, e.server.database())
		original, restored = oid == r.OriginalOID, oid == r.StagingOID
		return err
	})
}

// ready fails when somebody has renamed or dropped one of the databases.
func (e *engine) ready(ctx context.Context, r *Restore) error {
	if err := r.checkDatabases(e.server.database()); err != nil {
		return err
	}
	return e.server.maintenance(ctx, func(s *session) error {
		for name, want := range map[string]uint32{*r.OriginalDatabase: r.OriginalOID, *r.StagingDatabase: r.StagingOID, *r.PreviousDatabase: 0} {
			if oid, err := s.oid(ctx, name); err != nil {
				return err
			} else if oid != want {
				return failure("Recorded database identities changed before activation")
			}
		}
		return nil
	})
}

// swap gives the restored database the name of the original one, in one transaction. Nobody may be connected to either.
func (e *engine) swap(ctx context.Context, r *Restore) error {
	if err := r.checkDatabases(e.server.database()); err != nil {
		return err
	}
	var last error
	for range 3 {
		last = e.server.maintenance(ctx, func(s *session) error {
			rows, err := s.texts(ctx, `SELECT pg_terminate_backend(pid, 5000)::text FROM pg_stat_activity WHERE datid IN ($1, $2) AND pid <> pg_backend_pid()`, r.OriginalOID, r.StagingOID)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if *row[0] != "true" {
					return errors.New("somebody is still connected to the database")
				}
			}
			original, staging, previous := quote(*r.OriginalDatabase), quote(*r.StagingDatabase), quote(*r.PreviousDatabase)
			return s.in(ctx, pgx.TxOptions{}, func(s *session) error {
				for _, sql := range []string{`SET LOCAL lock_timeout = '5s'`, `SET LOCAL statement_timeout = '20s'`,
					`ALTER DATABASE ` + original + ` RENAME TO ` + previous, `ALTER DATABASE ` + staging + ` RENAME TO ` + original,
					`ALTER DATABASE ` + previous + ` ALLOW_CONNECTIONS false`} {
					if err := s.exec(ctx, sql); err != nil {
						return err
					}
				}
				return nil
			})
		})
		if last == nil {
			return nil
		}
		slog.Warn("the databases cannot change their names yet", "error", last)
		if _, restored, err := e.which(ctx, r); err == nil && restored { // the answer to the commit was lost
			return nil
		}
	}
	return fmt.Errorf("the database was not replaced: %w", last)
}

// locks keep backends of the same database from working against each other. Every backend holds the instance lock together with
// the others; to replace the database one needs it alone. The operation lock is for whoever makes or restores a backup. The numbers are those
// of the Java backend. All are held by one connection, which stays open.
type locks struct {
	server *server

	mu        sync.Mutex
	session   *session
	alone     bool // has the instance lock alone
	operation bool
}

var errOthersActivate = errors.New("another GeoPulse backend is activating a restore")

const operationBit = 0x0100000000000000

func (l *locks) try(ctx context.Context, function string, key int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return value[bool](ctx, l.session, `SELECT `+function+`($1)`, key)
}

// connect makes sure that there is a connection with the shared lock. After a restart of the server it is made again.
func (l *locks) connect(ctx context.Context) error {
	if l.session != nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if l.session.conn.Ping(ctx) == nil {
			return nil
		}
		l.session.close()
		l.session, l.alone, l.operation = nil, false, false
	}
	s, err := l.server.open(ctx, l.server.cfg.MaintenanceDatabase, true)
	if err != nil {
		return fmt.Errorf("cannot coordinate backups with other backends: %w", err)
	}
	if err := s.exec(ctx, `SET statement_timeout = 0`); err != nil {
		s.close()
		return err
	}
	l.session = s
	if ok, err := l.try(ctx, "pg_try_advisory_lock_shared", l.server.lockKey()); err != nil || !ok {
		s.close()
		l.session = nil
		return errors.Join(err, errOthersActivate)
	}
	return nil
}

// begin waits a little for a backend that has just ended, such as this one before its restart: the server may still hold its lock.
func (l *locks) begin(ctx context.Context) error {
	const most, pause = 10 * time.Second, 200 * time.Millisecond
	l.mu.Lock()
	defer l.mu.Unlock()
	for deadline := time.Now().Add(most); ; {
		err := l.connect(ctx)
		if !errors.Is(err, errOthersActivate) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
	}
}

// start returns false when this or another backend makes or restores a backup.
func (l *locks) start(ctx context.Context) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.connect(ctx); err != nil || l.operation {
		return false, err
	}
	var err error
	l.operation, err = l.try(ctx, "pg_try_advisory_lock", l.server.lockKey()^operationBit)
	return l.operation, err
}

// takeAlone needs that no other backend runs. When it returns false or an error, everything is as before, except after
// errLostLock: then another backend may have begun to replace the database.
func (l *locks) takeAlone(ctx context.Context) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.session == nil {
		return false, errLostLock
	}
	if ok, err := l.try(ctx, "pg_advisory_unlock_shared", l.server.lockKey()); err != nil || !ok {
		return false, errors.Join(err, errLostLock)
	}
	ok, err := l.try(ctx, "pg_try_advisory_lock", l.server.lockKey())
	if err == nil && ok {
		l.alone = true
		return true, nil
	}
	if again, e := l.try(ctx, "pg_try_advisory_lock_shared", l.server.lockKey()); e != nil || !again {
		return false, errors.Join(err, e, errLostLock)
	}
	return false, err
}

var errLostLock = errors.New("the lock that coordinates backends is lost")

// finish gives everything back but the shared lock.
func (l *locks) finish(ctx context.Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.session == nil {
		return
	}
	var err error
	if l.operation {
		_, err = l.try(ctx, "pg_advisory_unlock", l.server.lockKey()^operationBit)
		l.operation = false
	}
	if l.alone {
		_, e1 := l.try(ctx, "pg_advisory_unlock", l.server.lockKey())
		_, e2 := l.try(ctx, "pg_try_advisory_lock_shared", l.server.lockKey())
		err = errors.Join(err, e1, e2)
		l.alone = false
	}
	if err != nil { // the server gives them back when the connection ends
		slog.Warn("locks of a backup not given back", "error", err)
		l.session.close()
		l.session = nil
	}
}

func (l *locks) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.session != nil {
		l.session.close()
		l.session = nil
	}
}
