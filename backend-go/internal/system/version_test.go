package system_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestNewReleases(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	var asked atomic.Int32
	var broken atomic.Bool
	tag := atomic.Value{}
	tag.Store("v1.28.0")
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		if broken.Load() {
			w.WriteHeader(500)
		}
		_, _ = io.WriteString(w, `{"tag_name": "`+tag.Load().(string)+`", "html_url": "https://github.com/tess1o/geopulse/releases/tag/v1.28.0", "published_at": "2026-04-19T12:00:00Z"}`)
	}))
	t.Cleanup(github.Close)
	b.Set("system.version-check.github-api-url", github.URL)
	want := func(want string, requests int32) {
		t.Helper()
		s := testkit.JSON[M](b.Anonymous().Get("/system/version/status").Want(200))
		if got := fmt.Sprint(s["currentVersion"], " ", s["latestVersion"], " ", s["updateAvailable"], " ", s["sourceStatus"]); got != want || asked.Swap(0) != requests {
			t.Errorf("got  %s\nwant %s, with %d requests", got, want, requests)
		}
	}
	broken.Store(true)
	b.System.Pretend("1.27.0", 0)
	want("1.27.0 <nil> false unavailable", 1)
	broken.Store(false)
	want("1.27.0 1.28.0 true fresh", 1)
	want("1.27.0 1.28.0 true fresh", 0)
	broken.Store(true)
	b.System.Pretend("1.27.0", 59*time.Minute)
	want("1.27.0 1.28.0 true fresh", 0)
	b.System.Pretend("1.27.0", 2*time.Minute)
	want("1.27.0 1.28.0 true stale", 1)
	broken.Store(false)
	want("1.27.0 1.28.0 true fresh", 1)
	b.System.Pretend("1.27.0-SNAPSHOT", 0)
	want("1.27.0-SNAPSHOT 1.28.0 false fresh", 0)

	for _, c := range []struct {
		current, latest string
		want            bool
	}{{"1.27", "1.27.0", false}, {"1.27.0", "1.27", false}, {"1.27", "1.27.1", true}, {"1.27.1", "1.27", false}, {"1.27.0", "1.27.1", true}, {"1.27.1", "1.27.0", false}, {"1.9.0", "1.10.0", true}} {
		tag.Store("v" + c.latest)
		b.System.Pretend(c.current, 2*time.Hour)
		want(fmt.Sprint(c.current, " ", c.latest, " ", c.want, " fresh"), 1)
	}

	for _, path := range []string{"/system/version", "/system/version/status"} {
		if got := testkit.JSON[M](b.Anonymous().Get(path).Want(200))["backend"]; got != "go" {
			t.Errorf("%s: the backend is %v", path, got)
		}
	}
}

// Every connection works in UTC and without compiling statements, also after a transaction has ended.
func TestEveryConnectionHasTheSameSettings(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	const settings = `SELECT current_setting('jit') || ' ' || current_setting('TimeZone')`
	processes := map[uint32]bool{}
	for range 3 { // at the same time, so that several are opened
		c, err := b.DB.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		processes[c.Conn().PgConn().PID()] = true
		for _, sql := range []string{"SELECT 1", "BEGIN", "COMMIT", "BEGIN", "ROLLBACK"} {
			if _, err := c.Exec(t.Context(), sql); err != nil {
				t.Fatal(err)
			}
			var got string
			if err := c.QueryRow(t.Context(), settings).Scan(&got); err != nil || got != "off UTC" {
				t.Errorf("after %s: %q, %v", sql, got, err)
			}
		}
	}
	if len(processes) != 3 {
		t.Errorf("%d connections", len(processes))
	}
}
