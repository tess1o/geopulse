package backup

import (
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// prepared is a restore whose database is ready to be used.
func prepared() *Restore {
	r := newRestore("backup.gpb")
	r.OriginalDatabase, r.StagingDatabase, r.PreviousDatabase = new("geopulse"), new(r.stagingName()), new(r.previousName())
	r.OriginalOID, r.StagingOID = 10, 11
	return r
}

func TestARestoreGoesOnlyForward(t *testing.T) {
	r := prepared()
	for _, step := range [][2]string{{"ACTIVATING", "CUTOVER"}, {"SWAPPED_PENDING_RESTART", "RESTARTING"}, {"COMPLETED", "COMPLETED"}} {
		if err := r.to(State(step[0]), step[1], ""); err != nil {
			t.Fatal(err)
		}
	}
	if r.blocks() || r.active() || r.Progress != 100 || r.check() != nil {
		t.Errorf("got %+v, %v", r, r.check())
	}
	for _, state := range slices.Sorted(maps.Keys(states)) {
		if state != completed && r.to(state, states[state].phases[0], "") == nil {
			t.Errorf("went from the end to %s", state)
		}
	}
	r = prepared()
	if r.to(swapped, "RESTARTING", "") == nil || r.to(activating, "RESTORING", "") == nil || r.State != preparing {
		t.Errorf("got %+v", r)
	}
	if err := r.to(preparationFailed, "FAILED", "no room"); err != nil || *r.Error != "no room" {
		t.Errorf("got %+v, %v", r, err)
	}
}

// Somebody may have edited the journal, or the disk was full. No database is renamed or dropped because of that.
func TestADamagedJournalIsRefused(t *testing.T) {
	directory := t.TempDir()
	j := journal(directory)
	if r, err := j.read(); r != nil || err != nil {
		t.Errorf("without a restore: %+v, %v", r, err)
	}
	good := prepared()
	if err := good.to(activating, "CUTOVER", ""); err != nil {
		t.Fatal(err)
	}
	if err := j.write(good); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(directory, stateFile)
	if r, err := j.read(); err != nil || r.OperationID != good.OperationID || r.State != activating || good.checkDatabases("geopulse") != nil {
		t.Errorf("got %+v, %v", r, err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read it: %v, %v", info.Mode(), err)
	}
	if good.checkDatabases("another") == nil {
		t.Error("the restore is of another database")
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(map[string]any){
		"operation": func(m map[string]any) { m["operationId"] = "1" }, "file name": func(m map[string]any) { m["fileName"] = "../x" }, "time": func(m map[string]any) { m["startedAt"] = "yesterday" },
		"state": func(m map[string]any) { m["state"] = "DONE" }, "phase": func(m map[string]any) { m["phase"] = "COMPLETED" }, "progress": func(m map[string]any) { m["progress"] = 1 },
		"name of the new database": func(m map[string]any) { m["stagingDatabase"] = "postgres" }, "name of the old database": func(m map[string]any) { m["previousDatabase"] = "postgres" },
		"no database": func(m map[string]any) { m["stagingDatabase"] = nil }, "the same database": func(m map[string]any) { m["stagingOid"] = 10 }, "number 0": func(m map[string]any) { m["originalOid"] = 0 },
	} {
		values := map[string]any{}
		if err := json.Unmarshal(text, &values); err != nil {
			t.Fatal(err)
		}
		change(values)
		changed, _ := json.Marshal(values)
		if err := os.WriteFile(file, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := j.read(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, content := range map[string]string{"empty": "", "cut off": string(text[:len(text)/2]), "too large": string(text) + strings.Repeat(" ", 1<<16)} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := j.read(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	os.WriteFile(filepath.Join(directory, "other.json"), text, 0o600)
	os.Remove(file)
	if err := os.Symlink("other.json", file); err != nil {
		t.Fatal(err)
	}
	if _, err := j.read(); err == nil {
		t.Error("a link: accepted")
	}
	bad := prepared()
	bad.Progress = 1
	if j.write(bad) == nil {
		t.Error("a restore that is not valid was written")
	}
}

func TestFilesOfBackups(t *testing.T) {
	directory := t.TempDir()
	write := func(name string, age time.Duration) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, time.Now(), time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good, linked := newName(), newName()
	path := write(good, 0)
	write("other.gpb", 0)
	write(good+".tmp", 0)
	if err := os.Symlink("other.gpb", filepath.Join(directory, linked)); err != nil {
		t.Fatal(err)
	}
	if files, err := list(directory); err != nil || len(files) != 1 || files[0].Name != good {
		t.Errorf("got %v, %v", files, err)
	}
	if got, err := resolve(directory, good); got != path || err != nil {
		t.Errorf("got %s, %v", got, err)
	}
	for _, wrong := range []string{"../" + good, good + "\n.log", "other.gpb", linked, newName(), "", "geopulse-full-backup-1700000000000-------------------------------------.gpb"} {
		if got, err := resolve(directory, wrong); err == nil {
			t.Errorf("%q is %s", wrong, got)
		}
	}
	prune(filepath.Join(directory, "other.gpb"), 1) // is no folder: only logged
	if files, err := list(filepath.Join(directory, "missing")); err != nil || len(files) != 0 {
		t.Errorf("got %v, %v", files, err)
	}

	stale, fresh := write("stale.gpb.part", 72*time.Hour), write("fresh.gpb.part", 0)
	outside := filepath.Join(t.TempDir(), "outside")
	os.WriteFile(outside, []byte("x"), 0o600)
	os.Chtimes(outside, time.Now(), time.Now().Add(-72*time.Hour))
	link := filepath.Join(directory, "link.gpb.part")
	os.Symlink(outside, link)
	deleteOld(directory, 48*time.Hour)
	deleteOld(filepath.Join(directory, "missing"), time.Hour)
	for path, want := range map[string]bool{stale: false, fresh: true, outside: true, link: true} {
		if _, err := os.Lstat(path); (err == nil) != want {
			t.Errorf("%s is there: %t", path, err == nil)
		}
	}
}

type disconnected struct{ room int }

func (d *disconnected) Write(p []byte) (int, error) {
	if d.room -= len(p); d.room < 0 {
		return 0, errors.New("the client has gone")
	}
	return len(p), nil
}

func TestATransferThatIsInterruptedIsNoFailureOfTheBackup(t *testing.T) {
	id := "the operation"
	s := &Service{last: Status{OperationID: &id, Status: "completed"}}
	content := strings.Repeat("x", 3<<18)
	if err := s.transfer(id, int64(len(content)), &disconnected{room: 1 << 18}, strings.NewReader(content)); err == nil {
		t.Error("the client has got everything")
	}
	if *s.last.Transfer != "failed" || *s.last.Transferred != 1<<18 || s.last.Status != "completed" {
		t.Errorf("got %s after %d bytes, the backup is %s", *s.last.Transfer, *s.last.Transferred, s.last.Status)
	}
	if err := s.transfer("an older one", int64(len(content)), io.Discard, strings.NewReader(content)); err != nil || *s.last.Transfer != "failed" {
		t.Errorf("an older download is shown: %s, %v", *s.last.Transfer, err)
	}
}
