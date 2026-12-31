package geocode_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestForwardSearchUsesChibiGeoWhenPublicNominatimIsDisabled(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/v1/photon/api" || q.Get("q") != "Berlin" || q.Get("lang") != "en" ||
			q.Get("lat") != "52.52" || q.Get("limit") != "1" || r.Header.Get("X-Api-Key") != "fake-api-key" {
			t.Errorf("unexpected ChibiGeo request: %s (%v)", r.URL, r.Header.Get("X-Api-Key") == "fake-api-key")
		}
		fmt.Fprint(w, `{"features":[
			{"geometry":{"coordinates":[13.405,52.52]},"properties":{"name":"Berlin","city":"Berlin","country":"Germany"}},
			{"geometry":{"coordinates":[13.5,52.5]},"properties":{"name":"Other"}}
		]}`)
	}))
	defer provider.Close()
	b := testkit.Start(t, testkit.Env{
		"GEOPULSE_GEOCODING_NOMINATIM_URL":     "https://nominatim.openstreetmap.org",
		"GEOPULSE_GEOCODING_FALLBACK_PROVIDER": "chibigeo",
		"GEOPULSE_GEOCODING_CHIBIGEO_ENABLED":  "true",
		"GEOPULSE_GEOCODING_CHIBIGEO_API_KEY":  "fake-api-key",
		"GEOPULSE_GEOCODING_CHIBIGEO_URL":      provider.URL + "/v1/photon",
		"GEOPULSE_GEOCODING_CHIBIGEO_LANGUAGE": "en",
	})
	g := geocode.New(b.DB, b.Settings, secret.NewCipher(""), health.NewStore(b.DB),
		config.Geocoding{CircuitWindow: 10, CircuitRatio: 0.7, CircuitTrials: 2}, "test")
	got, err := g.Search(t.Context(), "  Berlin  ", &geocode.Position{Lat: 52.52, Lon: 13.405}, 1)
	if err != nil || calls.Load() != 1 || len(got) != 1 || got[0].Provider != "ChibiGeo" || got[0].Name != "Berlin" {
		t.Fatalf("search returned %v (%v); ChibiGeo calls: %d", got, err, calls.Load())
	}
	if got, err := g.Search(t.Context(), "x", nil, 1); err != nil || len(got) != 0 || calls.Load() != 1 {
		t.Fatalf("short query was searched: %v (%v)", got, err)
	}
}
