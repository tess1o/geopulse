package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

func TestClientAddressThroughRouter(t *testing.T) {
	for _, tc := range []struct{ name, forward, trusted, peer, sent, real, want string }{
		{"disabled", "false", "", "192.0.2.5:123", "203.0.113.1", "", "192.0.2.5"},
		{"all peers", "true", "", "192.0.2.5:123", "2001:db8::5, 192.0.2.7", "", "2001:db8::5"},
		{"untrusted", "true", "198.51.100.0/24", "192.0.2.5:123", "203.0.113.1", "203.0.113.2", "192.0.2.5"},
		{"trusted subnet", "true", "192.0.2.0/24", "192.0.2.5:123", "203.0.113.1", "", "203.0.113.1"},
		{"trusted port and fallback", "true", "[2001:db8::2]:123", "[2001:db8::2]:123", "unknown", "203.0.113.2", "203.0.113.2"},
		{"wrong port", "true", "192.0.2.5:124", "192.0.2.5:123", "203.0.113.1", "", "192.0.2.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := config.Load(config.Env{
				"GEOPULSE_POSTGRES_URL":             "jdbc:postgresql://db:5432/geopulse",
				"GEOPULSE_PROXY_ADDRESS_FORWARDING": tc.forward,
				"GEOPULSE_TRUSTED_PROXIES":          tc.trusted,
			})
			if err != nil {
				t.Fatal(err)
			}
			router := NewRouter(cfg, nil)
			router.Public("GET /ip", func(w http.ResponseWriter, r *http.Request) error {
				if got := ClientIP(r); got != tc.want {
					t.Errorf("got %q, want %q", got, tc.want)
				}
				return nil
			})
			r := httptest.NewRequest("GET", "/api/v1/ip", nil)
			r.RemoteAddr = tc.peer
			r.Header.Set("X-Forwarded-For", tc.sent)
			r.Header.Set("X-Real-IP", tc.real)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("got %d: %s", w.Code, w.Body)
			}
		})
	}
}
