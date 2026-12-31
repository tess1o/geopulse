package geocode_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func addResult(b *testkit.Backend, owner any, lat float64) int64 {
	return testkit.Value[int64](b, `
		INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, display_name, provider_name, city, country, user_id, created_at, last_accessed_at)
		VALUES (nextval('reverse_geocoding_location_seq'), st_setsrid(st_makepoint(30, $1), 4326),
			st_setsrid(st_makepoint(30, $1), 4326), 'Old place', 'Nominatim', 'Kiev', 'Ukraine', $2, now(), now())
		RETURNING id`, lat, owner)
}

func TestSharedAddressEditsArePrivate(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	id := addResult(b, nil, 50)
	hidden := addResult(b, ben.ID, 51)
	for _, user := range []*testkit.User{anna, ben} {
		b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
			VALUES ($1, '2026-01-01', 300, st_setsrid(st_makepoint(30, 50), 4326), 'Old place', $2, now(), now())`, user.ID, id)
	}
	path := fmt.Sprintf("/geocoding/%d", id)
	anna.Get(fmt.Sprintf("/geocoding/%d", hidden)).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	anna.Get("/geocoding?providerName=Nominatim&searchText=KIEV").Want(200)
	edited := testkit.JSON[struct {
		ID           int64
		UserSpecific bool
	}](anna.Put(path, testkit.M{"displayName": "New place", "city": "Kyiv", "country": "Ukraine"}).Want(200))
	if edited.ID == id || !edited.UserSpecific {
		t.Fatalf("the shared row was not copied: %+v", edited)
	}
	anna.Get(path).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	ben.Get(path).Want(200)
	for _, want := range []struct {
		user *testkit.User
		id   int64
		name string
	}{{anna, edited.ID, "New place"}, {ben, id, "Old place"}} {
		name := testkit.Value[string](b, `SELECT location_name FROM timeline_stays WHERE user_id = $1 AND geocoding_id = $2`, want.user.ID, want.id)
		if name != want.name {
			t.Fatalf("stay for %s: got %q, want %q", want.user.Email, name, want.name)
		}
	}
}

func TestCandidatesAreScopedToCurrentPreview(t *testing.T) {
	t.Parallel()
	var directions atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reverse" || r.URL.Query().Get("limit") != "10" {
			t.Errorf("unexpected Photon request %s", r.URL)
		}
		directions.Add(1)
		fmt.Fprint(w, `{"features":[
			{"geometry":{"coordinates":[30,50]},"properties":{"name":"First","city":"Kiev","country":"Ukraine"}},
			{"geometry":{"coordinates":[30.001,50.001]},"properties":{"name":"Second","city":"Kiev","country":"Ukraine"}}
		]}`)
	}))
	defer server.Close()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	b.Exec(`INSERT INTO geocoding_provider_configs (id, name, display_name, type, url, enabled, created_at, updated_at)
		VALUES (nextval('geocoding_provider_configs_seq'), 'test-photon', 'Test Photon', 'photon', $1, true, now(), now())`, server.URL)
	id := addResult(b, anna.ID, 50)
	path := fmt.Sprintf("/geocoding/%d/reconciliation-", id)
	type preview struct {
		PreviewID  string
		Candidates []struct{ DisplayName string }
	}
	first := testkit.JSON[preview](anna.Post(path+"candidates", testkit.M{"providerName": "test-photon"}).Want(200))
	latest := testkit.JSON[preview](anna.Post(path+"candidates", testkit.M{"providerName": "test-photon"}).Want(200))
	if len(latest.Candidates) != 2 || latest.Candidates[1].DisplayName != "Second" {
		t.Fatalf("unexpected preview: %+v", latest)
	}
	choose := testkit.M{"previewId": first.PreviewID, "candidateId": 1}
	anna.Post(path+"selection", choose).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	choose["previewId"] = latest.PreviewID
	ben.Post(path+"selection", choose).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	out := testkit.JSON[testkit.M](anna.Post(path+"selection", choose).Want(200))
	if out["displayName"] != "Second" || out["providerName"] != "Test Photon" || directions.Load() != 2 {
		t.Fatalf("selection: %v, requests: %d", out, directions.Load())
	}
	anna.Post(path+"selection", choose).WantProblem(400, "INVALID_GEOCODING_REQUEST")
}

func TestNormalizationJobUpdatesAddressesAndFavorites(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	id := addResult(b, anna.ID, 50)
	b.Set("geocoding.primary-provider", "nominatim")
	favorite := testkit.JSON[struct{ FavoriteID int64 }](anna.Post("/favorites/points", testkit.M{"name": "Home", "lat": 50.45, "lon": 30.52}).Want(201))
	b.Exec(`UPDATE favorite_locations SET city = 'Kiev' WHERE id = $1`, favorite.FavoriteID)
	rules := "/geocoding/normalization-rules"
	q := testkit.M{"ruleType": "CITY", "sourceCity": " Ｋiev ", "sourceCountry": "Ireland", "targetCity": "Kyiv"}
	made := testkit.JSON[struct {
		ID            int64
		SourceCountry *string
	}](anna.Post(rules, q).Want(201))
	if made.SourceCountry != nil {
		t.Fatalf("city rule was restricted to a country: %+v", made)
	}
	q["sourceCity"] = "kiev"
	anna.Post(rules, q).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	path := fmt.Sprintf("%s/%d", rules, made.ID)
	ben.Put(path, q).WantProblem(403, "NORMALIZATION_RULE_ACCESS_DENIED")
	anna.Put(path, q).Want(200)
	job := testkit.JSON[struct{ JobID string }](anna.Post(path+"/apply", testkit.M{"applyToGeocoding": true, "applyToFavorites": true}).Want(200))
	jobPath := "/geocoding/reconcile/jobs/" + job.JobID
	ben.Get(jobPath).WantProblem(403, "RECONCILIATION_JOB_ACCESS_DENIED")
	b.Eventually("normalization job is complete", func() bool {
		progress := testkit.JSON[struct {
			Status       string
			SuccessCount int
			Metadata     map[string]any
		}](anna.Get(jobPath).Want(200))
		if progress.Status != "COMPLETED" {
			return false
		}
		if progress.SuccessCount != 2 || fmt.Sprint(progress.Metadata["geocodingUpdated"]) != "1" || fmt.Sprint(progress.Metadata["favoritesUpdated"]) != "1" {
			t.Fatalf("normalization job: %+v", progress)
		}
		return true
	})
	if city := testkit.Value[string](b, `SELECT city FROM reverse_geocoding_location WHERE id = $1`, id); city != "Kyiv" {
		t.Fatalf("address not normalized: %q", city)
	}
	if city := testkit.Value[string](b, `SELECT city FROM favorite_locations WHERE id = $1`, favorite.FavoriteID); city != "Kyiv" {
		t.Fatalf("favorite not normalized: %q", city)
	}
	anna.Delete(path).Want(204)
	anna.Delete(path).WantProblem(404, "NORMALIZATION_RULE_NOT_FOUND")
}

func TestProviderFallsBackAndRecordsCircuitHealth(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
	}))
	defer primary.Close()
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"features":[{"geometry":{"coordinates":[30,50]},"properties":{"name":"Fallback","city":"Kyiv","country":"Ukraine"}}]}`)
	}))
	defer secondary.Close()
	b := testkit.Start(t, testkit.Env{
		"GEOPULSE_GEOCODING_NOMINATIM_URL":     primary.URL,
		"GEOPULSE_GEOCODING_FALLBACK_PROVIDER": "photon",
		"GEOPULSE_GEOCODING_PHOTON_URL":        secondary.URL,
		"GEOPULSE_GEOCODING_RETRY_DELAY_MS":    "0",
		"GEOPULSE_GEOCODING_RETRY_JITTER_MS":   "0",
		"GEOPULSE_GEOCODING_CB_REQUEST_VOLUME": "2",
	})
	user := b.User("fallback")
	user.Post("/favorites/points", testkit.M{"name": "Home", "lat": 50, "lon": 30}).Want(201)
	if calls.Load() != 2 {
		t.Fatalf("request sent after circuit opened: %d calls", calls.Load())
	}
	for provider, want := range map[string]string{"nominatim": "CIRCUIT_OPEN", "photon": "HEALTHY"} {
		status := testkit.Value[string](b, `SELECT status FROM external_integration_health WHERE integration_type = 'GEOCODING' AND provider_key = $1`, provider)
		if status != want {
			t.Errorf("%s health: %s, want %s", provider, status, want)
		}
	}
	if city := testkit.Value[string](b, `SELECT city FROM favorite_locations WHERE user_id = $1`, user.ID); city != "Kyiv" {
		t.Fatalf("favorite city: %q", city)
	}
}

func TestTimelineRebuildUsesPrivateNormalizedAddress(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	start := time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC)
	shared := addResult(b, nil, 50)
	for _, user := range []*testkit.User{anna, ben} {
		user.Record(new(testkit.Track).Stay(testkit.Place{Lat: 50, Lon: 30}, start, start.Add(40*time.Minute)))
	}
	anna.Post("/geocoding/normalization-rules", testkit.M{"ruleType": "CITY", "sourceCity": "Kiev", "targetCity": "Kyiv"}).Want(201)
	anna.Rebuild()
	ben.Rebuild()
	city := func(user *testkit.User) string {
		return testkit.Value[string](b, `SELECT g.city FROM timeline_stays s JOIN reverse_geocoding_location g ON g.id = s.geocoding_id WHERE s.user_id = $1`, user.ID)
	}
	if got := city(anna); got != "Kyiv" {
		t.Fatalf("Anna's timeline has %q", got)
	}
	if got := city(ben); got != "Kiev" {
		t.Fatalf("Ben's timeline has %q", got)
	}
	if got := testkit.Value[string](b, `SELECT city FROM reverse_geocoding_location WHERE id = $1`, shared); got != "Kiev" {
		t.Fatalf("shared cache was changed: %q", got)
	}
	anna.Rebuild()
	if count := testkit.Value[int](b, `SELECT count(*) FROM reverse_geocoding_location WHERE user_id = $1`, anna.ID); count != 1 {
		t.Fatalf("repeat rebuild created private copies: %d", count)
	}
}

func TestCandidateCannotOverwriteAResultChangedAfterPreview(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("candidate")
	id := addResult(b, u.ID, 50)
	path := fmt.Sprintf("/geocoding/%d", id)
	makePreview := func() string {
		return testkit.JSON[struct{ PreviewID string }](u.Post(path+"/reconciliation-candidates", testkit.M{"providerName": "nominatim"}).Want(200)).PreviewID
	}
	choose := func(id string, index int) *testkit.Response {
		return u.Post(path+"/reconciliation-selection", testkit.M{"previewId": id, "candidateId": index})
	}
	preview := makePreview()
	choose(preview, 7).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	u.Put(path, testkit.M{"displayName": "Changed while preview was open"}).Want(200)
	choose(preview, 0).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	preview = makePreview()
	b.Set("geocoding.nominatim.enabled", "false")
	choose(preview, 0).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	if got := testkit.JSON[testkit.M](u.Get(path).Want(200)); got["displayName"] != "Changed while preview was open" {
		t.Fatalf("stale preview changed the address: %+v", got)
	}
}

func TestBrokenInactiveChoiceDoesNotStopHealthyProviders(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_SETTINGS_CACHE_ENABLED": "false"})
	b.Set("geocoding.mapbox.enabled", "true")
	b.Set("geocoding.mapbox.access-token", "test-token")
	b.Exec(`UPDATE system_settings SET value = 'unreadable' WHERE key = 'geocoding.mapbox.access-token'`)
	user := b.User("healthy")
	user.Get("/geocoding/providers").Want(200)
	user.Post("/favorites/points", testkit.M{"name": "Home", "lat": 50, "lon": 30}).Want(201)
	if city := testkit.Value[string](b, `SELECT city FROM favorite_locations WHERE user_id = $1`, user.ID); city != "Kyiv" {
		t.Fatalf("Nominatim did not supply the city: %q", city)
	}
}

func TestGeocodingCacheKeepsOnlyUsableBoundingBoxes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		lat  string
		box  []string
		kept bool
	}{
		{"59.330209", []string{"0", "1", "0", "1"}, false},
		{"59.330609", []string{"-14.7608358", "71.5889534", "-180", "180"}, false},
		{"59.330709", []string{"-14.7608358", "71.5889534", "-179.999", "179.999"}, false},
		{"59.330309", []string{"59.3302", "59.3304", "18.0602", "18.0604"}, true},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		for _, c := range cases {
			if q.Get("lat") == c.lat {
				json.MarshalWrite(w, testkit.M{"lat": c.lat, "lon": q.Get("lon"), "display_name": "Stockholm",
					"address": testkit.M{"city": "Stockholm", "country": "Sweden"}, "boundingbox": c.box})
				return
			}
		}
		http.Error(w, "unexpected position", http.StatusBadRequest)
	}))
	defer server.Close()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_NOMINATIM_URL": server.URL})
	user := b.User("bbox")
	for _, c := range cases {
		user.Post("/favorites/points", testkit.M{"name": "Test", "lat": c.lat, "lon": 18.0603}).Want(201)
		kept := testkit.Value[bool](b, `SELECT bounding_box IS NOT NULL FROM reverse_geocoding_location
			WHERE st_y(request_coordinates) = $1::float8 AND user_id IS NULL`, c.lat)
		if kept != c.kept {
			t.Errorf("bounding box %v: kept=%t, wanted %t", c.box, kept, c.kept)
		}
	}
}
