package backup

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"
)

//openapi:schema RestoreOperationState
type State string

const (
	preparing         State = "PREPARING"  // the other database is being filled; everything goes on as usual
	activating        State = "ACTIVATING" // the databases change their names
	swapped           State = "SWAPPED_PENDING_RESTART"
	completed         State = "COMPLETED"
	preparationFailed State = "PREPARATION_FAILED"
	retryable         State = "ACTIVATION_RETRYABLE" // the old database is still used, and the other one is ready
	activationFailed  State = "ACTIVATION_FAILED"    // nobody knows which database is the right one
	discarded         State = "DISCARDED"
)

// states has for each state which phases it has, which states may follow, and what administrators and users are told.
var states = map[State]struct {
	phases []string
	next   []State
	text   string
}{
	preparing: {[]string{"UPLOAD", "PREFLIGHT", "RESTORING", "SECRETS", "VALIDATING"}, []State{activating, preparationFailed, retryable, activationFailed},
		"Restoration is being prepared in the background. GeoPulse remains available, but data and changes newer than this backup will be replaced when restoration activates."},
	activating: {[]string{"CUTOVER"}, []State{swapped, completed, retryable, activationFailed}, "Activating restored data. Please wait."},
	swapped: {[]string{"RESTARTING"}, []State{completed, retryable, activationFailed},
		"Restored data was activated. GeoPulse is stopping the backend to complete restoration. A configured supervisor may restart it automatically."},
	completed:         {[]string{"COMPLETED"}, nil, "Restoration completed. Please sign in again."},
	preparationFailed: {[]string{"FAILED", "INTERRUPTED"}, nil, "Restoration preparation failed. The original database remains active."},
	retryable: {[]string{"ACTIVATION_ROLLED_BACK"}, []State{activating, discarded, activationFailed},
		"Activation did not complete. The original database remains active and the prepared restore can be retried."},
	activationFailed: {[]string{"ACTIVATION_FAILED", "IDENTITY_MISMATCH"}, nil,
		"Restored data could not be activated. GeoPulse remains unavailable. Administrator action is required."},
	discarded: {[]string{"DISCARDED"}, nil, "Prepared restoration discarded. The original database remains active."},
}

// progress is what is shown for a phase, in percent.
var progress = map[string]int{"UPLOAD": 5, "PREFLIGHT": 20, "RESTORING": 35, "SECRETS": 75, "VALIDATING": 90, "CUTOVER": 95, "RESTARTING": 100, "COMPLETED": 100,
	"ACTIVATION_ROLLED_BACK": 95, "IDENTITY_MISMATCH": 95, "INTERRUPTED": 0, "FAILED": 0, "ACTIVATION_FAILED": 95, "DISCARDED": 0}

// Restore is a restore as it is on the disk, where it survives that the database is replaced. The format is that of the Java
// backend.
type Restore struct {
	OperationID      string  `json:"operationId"`
	State            State   `json:"state"`
	Phase            string  `json:"phase"`
	FileName         string  `json:"fileName"`
	BackupCreatedAt  *string `json:"backupCreatedAt"`
	OriginalDatabase *string `json:"originalDatabase"`
	StagingDatabase  *string `json:"stagingDatabase"`  // that gets the data of the backup, and then the name of the original
	PreviousDatabase *string `json:"previousDatabase"` // how the original is called afterwards
	OriginalOID      uint32  `json:"originalOid"`      // of the databases, which stay when the names change
	StagingOID       uint32  `json:"stagingOid"`
	KeyFingerprint   *string `json:"keyFingerprint"`
	Error            *string `json:"error"`
	StartedAt        string  `json:"startedAt"`
	UpdatedAt        string  `json:"updatedAt"`
	Progress         int     `json:"progress"`
}

func newRestore(fileName string) *Restore {
	now := instant(time.Now())
	return &Restore{OperationID: uuid.New().String(), State: preparing, Phase: "UPLOAD", FileName: fileName, StartedAt: now, UpdatedAt: now, Progress: progress["UPLOAD"]}
}

func instant(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func (r *Restore) suffix() string { return strings.ReplaceAll(r.OperationID, "-", "") }

func (r *Restore) stagingName() string  { return "gp_restore_" + r.suffix() }
func (r *Restore) previousName() string { return "gp_previous_" + r.suffix() }

// to changes the state. Why is "" when nothing is wrong.
func (r *Restore) to(next State, phase, why string) error {
	if next != r.State && !slices.Contains(states[r.State].next, next) || !slices.Contains(states[next].phases, phase) {
		return fmt.Errorf("a restore cannot go from %s to %s, %s", r.State, next, phase)
	}
	r.State, r.Phase, r.Progress, r.Error = next, phase, progress[phase], nil
	if why != "" {
		r.Error = &why
	}
	return nil
}

func (r *Restore) in(some ...State) bool { return r != nil && slices.Contains(some, r.State) }

// blocks tells whether nobody may use the application.
func (r *Restore) blocks() bool { return r.in(activating, swapped, activationFailed) }

// active tells whether no backup and no other restore may start.
func (r *Restore) active() bool {
	return r.in(preparing, activating, swapped, retryable, activationFailed)
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,255}$`)

// check fails when the databases are not those of this restore. A journal somebody has edited must not rename or drop others.
func (r *Restore) check() error {
	_, badID := uuid.Parse(r.OperationID)
	_, badStart := time.Parse(time.RFC3339, r.StartedAt)
	_, badUpdate := time.Parse(time.RFC3339, r.UpdatedAt)
	s, known := states[r.State]
	switch {
	case badID != nil || badStart != nil || badUpdate != nil || !plainName.MatchString(r.FileName):
		return errors.New("the restore journal has invalid values")
	case !known || !slices.Contains(s.phases, r.Phase) || r.Progress != progress[r.Phase]:
		return errors.New("state, phase and progress of the restore journal do not fit together")
	case r.in(activating, swapped, completed, retryable, activationFailed):
		return r.checkDatabases("")
	}
	return nil
}

// checkDatabases also compares with the name in the configuration, unless it is "".
func (r *Restore) checkDatabases(configured string) error {
	is := func(name *string, want string) bool { return name != nil && *name == want }
	switch {
	case configured != "" && !is(r.OriginalDatabase, configured):
		return errors.New("the restore is of another database than the configured one")
	case !is(r.StagingDatabase, r.stagingName()) || !is(r.PreviousDatabase, r.previousName()):
		return errors.New("the databases of the restore have unexpected names")
	case r.OriginalOID == 0 || r.StagingOID == 0 || r.OriginalOID == r.StagingOID:
		return errors.New("the databases of the restore have unexpected numbers")
	}
	return nil
}

// journal is the directory with the state of the latest restore, those before it, and files that are being worked on.
type journal string

func (j journal) path(parts ...string) string {
	return filepath.Join(append([]string{string(j)}, parts...)...)
}

const stateFile = "restore-state.json"

// read returns nil when nothing was ever restored.
func (j journal) read() (*Restore, error) {
	info, err := os.Lstat(j.path(stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<16 {
		return nil, errors.New("the restore journal is not a usual file")
	}
	text, err := os.ReadFile(j.path(stateFile))
	if err != nil {
		return nil, err
	}
	r := &Restore{}
	if err := json.Unmarshal(text, r); err != nil {
		return nil, fmt.Errorf("restore journal: %w", err)
	}
	return r, r.check()
}

func (j journal) write(r *Restore) error {
	r.UpdatedAt = instant(time.Now())
	return j.save(r, string(j), stateFile)
}

// archive keeps a restore that is over.
func (j journal) archive(r *Restore) error {
	if r == nil {
		return nil
	}
	return j.save(r, j.path("history"), r.OperationID+".json")
}

// save writes the file so that after a power failure there is either the old or the new one.
func (j journal) save(r *Restore, directory, name string) error {
	if err := r.check(); err != nil {
		return err
	}
	if err := private(directory); err != nil {
		return err
	}
	text, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(directory, "journal-*.tmp") // nobody else can read it
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(text)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(directory, name)); err != nil {
		return err
	}
	return syncDirectory(directory)
}

// syncDirectory makes sure that a new name in a directory survives a power failure.
func syncDirectory(directory string) error {
	d, err := os.Open(directory)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// private makes a directory only this user can enter.
func private(directory string) error {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	if info, err := os.Lstat(directory); err != nil {
		return err
	} else if !info.IsDir() {
		return errors.New("the working directory of backups must not be a link")
	}
	return os.Chmod(directory, 0o700)
}
