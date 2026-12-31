package poi_test

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

// wikimedia is Wikidata, Commons and the server with the photos in one.
type wikimedia struct {
	url      string
	queries  []string
	searches int
	photos   int
	broken   bool
	kind     string // of the photos
}

func (s *wikimedia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	value := func(v string) M { return M{"value": v} }
	sight := func(id, name, at, image string) M {
		return M{"item": value("http://www.wikidata.org/entity/" + id), "itemLabel": value(name), "coord": value(at), "image": value(image)}
	}
	const files = "http://commons.wikimedia.org/wiki/Special:FilePath/"
	switch {
	case s.broken:
		w.WriteHeader(503)
	case r.URL.Path == "/sparql":
		s.searches++
		s.queries = append(s.queries, r.PostFormValue("query"))
		json.MarshalWrite(w, M{"results": M{"bindings": []M{
			sight("Q2", "Far church", "Point(24.05 49.8)", files+"Church.jpg"), sight("Q1", "Near castle", "Point(24.01 49.8)", files+"My%20castle.jpg?width=300"),
			sight("Q3", "Q3", "Point(24 49.8)", files+"a.jpg"), sight("Q4", "Nowhere", "somewhere", files+"a.jpg"), sight("Q5", "No photo", "Point(24 49.8)", ""), sight("Q6", "In the corner", "Point(24.1 49.86)", files+"a.jpg")}}})
	case r.URL.Query().Get("meta") == "siteinfo":
		json.MarshalWrite(w, M{"query": M{"general": M{"sitename": "Commons"}}})
	case r.URL.Path == "/w/api.php":
		meta := func(license string) M {
			return M{"Artist": value(`<a href="x">Anna &amp; <b>Ben</b></a>`), "LicenseShortName": value(license), "LicenseUrl": value("https://l")}
		}
		page := func(name, license string) M {
			return M{"title": "File:" + name, "imageinfo": []M{{"url": s.url + "/big.jpg", "thumburl": s.url + "/photo", "descriptionurl": "https://page", "extmetadata": meta(license)}}}
		}
		json.MarshalWrite(w, M{"query": M{"pages": M{"1": page("My castle.jpg", "CC BY-SA 4.0"), "2": page("Church.jpg", "")}}})
	case r.URL.Path == "/photo":
		s.photos++
		w.Header().Set("Content-Type", s.kind)
		w.Write([]byte("the photo"))
	}
}

func TestSightsNearAPlace(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	servers := &wikimedia{kind: "image/jpeg"}
	server := httptest.NewTLSServer(servers)
	defer server.Close()
	servers.url = server.URL
	plain := httptest.NewServer(servers)
	defer plain.Close()
	b.Sights.LoadPhotosFrom(strings.TrimPrefix(server.URL, "https://"), server.Client().Transport)
	b.Set("poi.wikidata.endpoint", plain.URL+"/")
	b.Set("poi.commons.endpoint", plain.URL)
	b.Set("poi.language", `de"; DROP`)
	anna := b.User("anna")
	const path = "/poi/search?latitude=49.8&longitude=24"
	search := func(path string) ([]any, bool) {
		t.Helper()
		got := testkit.JSON[M](anna.Get(path).Want(200))
		return got["results"].([]any), got["cached"].(bool)
	}
	found, cached := search(path)
	if len(found) != 2 || cached {
		t.Fatalf("got %v", found)
	}
	castle, church := found[0].(M), found[1].(M)
	if castle["name"] != "Near castle" || castle["externalId"] != "Q1" || castle["imageAuthor"] != "Anna & Ben" || castle["imageLicense"] != "CC BY-SA 4.0" || castle["imageFilePageUrl"] != "https://page" {
		t.Errorf("got %v", castle)
	}
	if church["imageUrl"] != nil {
		t.Errorf("a photo without a licence is shown: %v", church)
	}
	if q := servers.queries[0]; !strings.Contains(q, `lang(?desc) = "en"`) || !strings.Contains(q, "LIMIT 40") {
		t.Errorf("got %s", q)
	}
	if again, cached := search(path + "&limit=1"); len(again) != 1 || !cached || servers.searches != 1 {
		t.Errorf("got %d places, %v, after %d searches", len(again), cached, servers.searches)
	}

	image := castle["imageUrl"].(string)
	for range 2 {
		answer := anna.Get(image).Want(200)
		if string(answer.Body) != "the photo" || answer.Header.Get("Content-Type") != "image/jpeg" || answer.Header.Get("X-Image-Author") != "Anna & Ben" || servers.photos != 1 {
			t.Errorf("got %q, %v after %d downloads", answer.Body, answer.Header, servers.photos)
		}
	}
	anna.Get("/poi/images/999999/thumbnail").WantProblem(404, "POI_IMAGE_NOT_FOUND")

	// After a while everything is looked up again.
	for _, table := range []string{"poi_cache", "poi_area_query", "poi_image_cache"} {
		b.Exec(`UPDATE ` + table + ` SET expires_at = now() - interval '1 day'`)
	}
	if again, cached := search(path); len(again) != 2 || cached || servers.searches != 2 {
		t.Errorf("got %d places, %v, after %d searches", len(again), cached, servers.searches)
	}
	servers.kind = "text/html"
	anna.Get(image).WantProblem(404, "POI_IMAGE_NOT_FOUND")
	servers.kind = "image/png"
	if kind := anna.Get(image).Want(200).Header.Get("Content-Type"); kind != "image/png" {
		t.Errorf("got %s", kind)
	}

	servers.broken = true
	anna.Get("/poi/search?latitude=10&longitude=10").WantProblem(503, "POI_UNAVAILABLE")
	for _, wrong := range []string{"", "?latitude=1", "?latitude=91&longitude=1", "?latitude=NaN&longitude=1"} {
		anna.Get("/poi/search"+wrong).WantProblem(400, "INVALID_POI_REQUEST")
	}
	b.Set("poi.enabled", "false")
	if none, _ := search(path); len(none) != 0 {
		t.Errorf("got %v", none)
	}
	b.Anonymous().Get(path).Want(401)
}

func TestTheServersAreTested(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	servers := &wikimedia{}
	server := httptest.NewServer(servers)
	defer server.Close()
	b.Set("poi.wikidata.endpoint", server.URL)
	test := func() M { return testkit.JSON[M](admin.Post("/admin/settings/poi/connection-tests", nil).Want(200)) }
	if got := test(); got["success"] != false || got["wikidataSuccess"] != true || got["commonsSuccess"] != false || !strings.HasPrefix(got["commonsDetail"].(string), "Could not reach Commons") {
		t.Errorf("got %v", got)
	}
	b.Set("poi.commons.endpoint", server.URL)
	if got := test(); got["success"] != true || got["commonsDetail"] != nil {
		t.Errorf("got %v", got)
	}
	servers.broken = true
	if got := test(); got["wikidataDetail"] != "Wikidata returned HTTP 503" || got["commonsDetail"] != "Commons did not return API metadata (HTTP 503)" {
		t.Errorf("got %v", got)
	}
}
