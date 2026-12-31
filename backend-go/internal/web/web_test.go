package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

func serve(h Handler, r *http.Request) *httptest.ResponseRecorder {
	router := NewRouter(&config.Config{}, nil)
	router.Public("POST /thing", h)
	router.Public("GET /thing", h)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func TestInternalErrorIsNotShownToTheClient(t *testing.T) {
	w := serve(func(http.ResponseWriter, *http.Request) error { return errors.New("secret detail") },
		httptest.NewRequest("GET", "/api/v1/thing", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") || !strings.Contains(w.Body.String(), `"INTERNAL_ERROR"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestAddressesThatDoNotExistAndMethodsTheyDoNotSupport(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) error { return WriteJSON(w, "ok") }
	if w := serve(ok, httptest.NewRequest("GET", "/api/v1/nothing", nil)); w.Code != 404 || !strings.Contains(w.Body.String(), `"NOT_FOUND"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := serve(ok, httptest.NewRequest("DELETE", "/api/v1/thing", nil)); w.Code != 405 || !strings.Contains(w.Body.String(), `"METHOD_NOT_ALLOWED"`) || w.Header().Get("Allow") != "GET, POST" {
		t.Errorf("%d %s %v", w.Code, w.Body, w.Header())
	}
}

func TestParametersWithoutAValueCountAsLeftOut(t *testing.T) {
	for query, want := range map[string]string{"": "", "a=": "", "a=&b=1": "b=1", "a=1&b=&c=x=": "a=1&c=x=", "a&b=2": "b=2", "a=%20": "a=%20"} {
		var got string
		serve(func(_ http.ResponseWriter, r *http.Request) error { got = r.URL.RawQuery; return nil }, httptest.NewRequest("GET", "/api/v1/thing?"+query, nil))
		if got != want {
			t.Errorf("%q: got %q", query, got)
		}
	}
}

func TestCSRF(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) error { return WriteJSON(w, "ok") }
	for name, c := range map[string]struct {
		session, cookie, header string
		want                    int
	}{
		"matching token":          {"s", "a", "a", 200},
		"wrong token":             {"s", "a", "b", 400},
		"header without cookie":   {"s", "", "b", 400},
		"no header":               {"s", "a", "", 200},
		"no session to be abused": {"", "a", "b", 200},
	} {
		r := httptest.NewRequest("POST", "/api/v1/thing", nil)
		for cookie, value := range map[string]string{SessionCookie: c.session, CSRFCookie: c.cookie} {
			if value != "" {
				r.AddCookie(&http.Cookie{Name: cookie, Value: value})
			}
		}
		r.Header.Set("X-CSRF-Token", c.header)
		if w := serve(ok, r); w.Code != c.want {
			t.Errorf("%s: got %d, want %d", name, w.Code, c.want)
		}
	}
}

func TestTimeRange(t *testing.T) {
	from, to, err := TimeRange(httptest.NewRequest("GET", "/timeline?from=2020-06-10T00:00:00Z&to=2020-06-10T23:59:59.999Z", nil), "BAD")
	if err != nil || from != time.Date(2020, 6, 10, 0, 0, 0, 0, time.UTC) || to != time.Date(2020, 6, 10, 23, 59, 59, 999e6, time.UTC) {
		t.Errorf("got %v, %v, %v", from, to, err)
	}
	if from, to, err = TimeRange(httptest.NewRequest("GET", "/timeline", nil), "BAD"); err != nil || from.Unix() != 0 || time.Since(to) > time.Minute {
		t.Errorf("defaults: got %v, %v, %v", from, to, err)
	}
	for _, query := range []string{"from=yesterday", "to=", "from=2020-01-02T00:00:00Z&to=2020-01-01T00:00:00Z"} {
		if _, _, err := TimeRange(httptest.NewRequest("GET", "/timeline?"+query, nil), "BAD"); err == nil {
			t.Errorf("%s: no error", query)
		}
	}
}
