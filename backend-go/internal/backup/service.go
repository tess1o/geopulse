package backup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Service makes and restores full backups, one at a time.
type Service struct {
	db         *pg.Pool
	cfg        config.Backup
	settings   *settings.Store
	background *background.Group
	engine     *engine
	locks      *locks

	// Stopped is closed when the database was replaced and this backend must end. Whoever has started it starts it again.
	Stopped chan struct{}

	mu      sync.Mutex
	last    Status        // of the last backup, or the one that is being made
	output  string        // the file it is written to
	restore *Restore      // the last one, or nil
	changed chan struct{} // tells the scheduler that its settings have changed
}

func NewService(db *pg.Pool, cfg *config.Config, values *settings.Store, cipher *secret.Cipher, background *background.Group, version string) *Service {
	server := &server{cfg.Database.ConnConfig, cfg.Backup}
	return &Service{db: db, cfg: cfg.Backup, settings: values, background: background, locks: &locks{server: server}, Stopped: make(chan struct{}), changed: make(chan struct{}, 1),
		engine: &engine{server, journal(cfg.Backup.WorkDirectory), cipher, version}, last: Status{Status: "idle"}}
}

// What a backup is doing.
const (
	snapshot   = "snapshot"
	dumping    = "dumping"
	finalizing = "finalizing"
)

var phaseTexts = map[string]string{snapshot: "Creating a consistent PostgreSQL snapshot", dumping: "Exporting database data",
	finalizing: "Encrypting and finalizing the backup archive"}

func errInvalid(detail string) error { return problem.BadRequest("INVALID_BACKUP_REQUEST", detail) }
func errBusy(detail string) error    { return problem.Conflict("BACKUP_OPERATION_CONFLICT", detail) }

const errFailed = "Could not create encrypted backup. Verify the backup password, client tools, permissions, and free disk space."

// Begin finds out at the start what has become of a restore, before anything else uses the database.
func (s *Service) Begin(ctx context.Context) error {
	r, err := s.engine.journal.read()
	if err != nil {
		return err // better no backend than one that works with the wrong database
	}
	s.restore = r
	if err := s.reconcile(ctx); err != nil {
		return err
	}
	deleteOld(s.engine.journal.path("downloads"), 48*time.Hour)
	if err := s.locks.begin(ctx); errors.Is(err, errOthersActivate) {
		return err
	} else if err != nil {
		slog.Error("backups are not possible", "error", err)
	}
	return nil
}

func (s *Service) reconcile(ctx context.Context) error {
	r := s.restore
	switch {
	case r.in(activating, swapped):
		if err := r.checkDatabases(s.engine.server.database()); err != nil {
			return err
		}
		original, restored, err := s.engine.which(ctx, r)
		switch {
		case err != nil:
			return err
		case restored:
			slog.Info("the database of a backup is in use now", "operation", r.OperationID)
			return s.to(completed, "COMPLETED", "")
		case original:
			return s.to(retryable, "ACTIVATION_ROLLED_BACK", "Activation did not commit. The original database is active and the prepared restore can be retried.")
		}
		return s.to(activationFailed, "IDENTITY_MISMATCH", "The configured database identity does not match the recorded original or staged database.")
	case r.in(preparing):
		why := "Restore preparation was interrupted. The original database remains active."
		if err := s.engine.discard(ctx, r); err != nil {
			slog.Error("the database of an interrupted restore is still there", "database", *r.StagingDatabase, "error", err)
			why += " Staging cleanup requires administrator attention."
		}
		if err := errors.Join(os.RemoveAll(s.engine.journal.path(r.OperationID+".extract")), os.RemoveAll(s.engine.journal.path(r.OperationID+".gpb"))); err != nil {
			why += " Temporary-file cleanup requires administrator attention."
		}
		return s.to(preparationFailed, "INTERRUPTED", why)
	}
	return nil
}

// to changes the state of the restore on the disk as well. The caller holds the mutex, or nobody else is there yet.
func (s *Service) to(next State, phase, why string) error {
	r := *s.restore
	if err := r.to(next, phase, why); err != nil {
		return err
	}
	err := s.engine.journal.write(&r)
	// Cutover requires a durable record. Other transitions report an outcome that already happened.
	if err == nil || next != activating {
		s.restore = &r
	}
	return err
}

func (s *Service) change(next State, phase, why string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.to(next, phase, why)
}

// Blocked tells whether nobody may use the application because the database is being replaced, or it is unclear which one is right.
func (s *Service) Blocked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restore.blocks()
}

// timeout is how long a backup or a restore may take.
func (s *Service) timeout(ctx context.Context) (context.Context, context.CancelFunc, settings.Values, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, nil, v, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(max(1, v.Int("backup.operation.timeout-minutes")))*time.Minute)
	return ctx, cancel, v, nil
}

// begin starts a backup unless something else is going on.
func (s *Service) begin(ctx context.Context, kind string) (id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	const busy = "Another backup or restore is already running"
	if s.last.BackupRunning || s.restore.active() {
		return "", errBusy(busy)
	}
	if ok, err := s.locks.start(ctx); err != nil {
		return "", err
	} else if !ok {
		return "", errBusy(busy)
	}
	id = uuid.New().String()
	s.output = ""
	s.last = Status{OperationID: &id, BackupRunning: true, Status: "running", Operation: &kind, Phase: new(snapshot), BytesWritten: new(int64(0)),
		Message: message("backup.creating", "Creating encrypted PostgreSQL backup"), StartedAt: new(time.Now().UTC())}
	slog.Info("backup begins", "operation", id, "kind", kind)
	return id, nil
}

// finish takes the result of a backup.
func (s *Service) finish(name string, size int64, err error) {
	s.locks.finish(context.Background())
	s.mu.Lock()
	defer s.mu.Unlock()
	s.output = ""
	s.last.BackupRunning, s.last.CompletedAt = false, new(time.Now().UTC())
	if err != nil {
		slog.Error("backup failed", "operation", *s.last.OperationID, "error", err)
		s.last.Status, s.last.Error = "failed", new(shownError(err))
		return
	}
	slog.Info("backup is complete", "operation", *s.last.OperationID, "file", name, "bytes", size)
	s.last.Status, s.last.FileName, s.last.SizeBytes, s.last.BytesWritten, s.last.Progress = "completed", &name, &size, new(size), new(100)
	s.last.Message = message("backup.completed", "Backup completed successfully.")
}

func shownError(err error) string {
	if p, ok := errors.AsType[*problem.Error](err); ok {
		return p.Detail
	}
	return errFailed
}

// made returns the error for the client.
func made(err error) error {
	if _, ok := errors.AsType[*problem.Error](err); ok || err == nil {
		return err
	}
	return problem.Internal("BACKUP_FAILED", errFailed)
}

func (s *Service) writing(name, path string) func(string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last.FileName, s.output = &name, path
	return func(phase string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.last.Phase, s.last.Message = &phase, message("backup."+phase, phaseTexts[phase])
	}
}

func backupPassword(v settings.Values) (string, error) {
	password, err := v.Secret("backup.password")
	if err == nil && password == "" {
		err = errInvalid("Configure a backup password first and save a recovery copy outside GeoPulse")
	}
	return password, err
}

func folder(v settings.Values) string { return filepath.Clean(v.String("backup.local.path")) }

// Make writes a backup into the folder of the server.
func (s *Service) Make(ctx context.Context, kind string) (file File, operation string, err error) {
	if operation, err = s.begin(ctx, kind); err != nil {
		return file, "", err
	}
	defer func() { s.finish(file.Name, file.Size, err); err = made(err) }()
	ctx, cancel, v, err := s.timeout(ctx)
	if err != nil {
		return file, operation, err
	}
	defer cancel()
	password, err := backupPassword(v)
	if err != nil {
		return file, operation, err
	}
	directory, name := folder(v), newName()
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return file, operation, err
	}
	path := filepath.Join(directory, name)
	unfinished := path + ".tmp"
	defer os.Remove(unfinished)
	if err := s.engine.make(ctx, unfinished, password, s.writing(name, unfinished)); err != nil {
		return file, operation, err
	}
	if err := errors.Join(os.Rename(unfinished, path), syncDirectory(directory)); err != nil {
		return file, operation, err
	}
	prune(directory, v.Int("backup.retention.count"))
	info, err := os.Stat(path)
	if err != nil {
		return file, operation, err
	}
	return File{name, info.Size(), info.ModTime()}, operation, nil
}

// makeDownload writes a backup that is only for one download. The caller deletes it.
func (s *Service) makeDownload(ctx context.Context) (path string, file File, operation string, err error) {
	if operation, err = s.begin(ctx, "download"); err != nil {
		return "", file, "", err
	}
	defer func() { s.finish(file.Name, file.Size, err); err = made(err) }()
	ctx, cancel, v, err := s.timeout(ctx)
	if err != nil {
		return "", file, operation, err
	}
	defer cancel()
	password, err := backupPassword(v)
	if err != nil {
		return "", file, operation, err
	}
	directory := s.engine.journal.path("downloads")
	if err := errors.Join(private(string(s.engine.journal)), private(directory)); err != nil {
		return "", file, operation, err
	}
	name := newName()
	path = filepath.Join(directory, name+".part")
	if err := s.engine.make(ctx, path, password, s.writing(name, path)); err != nil {
		return "", file, operation, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", file, operation, err
	}
	return path, File{name, info.Size(), info.ModTime()}, operation, nil
}

// transfer copies a backup to the client and shows how far that is.
func (s *Service) transfer(operation string, size int64, out io.Writer, in io.Reader) error {
	show := func(state string, bytes int64) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.last.OperationID != nil && *s.last.OperationID == operation {
			s.last.Transfer, s.last.Transferred = &state, &bytes
		}
	}
	show("running", 0)
	var sent int64
	buffer := make([]byte, 1<<18)
	for {
		n, err := in.Read(buffer)
		if n > 0 {
			if _, err := out.Write(buffer[:n]); err != nil {
				show("failed", sent)
				return err
			}
			sent += int64(n)
			show("running", sent)
		}
		if err == io.EOF {
			show("completed", size)
			return nil
		}
		if err != nil {
			show("failed", sent)
			return err
		}
	}
}

// Files returns the backups in the folder of the server, the latest first.
func (s *Service) Files(ctx context.Context) ([]File, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	files, err := list(folder(v))
	if err != nil {
		slog.Error("the backups cannot be listed", "error", err)
		return nil, problem.Internal("BACKUP_FAILED", "Failed to list local backup files. Check the configured backup folder.")
	}
	return files, nil
}

func (s *Service) path(ctx context.Context, file string) (string, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return "", err
	}
	return resolve(folder(v), file)
}

func (s *Service) deleteFile(ctx context.Context, file string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	const busy = "Cannot delete a backup while another backup or restore is running"
	if s.last.BackupRunning || s.restore.active() {
		return errBusy(busy)
	}
	if ok, err := s.locks.start(ctx); err != nil {
		return err
	} else if !ok {
		return errBusy(busy)
	}
	defer s.locks.finish(context.WithoutCancel(ctx))
	path, err := s.path(ctx, file)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		slog.Error("the backup cannot be deleted", "error", err)
		return problem.Internal("BACKUP_FAILED", "Failed to delete the local backup. Check backup folder permissions.")
	}
	return nil
}

// Schedule makes backups at the times in the settings.
func (s *Service) Schedule(ctx context.Context) {
	for ctx.Err() == nil {
		v, err := s.settings.Get(ctx)
		wait := time.Minute // then the settings are looked at again: another backend may have changed them
		var next time.Time
		if err == nil && v.Bool("backup.scheduled.enabled") {
			times, err := background.ParseSchedule(v.String("backup.scheduled.cron"))
			if err != nil {
				slog.Error("no backups are made: the schedule is not valid", "error", err)
			} else if times != nil {
				if next = times.Next(time.Now().UTC()); !next.IsZero() {
					wait = min(wait, time.Until(next))
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.changed:
			continue
		case <-time.After(wait):
		}
		if next.IsZero() || time.Now().Before(next) || s.background.Ready(ctx) != nil {
			continue
		}
		if _, _, err := s.Make(ctx, "scheduled"); err != nil {
			slog.Error("no scheduled backup", "error", err)
		}
	}
}

// SettingChanged makes the scheduler look at the settings.
func (s *Service) SettingChanged(context.Context, string) error {
	select {
	case s.changed <- struct{}{}:
	default:
	}
	return nil
}

const mostPassword = 1024

// length counts like Java and JavaScript.
func length(text string) int { return len(utf16.Encode([]rune(text))) }

var uploadName = regexp.MustCompile(`[^/\\]*$`)

// Restore begins to fill another database with a backup, which is copied first. When that has worked, the database is replaced and the backend ends.
func (s *Service) Restore(ctx context.Context, source func(path string) error, fileName, password string) (*Restore, error) {
	switch {
	case password == "":
		return nil, errInvalid("The source backup password is required")
	case length(password) > mostPassword:
		return nil, errInvalid("The source backup password must be at most 1024 characters")
	}
	if fileName = uploadName.FindString(fileName); !plainName.MatchString(fileName) || strings.Trim(fileName, ".") == "" {
		fileName = "uploaded-backup.gpb"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	busy := problem.Conflict("RESTORE_OPERATION_CONFLICT", "Another backup or restore is already running")
	if s.last.BackupRunning || s.restore.active() {
		return nil, busy
	}
	if ok, err := s.locks.start(ctx); err != nil {
		return nil, err
	} else if !ok {
		return nil, busy
	}
	fail := func(err error) error {
		s.locks.finish(context.WithoutCancel(ctx))
		slog.Error("a restore cannot begin", "error", err)
		return problem.Internal("RESTORE_PREPARATION_FAILED", "Could not prepare the restore. Check persistent working storage and database permissions.")
	}
	r := newRestore(fileName)
	if err := errors.Join(s.engine.journal.archive(s.restore), s.engine.journal.write(r)); err != nil {
		return nil, fail(err)
	}
	s.restore = r
	archive := s.engine.journal.path(r.OperationID + ".gpb")
	if err := source(archive); err != nil {
		os.Remove(archive)
		return nil, fail(errors.Join(err, s.to(preparationFailed, "FAILED", "Could not stage the uploaded backup. Check persistent working storage.")))
	}
	ctx, cancel, _, err := s.timeout(ctx)
	if err != nil {
		os.Remove(archive)
		return nil, fail(errors.Join(err, s.to(preparationFailed, "FAILED", "The settings cannot be read.")))
	}
	slog.Info("restore begins", "operation", r.OperationID, "file", fileName)
	s.background.Go(func(stop context.Context) {
		defer cancel()
		defer context.AfterFunc(stop, cancel)()
		defer os.Remove(archive)
		s.prepare(ctx, archive, password, r)
	})
	shown := *r
	return &shown, nil
}

func (s *Service) prepare(ctx context.Context, archive, password string, r *Restore) {
	err := s.engine.prepare(ctx, archive, password, r, func(change func()) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		change()
		return s.engine.journal.write(r)
	})
	if err == nil {
		err = s.activate(ctx, r)
	}
	if err == nil {
		return
	}
	slog.Error("restore failed", "operation", r.OperationID, "error", err)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.restore.in(preparing) {
		return
	}
	why := "Database restoration or secret validation failed. Verify backup compatibility and restore permissions."
	if f, ok := errors.AsType[failure](err); ok {
		why = f.Error()
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := s.engine.discard(cleanup, r); err != nil {
		slog.Error("the database of a failed restore is still there", "error", err)
		why += " Staging cleanup requires administrator attention."
	}
	if err := s.to(preparationFailed, "FAILED", why); err != nil {
		slog.Error("the restore journal cannot be written", "error", err)
	}
	s.locks.finish(cleanup)
}

// drain is how long requests and jobs have to finish before their connections are closed. Tests make it shorter.
var drain = 3 * time.Second

// activate replaces the database. Before that, errors leave everything as it was. After it this backend ends in any case.
func (s *Service) activate(ctx context.Context, r *Restore) error {
	if err := s.engine.ready(ctx, r); err != nil {
		return err
	}
	if err := s.engine.refresh(ctx, r); err != nil {
		return err
	}
	if now, err := s.engine.cipher.Fingerprint(); err != nil || r.KeyFingerprint == nil || now != *r.KeyFingerprint {
		return errors.Join(failure("The destination encryption key changed after restore preparation"), err)
	}
	alone, err := s.locks.takeAlone(ctx)
	if errors.Is(err, errLostLock) {
		slog.Error("the backend ends, because another one may be replacing the database", "error", err)
		defer close(s.Stopped)
		return s.change(activationFailed, "ACTIVATION_FAILED", "Restore coordination lock could not be recovered. The backend must restart before recovery.")
	}
	if err != nil {
		return err
	}
	if !alone {
		defer s.locks.finish(context.WithoutCancel(ctx))
		return s.change(retryable, "ACTIVATION_ROLLED_BACK", "Stop all other backend instances before retrying activation.")
	}
	if err := s.change(activating, "CUTOVER", ""); err != nil { // from now on requests are refused
		return err
	}
	resume := s.background.Pause()
	select {
	case <-time.After(drain):
	case <-ctx.Done():
		resume()
		s.locks.finish(context.WithoutCancel(ctx))
		return s.change(retryable, "ACTIVATION_ROLLED_BACK", "Activation was interrupted before the database pool closed. The prepared restore can be retried.")
	}
	defer close(s.Stopped)
	s.cfg.Cutover.Store(true)
	err = s.engine.swap(ctx, r)
	if err == nil {
		return s.change(swapped, "RESTARTING", "")
	}
	slog.Error("the database was not replaced", "error", err)
	check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	switch original, restored, err := s.engine.which(check, r); {
	case err == nil && restored:
		return s.change(swapped, "RESTARTING", "")
	case err == nil && original:
		return s.change(retryable, "ACTIVATION_ROLLED_BACK", "Database activation rolled back. The original database remains active after backend restart.")
	}
	return s.change(activationFailed, "ACTIVATION_FAILED", "Activation outcome could not be verified. Inspect the recorded database OIDs before recovery.")
}

func errNoRestore() error {
	return problem.Conflict("RESTORE_OPERATION_CONFLICT", "No retryable prepared restore is available")
}

// retry tries once more to replace the database with one that is ready.
func (s *Service) retry(ctx context.Context) (Restore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.restore
	if !r.in(retryable) {
		return Restore{}, errNoRestore()
	}
	if ok, err := s.locks.start(ctx); err != nil {
		return Restore{}, err
	} else if !ok {
		return Restore{}, errNoRestore()
	}
	ctx, cancel, _, err := s.timeout(ctx)
	if err != nil {
		return Restore{}, err
	}
	s.background.Go(func(stop context.Context) {
		defer cancel()
		defer context.AfterFunc(stop, cancel)()
		if err := s.activate(ctx, r); err != nil {
			slog.Error("the prepared restore was not activated", "error", err)
			select {
			case <-s.Stopped: // startup reconciles the recorded OIDs after cutover
				return
			default:
			}
			s.locks.finish(context.WithoutCancel(ctx))
			if err := s.change(retryable, "ACTIVATION_ROLLED_BACK", "Activation retry failed before database cutover."); err != nil {
				slog.Error("the restore journal cannot be written", "error", err)
			}
		}
	})
	return *r, nil
}

// drop gives up a restore that is ready, and deletes its database.
func (s *Service) drop(ctx context.Context) (Restore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.restore.in(retryable) {
		return Restore{}, errNoRestore()
	}
	if err := s.engine.discard(ctx, s.restore); err != nil {
		slog.Error("a prepared restore cannot be given up", "error", err)
		return Restore{}, problem.Internal("RESTORE_PREPARATION_FAILED", "Could not discard staging. Check database connections and permissions.")
	}
	err := s.to(discarded, "DISCARDED", "")
	s.locks.finish(context.WithoutCancel(ctx))
	return *s.restore, err
}

// Close gives the locks back.
func (s *Service) Close() { s.locks.close() }
