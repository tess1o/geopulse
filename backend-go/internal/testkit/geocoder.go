package testkit

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
)

// Geocoder is a Nominatim server that knows one address: every coordinate is in Kyiv. With Streets it knows one in each square of
// about 100 meters.
type Geocoder struct {
	url string

	mu      sync.Mutex
	calls   int
	streets bool
	broken  bool
	hold    chan struct{}
}

func startGeocoder(t testing.TB) *Geocoder {
	g := &Geocoder{}
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	g.url = server.URL
	return g
}

func (g *Geocoder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.calls++
	broken, hold, name := g.broken, g.hold, "Kyiv, Ukraine"
	if g.streets {
		name = street(r.URL.Query())
	}
	g.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if broken {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	json.MarshalWrite(w, M{"lat": r.URL.Query().Get("lat"), "lon": r.URL.Query().Get("lon"), "display_name": name,
		"address": M{"city": "Kyiv", "country": "Ukraine"}})
}

// URL is where the server is.
func (g *Geocoder) URL() string { return g.url }

// Streets gives places different addresses from now on.
func (g *Geocoder) Streets() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.streets = true
}

func street(q url.Values) string {
	lat, _ := strconv.ParseFloat(q.Get("lat"), 64)
	lon, _ := strconv.ParseFloat(q.Get("lon"), 64)
	return fmt.Sprintf("Street %.3f, House %.3f", lat, lon)
}

// Calls is how many lookups there were.
func (g *Geocoder) Calls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

// Break lets all lookups fail from now on.
func (g *Geocoder) Break() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.broken = true
}

// Repair ends Break.
func (g *Geocoder) Repair() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.broken = false
}

// Hold lets all lookups wait until release is called.
func (g *Geocoder) Hold() (release func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hold = make(chan struct{})
	return sync.OnceFunc(func() { close(g.hold) })
}
