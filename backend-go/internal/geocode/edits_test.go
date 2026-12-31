package geocode_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

// server is a geocoding server like Nominatim. A test says what it answers, and nil is an error of the server.
type server struct {
	*httptest.Server
	calls atomic.Int32
}

func startServer(t *testing.T, answer func(lat float64) M) *server {
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		lat, _ := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
		a := answer(lat)
		if a == nil {
			http.Error(w, "broken", http.StatusInternalServerError)
			return
		}
		if a["lat"] == nil {
			a["lat"], a["lon"] = r.URL.Query().Get("lat"), r.URL.Query().Get("lon")
		}
		json.MarshalWrite(w, a)
	}))
	t.Cleanup(s.Close)
	return s
}

func addressAnswer(name, city, country string) M {
	return M{"display_name": name, "address": M{"city": city, "country": country}}
}

// addProvider makes the server known as "mine", which is not asked again when it fails.
func addProvider(b *testkit.Backend, s *server) {
	b.Exec(`INSERT INTO geocoding_provider_configs (id, name, display_name, type, url, enabled, created_at, updated_at)
		VALUES (nextval('geocoding_provider_configs_seq'), 'mine', 'Mine', 'nominatim', $1, true, now(), now())`, s.URL)
}

func addStay(b *testkit.Backend, u *testkit.User, address int64) int64 {
	return testkit.Value[int64](b, `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, geocoding_id, location_source, created_at, last_updated)
		VALUES ($1, '2026-01-01', 300, st_setsrid(st_makepoint(30, 50), 4326), 'Old place', $2, 'GEOCODING', now(), now()) RETURNING id`, u.ID, address)
}

// stay is like "7 New place": the address of a stay and its name.
func stayText(b *testkit.Backend, stay int64) string {
	return testkit.Value[string](b, `SELECT geocoding_id || ' ' || location_name FROM timeline_stays WHERE id = $1`, stay)
}

func addressText(b *testkit.Backend, id int64) string {
	return testkit.Value[string](b, `SELECT concat_ws('|', display_name, city, country, provider_name) FROM reverse_geocoding_location WHERE id = $1`, id)
}

func nameEdited(b *testkit.Backend, id int64) bool {
	return testkit.Value[bool](b, `SELECT name_edited FROM reverse_geocoding_location WHERE id = $1`, id)
}

func ownCount(b *testkit.Backend, u *testkit.User) int {
	return testkit.Value[int](b, `SELECT count(*)::int FROM reverse_geocoding_location WHERE user_id = $1`, u.ID)
}

type address struct {
	ID                                       int64
	Longitude, Latitude                      float64
	DisplayName, City, Country, ProviderName string
	CreatedAt, LastAccessedAt                time.Time
	UserSpecific                             bool
}

func TestEachUserHasTheirOwnCopy(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	shared, other := addResult(b, nil, 50), addResult(b, nil, 51)
	first, second, elsewhere, bens := addStay(b, anna, shared), addStay(b, anna, shared), addStay(b, anna, other), addStay(b, ben, shared)
	b.Exec(`UPDATE reverse_geocoding_location SET created_at = '2025-01-01', last_accessed_at = '2025-01-01'`)
	b.Exec(`UPDATE reverse_geocoding_location SET bounding_box = st_makeenvelope(29.999, 49.999, 30.001, 50.001, 4326) WHERE id = $1`, shared)

	if got := testkit.JSON[address](anna.Get(fmt.Sprintf("/geocoding/%d", shared)).Want(200)); got.UserSpecific || got.Latitude != 50 || got.Longitude != 30 || got.CreatedAt.Year() != 2025 || got.DisplayName != "Old place" {
		t.Errorf("got %+v", got)
	}
	begin := time.Now().Add(-time.Minute)
	annas := testkit.JSON[address](anna.Put(fmt.Sprintf("/geocoding/%d", shared), M{"displayName": "Anna's", "city": "Kyiv", "country": ""}).Want(200))
	if annas.ID == shared || !annas.UserSpecific || annas.City != "Kyiv" || annas.Country != "" || annas.ProviderName != "Nominatim" || annas.Latitude != 50 || annas.CreatedAt.Before(begin) || annas.LastAccessedAt.Before(begin) {
		t.Errorf("got %+v", annas)
	}
	if same := testkit.Value[bool](b, `SELECT a.request_coordinates = b.request_coordinates AND a.result_coordinates = b.result_coordinates AND a.bounding_box = b.bounding_box
		FROM reverse_geocoding_location a, reverse_geocoding_location b WHERE a.id = $1 AND b.id = $2`, shared, annas.ID); !same {
		t.Error("the copy is at another place")
	}
	bensCopy := testkit.JSON[address](ben.Put(fmt.Sprintf("/geocoding/%d", shared), M{"displayName": "Ben's"}).Want(200))
	if bensCopy.ID == annas.ID || bensCopy.ID == shared {
		t.Errorf("got %+v", bensCopy)
	}
	for stay, want := range map[int64]string{first: fmt.Sprint(annas.ID, " Anna's"), second: fmt.Sprint(annas.ID, " Anna's"), elsewhere: fmt.Sprint(other, " Old place"), bens: fmt.Sprint(bensCopy.ID, " Ben's")} {
		if got := stayText(b, stay); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	if got := addressText(b, shared); got != "Old place|Kiev|Ukraine|Nominatim" {
		t.Errorf("the shared address is %s", got)
	}

	for _, name := range []string{"Version 1", "Version 2"} { // a copy is changed in place
		if !nameEdited(b, annas.ID) {
			t.Error("nobody seems to have named the copy")
		}
		if got := testkit.JSON[address](anna.Put(fmt.Sprintf("/geocoding/%d", annas.ID), M{"displayName": name, "city": "Brooklyn"}).Want(200)); got.ID != annas.ID || got.DisplayName != name || !got.CreatedAt.Equal(annas.CreatedAt) {
			t.Errorf("got %+v", got)
		}
	}
	if n := ownCount(b, anna); n != 1 || stayText(b, first) != fmt.Sprint(annas.ID, " Version 2") || stayText(b, bens) != fmt.Sprint(bensCopy.ID, " Ben's") {
		t.Errorf("%d copies, stays %s and %s", n, stayText(b, first), stayText(b, bens))
	}
	ben.Put(fmt.Sprintf("/geocoding/%d", annas.ID), M{"displayName": "Hijacked"}).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	ben.Get("/geocoding/999999").WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	anna.Put(fmt.Sprintf("/geocoding/%d", annas.ID), M{"displayName": "  "}).WantProblem(400, "VALIDATION_FAILED")
}

// A copy belongs to the user also when only a rule or the provider has changed it. They have named it when the name is another one.
func TestWhoHasNamedAnAddress(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	addProvider(b, startServer(t, func(float64) M { return addressAnswer("From the provider", "Kyiv", "Ukraine") }))
	id := addResult(b, nil, 50)
	addStay(b, anna, id)
	put := func(name, city string, want bool) {
		t.Helper()
		id = testkit.JSON[address](anna.Put(fmt.Sprintf("/geocoding/%d", id), M{"displayName": name, "city": city}).Want(200)).ID
		if nameEdited(b, id) != want {
			t.Errorf("%s in %s: want %v", name, city, want)
		}
	}
	put("Old place", "Kyiv", false)
	put("Anna's", "Kyiv", true)
	put("Anna's", "Brovary", true)
	anna.Post("/geocoding/reconcile/single", M{"providerName": "mine", "geocodingIds": []int64{id}}).Want(200)
	if text := addressText(b, id); nameEdited(b, id) || strings.Contains(text, "Anna's") {
		t.Errorf("got %s", text)
	}
}

// A stay that somebody has entered is at the renamed address after the next rebuild, but only for the user who has renamed it.
func TestCorrectionsFollowTheCopy(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	shared := addResult(b, nil, 50)
	begin := time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC)
	anna, ben := b.User("anna"), b.User("ben")
	for _, u := range []*testkit.User{anna, ben} {
		addStay(b, u, shared) // so that they may see it
		u.Post("/timeline/corrections", M{"activities": []M{{"segmentType": "STAY", "startTime": begin, "endTime": begin.Add(time.Hour), "geocodingId": shared}}}).Want(200)
	}
	anna.Put(fmt.Sprintf("/geocoding/%d", shared), M{"displayName": "Parking"}).Want(200)
	for u, want := range map[*testkit.User]string{anna: "Parking", ben: "Old place"} {
		u.WaitForRebuild()
		u.Rebuild()
		if s := u.StayAt(begin); s.Name != want {
			t.Errorf("%s has %+v, want %s", u.Email, s, want)
		}
	}
}

func TestTheListHasWhatConcernsTheUser(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	used, own := addResult(b, nil, 50), addResult(b, anna.ID, 51)
	addResult(b, nil, 52)
	addResult(b, ben.ID, 53)
	addStay(b, anna, used)
	b.Exec(`UPDATE reverse_geocoding_location SET display_name = 'My Coffee Shop', provider_name = 'Google', city = 'Lviv' WHERE id = $1`, own)
	type list struct {
		Items         []address
		TotalElements int
	}
	for query, want := range map[string][]int64{"": {own, used}, "?providerName=Google": {own}, "?searchText=coffee": {own}, "?searchText=KIEV": {used}, "?limit=1&page=2&sortField=city&sortDirection=asc": {own}, "?searchText=nothing": nil} {
		var ids []int64
		page := testkit.JSON[list](anna.Get("/geocoding" + query).Want(200))
		for _, a := range page.Items {
			ids = append(ids, a.ID)
		}
		if page.TotalElements != len(ids) && !strings.Contains(query, "limit") {
			t.Errorf("%s: %d in all", query, page.TotalElements)
		}
		slices.Sort(ids)
		slices.Sort(want)
		if !slices.Equal(ids, want) {
			t.Errorf("%s: got %v, want %v", query, ids, want)
		}
	}
	anna.Get("/geocoding?page=0").WantProblem(400, "INVALID_GEOCODING_REQUEST")
	anna.Get("/geocoding?limit=0").WantProblem(400, "INVALID_GEOCODING_REQUEST")
	if v := testkit.JSON[M](anna.Get("/geocoding/distinct-values").Want(200)); !strings.Contains(fmt.Sprint(v), "Lviv") || !strings.Contains(fmt.Sprint(v), "Kiev") {
		t.Errorf("got %v", v)
	}
	if got := testkit.JSON[M](anna.Patch("/geocoding/bulk-update", M{"geocodingIds": []int64{own, used, 999999}, "updateCity": true, "city": "Kyiv"}).Want(200)); got["totalRequested"] != 3.0 || got["successCount"] != 2.0 || got["failedCount"] != 1.0 {
		t.Errorf("got %v", got)
	}
}

// Shared addresses are known only to those who have been there: they tell where others have been.
func TestAddressesOfOthersAreHidden(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	shared := addResult(b, nil, 50)
	b.Exec(`UPDATE reverse_geocoding_location SET display_name = 'Hidden street' WHERE id = $1`, shared)
	addStay(b, anna, shared)
	path, place := fmt.Sprintf("/geocoding/%d", shared), fmt.Sprintf("/places/geocoding/%d", shared)
	found := func(u *testkit.User) bool {
		return strings.Contains(string(u.Get("/location-analytics/search?q=hidden").Want(200).Body), "Hidden street")
	}
	anna.Get(path).Want(200)
	anna.Get(place).Want(200)
	if !found(anna) || found(ben) {
		t.Errorf("found by anna: %t, by ben: %t", found(anna), found(ben))
	}
	ben.Get(path).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	ben.Get(place).WantProblem(404, "PLACE_NOT_FOUND")
	ben.Put(path, M{"displayName": "Mine"}).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	ben.Patch("/geocoding/bulk-update", M{"geocodingIds": []int64{shared}, "updateCity": true, "city": "Mine"}).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	ben.Post(path+"/reconciliation-candidates", M{"providerName": "Nominatim"}).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	ben.Post(path+"/reconciliation-selection", M{"previewId": "00000000-0000-0000-0000-000000000001", "candidateId": 0}).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	result := testkit.JSON[struct {
		FailedUpdates int
		Errors        []struct{ ErrorMessage string }
	}](ben.Post("/geocoding/reconcile/single", M{"providerName": "Nominatim", "geocodingIds": []int64{shared}}).Want(200))
	if result.FailedUpdates != 1 || result.Errors[0].ErrorMessage != "Geocoding result not found" || b.Geocoder.Calls() != 0 || ownCount(b, ben) != 0 {
		t.Errorf("got %+v after %d lookups", result, b.Geocoder.Calls())
	}

	for i, key := range []string{"geocodingId", "startGeocodingId", "endGeocodingId", "rightGeocodingId"} {
		id := addResult(b, nil, 60+float64(i))
		addEdit(b, ben, nil, fmt.Sprintf(`{%q: %d}`, key, id), nil, i)
		ben.Get(fmt.Sprintf("/geocoding/%d", id)).Want(200)
		anna.Get(fmt.Sprintf("/geocoding/%d", id)).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	}
}

// addEdit stores a correction that was taken back, so only its references count.
func addEdit(b *testkit.Backend, u *testkit.User, place any, payload string, before any, seq int) {
	b.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, before_values, place_geocoding_id, status)
		VALUES ($1, gen_random_uuid(), $2, 'SET_PLACE', now(), now() + interval '1 hour', now(), now() + interval '1 hour', $3::text::jsonb, $4::text::jsonb, $5, 'REVERTED')`, u.ID, seq, payload, before, place)
}

func TestReconciling(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	answer := addressAnswer("Old place", "Kiev", "Ukraine")
	mine := startServer(t, func(float64) M { return answer })
	addProvider(b, mine)
	b.Exec(`UPDATE geocoding_provider_configs SET display_name = 'Nominatim'`)
	anna, ben := b.User("anna"), b.User("ben")
	reconcile := func(u *testkit.User, ids ...int64) (updated, failed int) {
		t.Helper()
		r := testkit.JSON[struct{ TotalProcessed, SuccessfulUpdates, FailedUpdates int }](u.Post("/geocoding/reconcile/single", M{"providerName": "mine", "geocodingIds": ids, "reconcileAll": false}).Want(200))
		if r.TotalProcessed != len(ids) {
			t.Errorf("got %+v", r)
		}
		return r.SuccessfulUpdates, r.FailedUpdates
	}
	if a, f := reconcile(anna, []int64{}...); a != 0 || f != 0 || mine.calls.Load() != 0 {
		t.Errorf("without addresses: %d and %d", a, f)
	}

	shared := addResult(b, nil, 50)
	annas, bens := addStay(b, anna, shared), addStay(b, ben, shared)
	if a, _ := reconcile(anna, shared); a != 1 || ownCount(b, anna) != 0 || stayText(b, annas) != fmt.Sprint(shared, " Old place") {
		t.Errorf("nothing has changed, but there are %d copies", ownCount(b, anna))
	}
	for i, changed := range []M{addressAnswer("New place", "Kiev", "Ukraine"), addressAnswer("Old place", "Kyiv", "Ukraine"), addressAnswer("Old place", "Kiev", "Poland"), addressAnswer("Old place", "", "Ukraine")} {
		answer = changed
		id := addResult(b, nil, 51+float64(i))
		addStay(b, anna, id)
		reconcile(anna, id)
		if n := ownCount(b, anna); n != i+1 {
			t.Errorf("%v made no copy: %d", changed, n)
		}
	}

	// the copy has the new address at the old coordinate; a box as large as a country is not kept
	answer = addressAnswer("New place", "Kyiv", "Ukraine")
	answer["lat"], answer["lon"], answer["boundingbox"] = "50.001", "30.001", []string{"40", "60", "20", "40"}
	reconcile(anna, shared)
	var id int64
	fmt.Sscan(stayText(b, annas), &id)
	if got := testkit.Value[string](b, `SELECT concat_ws(' ', display_name, st_y(request_coordinates), st_y(result_coordinates), bounding_box IS NULL, user_id = $2) FROM reverse_geocoding_location WHERE id = $1`, id, anna.ID); got != "New place 50 50.001 t t" {
		t.Errorf("got %s", got)
	}
	if stayText(b, annas) != fmt.Sprint(id, " New place") || stayText(b, bens) != fmt.Sprint(shared, " Old place") || addressText(b, shared) != "Old place|Kiev|Ukraine|Nominatim" {
		t.Errorf("stays %s and %s, shared %s", stayText(b, annas), stayText(b, bens), addressText(b, shared))
	}
	copies := ownCount(b, anna)
	answer["lat"] = "50.002" // only the coordinate has changed
	reconcile(anna, id)
	if got := testkit.Value[float64](b, `SELECT st_y(result_coordinates) FROM reverse_geocoding_location WHERE id = $1`, id); got != 50.002 || ownCount(b, anna) != copies {
		t.Errorf("got %v and %d copies", got, ownCount(b, anna))
	}
	reconcile(ben, shared) // makes one of its own
	if n := ownCount(b, ben); n != 1 {
		t.Errorf("ben has %d", n)
	}
	calls := mine.calls.Load()
	if a, f := reconcile(ben, id, 999999); a != 0 || f != 2 || mine.calls.Load() != calls {
		t.Errorf("addresses of others: %d and %d", a, f)
	}
}

type job struct {
	JobID, UserID, Status                                 string
	TotalItems, ProcessedItems, SuccessCount, FailedCount int
	ErrorMessage                                          string
}

func startJob(t *testing.T, u *testkit.User, body M) func() job {
	t.Helper()
	id := testkit.JSON[job](u.Post("/geocoding/reconcile/bulk", body).Want(200)).JobID
	return func() job { return testkit.JSON[job](u.Get("/geocoding/reconcile/jobs/" + id).Want(200)) }
}

func finished(b *testkit.Backend, state func() job) (j job) {
	b.T().Helper()
	b.Eventually("the job has ended", func() bool { j = state(); return j.Status == "COMPLETED" || j.Status == "FAILED" })
	return j
}

func TestReconciliationJobs(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	mine := startServer(t, func(lat float64) M {
		if lat >= 80 {
			return nil
		}
		return addressAnswer("New place", "Kyiv", "Ukraine")
	})
	addProvider(b, mine)
	b.Set("geocoding.reconcile.inter-item-delay-ms", "1")
	b.Set("geocoding.reconcile.circuit-open-wait-ms", "1")
	b.Set("geocoding.reconcile.item.max-attempts", "3")
	anna, ben := b.User("anna"), b.User("ben")
	for _, rule := range []M{{"ruleType": "CITY", "sourceCity": "Kyiv", "targetCity": "Kyiv City"}, {"ruleType": "COUNTRY", "sourceCountry": "Ukraine", "targetCountry": "UA"}} {
		anna.Post("/geocoding/normalization-rules", rule).Want(201)
	}
	good, bad := addResult(b, anna.ID, 50), addResult(b, anna.ID, 80)
	if j := finished(b, startJob(t, anna, M{"providerName": "mine", "geocodingIds": []int64{bad, good}})); j.Status != "COMPLETED" || j.TotalItems != 2 || j.ProcessedItems != 2 || j.SuccessCount != 1 || j.FailedCount != 1 || j.UserID != anna.ID.String() {
		t.Errorf("got %+v", j)
	}
	if got := addressText(b, good); got != "New place|Kyiv City|UA|Mine" || addressText(b, bad) != "Old place|Kiev|Ukraine|Nominatim" || mine.calls.Load() != 1+3 {
		t.Errorf("got %s after %d requests", got, mine.calls.Load())
	}
	b.Exec(`DELETE FROM reverse_geocoding_location WHERE id = $1`, bad)
	b.Exec(`UPDATE reverse_geocoding_location SET city = 'Old' WHERE id = $1`, good)
	if j := finished(b, startJob(t, anna, M{"providerName": "mine", "geocodingIds": []int64{}, "reconcileAll": true})); j.Status != "COMPLETED" || j.SuccessCount != 1 || addressText(b, good) != "New place|Kyiv City|UA|Mine" {
		t.Errorf("all: got %+v and %s", j, addressText(b, good))
	}
	if j := finished(b, startJob(t, anna, M{"providerName": "mine", "geocodingIds": []int64{addResult(b, anna.ID, 81)}})); j.Status != "FAILED" || j.FailedCount != 1 || !strings.Contains(j.ErrorMessage, "failed for all 1 item") {
		t.Errorf("only failures: got %+v", j)
	}
	anna.Get("/geocoding/reconcile/jobs/no-uuid").WantProblem(400, "INVALID_RECONCILIATION_JOB_ID")
	anna.Get("/geocoding/reconcile/jobs/00000000-0000-0000-0000-000000000001").WantProblem(404, "RECONCILIATION_JOB_NOT_FOUND")

	release := b.Geocoder.Hold()
	body := M{"providerName": "nominatim", "geocodingIds": []int64{good}}
	state := startJob(t, anna, body)
	if p := anna.Post("/geocoding/reconcile/bulk", body).WantProblem(409, "RECONCILIATION_ALREADY_ACTIVE"); p["parameters"].(M)["jobId"] != state().JobID {
		t.Errorf("got %v", p)
	}
	ben.Get("/geocoding/reconcile/jobs/"+state().JobID).WantProblem(403, "RECONCILIATION_JOB_ACCESS_DENIED")
	release()
	finished(b, state)
}

func TestJobsAreWaitingForAPausedProviderAndBetweenAddresses(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_CB_REQUEST_VOLUME": "2", "GEOPULSE_GEOCODING_CB_DELAY_SECONDS": "1", "GEOPULSE_GEOCODING_RETRY_MAX_RETRIES": "1"})
	b.Set("geocoding.reconcile.inter-item-delay-ms", "120")
	b.Set("geocoding.reconcile.circuit-open-wait-ms", "600")
	anna := b.User("anna")
	ids := []int64{addResult(b, anna.ID, 50), addResult(b, anna.ID, 51), addResult(b, anna.ID, 52)}
	b.Geocoder.Break()
	anna.Post("/geocoding/reconcile/single", M{"providerName": "nominatim", "geocodingIds": ids[:1]}).Want(200) // opens the circuit
	b.Geocoder.Repair()
	calls, begin := b.Geocoder.Calls(), time.Now()
	j := finished(b, startJob(t, anna, M{"providerName": "nominatim", "geocodingIds": ids}))
	if took := time.Since(begin); j.Status != "COMPLETED" || j.SuccessCount != 3 || b.Geocoder.Calls()-calls != 3 || took < 600*time.Millisecond+2*120*time.Millisecond {
		t.Errorf("got %+v after %d requests and %v", j, b.Geocoder.Calls()-calls, took)
	}
}

func TestRules(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	const rules = "/geocoding/normalization-rules"
	country := M{"ruleType": "COUNTRY", "sourceCountry": "Болгарія", "targetCountry": "Bulgaria"}
	id := testkit.JSON[address](anna.Post(rules, country).Want(201)).ID
	anna.Post(rules, M{"ruleType": "COUNTRY", "sourceCountry": " болгарія ", "targetCountry": "Bulgaria"}).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	ben.Post(rules, country).Want(201)
	ben.Delete(fmt.Sprintf("%s/%d", rules, id)).WantProblem(403, "NORMALIZATION_RULE_ACCESS_DENIED")
	anna.Post(rules, M{"ruleType": "CITY", "sourceCity": "София", "targetCity": "Sofia"}).Want(201)
	anna.Post(rules, M{"ruleType": "COUNTRY", "sourceCountry": "USA"}).WantProblem(400, "VALIDATION_FAILED")
	anna.Put(rules+"/999999", M{"ruleType": "CITY", "sourceCity": "A", "targetCity": "B"}).WantProblem(404, "NORMALIZATION_RULE_NOT_FOUND")
	anna.Delete(rules+"/999999").WantProblem(404, "NORMALIZATION_RULE_NOT_FOUND")
	if list := testkit.JSON[[]M](anna.Get(rules).Want(200)); len(list) != 2 {
		t.Errorf("got %v", list)
	}

	shared := addResult(b, nil, 50)
	b.Exec(`UPDATE reverse_geocoding_location SET city = '  СОФИЯ ', country = 'болгарія' WHERE id = $1`, shared)
	stay := addStay(b, anna, shared)
	b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry, city, country) VALUES ($1, 'Favorite', 'POINT', st_setsrid(st_makepoint(1, 2), 4326), 'София', 'Болгарія')`, anna.ID)
	jobID := testkit.JSON[job](anna.Post(rules+"/apply", M{"applyToGeocoding": true, "applyToFavorites": true}).Want(200)).JobID
	finished(b, func() job { return testkit.JSON[job](anna.Get("/geocoding/reconcile/jobs/" + jobID).Want(200)) })
	if m := testkit.JSON[struct{ Metadata M }](anna.Get("/geocoding/reconcile/jobs/" + jobID).Want(200)).Metadata; m["mode"] != "normalization-rules" || m["geocodingUpdated"] != 1.0 || m["favoritesUpdated"] != 1.0 {
		t.Errorf("got %v", m)
	}
	var copied int64
	if fmt.Sscan(stayText(b, stay), &copied); copied == shared || addressText(b, copied) != "Old place|Sofia|Bulgaria|Nominatim" {
		t.Errorf("the stay has %s: %s", stayText(b, stay), addressText(b, copied))
	}
	if got := testkit.Value[string](b, `SELECT city || ' ' || country FROM favorite_locations WHERE user_id = $1`, anna.ID); got != "Sofia Bulgaria" {
		t.Errorf("the favorite has %s", got)
	}
}

func TestSelectedAddressesAreNormalized(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	mine := startServer(t, func(float64) M {
		a := addressAnswer("New place", "Kiev", "Ukraine")
		a["lat"], a["lon"] = "50.001", "30"
		return a
	})
	addProvider(b, mine)
	anna.Post("/geocoding/normalization-rules", M{"ruleType": "CITY", "sourceCity": "Kiev", "targetCity": "Kyiv"}).Want(201)
	shared := addResult(b, nil, 50)
	stays := []int64{addStay(b, anna, shared), addStay(b, anna, shared)}
	bens := addStay(b, ben, shared)
	path := fmt.Sprintf("/geocoding/%d/reconciliation-", shared)
	anna.Post(path+"candidates", M{"providerName": ""}).WantProblem(400, "VALIDATION_FAILED")
	type preview struct {
		PreviewID  string
		Candidates []struct{ DistanceMeters float64 }
	}
	p := testkit.JSON[preview](anna.Post(path+"candidates", M{"providerName": "mine"}).Want(200))
	if len(p.Candidates) != 1 || p.Candidates[0].DistanceMeters < 100 || p.Candidates[0].DistanceMeters > 120 || ownCount(b, anna) != 0 {
		t.Errorf("got %+v", p)
	}
	choose := M{"previewId": p.PreviewID, "candidateId": 0}
	ben.Post(path+"selection", choose).WantProblem(400, "INVALID_GEOCODING_REQUEST")
	anna.Post(path+"selection", M{"previewId": p.PreviewID, "candidateId": 10}).WantProblem(400, "VALIDATION_FAILED")
	chosen := testkit.JSON[address](anna.Post(path+"selection", choose).Want(200))
	if chosen.City != "Kyiv" || chosen.ID == shared || chosen.Latitude != 50 || mine.calls.Load() != 1 {
		t.Errorf("got %+v after %d requests", chosen, mine.calls.Load())
	}
	for _, stay := range stays {
		if got := stayText(b, stay); got != fmt.Sprint(chosen.ID, " New place") {
			t.Errorf("got %s", got)
		}
	}
	if got := stayText(b, bens); got != fmt.Sprint(shared, " Old place") {
		t.Errorf("ben has %s", got)
	}

	p = testkit.JSON[preview](anna.Post(fmt.Sprintf("/geocoding/%d/reconciliation-candidates", chosen.ID), M{"providerName": "mine"}).Want(200))
	geocode.AgePreviews(b.Addresses, 10*time.Minute)
	anna.Post(fmt.Sprintf("/geocoding/%d/reconciliation-selection", chosen.ID), M{"previewId": p.PreviewID, "candidateId": 0}).WantProblem(400, "INVALID_GEOCODING_REQUEST")
}

// After a preview the only stay at a shared address may be gone, and with it the right to change the address.
func TestSelectionChecksAgainWhoMayChangeTheAddress(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	shared := addResult(b, nil, 50)
	stay := addStay(b, anna, shared)
	path := fmt.Sprintf("/geocoding/%d/reconciliation-", shared)
	id := testkit.JSON[struct{ PreviewID string }](anna.Post(path+"candidates", M{"providerName": "nominatim"}).Want(200)).PreviewID
	b.Exec(`DELETE FROM timeline_stays WHERE id = $1`, stay)
	anna.Post(path+"candidates", M{"providerName": "nominatim"}).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	anna.Post(path+"selection", M{"previewId": id, "candidateId": 0}).WantProblem(404, "GEOCODING_RESULT_NOT_FOUND")
	if b.Geocoder.Calls() != 1 || ownCount(b, anna) != 0 {
		t.Errorf("%d lookups, %d copies", b.Geocoder.Calls(), ownCount(b, anna))
	}
}

func TestMigrationRemovesBoxesThatAreTooLarge(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	migration, err := os.ReadFile("../migrate/sql/V36.86.0__Fix_geocoding_bbox_area_guard.sql")
	if err != nil {
		t.Fatal(err)
	}
	kept := map[int64]bool{}
	for i, box := range []string{"0, 0, 1, 1", "-180, -14.76, 180, 71.58", "18.0602, 59.3302, 18.0604, 59.3304"} {
		id := addResult(b, nil, 50+float64(i))
		b.Exec(`UPDATE reverse_geocoding_location SET bounding_box = st_makeenvelope(`+box+`, 4326) WHERE id = $1`, id)
		kept[id] = i == 2
	}
	b.Exec(string(migration))
	for id, want := range kept {
		if got := testkit.Value[bool](b, `SELECT bounding_box IS NOT NULL FROM reverse_geocoding_location WHERE id = $1`, id); got != want {
			t.Errorf("address %d has a box: %t", id, got)
		}
	}
}

// How patient the backend is when nobody has configured it, as in the documentation.
func TestPatienceByDefault(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	cfg, err := config.Load(config.Env{"GEOPULSE_POSTGRES_URL": "jdbc:postgresql://x/y", "GEOPULSE_POSTGRES_USERNAME": "x", "GEOPULSE_POSTGRES_PASSWORD": "x"})
	if err != nil {
		t.Fatal(err)
	}
	g := cfg.Geocoding
	if g.Retries != 5 || g.RetryDelay != 1250*time.Millisecond || g.RetryJitter != 250*time.Millisecond || g.CircuitWindow != 10 || g.CircuitRatio != 0.7 || g.CircuitDelay != 20*time.Second || g.CircuitTrials != 2 {
		t.Errorf("got %+v", g)
	}
	v, err := b.Settings.Get(t.Context())
	if err != nil || v.Int("geocoding.reconcile.item.max-attempts") != 4 || v.Int("geocoding.reconcile.circuit-open-wait-ms") != 20_000 {
		t.Errorf("got %d attempts, %d ms", v.Int("geocoding.reconcile.item.max-attempts"), v.Int("geocoding.reconcile.circuit-open-wait-ms"))
	}
}

func TestOneSharedAddressForEachPlace(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	shared := addResult(b, nil, 50)
	own := addResult(b, anna.ID, 50)
	for range 3 {
		if city, _, err := b.Addresses.City(t.Context(), anna.ID, 50, 30); err != nil || city != "Kyiv" {
			t.Fatal(city, err)
		}
	}
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM reverse_geocoding_location`); n != 2 || addressText(b, shared) != "Kyiv, Ukraine|Kyiv|Ukraine|Nominatim" || addressText(b, own) != "Old place|Kiev|Ukraine|Nominatim" {
		t.Errorf("%d addresses, the shared one is %s, the own one %s", n, addressText(b, shared), addressText(b, own))
	}
}
