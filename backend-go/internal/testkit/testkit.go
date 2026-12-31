// Package testkit runs the whole backend for integration tests.
//
//	b := testkit.Start(t)
//	anna := b.User("anna")
//	anna.Post("/favorites/points", testkit.M{"name": "Home", "lat": 49.8, "lon": 24.0}).Want(201)
//
// Every test has a database of its own with the real schema, so tests can run in parallel and need no cleaning up.
// External servers are replaced by fakes.
package testkit

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tess1o/geopulse/backend-go/internal/app"
	"github.com/tess1o/geopulse/backend-go/internal/auth"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/migrate"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/pgtest"
)

func init() { slog.SetLogLoggerLevel(slog.LevelWarn) }

// M is a JSON object.
type M = map[string]any

// Env are environment variables of the backend.
type Env = config.Env

type Backend struct {
	*app.App
	DB       *pg.Pool
	Geocoder *Geocoder

	t       testing.TB
	url     string
	imports string
	env     Env
	stop    func()
}

// ImportDirectory is where files wait to be imported.
func (b *Backend) ImportDirectory() string { return b.imports }

// Start runs the backend until the test ends. Regular jobs do not run; User.Update does what they do for a user.
func Start(t testing.TB, env ...Env) *Backend {
	t.Helper()
	fingerprint, err := migrate.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	database := pgtest.Copy(t, "gp_schema_"+fingerprint, migrate.Run)
	b := &Backend{t: t, Geocoder: startGeocoder(t)}
	key := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(key, []byte("MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="), 0o600); err != nil {
		t.Fatal(err)
	}
	values := Env{
		"GEOPULSE_POSTGRES_URL":                fmt.Sprintf("jdbc:postgresql://%s:%d/%s", database.Host, database.Port, database.Database),
		"GEOPULSE_POSTGRES_USERNAME":           database.User,
		"GEOPULSE_POSTGRES_PASSWORD":           database.Password,
		"GEOPULSE_GEOCODING_NOMINATIM_URL":     b.Geocoder.url,
		"GEOPULSE_GEOCODING_FALLBACK_PROVIDER": "nominatim",
		"GEOPULSE_GEOCODING_DELAY_MS":          "0",
		"GEOPULSE_GEOCODING_RETRY_DELAY_MS":    "10", // as many attempts as usual, without the waiting
		"GEOPULSE_GEOCODING_RETRY_JITTER_MS":   "0",
		"GEOPULSE_AI_ENCRYPTION_KEY_LOCATION":  "file:" + key,
		"GEOPULSE_FIRST_USER_ADMIN":            "false",
		"GEOPULSE_EXPORT_TEMP_DIR":             t.TempDir(),
		"GEOPULSE_IMPORT_TEMP_DIR":             t.TempDir(),
		"GEOPULSE_IMPORT_CHUNKS_DIR":           t.TempDir(),
		"GEOPULSE_BACKUP_WORK_PATH":            filepath.Join(t.TempDir(), "work"),
		"GEOPULSE_BACKUP_LOCAL_PATH":           filepath.Join(t.TempDir(), "backups"),
		// Nothing is there: no test may use the real servers, also not by mistake
		"GEOPULSE_WATER_DATASET_URL":      "http://127.0.0.1:1/water",
		"GEOPULSE_GEOCODING_PHOTON_URL":   "http://127.0.0.1:1/photon",
		"GEOPULSE_GEOCODING_CHIBIGEO_URL": "http://127.0.0.1:1/chibigeo",

		"GEOPULSE_POI_WIKIDATA_ENDPOINT": "http://127.0.0.1:1/wikidata",
		"GEOPULSE_POI_COMMONS_ENDPOINT":  "http://127.0.0.1:1/commons",

		"GEOPULSE_WEATHER_OPEN_METEO_FORECAST_URL": "http://127.0.0.1:1/weather",
		"GEOPULSE_WEATHER_OPEN_METEO_ARCHIVE_URL":  "http://127.0.0.1:1/weather",
		"GEOPULSE_WEATHER_PIRATE_BASE_URL":         "http://127.0.0.1:1/weather",
		"GEOPULSE_WEATHER_PIRATE_TIME_MACHINE_URL": "http://127.0.0.1:1/weather",
	}
	for _, e := range env {
		maps.Copy(values, e)
	}
	b.imports, b.env = values["GEOPULSE_IMPORT_TEMP_DIR"], values
	b.run()
	t.Cleanup(func() { b.stop() })
	return b
}

// Stop ends the backend. Restart starts it again.
func (b *Backend) Stop() { b.stop() }

// Restart ends the backend and starts it again, with the same database, files and environment. Users stay signed in.
func (b *Backend) Restart() {
	b.t.Helper()
	b.stop()
	b.run()
}

func (b *Backend) run() {
	t := b.t
	t.Helper()
	cfg, err := config.Load(b.env)
	if err != nil {
		t.Fatal(err)
	}
	if b.DB, err = pgxpool.NewWithConfig(context.Background(), cfg.Database); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.stop = func() { cancel(); b.DB.Close() }
	if b.App, err = app.New(ctx, cfg, b.DB, "test"); err != nil {
		t.Fatal(err)
	}
	if err := b.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(b.Handler)
	b.url = server.URL
	running, db := b.App, b.DB
	b.stop = sync.OnceFunc(func() {
		server.Close()
		cancel()
		running.Background.Wait()
		running.Backups.Close()
		db.Close()
	})
}

// T is the test the backend runs for.
func (b *Backend) T() testing.TB { return b.t }

// User creates a user and signs them in.
func (b *Backend) User(name string) *User {
	b.t.Helper()
	u := &User{ID: uuid.New(), Email: name + "@example.com", b: b}
	b.Exec(`INSERT INTO users (id, email, emailverified, full_name, role, is_active, created_at, updated_at)
		VALUES ($1, $2, true, $3, 'USER', true, now(), now())`, u.ID, u.Email, name)
	token, err := b.Sessions.Create(b.t.Context(), auth.Origin{UserID: u.ID, Method: "PASSWORD"})
	if err != nil {
		b.t.Fatal(err)
	}
	u.session = token
	return u
}

// Set changes a setting as an administrator does.
func (b *Backend) Set(key, value string) {
	b.t.Helper()
	if err := b.Settings.Set(b.t.Context(), key, value, nil); err != nil {
		b.t.Fatal(err)
	}
}

// Exec runs a statement, for what the API cannot do.
func (b *Backend) Exec(sql string, args ...any) {
	b.t.Helper()
	if _, err := b.DB.Exec(b.t.Context(), sql, args...); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
}

// Value reads one value from the database.
func Value[T any](b *Backend, sql string, args ...any) (v T) {
	b.t.Helper()
	if err := b.DB.QueryRow(b.t.Context(), sql, args...).Scan(&v); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// Eventually waits until a condition is true.
func (b *Backend) Eventually(what string, condition func() bool) {
	b.t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if condition() {
			return
		}
	}
	b.t.Fatalf("this did not happen: %s", what)
}

// WaitUntilBlocked waits until some statement waits for a lock that tx holds.
func (b *Backend) WaitUntilBlocked(tx pg.DB) {
	b.t.Helper()
	var holder int
	if err := tx.QueryRow(b.t.Context(), `SELECT pg_backend_pid()`).Scan(&holder); err != nil {
		b.t.Fatal(err)
	}
	b.Eventually("another statement waits for the lock", func() bool {
		return Value[bool](b, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, holder)
	})
}

// Admin creates an administrator and signs them in.
func (b *Backend) Admin(name string) *User {
	b.t.Helper()
	u := b.User(name)
	b.Exec(`UPDATE users SET role = 'ADMIN' WHERE id = $1`, u.ID)
	return u
}
