package backup

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

// engine makes backups and fills databases with them.
type engine struct {
	server  *server
	journal journal
	cipher  *secret.Cipher
	version string
}

// make writes a backup. Everything in it is as it was at one moment. Phase is told what is being done.
func (e *engine) make(ctx context.Context, path, password string, phase func(name string)) (err error) {
	key, err := e.cipher.Key()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(path)
		}
	}()
	phase(snapshot)
	return e.server.with(ctx, e.server.database(), false, func(s *session) error {
		return s.snapshot(ctx, func(s *session, id string) error {
			m, err := s.describe(ctx, e.version)
			if err != nil {
				return err
			}
			t := newTools(e.server, m.PostgresMajor)
			if err := t.require(ctx, "pg_dump", m.PostgresMajor); err != nil {
				return err
			}
			a, err := newArchive(path, password)
			if err != nil {
				return err
			}
			err = func() error {
				w, err := a.zip.Create(dumpEntry)
				if err != nil {
					return err
				}
				phase(dumping)
				hash := sha256.New()
				if err := t.run(ctx, io.MultiWriter(w, hash), false, e.server.database(), "pg_dump", "--format=custom", "--snapshot="+id,
					"--exclude-table-data=public.oidc_session_states", "--exclude-table-data=public.mobile_auth_codes"); err != nil {
					return err
				}
				phase(finalizing)
				m.DumpSHA256 = hex.EncodeToString(hash.Sum(nil))
				if m.KeyFingerprint, err = e.cipher.Fingerprint(); err != nil {
					return err
				}
				text, err := marshal(m)
				if err != nil {
					return err
				}
				return errors.Join(a.add(manifestEntry, text), a.add(keyEntry, key))
			}()
			return errors.Join(err, a.close())
		})
	})
}

// prepare fills a new database with a backup and makes it ready to replace that of the application. Of this installation it keeps the
// settings of backups and the key of secrets.
//
// Whatever is found out about the restore is written down with note, because others look at it at the same time.
func (e *engine) prepare(ctx context.Context, archive, password string, r *Restore, note func(change func()) error) error {
	phase := func(name string) error {
		var err error
		return errors.Join(note(func() { err = r.to(preparing, name, "") }), err)
	}
	directory := e.journal.path(r.OperationID + ".extract")
	if err := private(directory); err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	x, err := extract(ctx, archive, password, directory)
	if err != nil {
		return err
	}
	source := secret.WithKey(x.key)
	if fingerprint, err := source.Fingerprint(); err != nil {
		return err
	} else if fingerprint != x.manifest.KeyFingerprint {
		return failure("Backup key fingerprint mismatch")
	}
	fingerprint, err := e.cipher.Fingerprint()
	if err != nil {
		return err
	}
	if err := note(func() { r.BackupCreatedAt, r.KeyFingerprint = &x.manifest.CreatedAt, &fingerprint }); err != nil {
		return err
	}
	if err := phase("PREFLIGHT"); err != nil {
		return err
	}

	var local *manifest
	var kept string
	if err := e.server.with(ctx, e.server.database(), false, func(s *session) (err error) {
		if local, err = s.describe(ctx, e.version); err != nil {
			return err
		}
		kept, err = s.backupSettings(ctx)
		return err
	}); err != nil {
		return err
	}
	if err := compatible(x.manifest, local); err != nil {
		return err
	}
	t := newTools(e.server, local.PostgresMajor)
	if err := t.require(ctx, "pg_restore", local.PostgresMajor); err != nil {
		return err
	}
	extensions, err := e.createStaging(ctx, r, x.manifest, local.PostgresMajor, note)
	if err != nil {
		return err
	}
	if err := phase("RESTORING"); err != nil {
		return err
	}
	if err := e.fill(ctx, t, r, x.dump, extensions); err != nil {
		return err
	}
	if err := phase("SECRETS"); err != nil {
		return err
	}
	return e.server.with(ctx, *r.StagingDatabase, false, func(s *session) error {
		if err := s.replaceSecrets(ctx, source, e.cipher, kept); err != nil {
			return err
		}
		if err := phase("VALIDATING"); err != nil {
			return err
		}
		restored, err := s.describe(ctx, e.version)
		if err != nil {
			return err
		}
		if restored.SchemaFingerprint != x.manifest.SchemaFingerprint || !same(restored.Migrations, x.manifest.Migrations) || !maps.Equal(restored.Extensions, extensions) {
			return failure("Restored database metadata does not match the backup")
		}
		if err := s.validate(ctx); err != nil {
			return err
		}
		return s.exec(ctx, `ANALYZE`)
	})
}

// compatible fails when this backend could not work with the data of a backup.
func compatible(backup, local *manifest) error {
	switch {
	case backup.PostgresMajor > local.PostgresMajor:
		slog.Error("the backup is of a newer PostgreSQL", "backup", backup.PostgresMajor, "server", local.PostgresMajor)
		return failure("Backup was created on a newer PostgreSQL and cannot be restored onto this one")
	case !same(backup.Migrations, local.Migrations):
		slog.Error("the backup is of another version of GeoPulse", "backup", backup.ApplicationVersion, "migrations", len(backup.Migrations), "here", len(local.Migrations))
		return failure("Backup requires the same Flyway migration history")
	case backup.SchemaFingerprint != local.SchemaFingerprint:
		slog.Warn("the tables of this database are not exactly those of the backup; it is restored all the same")
	}
	return nil
}

// createStaging returns the extensions of the new database with their versions.
func (e *engine) createStaging(ctx context.Context, r *Restore, m *manifest, major int, note func(func()) error) (extensions map[string]string, err error) {
	return extensions, e.server.maintenance(ctx, func(s *session) error {
		original := e.server.database()
		oid, err := s.oid(ctx, original)
		if err != nil {
			return err
		}
		if err := note(func() { // before it exists, so that it is never forgotten
			r.OriginalDatabase, r.StagingDatabase, r.PreviousDatabase, r.OriginalOID = &original, new(r.stagingName()), new(r.previousName()), oid
		}); err != nil {
			return err
		}
		if extensions, err = s.extensionVersions(ctx, m, major); err != nil {
			return err
		}
		if err := s.createDatabase(ctx, *r.StagingDatabase, r.OriginalOID, e.server.app.User); err != nil {
			return err
		}
		staging, err := s.oid(ctx, *r.StagingDatabase)
		if err != nil {
			return err
		}
		return note(func() { r.StagingOID = staging })
	})
}

var schemaLine = regexp.MustCompile(`^\d+; \d+ \d+ SCHEMA - (.*) \S*$`)

// fill restores the dump. Extensions are installed before, because their versions may be others, and they bring some schemas.
func (e *engine) fill(ctx context.Context, t tools, r *Restore, dump string, extensions map[string]string) error {
	staging := *r.StagingDatabase
	schemas := map[string]bool{}
	if err := e.server.with(ctx, staging, true, func(s *session) (err error) {
		schemas, err = s.installExtensions(ctx, extensions, e.server.app.User)
		return err
	}); err != nil {
		return err
	}
	var all strings.Builder
	if err := t.run(ctx, &all, true, staging, "pg_restore", "--list", dump); err != nil {
		return err
	}
	var wanted strings.Builder
	for lines := bufio.NewScanner(strings.NewReader(all.String())); lines.Scan(); {
		if m := schemaLine.FindStringSubmatch(lines.Text()); m == nil || !schemas[m[1]] {
			wanted.WriteString(lines.Text() + "\n")
		}
	}
	list := filepath.Join(filepath.Dir(dump), "restore.list")
	if err := os.WriteFile(list, []byte(wanted.String()), 0o600); err != nil {
		return err
	}
	return t.run(ctx, io.Discard, true, staging, "pg_restore", "--dbname="+staging, "--exit-on-error", "--no-owner", "--no-acl", "--no-comments",
		"--role="+e.server.app.User, "--use-list="+list, dump)
}

// discard deletes the database of a restore that is not wanted any more.
func (e *engine) discard(ctx context.Context, r *Restore) error {
	if r.StagingDatabase == nil || r.StagingOID == 0 {
		return e.discardUnfinished(ctx, r)
	}
	if err := r.checkDatabases(e.server.database()); err != nil {
		return err
	}
	return e.server.maintenance(ctx, func(s *session) error {
		switch oid, err := s.oid(ctx, *r.StagingDatabase); {
		case err != nil || oid == 0:
			return err
		case oid != r.StagingOID:
			return errors.New("the database of the restore is another one than before; somebody has to look at it")
		}
		return s.exec(ctx, `DROP DATABASE `+quote(*r.StagingDatabase))
	})
}

// discardUnfinished is for the moment between creating the database and writing down its number. The name is made of a random one, so it is ours.
func (e *engine) discardUnfinished(ctx context.Context, r *Restore) error {
	if r.StagingDatabase == nil || *r.StagingDatabase != r.stagingName() {
		return nil
	}
	return e.server.maintenance(ctx, func(s *session) error { return s.exec(ctx, `DROP DATABASE IF EXISTS `+quote(*r.StagingDatabase)) })
}
