package place_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type found struct {
	Results []struct {
		SourceType, Title       string
		Subtitle                *string
		FavoriteID, GeocodingID *int64
		FavoriteStatus          *string
	}
	ExternalStatus, ExternalProvider string
	ExternalMessage                  *string
}

// titles writes the results as "favorite-point Museum (Kyiv • Ukraine), ...".
func (f found) titles() string {
	var parts []string
	for _, r := range f.Results {
		part := r.SourceType + " " + r.Title
		if r.Subtitle != nil {
			part += " (" + *r.Subtitle + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// server is a Nominatim server that answers every search with these places, or fails.
func server(t *testing.T) (env testkit.Env, answer *atomic.Pointer[string]) {
	answer = &atomic.Pointer[string]{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if text := answer.Load(); text != nil {
			fmt.Fprint(w, *text)
			return
		}
		w.WriteHeader(403) // asking again would not help
	}))
	t.Cleanup(s.Close)
	return testkit.Env{"GEOPULSE_GEOCODING_NOMINATIM_URL": s.URL}, answer
}

func TestPlacesForAPlan(t *testing.T) {
	env, answer := server(t)
	f := start(t, env)
	anna, ben := f.User("anna"), f.User("ben")
	search := func(query string) found {
		return testkit.JSON[found](anna.Get("/trip-planning/searches?" + query).Want(200))
	}

	f.favorite(anna, "Berlin museum", "Berlin", "Germany", 52.52, 13.405)
	f.favorite(ben, "Berlin of Ben", "", "", 52.52, 13.405)
	gate := f.address(anna, "Gate, Berlin", "Berlin", "Germany", 52.5163, 13.3777)
	f.address(ben, "Street in Berlin", "", "", 52.5, 13.3)
	answer.Store(new(`[{"lat":"52.525","lon":"13.369","display_name":"Berlin station","address":{"city":"Berlin","country":"Germany"}},
		{"lat":"52.5201","lon":"13.4051","display_name":" berlin  MUSEUM ","address":{}},
		{"lat":"53.52","lon":"13.405","display_name":"Berlin museum","address":{}}]`))
	got := search("q=+berlin+&latitude=52.52&longitude=13.4")
	f.equal("all of them", got.titles(), "favorite-point Berlin museum (Berlin • Germany), geocoding Gate, Berlin (Berlin • Germany • test-provider), "+
		"external-search Berlin station (Berlin • Germany • Nominatim), external-search Berlin museum (Nominatim)")
	f.equal("status", fmt.Sprint(got.ExternalStatus, " ", got.ExternalMessage == nil, *got.Results[1].GeocodingID == gate), "OK true true")
	f.equal("two of them", len(search("q=berlin&limit=2").Results), 2)
	f.equal("at least one", len(search("q=berlin&limit=-5").Results), 1)

	answer.Store(new(`[]`))
	got = search("q=nowhere")
	f.equal("nothing is found", fmt.Sprint(len(got.Results), " ", got.ExternalStatus, " ", got.ExternalMessage == nil), "0 OK true")

	answer.Store(nil)
	got = search("q=museum")
	f.equal("the provider fails", got.titles()+" "+got.ExternalStatus, "favorite-point Berlin museum (Berlin • Germany) FAILED")
	if got.ExternalMessage == nil {
		t.Error("nothing explains the failure")
	}
	for _, query := range []string{"", "q=a", "q=+a+", "q=berlin&latitude=52", "q=berlin&latitude=91&longitude=0", "q=berlin&at=soon"} {
		anna.Get("/trip-planning/searches?"+query).WantProblem(400, "INVALID_TRIP_SEARCH")
	}
}

// Two versions of a favorite stay two results. The one that applies when the place is visited comes first.
func TestVersionsOfAFavoriteForAPlan(t *testing.T) {
	env, answer := server(t)
	f := start(t, env)
	answer.Store(new(`[]`))
	anna := f.User("anna")
	old, now := f.favorite(anna, "Cafe", "", "", 50, 30), f.favorite(anna, "Cafe", "", "", 50, 30)
	f.Exec(`UPDATE favorite_locations SET valid_until = '2026-01-01' WHERE id = $1`, old)
	f.Exec(`UPDATE favorite_locations SET valid_from = '2026-01-01' WHERE id = $1`, now)
	for at, want := range map[string]string{
		"2026-06-01T00:00:00Z": fmt.Sprintf("%d ACTIVE %d PAST ", now, old), "2025-06-01T00:00:00Z": fmt.Sprintf("%d ACTIVE %d SCHEDULED ", old, now), "2026-01-01T00:00:00Z": fmt.Sprintf("%d ACTIVE %d PAST ", now, old),
	} {
		got := ""
		for _, r := range testkit.JSON[found](anna.Get("/trip-planning/searches?q=cafe&at=" + at).Want(200)).Results {
			got += fmt.Sprint(*r.FavoriteID, " ", *r.FavoriteStatus, " ")
		}
		f.equal(at, got, want)
	}
}

// Whoever finds nothing because there is no provider is told what an administrator can do.
func TestNoProviderForAPlan(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_GEOCODING_NOMINATIM_URL": "https://nominatim.openstreetmap.org", "GEOPULSE_GEOCODING_FALLBACK_PROVIDER": "nominatim"})
	anna := f.User("anna")
	disabled := func(mention string) {
		t.Helper()
		got := testkit.JSON[found](anna.Get("/trip-planning/searches?q=paris").Want(200))
		if got.ExternalStatus != "DISABLED" || got.ExternalMessage == nil || !strings.Contains(*got.ExternalMessage, mention) {
			t.Errorf("got %+v", got)
		}
	}
	disabled("public-host-forward-search-enabled") // the public server does not want such searches
	f.Set("geocoding.nominatim.enabled", "false")
	disabled("No geocoding provider")
}

func TestNameOfACoordinateForAPlan(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	f.favorite(anna, "Museum", "", "", 52.52, 13.405)
	f.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Park', 'AREA', st_makeenvelope(30, 50, 30.02, 50.02, 4326))`, anna.ID)
	suggest := func(lat, lon float64) string {
		t.Helper()
		got := testkit.JSON[struct {
			Title                   *string
			SourceType              string
			FavoriteType            *string
			FavoriteID, GeocodingID *int64
			Latitude                float64
		}](anna.Get(fmt.Sprintf("/trip-planning/suggestions?latitude=%v&longitude=%v", lat, lon)).Want(200))
		title := "-"
		if got.Title != nil {
			title = *got.Title
		}
		f.equal("the coordinate", got.Latitude, lat)
		return fmt.Sprint(got.SourceType, " ", title, " ", got.FavoriteID != nil, got.GeocodingID != nil)
	}
	f.equal("a favorite", suggest(52.5201, 13.405), "favorite-point Museum true false")
	f.equal("inside of an area", suggest(50.015, 30.015), "favorite-area Park true false")
	f.equal("an address", suggest(50.45, 30.52), "geocoding Kyiv, Ukraine false true")
	f.Geocoder.Break()
	f.equal("no address", suggest(10, 10), "coordinates - false false")
	for _, query := range []string{"", "latitude=1", "latitude=91&longitude=0"} {
		anna.Get("/trip-planning/suggestions?"+query).WantProblem(400, "INVALID_TRIP_SEARCH")
	}
}
