package web

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type line struct {
	Level, Msg, Method, Path, RequestID, Error string
	Status                                     int
	Ms                                         *float64
}

// logged returns what is written into the log while f runs. No test of this package runs at the same time as another one.
func logged(t *testing.T, f func()) (lines []line) {
	t.Helper()
	before := slog.Default()
	defer slog.SetDefault(before)
	var written bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&written, nil)))
	f()
	for text := range strings.Lines(written.String()) {
		var l line
		if err := json.Unmarshal([]byte(text), &l, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l)
	}
	return lines
}

func logging() *Router {
	router := NewRouter(&config.Config{AccessLog: true}, func(*http.Request) (Identity, error) {
		return Identity{}, problem.Unauthorized("AUTHENTICATION_REQUIRED", "Invalid API token")
	})
	ok := func(w http.ResponseWriter, _ *http.Request) error { return WriteJSON(w, "ok") }
	for _, route := range []string{"/system/version", "/system/health", "/system/metrics", "/registration-invitations/{token}", "/public/share-links/{id}/info"} {
		router.Public("GET "+route, ok)
	}
	router.Alias("GET /api/health", ok)
	router.User("GET /users/me", func(http.ResponseWriter, *http.Request, uuid.UUID) error { return nil })
	router.Public("GET /refused", func(http.ResponseWriter, *http.Request) error { return problem.BadRequest("REFUSED", "No") })
	router.Public("GET /broken", func(http.ResponseWriter, *http.Request) error { return errors.New("not a hash of bcrypt") })
	router.Public("GET /failed", func(http.ResponseWriter, *http.Request) error {
		return errors.Join(problem.Internal("IMPORT_ASSEMBLY_FAILED", "Failed to assemble uploaded chunks"), errors.New("disk full"))
	})
	router.Public("GET /elsewhere", func(http.ResponseWriter, *http.Request) error {
		return fmt.Errorf("models: %w", problem.BadGateway("AI_CONNECTION_FAILED", "Failed to connect to the AI provider"))
	})
	return router
}

func TestRequestsInTheLog(t *testing.T) {
	router := logging()
	for path, want := range map[string]string{ // what is logged beside the request
		"/api/v1/system/version?secret=marker": "",
		"/api/v1/refused":                      "",
		"/api/v1/users/me":                     "",
		"/api/v1/broken":                       "not a hash of bcrypt",
		"/api/v1/failed":                       "disk full",
		"/api/v1/elsewhere":                    "AI_CONNECTION_FAILED",
	} {
		w := httptest.NewRecorder()
		lines := logged(t, func() { router.ServeHTTP(w, httptest.NewRequest("GET", path, nil)) })
		id := w.Header().Get("X-Request-Id")
		if want != "" {
			if len(lines) != 2 || lines[0].Level != "ERROR" || !strings.Contains(lines[0].Error, want) || lines[0].RequestID != id {
				t.Fatalf("%s: got %+v", path, lines)
			}
			lines = lines[1:]
		}
		path, _, _ = strings.Cut(path, "?")
		if len(lines) != 1 || lines[0].Level != "INFO" || lines[0].Method != "GET" || lines[0].Path != path || lines[0].Status != w.Code || lines[0].Ms == nil || id == "" || lines[0].RequestID != id {
			t.Errorf("%s: got %+v", path, lines)
		}
		if strings.Contains(w.Body.String(), "bcrypt") || strings.Contains(w.Body.String(), "disk") {
			t.Errorf("%s tells the client %s", path, w.Body)
		}
	}
	for _, path := range []string{"/api/v1/system/health", "/api/v1/system/metrics", "/api/health", "/api/v1/registration-invitations/secret-token", "/api/v1/public/share-links/secret/info"} {
		w := httptest.NewRecorder()
		if lines := logged(t, func() { router.ServeHTTP(w, httptest.NewRequest("GET", path, nil)) }); len(lines) > 0 || w.Code != 200 {
			t.Errorf("%s: %d, got %+v", path, w.Code, lines)
		}
	}
}

func TestProblems(t *testing.T) {
	for name, c := range map[string]struct {
		err          error
		status, code string
	}{
		"plain":   {&problem.Error{Status: 403, Code: "ACCESS_DENIED", Detail: "Nope"}, "403", "ACCESS_DENIED"},
		"wrapped": {fmt.Errorf("friends: %w", errors.Join(errors.New("other"), &problem.Error{Status: 403, Code: "ACCESS_DENIED", Detail: "Nope"})), "403", "ACCESS_DENIED"},
	} {
		w := serve(func(w http.ResponseWriter, _ *http.Request) error {
			w.Header().Set("X-GeoPulse-Demo-Blocked", "true")
			return c.err
		}, httptest.NewRequest("GET", "/api/v1/thing", nil))
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(body["status"], body["code"], body["type"], body["title"], body["detail"], body["instance"]); got != c.status+c.code+"urn:geopulse:error:"+c.code+"ForbiddenNope/thing" {
			t.Errorf("%s: got %s", name, got)
		}
		if h := w.Header(); h.Get("X-GeoPulse-Demo-Blocked") != "true" || h.Get("Content-Type") != "application/problem+json" || h.Get("X-Error-Id") == "" || body["errorId"] != h.Get("X-Error-Id") || body["requestId"] != h.Get("X-Request-Id") {
			t.Errorf("%s: got %v and %v", name, h, body)
		}
	}
}

func TestEachRequestHasItsOwnID(t *testing.T) {
	router := logging()
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]bool{}
	for range 24 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/refused", nil))
			id := w.Header().Get("X-Request-Id")
			mu.Lock()
			defer mu.Unlock()
			seen[id] = true
			if !regexp.MustCompile(`"requestId": ?"` + id + `"`).Match(w.Body.Bytes()) {
				t.Errorf("%s: %s", id, w.Body)
			}
		})
	}
	wg.Wait()
	if len(seen) != 24 {
		t.Errorf("%d different ones", len(seen))
	}
}
