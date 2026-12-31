package backup_test

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// A backup made while somebody writes is that of one moment, and its secrets are readable where it is restored, although that installation has another key.
func TestABackupMovesToAnInstallationWithAnotherKey(t *testing.T) {
	from := start(t)
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	key := []byte("another key of thirty-two bytes!")
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(t.TempDir(), "work")
	b := testkit.Start(t, testkit.Env{"GEOPULSE_BACKUP_BINARY_DIRECTORY": binaries(t), "GEOPULSE_BACKUP_WORK_PATH": work, "GEOPULSE_AI_ENCRYPTION_KEY_LOCATION": "file:" + keyFile})
	to := fixture{b, t, b.Admin("other"), work}
	to.Exec(`UPDATE users SET password_hash = 'x'`)
	t.Cleanup(func() {
		for _, name := range to.others() {
			if _, err := to.server().Exec(context.Background(), `DROP DATABASE "`+name+`"`); err != nil {
				t.Error(err)
			}
		}
	})

	from.setPassword()
	from.admin.Put("/admin/settings/keys/weather.pirate.api-key", M{"value": "system secret"}).Want(204)
	from.admin.Post("/admin/geocoding/providers", M{"name": "mine", "displayName": "Mine", "type": "photon", "url": "http://x", "headers": M{"X-Key": "geocoding secret"}}).Want(201)
	from.admin.Post("/admin/oidc-providers", M{"name": "own", "displayName": "Own", "clientId": "c", "clientSecret": "OIDC secret", "discoveryUrl": "http://x"}).Want(201)
	from.admin.Put("/integrations/ai", M{"enabled": true, "openaiApiUrl": "http://127.0.0.1:1", "openaiModel": "kept", "openaiApiKey": "AI secret", "apiKeyRequired": true}).Want(204)
	if r := from.admin.Post("/gps/sources", M{"type": "OWNTRACKS", "username": "phone", "password": "source password", "payloadEncryptionSecret": "OwnTracks secret", "active": true}); r.Status/100 != 2 {
		t.Fatalf("got %d %s", r.Status, r.Body)
	}

	stop, stopped := make(chan struct{}), make(chan struct{})
	begun := make(chan struct{}) // the backup must not be older than the first moment
	first := sync.OnceFunc(func() { close(begun) })
	go func() {
		defer close(stopped)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			tx, err := from.DB.Begin(context.Background())
			if err != nil {
				return
			}
			tx.Exec(context.Background(), `UPDATE users SET full_name = $1`, fmt.Sprint("moment ", i))
			tx.Exec(context.Background(), `INSERT INTO system_settings (key, value, value_type, category, updated_at) VALUES ('test.moment', $1, 'STRING', 'test', now()) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, fmt.Sprint("moment ", i))
			if tx.Commit(context.Background()) == nil {
				first()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	select {
	case <-begun:
	case <-stopped:
		t.Fatal("nothing was written")
	}
	file := from.admin.Get("/admin/backups/download").Want(200).Body
	close(stop)
	<-stopped

	to.uploaded(file)
	<-to.Backups.Stopped
	to.Restart()
	if got := testkit.Value[string](to.Backend, `SELECT (SELECT full_name FROM users) || ' = ' || (SELECT value FROM system_settings WHERE key = 'test.moment')`); strings.Count(got, strings.Split(got, " = ")[0]) != 2 {
		t.Errorf("parts of the backup are of different moments: %s", got)
	}
	cipher := secret.WithKey(key)
	decrypt := func(query string) string {
		t.Helper()
		text, err := cipher.Decrypt(testkit.Value[string](to.Backend, query), secret.KeyID)
		if err != nil {
			t.Errorf("%s: %v", query, err)
		}
		return text
	}
	for query, want := range map[string]string{
		`SELECT value FROM system_settings WHERE key = 'weather.pirate.api-key'`: "system secret",
		`SELECT client_secret_encrypted FROM oidc_providers`:                     "OIDC secret",
		`SELECT headers_json FROM geocoding_provider_configs`:                    `{"X-Key":"geocoding secret"}`,
		`SELECT payload_encryption_secret_encrypted FROM gps_source_config`:      "OwnTracks secret",
	} {
		if got := decrypt(query); got != want {
			t.Errorf("%s: got %q", query, got)
		}
	}
	var assistant struct{ OpenaiAPIKey, OpenaiModel string }
	if err := json.Unmarshal([]byte(decrypt(`SELECT ai_settings_encrypted FROM users WHERE ai_settings_encrypted IS NOT NULL`)), &assistant, json.MatchCaseInsensitiveNames(true)); err != nil || assistant.OpenaiModel != "kept" {
		t.Errorf("got %+v, %v", assistant, err)
	}
	if got, err := cipher.Decrypt(assistant.OpenaiAPIKey, secret.KeyID); got != "AI secret" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestADownloadThatFailsLeavesNoFile(t *testing.T) {
	f := start(t)
	f.admin.Get("/admin/backups/download").WantProblem(400, "INVALID_BACKUP_REQUEST") // there is no password
	f.setPassword()
	f.Exec(`ALTER TABLE flyway_schema_history RENAME TO hidden`)
	if r := f.admin.Get("/admin/backups/download"); r.Status < 400 {
		t.Fatalf("got %d", r.Status)
	}
	if st := f.status(); st["status"] != "failed" || st["backupRunning"] != false {
		t.Errorf("got %v", st)
	}
	if left, _ := filepath.Glob(filepath.Join(f.work, "downloads", "*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// While nobody knows which database is the right one, administrators can still look and try again, and nobody else gets in by writing an address in another way.
func TestWhatCanBeReachedWhileBlocked(t *testing.T) {
	f := start(t)
	if err := os.MkdirAll(f.work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.journal("11111111-1111-4111-8111-111111111111", "ACTIVATING", "CUTOVER", 95, 1, 2)
	f.Restart()
	refused := func(r *testkit.Response) {
		t.Helper()
		if r.WantProblem(503, "RESTORE_IN_PROGRESS"); r.Header.Get("X-GeoPulse-Restore-Blocked") != "true" || r.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("got %v", r.Header)
		}
	}
	refused(f.Anonymous().Post("/registrations", M{"email": "a@example.com"}))
	refused(f.admin.Get("/admin/users"))
	refused(f.admin.Get("/system/maintenance/../../admin/users"))
	refused(f.admin.Get("/admin/users/?x=/system/maintenance"))
	refused(f.admin.Get("/admin/./users"))
	for _, path := range []string{"/system/maintenance", "/system/health", "/admin/backups/status"} {
		f.admin.Get(path).Want(200)
	}
	for _, path := range []string{"/admin/backups/restore/retry", "/admin/backups/restore/discard"} { // are answered, although nothing can be done
		if r := f.admin.Post(path, nil); r.Status == 503 || r.Status < 400 {
			t.Errorf("%s: got %d %s", path, r.Status, r.Body)
		}
	}
}

func TestSettingsComeBackToTheSameInstallation(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_DELAY_MS": "1", "GEOPULSE_GEOCODING_FALLBACK_PROVIDER": ""})
	admin := b.Admin("root")
	const level = "/admin/settings/keys/system.logging.application-level"
	admin.Put("/admin/settings/keys/weather.pirate.api-key", M{"value": "hunter2"}).Want(204)
	admin.Post("/admin/geocoding/providers", M{"name": "mine", "displayName": "Mine", "type": "photon", "url": "http://x", "headers": M{"X-Key": "header secret"}}).Want(201)
	admin.Post("/admin/oidc-providers", M{"name": "own", "displayName": "Own", "clientId": "c", "clientSecret": "s3cret", "discoveryUrl": "http://x"}).Want(201)
	file := testkit.JSON[M](admin.Get("/admin/backups/settings/exports").Want(200))
	entry := testkit.Value[string](b, `SELECT target_id || ' ' || details::text FROM audit_log WHERE action_type = 'ADMIN_SETTINGS_EXPORTED'`)
	for _, part := range []string{"admin-settings-backup", `"oidcProviders": 1`, `"customGeocodingProviders": 1`, `"settings": `} {
		if !strings.Contains(entry, part) {
			t.Errorf("%s is not in %s", part, entry)
		}
	}
	for _, private := range []string{"hunter2", "header secret", "s3cret"} {
		if strings.Contains(entry, private) {
			t.Errorf("%s is in the audit log", private)
		}
	}
	configured := func() []string {
		return strings.Split(testkit.Value[string](b, `SELECT coalesce(string_agg(key || '=' || value, ' ' ORDER BY key), '') FROM system_settings WHERE key LIKE 'system.logging%'`), " ")
	}
	admin.Put(level, M{"value": "WARN"}).Want(204) // was not in the file, so it goes back to the default
	result := testkit.JSON[M](load(admin, file).Want(200))
	if got := configured(); len(result["unsupportedSettings"].([]any)) != 0 || got[0] != "" {
		t.Errorf("got %v and the level %v", result, got)
	}
	for i, s := range file["settings"].([]any) {
		if s.(M)["key"] == "system.logging.application-level" {
			file["settings"].([]any)[i].(M)["value"] = "debug"
		}
	}
	load(admin, file).Want(200)
	if got := configured(); strings.ToUpper(got[0]) != "SYSTEM.LOGGING.APPLICATION-LEVEL=DEBUG" {
		t.Errorf("got the level %v", got)
	}
	admin.Delete(level).Want(200)
}
