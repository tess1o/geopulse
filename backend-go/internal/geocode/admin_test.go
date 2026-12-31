package geocode_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestAdministratorsAddProviders(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin, anna := b.Admin("root"), b.User("anna")
	type M = testkit.M
	const path = "/admin/geocoding/providers"
	mine := func(changes M) M {
		m := M{"name": "mine", "displayName": " Mine ", "type": "nominatim", "url": b.Geocoder.URL() + "//", "headers": M{" X-Key ": " hunter2 ", "empty": " "}, "language": " "}
		for k, v := range changes {
			m[k] = v
		}
		return m
	}
	anna.Post(path, mine(nil)).WantProblem(403, "ACCESS_DENIED")
	got := testkit.JSON[M](admin.Post(path, mine(nil)).Want(201))
	if got["displayName"] != "Mine" || got["url"] != b.Geocoder.URL() || got["enabled"] != true || got["language"] != nil || len(got["headers"].(M)) != 1 || got["headers"].(M)["X-Key"] != "********" {
		t.Errorf("got %v", got)
	}
	if sealed := testkit.Value[string](b, `SELECT headers_json FROM geocoding_provider_configs`); len(sealed) < 40 || sealed[0] == '{' {
		t.Errorf("headers are not encrypted: %s", sealed)
	}
	const invalid = "INVALID_CUSTOM_GEOCODING_PROVIDER"
	admin.Post(path, mine(nil)).WantProblem(400, invalid) // exists
	admin.Post(path, mine(M{"name": "photon"})).WantProblem(400, invalid)
	admin.Post(path, mine(M{"name": "other", "url": "example.com"})).WantProblem(400, invalid)
	admin.Post(path, mine(M{"name": "other", "delayMs": -1})).WantProblem(400, invalid)
	admin.Post(path, mine(M{"name": "Other"})).WantProblem(400, "VALIDATION_FAILED")
	admin.Post(path, mine(M{"name": "other", "type": "google"})).WantProblem(400, "VALIDATION_FAILED")

	b.Set("geocoding.primary-provider", "mine")
	admin.Put(path+"/mine", mine(M{"enabled": false})).WantProblem(400, invalid)
	admin.Put(path+"/mine", mine(M{"name": "renamed"})).WantProblem(400, invalid)
	admin.Delete(path+"/mine").WantProblem(400, invalid)
	b.Set("geocoding.primary-provider", "nominatim")
	b.Set("geocoding.fallback-provider", "mine")
	if p := admin.Put(path+"/mine", mine(M{"enabled": false})).WantProblem(400, invalid); p["detail"] != "Cannot disable custom provider 'mine' while it is the fallback provider" {
		t.Errorf("got %v", p)
	}
	admin.Delete(path+"/mine").WantProblem(400, invalid)
	b.Set("geocoding.fallback-provider", "")
	kept := mine(M{"name": "renamed", "enabled": false})
	delete(kept, "headers")
	if got := testkit.JSON[M](admin.Put(path+"/mine", kept).Want(200)); got["name"] != "renamed" || len(got["headers"].(M)) != 1 {
		t.Errorf("got %v", got)
	}
	admin.Put(path+"/mine", mine(nil)).WantProblem(404, "NOT_FOUND")
	admin.Delete(path + "/renamed").Want(204)
	admin.Delete(path+"/renamed").WantProblem(404, "NOT_FOUND")
	if list := testkit.JSON[[]M](admin.Get(path).Want(200)); len(list) != 0 {
		t.Errorf("got %v", list)
	}
}

func TestUnusedAddressesArePurged(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin, anna := b.Admin("root"), b.User("anna")
	anna.Get("/admin/geocoding/cache/unused").WantProblem(403, "ACCESS_DENIED")
	anna.Delete("/admin/geocoding/cache/unused").WantProblem(403, "ACCESS_DENIED")
	inStay, inEdit, private := addResult(b, nil, 50), addResult(b, nil, 51), addResult(b, anna.ID, 52)
	addResult(b, nil, 53)
	addResult(b, nil, 54)
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, created_at, last_updated)
		VALUES ($1, '2026-01-01', 300, st_setsrid(st_makepoint(30, 50), 4326), 'Old place', $2, now(), now())`, anna.ID, inStay)
	b.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, before_values, status, created_at, updated_at)
		VALUES ($1, gen_random_uuid(), 1, 'SET_PLACE', now(), now() + interval '1 hour', now(), now() + interval '1 hour', '{}', jsonb_build_object('geocodingId', $2::bigint), 'ACTIVE', now(), now())`, anna.ID, inEdit)
	kept := []int64{inStay, inEdit, private, addResult(b, nil, 55)}
	addEdit(b, anna, kept[3], "{}", nil, 2)
	for i, key := range []string{"geocodingId", "startGeocodingId", "endGeocodingId", "rightGeocodingId"} {
		id := addResult(b, nil, 60+float64(i))
		addEdit(b, anna, nil, fmt.Sprintf(`{%q: %d}`, key, id), nil, 3+i)
		kept = append(kept, id)
	}
	b.Exec(`UPDATE reverse_geocoding_location SET last_accessed_at = now() - interval '2 days'`)
	addResult(b, nil, 70) // somebody has just looked it up and may be about to save it
	const path = "/admin/geocoding/cache/unused"
	if n := testkit.JSON[testkit.M](admin.Get(path).Want(200))["count"]; n != 2.0 {
		t.Errorf("%v are unused", n)
	}

	// Somebody is about to store one of them.
	tx, err := b.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if err := generation.KeepAddresses(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	purged := make(chan any, 1)
	go func() { purged <- testkit.JSON[testkit.M](admin.Delete(path))["count"] }()
	b.WaitUntilBlocked(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := <-purged; n != 2.0 {
		t.Errorf("%v are purged", n)
	}
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM reverse_geocoding_location WHERE id = ANY($1)`, kept); n != len(kept) {
		t.Errorf("%d of %d are left", n, len(kept))
	}
	if n := testkit.Value[string](b, `SELECT details::text FROM audit_log WHERE action_type = 'GEOCODING_CACHE_PURGED'`); n != `{"deletedCount": 2}` {
		t.Errorf("got %s", n)
	}
}

func TestAllUnusedAddressesArePurged(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	b.Exec(`INSERT INTO reverse_geocoding_location (id, request_coordinates, display_name, provider_name, created_at, last_accessed_at)
		SELECT nextval('reverse_geocoding_location_seq'), st_setsrid(st_makepoint(n / 1000.0, 40), 4326), 'Unused', 'Test', now(), now() - interval '2 days' FROM generate_series(1, 1005) n`)
	for _, want := range []float64{1005, 0} { // more than are deleted at once
		if n := testkit.JSON[M](admin.Delete("/admin/geocoding/cache/unused").Want(200))["count"]; n != want {
			t.Errorf("%v are purged, not %v", n, want)
		}
	}
}

func TestProvidersAreListedByName(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	const path = "/admin/geocoding/providers"
	for name, display := range map[string]string{"a": "Beta", "z": "Alpha"} {
		admin.Post(path, M{"name": name, "displayName": display, "type": "photon", "url": "http://127.0.0.1:1", "language": " en ", "delayMs": 250}).Want(201)
	}
	if list := testkit.JSON[[]M](admin.Get(path).Want(200)); len(list) != 2 || list[0]["displayName"] != "Alpha" || list[1]["name"] != "a" || list[0]["language"] != "en" || list[0]["delayMs"] != 250.0 {
		t.Errorf("got %v", list)
	}
	admin.Post(path, M{"name": "x", "type": "photon", "url": "http://127.0.0.1:1"}).WantProblem(400, "VALIDATION_FAILED") // without a display name
	admin.Post(path, M{"name": "x", "displayName": "X", "type": "photon", "url": "ftp://example.test"}).WantProblem(400, "INVALID_CUSTOM_GEOCODING_PROVIDER")
	pause := func(provider string, want time.Duration) {
		t.Helper()
		b.Set("geocoding.primary-provider", provider)
		if got := b.Addresses.Pause(t.Context()); got != want {
			t.Errorf("%s: %v between requests, want %v", provider, got, want)
		}
	}
	b.Set("geocoding.delay-ms", "1000")
	pause("a", 250*time.Millisecond)
	b.Exec(`UPDATE geocoding_provider_configs SET delay_ms = NULL WHERE name = 'a'`)
	pause("a", time.Second)
	pause("nobody", time.Second)
	b.Set("geocoding.geoapify.delay-ms", "50")
	pause("geoapify", 50*time.Millisecond)
}

func TestDemoUsersSeeButDoNotPurge(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_DEMO_MODE": "true"})
	visitor := b.Browser(b.Anonymous().Post("/auth/demo-sessions", M{"personaId": "kyiv"}).Want(200).Cookie("gp_session"))
	addResult(b, nil, 50)
	b.Exec(`UPDATE reverse_geocoding_location SET last_accessed_at = now() - interval '2 days'`)
	const path = "/admin/geocoding/cache/unused"
	if n := testkit.JSON[M](visitor.Get(path).Want(200))["count"]; n != 1.0 {
		t.Errorf("got %v", n)
	}
	visitor.Delete(path).WantProblem(403, "ACCESS_DENIED")
}

// A rebuild finds the first address, waits as the provider wants it, finds the second, and only then saves the stays.
func TestPurgingDuringARebuildLeavesItsAddresses(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin, anna := b.Admin("root"), b.User("anna")
	b.Geocoder.Streets()
	b.Set("geocoding.delay-ms", "1500")
	at := time.Date(2026, 5, 15, 6, 0, 0, 0, time.UTC)
	home, work := testkit.Place{Lat: 50.45, Lon: 30.52}, testkit.Place{Lat: 50.55, Lon: 30.70}
	anna.Record(new(testkit.Track).Stay(home, at, at.Add(2*time.Hour)).Drive(home, work, at.Add(121*time.Minute), at.Add(150*time.Minute)).Stay(work, at.Add(151*time.Minute), at.Add(5*time.Hour)))
	done := make(chan error, 1)
	go func() { _, err := b.Timelines.RebuildAll(t.Context(), anna.ID); done <- err }()
	b.Eventually("the first address is saved", func() bool {
		return testkit.Value[int](b, `SELECT count(*)::int FROM reverse_geocoding_location`) == 1
	})
	admin.Delete("/admin/geocoding/cache/unused").Want(200)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM timeline_stays WHERE geocoding_id IS NOT NULL`); n != 2 {
		t.Errorf("%d of 2 stays know their address", n)
	}
}
