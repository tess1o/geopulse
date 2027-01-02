package app_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The rules of ARCHITECTURE.md that can be checked.

// base packages know nothing about the features. Every package may use them.
var base = []string{"apprise", "audit", "background", "config", "geo", "health", "javatext", "lenient", "logging", "memory", "metrics", "mqtt", "outbound", "overlap", "password", "pg", "problem", "reconcile", "remember", "secret", "settings", "tiles", "valhalla", "web", "zone"}

// tools may do what they need to: they are for the schemas and the tests.
var tools = []string{"migrate", "openapi", "pgtest", "testkit"}

// builtOn are features that belong to another one, and use its types.
var builtOn = map[string][]string{
	"system": {"generation", "geocode", "mapmatch", "weather"},
	"backup": {"geocode", "oidc"}, "campaign": {"generation"}, "digest": {"gps", "immich", "journey", "statistics"}, "search": {"geocode", "immich"}, "share": {"gps", "immich", "note", "timeline"}, "correction": {"generation"}, "generation": {"timelineconfig"}, "gps": {"generation", "geonames", "gpssource", "timelineconfig"}, "timeline": {"geonames", "gps", "timelineconfig"}, "trip": {"gps", "timeline"}, "ingest": {"generation", "geofence"}, "auth": {"user"}, "export": {"timelineconfig"}, "immich": {"timelineconfig"}, "imports": {"correction", "favorite", "generation", "gpssource", "immich", "timelineconfig"}, "mapmatch": {"timelineconfig"}, "memories": {"geonames", "immich", "journey"}, "oidc": {"auth", "user"}, "water": {"timelineconfig"}, "place": {"favorite", "generation", "geocode", "geonames"},
}

// unmoved packages are from before the rules. Take a package off the list when it has the final structure.
var unmoved []string

var statement = regexp.MustCompile(`^\s*(SELECT\s|INSERT INTO\s|UPDATE \w+ |DELETE FROM\s|WITH \w+ |LOCK TABLE\s)`)

type file struct {
	pkg, name string
	imports   []string
	syntax    *ast.File
}

func files(t *testing.T) (all []file) {
	t.Helper()
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		syntax, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		f := file{pkg: filepath.Base(filepath.Dir(path)), name: filepath.Base(path), syntax: syntax}
		for _, i := range syntax.Imports {
			name, _ := strconv.Unquote(i.Path.Value)
			f.imports = append(f.imports, name)
		}
		all = append(all, f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func (f *file) hasSQL() (found bool) {
	ast.Inspect(f.syntax, func(n ast.Node) bool {
		if literal, ok := n.(*ast.BasicLit); ok && literal.Kind == token.STRING {
			text, _ := strconv.Unquote(literal.Value)
			found = found || statement.MatchString(text)
		}
		return true
	})
	return found
}

func TestPackagesKeepTheirLayers(t *testing.T) {
	broken := map[string]bool{}
	for _, f := range files(t) {
		if slices.Contains(tools, f.pkg) || f.pkg == "app" {
			continue
		}
		report := func(rule string) {
			broken[f.pkg] = true
			if !slices.Contains(unmoved, f.pkg) {
				t.Errorf("%s/%s: %s", f.pkg, f.name, rule)
			}
		}
		isStore := strings.HasPrefix(f.name, "store")
		isHTTP := slices.Contains([]string{"handler.go", "request.go", "response.go"}, f.name)
		isSPARQL := f.pkg == "poi" && f.name == "client.go" // the language of Wikidata, which looks like SQL
		if f.hasSQL() && !isStore && !isSPARQL {
			report("SQL belongs into store.go")
		}
		for _, i := range f.imports {
			isClient := f.name == "client.go" && i == "net/http"
			if (strings.HasSuffix(i, "/internal/web") || i == "net/http") && !isHTTP && !isClient && !slices.Contains(base, f.pkg) {
				report("only handler.go, request.go and response.go know HTTP, not " + i)
			}
			if strings.HasPrefix(i, "github.com/jackc/pgx") && !isStore && !slices.Contains(base, f.pkg) {
				report("only the store knows pgx")
			}
		}
	}
	for _, pkg := range unmoved {
		if !broken[pkg] {
			t.Errorf("%s follows the rules now; take it off the list of unmoved packages", pkg)
		}
	}
}

func TestFeaturesDoNotImportEachOther(t *testing.T) {
	for _, f := range files(t) {
		if f.pkg == "app" || f.pkg == "testkit" {
			continue
		}
		for _, i := range f.imports {
			_, used, ok := strings.Cut(i, "/backend-go/internal/")
			if !ok || slices.Contains(base, used) || slices.Contains(tools, f.pkg) && slices.Contains(tools, used) || slices.Contains(builtOn[f.pkg], used) {
				continue
			}
			t.Errorf("%s/%s imports %s; say what it needs as an interface, and connect them in package app", f.pkg, f.name, used)
		}
	}
}

func TestOnlyMainReadsTheEnvironment(t *testing.T) {
	for _, f := range files(t) {
		ast.Inspect(f.syntax, func(n ast.Node) bool {
			call, ok := n.(*ast.SelectorExpr)
			if !ok || f.pkg == "pgtest" {
				return true
			}
			if pkg, ok := call.X.(*ast.Ident); ok && pkg.Name == "os" && slices.Contains([]string{"Getenv", "LookupEnv", "Environ"}, call.Sel.Name) {
				t.Errorf("%s/%s reads the environment; use package config", f.pkg, f.name)
			}
			return true
		})
	}
}

// Every variable of the Java backend is read, ignored on purpose or listed as missing, so that none is forgotten.
func TestEnvironmentVariables(t *testing.T) {
	java, err := os.ReadFile("../../../backend/src/main/resources/application.properties")
	if err != nil {
		t.Skip("the Java backend is not here")
	}
	wanted := map[string]bool{}
	for _, m := range regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]+)`).FindAllStringSubmatch(string(java), -1) {
		wanted[m[1]] = true
	}
	ignored, err := os.ReadFile("../../parity/env-ignored.txt") // each with the reason
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(ignored)) {
		name, _, _ := strings.Cut(line, " ")
		if !wanted[name] {
			t.Errorf("%s is ignored but gone in Java", name)
		}
		delete(wanted, name)
	}
	var ours strings.Builder
	for _, pattern := range []string{"../*/*.go", "../*/*.properties"} {
		names, _ := filepath.Glob(pattern)
		for _, name := range names {
			if !strings.HasSuffix(name, "_test.go") {
				text, _ := os.ReadFile(name)
				ours.Write(text)
			}
		}
	}
	read := map[string]bool{}
	for _, name := range regexp.MustCompile(`GEOPULSE_[A-Z0-9_]+|\b[A-Z]+_[A-Z0-9_]+`).FindAllString(ours.String(), -1) {
		read[name] = true
	}
	const path = "../../parity/env-missing.txt"
	if os.Getenv("UPDATE") != "" { // make parity-map
		missing := slices.DeleteFunc(slices.Sorted(maps.Keys(wanted)), func(name string) bool { return read[name] })
		if err := os.WriteFile(path, []byte(strings.Join(missing, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	missing := strings.Fields(string(list))
	for name := range wanted {
		if !read[name] && !slices.Contains(missing, name) {
			t.Errorf("%s is neither read nor in parity/env-missing.txt", name)
		}
	}
	for _, name := range missing {
		if read[name] || !wanted[name] {
			t.Errorf("%s is read now or gone in Java; run make parity-map", name)
		}
	}
	t.Logf("%d of %d variables are read", len(wanted)-len(missing), len(wanted))
}
