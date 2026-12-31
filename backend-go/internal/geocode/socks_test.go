package geocode_test

import (
	"bufio"
	"encoding/binary"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// socks is a SOCKS5 proxy that connects everybody with one server, whatever they ask for.
type socks struct {
	address, port string
	target        string

	mu             sync.Mutex
	user, password string // that are demanded, or ""
	asked          []string
}

func startSocks(t *testing.T, target string) *socks {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	s := &socks{address: l.Addr().String(), target: target}
	_, s.port, _ = net.SplitHostPort(s.address)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *socks) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	read := func(n int) []byte {
		b := make([]byte, n)
		io.ReadFull(r, b)
		return b
	}
	text := func() string { return string(read(int(read(1)[0]))) }
	version := read(1)[0]
	text() // the ways to sign in
	s.mu.Lock()
	user, password := s.user, s.password
	s.mu.Unlock()
	who := ""
	if user != "" {
		c.Write([]byte{5, 2})
		read(1)
		who = text()
		if who != user || text() != password {
			c.Write([]byte{1, 1})
			return
		}
		c.Write([]byte{1, 0})
	} else {
		c.Write([]byte{5, 0})
	}
	kind := read(4)[3]
	host := ""
	if kind == 3 { // a name, not an address: the proxy looks it up
		host = text()
	} else {
		host = fmt.Sprintf("address of kind %d", kind)
		read(4)
	}
	port := binary.BigEndian.Uint16(read(2))
	s.mu.Lock()
	s.asked = append(s.asked, strings.TrimSpace(fmt.Sprintf("%d %s:%d %s", version, host, port, who)))
	s.mu.Unlock()
	to, err := net.Dial("tcp", s.target)
	if err != nil {
		return
	}
	defer to.Close()
	c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	go io.Copy(to, r)
	io.Copy(c, to)
}

func (s *socks) took() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := s.asked
	s.asked = nil
	return asked
}

type proxied struct {
	*testkit.Backend
	proxy  *socks
	server *httptest.Server
	u      *testkit.User

	mu       sync.Mutex
	status   int
	requests []*http.Request
}

func (p *proxied) took() []*http.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	requests := p.requests
	p.requests = nil
	return requests
}

// behindProxy has all providers at names that exist only for the proxy.
func behindProxy(t *testing.T) *proxied {
	t.Parallel()
	p := &proxied{status: 200}
	place := M{"lat": "49", "lon": "24", "name": "Place", "display_name": "Place", "formatted": "Place", "formatted_address": "Place", "place_name": "Place", "address": M{"road": "Street"},
		"geometry": M{"coordinates": []float64{24, 49}, "location": M{"lat": 49, "lng": 24}}, "properties": M{"name": "Place", "formatted": "Place"}}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.requests = append(p.requests, r)
		w.WriteHeader(p.status)
		p.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/search") && r.URL.Query().Get("format") == "jsonv2" { // Nominatim
			json.MarshalWrite(w, []M{place})
			return
		}
		all := M{"status": "OK", "features": []M{place}, "results": []M{place}}
		for k, v := range place {
			all[k] = v
		}
		json.MarshalWrite(w, all)
	}))
	t.Cleanup(p.server.Close)
	p.proxy = startSocks(t, p.server.Listener.Addr().String())
	p.Backend = testkit.Start(t, testkit.Env{
		"QUARKUS_REST_CLIENT_GOOGLEMAPS_API_URL": "http://google.test", "QUARKUS_REST_CLIENT_MAPBOX_API_URL": "http://mapbox.test", "QUARKUS_REST_CLIENT_GEOAPIFY_API_URL": "http://geoapify.test",
		"GEOPULSE_GEOCODING_NOMINATIM_URL": "http://nominatim.test", "GEOPULSE_GEOCODING_PHOTON_URL": "http://photon.test", "GEOPULSE_GEOCODING_CHIBIGEO_URL": "http://chibigeo.test/v1/photon",
		"GEOPULSE_GEOCODING_FALLBACK_PROVIDER": "", "GEOPULSE_GEOCODING_RETRY_MAX_RETRIES": "0",
	})
	for key, value := range map[string]string{
		"photon.enabled": "true", "chibigeo.api-key": "chibi-key", "chibigeo.enabled": "true", "googlemaps.api-key": "google-key", "googlemaps.enabled": "true",
		"mapbox.access-token": "mapbox-token", "mapbox.enabled": "true", "geoapify.api-key": "geoapify-key", "geoapify.enabled": "true",
		"proxy.host": "127.0.0.1", "proxy.port": p.proxy.port, "proxy.enabled": "true",
	} {
		p.Set("geocoding."+key, value)
	}
	admin := p.Admin("root")
	for _, kind := range []string{"photon", "nominatim"} {
		admin.Post("/admin/geocoding/providers", M{"name": "my-" + kind, "displayName": "My " + kind, "type": kind, "url": "http://my-" + kind + ".test", "headers": M{"X-Test": kind}}).Want(201)
	}
	p.u = p.User("anna")
	return p
}

// reverse asks a provider for the address of a coordinate.
func (p *proxied) reverse(provider string) (ok bool) {
	id := addResult(p.Backend, p.u.ID, 49)
	defer p.Exec(`DELETE FROM reverse_geocoding_location`)
	return testkit.JSON[struct{ SuccessfulUpdates int }](p.u.Post("/geocoding/reconcile/single", M{"providerName": provider, "geocodingIds": []int64{id}}).Want(200)).SuccessfulUpdates == 1
}

func (p *proxied) search(provider string) (ok bool) {
	p.Set("geocoding.primary-provider", provider)
	found, err := p.Addresses.Search(p.T().Context(), "Proxy Test Place", nil, 5)
	return err == nil && len(found) > 0
}

func (p *proxied) candidates(provider string) (ok bool) {
	id := addResult(p.Backend, p.u.ID, 49)
	defer p.Exec(`DELETE FROM reverse_geocoding_location`)
	r := p.u.Post(fmt.Sprintf("/geocoding/%d/reconciliation-candidates", id), M{"providerName": provider})
	return r.Status == 200 && len(testkit.JSON[struct{ Candidates []M }](r).Candidates) > 0
}

func TestEverythingGoesThroughTheProxy(t *testing.T) {
	p := behindProxy(t)
	for provider, host := range map[string]string{
		"nominatim": "nominatim", "photon": "photon", "chibigeo": "chibigeo", "googlemaps": "google", "mapbox": "mapbox", "geoapify": "geoapify", "my-photon": "my-photon", "my-nominatim": "my-nominatim",
	} {
		if !p.reverse(provider) || !p.candidates(provider) || !p.search(provider) {
			t.Errorf("%s has failed", provider)
		}
		requests, connections := p.took(), p.proxy.took()
		if len(requests) != 3 || len(connections) == 0 {
			t.Errorf("%s: %d requests over %d connections", provider, len(requests), len(connections))
		}
		for _, c := range connections {
			if c != "5 "+host+".test:80" {
				t.Errorf("%s: the proxy was asked for %s", provider, c)
			}
		}
		for _, r := range requests {
			if r.Host != host+".test" || !strings.HasPrefix(r.UserAgent(), "GeoPulse/") {
				t.Errorf("%s: got a request to %s from %s", provider, r.Host, r.UserAgent())
			}
			if provider == "chibigeo" && r.Header.Get("X-Api-Key") != "chibi-key" || strings.HasPrefix(provider, "my-") && r.Header.Get("X-Test") != strings.TrimPrefix(provider, "my-") {
				t.Errorf("%s: headers %v", provider, r.Header)
			}
		}
	}
	p.mu.Lock()
	p.status = 500
	p.mu.Unlock()
	for _, provider := range []string{"googlemaps", "mapbox", "geoapify"} {
		if p.reverse(provider) || len(p.took()) != 1 {
			t.Errorf("%s: an error is no address", provider)
		}
	}
}

// When the proxy cannot be used, nothing is asked: the provider would see where the server is.
func TestNothingGoesAroundTheProxy(t *testing.T) {
	p := behindProxy(t)
	p.Set("geocoding.nominatim.url", p.server.URL) // can be reached directly
	p.Set("geocoding.photon.url", p.server.URL)
	refused := func(what string) {
		t.Helper()
		if p.reverse("nominatim") || p.search("photon") || len(p.took()) != 0 {
			t.Errorf("%s: asked directly", what)
		}
	}
	p.proxy.mu.Lock()
	p.proxy.user, p.proxy.password = "geo", "s3cret"
	p.proxy.mu.Unlock()
	p.Set("geocoding.proxy.username", "geo")
	p.Set("geocoding.proxy.password", "wrong")
	refused("a wrong password")
	p.Set("geocoding.proxy.password", "s3cret")
	if !p.reverse("my-photon") || len(p.took()) != 1 {
		t.Error("the right password does not help")
	}
	if got := p.proxy.took(); len(got) != 1 || got[0] != "5 my-photon.test:80 geo" {
		t.Errorf("got %q", got)
	}
	p.Set("geocoding.proxy.host", "")
	refused("no host")
	p.Set("geocoding.proxy.host", "127.0.0.1")
	p.Set("geocoding.proxy.port", "1")
	refused("nobody listens")

	p.Set("geocoding.proxy.enabled", "false")
	if !p.reverse("nominatim") || len(p.took()) != 1 || len(p.proxy.took()) != 0 {
		t.Error("without a proxy it is asked directly")
	}
}

func TestSomeHostsAreAskedDirectly(t *testing.T) {
	p := behindProxy(t)
	p.Set("geocoding.proxy.non-proxy-hosts", "127.0.0.1, *.lan")
	p.Set("geocoding.nominatim.url", p.server.URL)
	p.Set("geocoding.photon.url", "http://photonxlan")
	if !p.reverse("nominatim") || !p.reverse("photon") || len(p.took()) != 2 {
		t.Error("one of them was not asked")
	}
	if got := p.proxy.took(); len(got) != 1 || got[0] != "5 photonxlan:80" {
		t.Errorf("got %q", got)
	}
}
