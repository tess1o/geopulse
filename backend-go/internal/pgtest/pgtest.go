// Package pgtest gives tests a real PostgreSQL with PostGIS.
//
// The server is the one in GEOPULSE_TEST_POSTGRES_URL. Without it a container is started, which stays for the next run and
// keeps its data in memory. "make test-clean" removes it.
package pgtest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

const (
	container = "gp-go-test-postgres"
	prefix    = "gp_test_"

	templateLock = 7_265_283_101
)

// image returns the PostGIS of docker-compose.yml. That one only exists for amd64; emulated on an ARM machine the tests take more than twice as long, so
// there it is a build of the same versions. GEOPULSE_TEST_POSTGRES_IMAGE chooses another one, after "make test-clean".
func image() string {
	if name := os.Getenv("GEOPULSE_TEST_POSTGRES_IMAGE"); name != "" {
		return name
	}
	if runtime.GOARCH == "arm64" {
		return "imresamu/postgis:18-3.6-alpine"
	}
	return "postgis/postgis:18-3.6"
}

// Empty returns the connection to a new database without tables. It is dropped when the test ends.
func Empty(t testing.TB) *pgx.ConnConfig { return create(t, "template_postgis") }

// Copy is like Empty, but the database is a copy of a template. The first test that needs a template makes it with fill,
// which must do the same for the same name; it is used by later runs too.
func Copy(t testing.TB, template string, fill func(context.Context, *pgx.ConnConfig) error) *pgx.ConnConfig {
	t.Helper()
	ctx := t.Context()
	admin := connect(t, server(t))
	defer admin.Close(ctx)
	// Tests of several packages run at the same time, each package in its own process.
	must(t, admin, `SELECT pg_advisory_lock($1)`, templateLock)
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, template).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		unfinished := template + "_new"
		must(t, admin, `DROP DATABASE IF EXISTS `+unfinished)
		must(t, admin, `CREATE DATABASE `+unfinished+` TEMPLATE template_postgis`)
		if err := fill(ctx, database(server(t), unfinished)); err != nil {
			t.Fatalf("template database: %v", err)
		}
		must(t, admin, `ALTER DATABASE `+unfinished+` RENAME TO `+template)
	}
	must(t, admin, `SELECT pg_advisory_unlock($1)`, templateLock)
	return create(t, template)
}

func create(t testing.TB, template string) *pgx.ConnConfig {
	t.Helper()
	name := prefix + strconv.FormatInt(time.Now().Unix(), 10) + "_" + strings.ReplaceAll(uuid.New().String(), "-", "")[20:]
	admin := connect(t, server(t))
	defer admin.Close(t.Context())
	// The default strategy writes every page to the write-ahead log, where tests that begin at the same time wait for each other: 240 ms instead of 26 with ten of them.
	must(t, admin, `CREATE DATABASE `+name+` TEMPLATE `+template+` STRATEGY FILE_COPY`)
	t.Cleanup(func() {
		ctx := context.Background() // the one of the test has ended
		admin, err := pgx.ConnectConfig(ctx, server(t))
		if err != nil {
			t.Errorf("test database not dropped: %v", err)
			return
		}
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`); err != nil {
			t.Errorf("test database not dropped: %v", err)
		}
	})
	return database(server(t), name)
}

func database(server *pgx.ConnConfig, name string) *pgx.ConnConfig {
	c := server.Copy()
	c.Database = name
	return c
}

func connect(t testing.TB, c *pgx.ConnConfig) *pgx.Conn {
	t.Helper()
	db, err := pgx.ConnectConfig(t.Context(), c)
	if err != nil {
		t.Fatalf("test database: %v", err)
	}
	return db
}

func must(t testing.TB, db *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// server returns the connection to the server. With "go test -short" the test is skipped.
func server(t testing.TB) *pgx.ConnConfig {
	t.Helper()
	if testing.Short() {
		t.Skip("needs PostgreSQL")
	}
	c, err := start()
	if err != nil {
		t.Fatalf("PostgreSQL for tests: %v", err)
	}
	return c
}

var start = sync.OnceValues(func() (*pgx.ConnConfig, error) {
	url := os.Getenv("GEOPULSE_TEST_POSTGRES_URL")
	if url == "" {
		address, err := startContainer()
		if err != nil {
			return nil, err
		}
		url = "postgres://postgres:test@" + address + "/postgres"
	}
	c, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		db, err := pgx.ConnectConfig(ctx, c)
		if err == nil {
			defer db.Close(ctx)
			return c, dropOld(ctx, db)
		}
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
			return nil, err
		}
	}
})

// startContainer returns the address of the server. PostgreSQL answers on the network only when it is ready.
func startContainer() (string, error) {
	port := func() (string, error) {
		out, err := exec.Command("docker", "port", container, "5432/tcp").Output()
		address, _, _ := strings.Cut(string(out), "\n")
		if err == nil && address == "" {
			err = fmt.Errorf("container %s has no port", container)
		}
		return address, err
	}
	if address, err := port(); err == nil {
		return address, nil
	}
	exec.Command("docker", "rm", container).Run() // a stopped one has lost its data; a running one stays
	out, err := exec.Command("docker", "run", "-d", "--name", container, "--tmpfs", "/var/lib/postgresql",
		"-e", "POSTGRES_PASSWORD=test", "-p", "127.0.0.1:0:5432", image(), "-c", "fsync=off", "-c", "synchronous_commit=off",
		"-c", "full_page_writes=off", "-c", "max_connections=500").CombinedOutput()
	if err != nil && !strings.Contains(string(out), "already in use") { // the tests of another package were faster
		return "", fmt.Errorf("docker run: %s", out)
	}
	for range 50 {
		if address, err := port(); err == nil {
			return address, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return port()
}

// dropOld removes databases of runs that were killed.
func dropOld(ctx context.Context, db *pgx.Conn) error {
	rows, err := db.Query(ctx, `SELECT datname FROM pg_database WHERE starts_with(datname, $1)`, prefix)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, name := range names {
		created, _, _ := strings.Cut(strings.TrimPrefix(name, prefix), "_")
		if at, err := strconv.ParseInt(created, 10, 64); err == nil && time.Since(time.Unix(at, 0)) > time.Hour {
			if _, err := db.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
				return err
			}
		}
	}
	return nil
}
