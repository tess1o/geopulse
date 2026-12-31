package backup_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const password = "backup password kept outside"

// binaries is where the programs of PostgreSQL 18 are, the version of the test server. Without them the test is skipped.
func binaries(t *testing.T) string {
	t.Helper()
	for _, directory := range []string{os.Getenv("GEOPULSE_TEST_POSTGRES_BINARIES"), "/usr/libexec/postgresql18", "/usr/lib/postgresql/18/bin", "/opt/homebrew/opt/libpq@18/bin"} {
		if _, err := exec.LookPath(filepath.Join(directory, "pg_dump")); directory != "" && err == nil {
			return directory
		}
	}
	t.Skip("needs pg_dump and pg_restore 18; GEOPULSE_TEST_POSTGRES_BINARIES says where they are")
	return ""
}

type fixture struct {
	*testkit.Backend
	t     *testing.T
	admin *testkit.User
	work  string
}

func start(t *testing.T) fixture {
	t.Parallel()
	work := filepath.Join(t.TempDir(), "work")
	b := testkit.Start(t, testkit.Env{"GEOPULSE_BACKUP_BINARY_DIRECTORY": binaries(t), "GEOPULSE_BACKUP_WORK_PATH": work})
	f := fixture{b, t, b.Admin("root"), work}
	f.Exec(`UPDATE users SET password_hash = 'x'`)
	t.Cleanup(func() { // the original database is kept by a restore
		ctx := context.Background()
		for _, name := range f.others() {
			if _, err := f.server().Exec(ctx, `DROP DATABASE "`+name+`"`); err != nil {
				t.Error(err)
			}
		}
	})
	return f
}

// lockKey is the number every backend of the database holds a lock with.
func (f fixture) lockKey() int64 {
	var hash int32
	for _, c := range f.DB.Config().ConnConfig.Database {
		hash = 31*hash + int32(c)
	}
	return 0x4750420000000000 ^ int64(uint32(hash))
}

// server is a connection to another database of the server.
func (f fixture) server() *pgx.Conn {
	c := f.DB.Config().ConnConfig.Copy()
	c.Database = "postgres"
	conn, err := pgx.ConnectConfig(context.Background(), c)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

// others returns the databases restores of this installation have made.
func (f fixture) others() (names []string) {
	journals, _ := filepath.Glob(filepath.Join(f.work, "history", "*.json"))
	for _, path := range append(journals, filepath.Join(f.work, "restore-state.json")) {
		text, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		id := regexp.MustCompile(`"operationId":"([^"]+)"`).FindSubmatch(text)
		suffix := strings.ReplaceAll(string(id[1]), "-", "")
		rows, err := f.server().Query(context.Background(), `SELECT datname::text FROM pg_database WHERE datname = ANY($1)`, []string{"gp_restore_" + suffix, "gp_previous_" + suffix})
		if err != nil {
			f.t.Fatal(err)
		}
		found, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			f.t.Fatal(err)
		}
		names = append(names, found...)
	}
	return names
}

func get(u *testkit.User, path string) M { return testkit.JSON[M](u.Get(path).Want(200)) }

func (f fixture) status() M { return get(f.admin, "/admin/backups/status") }

func (f fixture) setPassword() {
	f.admin.Put("/admin/backups/password", M{"password": password}).Want(200)
}

func (f fixture) wait(state string) M {
	f.t.Helper()
	var last M
	f.Eventually("restore is "+state, func() bool {
		if last = f.status(); last["state"] == "PREPARATION_FAILED" && state != "PREPARATION_FAILED" {
			f.t.Fatalf("got %v", last)
		}
		return last["state"] == state
	})
	return last
}

func TestABackupIsRestored(t *testing.T) {
	f := start(t)
	f.admin.Post("/admin/backups/run-now", nil).WantProblem(400, "INVALID_BACKUP_REQUEST") // no password
	f.setPassword()
	f.admin.Put("/admin/settings/keys/weather.pirate.api-key", M{"value": "hunter2"}).Want(204)
	f.User("anna").Post("/favorites/points", M{"name": "Home", "lat": 49.8, "lon": 24.0}).Want(201)
	made := testkit.JSON[M](f.admin.Post("/admin/backups/run-now", nil).Want(200))
	name := made["fileName"].(string)
	if st := f.status(); st["message"] == nil {
		t.Errorf("got %v", st)
	}
	if st := f.status(); st["status"] != "completed" || st["fileName"] != name || st["progressPercent"] != 100.0 || st["sizeBytes"] != made["sizeBytes"] {
		t.Errorf("got %v", st)
	}

	f.User("ben") // is not in the backup
	f.admin.Put("/admin/settings/keys/backup.retention.count", M{"value": "3"}).Want(204)
	f.admin.Post("/admin/backups/restore/local", M{"fileName": name, "password": password}).Want(202)
	<-f.Backups.Stopped
	f.admin.Get("/users/me").WantProblem(503, "RESTORE_IN_PROGRESS")
	if m := testkit.JSON[M](f.Anonymous().Get("/system/maintenance").Want(200)); m["blocked"] != true || m["restarting"] != true {
		t.Errorf("got %v", m)
	}
	f.Restart()
	if m := testkit.JSON[M](f.Anonymous().Get("/system/maintenance").Want(200)); m["state"] != "COMPLETED" || m["blocked"] != false || m["completedAt"] == "" {
		t.Errorf("got %v", m)
	}
	users := testkit.Value[string](f.Backend, `SELECT string_agg(full_name, ' ' ORDER BY full_name) FROM users`)
	keep := testkit.Value[string](f.Backend, `SELECT value FROM system_settings WHERE key = 'backup.retention.count'`)
	if users != "anna root" || keep != "3" {
		t.Errorf("got users %s, and %s backups are kept", users, keep)
	}
	v, err := f.Settings.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if key, err := v.Secret("weather.pirate.api-key"); key != "hunter2" || err != nil {
		t.Errorf("got %q, %v", key, err)
	}
	if left, _ := filepath.Glob(filepath.Join(f.work, "*")); len(left) != 1 || filepath.Base(left[0]) != "restore-state.json" {
		t.Errorf("left behind: %v", left)
	}
}

func (f fixture) make() string {
	f.t.Helper()
	return testkit.JSON[M](f.admin.Post("/admin/backups/run-now", nil).Want(200))["fileName"].(string)
}

func (f fixture) restore(name, password string) *testkit.Response {
	return f.admin.Post("/admin/backups/restore/local", M{"fileName": name, "password": password})
}

func TestARestoreThatFailsChangesNothing(t *testing.T) {
	f := start(t)
	f.setPassword()
	name := f.make()
	const path = "/admin/backups/restore/local"
	f.admin.Post(path, M{"fileName": name}).WantProblem(400, "INVALID_BACKUP_REQUEST")
	f.admin.Post(path, M{"fileName": "../" + name, "password": password}).WantProblem(400, "INVALID_BACKUP_REQUEST")
	f.admin.Post(path, M{"fileName": name, "password": strings.Repeat("x", 1025)}).WantProblem(400, "INVALID_BACKUP_REQUEST")
	f.admin.Post("/admin/backups/restore/retry", nil).WantProblem(409, "RESTORE_OPERATION_CONFLICT")

	f.restore(name, "another password").Want(202)
	if st := f.wait("PREPARATION_FAILED"); st["error"] != "Incorrect backup password or damaged backup" || st["phase"] != "failed" || st["environmentBlocked"] != false {
		t.Errorf("got %v", st)
	}
	f.Exec(`INSERT INTO flyway_schema_history SELECT 9999, '99', 'x', 'SQL', 'x', 1, 'x', now(), 1, true`)
	f.restore(name, password).Want(202)
	if st := f.wait("PREPARATION_FAILED"); st["error"] != "Backup requires the same Flyway migration history" {
		t.Errorf("got %v", st)
	}
	f.Exec(`DELETE FROM flyway_schema_history WHERE installed_rank = 9999`)

	f.Exec(`UPDATE users SET password_hash = NULL`)
	locked := f.make()
	f.restore(locked, password).Want(202)
	if st := f.wait("PREPARATION_FAILED"); st["error"] != "The backup does not contain an active administrator with login credentials" {
		t.Errorf("got %v", st)
	}
	if left := f.others(); len(left) != 0 {
		t.Errorf("databases are left: %v", left)
	}
	f.make() // possible again
	if st := f.status(); st["status"] != "completed" || st["state"] != nil {
		t.Errorf("a later backup is shown instead of the restore: got %v", st)
	}
}

func TestRestoreContinuesServingWhenCutoverJournalFails(t *testing.T) {
	f := start(t)
	f.setPassword()
	// The first settings refresh is preparation. Block the second just before cutover.
	f.Exec(`CREATE SEQUENCE restore_refresh;
		CREATE FUNCTION wait_for_restore_refresh() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF nextval('restore_refresh') = 2 THEN
				PERFORM 1 FROM pg_database WHERE datname = TG_ARGV[0] FOR UPDATE;
			END IF;
			RETURN NULL;
		END $$;
		CREATE TRIGGER wait_for_restore_refresh BEFORE DELETE ON system_settings
		FOR EACH STATEMENT EXECUTE FUNCTION wait_for_restore_refresh('` + f.DB.Config().ConnConfig.Database + `')`)
	name := f.make()
	original := testkit.Value[uint32](f.Backend, `SELECT oid FROM pg_database WHERE datname = current_database()`)
	tx, err := f.server().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM pg_database WHERE oid = $1 FOR UPDATE`, original); err != nil {
		t.Fatal(err)
	}
	f.restore(name, password).Want(202)
	f.WaitUntilBlocked(tx)
	path := filepath.Join(f.work, "restore-state.json")
	if err := os.Rename(path, path+".before"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Remove(path)
		if err := os.Rename(path+".before", path); err != nil {
			t.Error(err)
		}
	})
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.wait("PREPARATION_FAILED")
	f.admin.Get("/users/me").Want(200)
	if got := testkit.Value[uint32](f.Backend, `SELECT oid FROM pg_database WHERE datname = current_database()`); got != original {
		t.Errorf("database changed from %d to %d", original, got)
	}
	f.make() // the previous restore released its operation lock
}

func TestRestoreRetryKeepsCutoverLockWhenRestartJournalFails(t *testing.T) {
	f := start(t)
	f.setPassword()
	name := f.make()
	key := f.lockKey()
	other := f.server()
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_lock_shared($1)`, key); err != nil {
		t.Fatal(err)
	}
	f.restore(name, password).Want(202)
	f.wait("ACTIVATION_RETRYABLE")
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_unlock_shared($1)`, key); err != nil {
		t.Fatal(err)
	}
	f.admin.Post("/admin/backups/restore/retry", nil).Want(202)
	f.wait("ACTIVATING")
	path := filepath.Join(f.work, "restore-state.json")
	prior, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	<-f.Backups.Stopped
	f.Background.Wait()
	// Restore the last durable state so startup can reconcile the committed swap.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, prior, 0o600); err != nil {
		t.Fatal(err)
	}
	if m := testkit.JSON[M](f.Anonymous().Get("/system/maintenance").Want(200)); m["state"] != "SWAPPED_PENDING_RESTART" {
		t.Errorf("got %v", m)
	}
	var shared bool
	if err := other.QueryRow(t.Context(), `SELECT pg_try_advisory_lock_shared($1)`, key).Scan(&shared); err != nil || shared {
		t.Errorf("the finishing backend lost its exclusive lock: shared=%v, err=%v", shared, err)
	}
	f.Restart()
	f.wait("COMPLETED")
}

// The server notices a little later that the backend before has ended, and holds its lock until then.
func TestStartWhileTheLockOfTheBackendBeforeIsStillHeld(t *testing.T) {
	f := start(t)
	other := f.server()
	f.Stop()
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_lock($1)`, f.lockKey()); err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	go func() {
		time.Sleep(time.Second)
		_, err := other.Exec(t.Context(), `SELECT pg_advisory_unlock_all()`)
		released <- err
	}()
	f.Restart()
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	f.admin.Get("/users/me").Want(200)
}

// Two backends on one database: it can only be replaced when the other one has ended.
func TestARestoreWaitsForOtherBackends(t *testing.T) {
	f := start(t)
	f.setPassword()
	name := f.make()
	other := f.server()
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_lock_shared($1)`, f.lockKey()); err != nil {
		t.Fatal(err)
	}
	f.restore(name, password).Want(202)
	f.restore(name, password).WantProblem(409, "RESTORE_OPERATION_CONFLICT")
	if st := f.wait("ACTIVATION_RETRYABLE"); st["error"] != "Stop all other backend instances before retrying activation." || len(f.others()) != 1 {
		t.Errorf("got %v", st)
	}
	f.admin.Get("/users/me").Want(200)
	f.admin.Post("/admin/backups/run-now", nil).WantProblem(409, "BACKUP_OPERATION_CONFLICT")
	f.admin.Delete("/admin/backups/files/"+name).WantProblem(409, "BACKUP_OPERATION_CONFLICT")

	if st := testkit.JSON[M](f.admin.Post("/admin/backups/restore/discard", nil).Want(200)); st["state"] != "DISCARDED" || len(f.others()) != 0 {
		t.Errorf("got %v", st)
	}
	f.restore(name, password).Want(202)
	f.wait("ACTIVATION_RETRYABLE")
	f.Restart() // the prepared database is still known
	if _, err := other.Exec(t.Context(), `SELECT pg_advisory_unlock_all()`); err != nil {
		t.Fatal(err)
	}
	f.admin.Post("/admin/backups/restore/retry", nil).Want(202)
	<-f.Backups.Stopped
	f.Restart()
	if m := testkit.JSON[M](f.Anonymous().Get("/system/maintenance").Want(200)); m["state"] != "COMPLETED" {
		t.Errorf("got %v", m)
	}
}

// journal writes the state a backend has left when it was killed.
func (f fixture) journal(id, state, phase string, percent, original, staging int) {
	f.t.Helper()
	suffix := strings.ReplaceAll(id, "-", "")
	text := fmt.Sprintf(`{"operationId":%q,"state":%q,"phase":%q,"fileName":"a.gpb","backupCreatedAt":null,"originalDatabase":%q,"stagingDatabase":"gp_restore_%s","previousDatabase":"gp_previous_%s",
		"originalOid":%d,"stagingOid":%d,"keyFingerprint":null,"error":null,"startedAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z","progress":%d}`,
		id, state, phase, f.DB.Config().ConnConfig.Database, suffix, suffix, original, staging, percent)
	if err := os.WriteFile(filepath.Join(f.work, "restore-state.json"), []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func TestABackendThatWasKilledDuringARestore(t *testing.T) {
	f := start(t)
	f.setPassword()
	f.make()
	if err := os.MkdirAll(f.work, 0o700); err != nil {
		t.Fatal(err)
	}
	server := f.server()
	create := func(id string) (oid int) {
		name := "gp_restore_" + strings.ReplaceAll(id, "-", "")
		if _, err := server.Exec(t.Context(), `CREATE DATABASE `+name+` TEMPLATE template0`); err != nil {
			t.Fatal(err)
		}
		if err := server.QueryRow(t.Context(), `SELECT oid::int FROM pg_database WHERE datname = $1`, name).Scan(&oid); err != nil {
			t.Fatal(err)
		}
		return oid
	}
	original := testkit.Value[int](f.Backend, `SELECT oid::int FROM pg_database WHERE datname = current_database()`)

	first, second := uuid.New().String(), uuid.New().String()
	f.journal(first, "PREPARING", "RESTORING", 35, original, create(first))
	f.Restart()
	if st := f.status(); st["state"] != "PREPARATION_FAILED" || st["phase"] != "interrupted" || len(f.others()) != 0 {
		t.Errorf("got %v and databases %v", st, f.others())
	}
	f.journal(second, "ACTIVATING", "CUTOVER", 95, original, create(second))
	f.Restart()
	if st := f.status(); st["state"] != "ACTIVATION_RETRYABLE" || st["phase"] != "activation-rolled-back" {
		t.Errorf("got %v", st)
	}
	f.admin.Post("/admin/backups/restore/discard", nil).Want(200)

	// Somebody has changed the databases: nobody may use them until that is clear.
	f.journal(second, "ACTIVATING", "CUTOVER", 95, 1, 2)
	f.Restart()
	if st := f.status(); st["state"] != "ACTIVATION_FAILED" || st["restoreRequired"] != true || st["environmentBlocked"] != true {
		t.Errorf("got %v", st)
	}
	f.admin.Get("/users/me").WantProblem(503, "RESTORE_IN_PROGRESS")
	f.Anonymous().Get("/system/health").Want(200)
	f.admin.Delete("/auth/sessions/current").Want(200)
}

func TestBackupFiles(t *testing.T) {
	f := start(t)
	f.setPassword()
	f.Set("backup.retention.count", "2")
	names := []string{f.make(), f.make(), f.make()}
	list := func() (all []string) {
		for _, file := range testkit.JSON[[]M](f.admin.Get("/admin/backups/files").Want(200)) {
			all = append(all, file["fileName"].(string))
		}
		return all
	}
	if got := list(); !slices.Equal(got, []string{names[2], names[1]}) {
		t.Errorf("got %v, want the last two of %v", got, names)
	}
	downloaded := f.admin.Get("/admin/backups/files/" + names[2]).Want(200)
	if !strings.HasPrefix(string(downloaded.Body), "GEOPULSE-GPB\x00") || downloaded.Header.Get("Content-Disposition") != `attachment; filename="`+names[2]+`"` {
		t.Errorf("got %d bytes, %v", len(downloaded.Body), downloaded.Header)
	}
	f.admin.Get("/admin/backups/files/"+names[0]).WantProblem(400, "INVALID_BACKUP_REQUEST")
	f.admin.Get("/admin/backups/files/passwd").WantProblem(400, "INVALID_BACKUP_REQUEST")
	f.admin.Delete("/admin/backups/files/" + names[2]).Want(204)

	fresh := f.admin.Get("/admin/backups/download").Want(200)
	if st := f.status(); st["downloadTransfer"] != "completed" || st["downloadTransferredBytes"] != float64(len(fresh.Body)) || st["operation"] != "download" {
		t.Errorf("got %v", st)
	}
	if left, _ := filepath.Glob(filepath.Join(f.work, "downloads", "*")); len(left) != 0 || len(list()) != 1 {
		t.Errorf("left behind: %v, listed: %v", left, list())
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM audit_log WHERE target_type = 'BACKUP'`); n != 7 {
		t.Errorf("%d entries in the audit log", n)
	}
	f.User("anna").Get("/admin/backups/files").WantProblem(403, "ACCESS_DENIED")

	f.uploaded(fresh.Body)
	<-f.Backups.Stopped
}

func (f fixture) uploaded(file []byte) {
	f.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", `C:\fakepath\my backup.gpb`)
	part.Write(file)
	form.WriteField("password", password)
	form.Close()
	if got := testkit.JSON[M](f.admin.SendBody("POST", "/admin/backups/restore/upload", form.FormDataContentType(), body.Bytes()).Want(202)); got["state"] != "PREPARING" {
		f.t.Errorf("got %v", got)
	}
	if st := f.status(); st["fileName"] != "uploaded-backup.gpb" {
		f.t.Errorf("got %v", st)
	}
}

func TestSettingsOfBackups(t *testing.T) {
	f := start(t)
	config := func(changes M) M {
		c := get(f.admin, "/admin/backups/config")
		for k, v := range changes {
			c[k] = v
		}
		return c
	}
	for _, wrong := range []M{{"scheduledCron": " "}, {"localPath": ""}, {"localPath": "/dev/null/x"}, {"retentionCount": 0}, {"retentionCount": 366}, {"operationTimeoutMinutes": 1441}, {"healthMaxAgeDays": -1},
		{"healthAppriseEnabled": true}, {"healthAppriseEnabled": true, "healthAppriseRoutingMode": "KEY_TAG", "healthAppriseDestination": "x"}, {"password": "too short"},
		{"scheduledEnabled": true}, {"scheduledEnabled": true, "password": password, "scheduledCron": "every day"}} {
		f.admin.Put("/admin/backups/config", config(wrong)).WantProblem(400, "INVALID_BACKUP_REQUEST")
	}
	for _, wrong := range []any{nil, "", "eleven char", strings.Repeat("x", 1025)} {
		f.admin.Put("/admin/backups/password", M{"password": wrong}).WantProblem(400, "INVALID_BACKUP_REQUEST")
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM system_settings`); n != 0 {
		t.Errorf("%d settings are changed", n)
	}
	got := testkit.JSON[M](f.admin.Put("/admin/backups/config", config(M{"scheduledEnabled": true, "password": password, "retentionCount": 5})).Want(200))
	if got["scheduledEnabled"] != true || got["retentionCount"] != 5.0 || got["passwordConfigured"] != true || got["password"] != nil {
		t.Errorf("got %v", got)
	}
	if keys := testkit.Value[string](f.Backend, `SELECT string_agg(target_id, ' ' ORDER BY id) FROM audit_log`); keys != "backup.password backup.scheduled.enabled backup.retention.count" {
		t.Errorf("changed: %s", keys)
	}
}

func TestBackupsAreMadeOnTime(t *testing.T) {
	f := start(t)
	f.setPassword()
	go f.Backups.Schedule(t.Context())
	f.admin.Put("/admin/backups/config", M{"scheduledEnabled": true, "scheduledCron": "* * * * * ?", "localPath": get(f.admin, "/admin/backups/config")["localPath"], "retentionCount": 1, "operationTimeoutMinutes": 5}).Want(200)
	f.Eventually("a backup is made", func() bool { st := f.status(); return st["operation"] == "scheduled" && st["status"] == "completed" })
}
