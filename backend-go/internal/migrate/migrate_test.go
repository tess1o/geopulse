package migrate

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pgtest"
)

const javaMigrations = "../../../backend/src/main/resources/db/migration"

func TestFilesAreThoseOfTheJavaBackend(t *testing.T) {
	java, err := fs.ReadDir(os.DirFS(javaMigrations), ".")
	if err != nil {
		t.Skip("the Java backend is not here")
	}
	ours, err := fs.ReadDir(files(), ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(ours) != len(java) {
		t.Errorf("%d files here, %d in Java; run make migrations", len(ours), len(java))
	}
	for _, file := range java {
		want, _ := fs.ReadFile(os.DirFS(javaMigrations), file.Name())
		if got, _ := fs.ReadFile(files(), file.Name()); string(got) != string(want) {
			t.Errorf("%s differs; run make migrations", file.Name())
		}
	}
}

// The numbers come from a database the Java backend has migrated.
func TestChecksumIsFlyways(t *testing.T) {
	all, err := load(files())
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]int32{"1.0.0": 347027799, "1.1.0": 1723278255, "36.106.0": 1631943953}
	for _, m := range all {
		if want, ok := known[m.number]; ok && m.checksum != want {
			t.Errorf("%s: checksum %d, want %d", m.file, m.checksum, want)
		}
	}
	if checksum("a\r\nb\n") != checksum("ab") {
		t.Error("ends of lines must not count")
	}
}

func TestVersionsAreComparedAsNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"1.9.0", "1.10.0", -1}, {"1", "1.0.0", 0}, {"36.2", "36.1.9", 1}, {"2", "10", -1}} {
		a, _ := parseVersion(c.a)
		b, _ := parseVersion(c.b)
		if got := a.compare(b); got != c.want {
			t.Errorf("%s and %s: got %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func migrations(t *testing.T, sql map[string]string) []*migration {
	t.Helper()
	dir := fstest.MapFS{}
	for name, text := range sql {
		dir[name] = &fstest.MapFile{Data: []byte(text)}
	}
	all, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func open(t *testing.T, c *pgx.ConnConfig) *pgx.Conn {
	t.Helper()
	db, err := pgx.ConnectConfig(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(context.Background()) })
	return db
}

func versions(t *testing.T, db *pgx.Conn) string {
	t.Helper()
	applied, err := history(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, e := range applied {
		list = append(list, *e.Version)
	}
	return strings.Join(list, " ")
}

func TestTwoBackendsStartingTogetherMigrateOnce(t *testing.T) {
	t.Parallel()
	database := pgtest.Empty(t)
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			if err := Run(t.Context(), database); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	all, _ := load(files())
	db := open(t, database)
	if got := strings.Count(versions(t, db), " ") + 1; got != len(all) {
		t.Errorf("%d migrations recorded, want %d", got, len(all))
	}
	if err := Run(t.Context(), database); err != nil {
		t.Errorf("starting again: %v", err)
	}
}

func TestOlderMigrationsAreAppliedLater(t *testing.T) {
	t.Parallel()
	db := open(t, pgtest.Empty(t))
	first := map[string]string{"V1__a.sql": "CREATE TABLE a (); CREATE TABLE a2 ();", "V3__c.sql": "CREATE TABLE c ()"}
	if err := run(t.Context(), db, migrations(t, first)); err != nil {
		t.Fatal(err)
	}
	first["V2__b.sql"] = "CREATE TABLE b ()"
	if err := run(t.Context(), db, migrations(t, first)); err != nil {
		t.Fatal(err)
	}
	if got := versions(t, db); got != "1 3 2" {
		t.Errorf("got %s", got)
	}
}

func TestAFailedMigrationLeavesNothing(t *testing.T) {
	t.Parallel()
	db := open(t, pgtest.Empty(t))
	err := run(t.Context(), db, migrations(t, map[string]string{"V1__a.sql": "CREATE TABLE a ()", "V2__b.sql": "CREATE TABLE b (); SELECT 1/0"}))
	if err == nil || !strings.Contains(err.Error(), "V2__b.sql") {
		t.Errorf("got error %v", err)
	}
	var b *string
	if err := db.QueryRow(t.Context(), `SELECT to_regclass('b')::text`).Scan(&b); err != nil || b != nil {
		t.Errorf("table b exists: %v, %v", b, err)
	}
	if got := versions(t, db); got != "1" {
		t.Errorf("got %s", got)
	}
}

func TestADatabaseThatDoesNotFitIsRefused(t *testing.T) {
	t.Parallel()
	db := open(t, pgtest.Empty(t))
	sql := map[string]string{"V1__a.sql": "CREATE TABLE a ()", "V2__b.sql": "CREATE TABLE b ()"}
	if err := run(t.Context(), db, migrations(t, sql)); err != nil {
		t.Fatal(err)
	}
	for problem, files := range map[string]map[string]string{
		"newer release": {"V1__a.sql": sql["V1__a.sql"]},
		"2 was changed": {"V1__a.sql": sql["V1__a.sql"], "V2__b.sql": "CREATE TABLE other ()"},
		"1 was changed": {"V1__renamed.sql": sql["V1__a.sql"], "V2__b.sql": sql["V2__b.sql"]},
		"1 is unknown":  {"V2__b.sql": sql["V2__b.sql"], "V3__c.sql": "CREATE TABLE c ()"},
	} {
		if err := run(t.Context(), db, migrations(t, files)); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: got %v", problem, err)
		}
	}
	if got := versions(t, db); got != "1 2" {
		t.Errorf("got %s", got)
	}
}

func TestTablesWithoutHistoryAreTakenForVersion1(t *testing.T) {
	t.Parallel()
	db := open(t, pgtest.Empty(t))
	if _, err := db.Exec(t.Context(), `CREATE TABLE a ()`); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), db, migrations(t, map[string]string{"V1.0.0__a.sql": "CREATE TABLE a ()", "V1.1.0__b.sql": "CREATE TABLE b ()"})); err != nil {
		t.Fatal(err)
	}
	if got := versions(t, db); got != "1 1.1.0" {
		t.Errorf("got %s", got)
	}
}
