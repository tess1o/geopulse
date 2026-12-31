package generation_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// addresses is a backend with a user and stored addresses.
type addresses struct {
	*testkit.Backend
	t *testing.T
	u *testkit.User
}

func withAddresses(t *testing.T) *addresses {
	t.Parallel()
	b := testkit.Start(t)
	return &addresses{b, t, b.User("anna")}
}

// store saves an address with the coordinate that was asked for and the one that was found. Without a user it is for all.
func (a *addresses) store(u *testkit.User, name string, request, result testkit.Place) int64 {
	a.t.Helper()
	var owner any
	if u != nil {
		owner = u.ID
	}
	return testkit.Value[int64](a.Backend, `INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, city, country, request_coordinates, result_coordinates, created_at, last_accessed_at)
		VALUES (nextval('reverse_geocoding_location_seq'), $1, $2, 'test', 'Kyiv', 'Ukraine', st_setsrid(st_makepoint($3, $4), 4326), st_setsrid(st_makepoint($5, $6), 4326), now(), now()) RETURNING id`,
		owner, name, request.Lon, request.Lat, result.Lon, result.Lat)
}

func (a *addresses) at(u *testkit.User, p testkit.Place) (name string, id int64) {
	a.t.Helper()
	place, err := a.Timelines.PlaceOf(a.t.Context(), u.ID, p.Lat, p.Lon, time.Now())
	if err != nil {
		a.t.Fatal(err)
	}
	return place.Name, place.GeocodingID
}

// stays rebuilds a timeline with an hour at each place, and returns the names of the stays and the addresses they have.
func (a *addresses) stays(places ...testkit.Place) (names []string, ids []int64) {
	a.t.Helper()
	a.Exec(`DELETE FROM gps_points`)
	track := new(testkit.Track)
	for i, p := range places {
		begin := time.Date(2026, 9, 1, 2*i, 0, 0, 0, time.UTC)
		track.Stay(p, begin, begin.Add(time.Hour))
		far := testkit.Place{Lat: p.Lat + 0.2, Lon: p.Lon}
		track.Drive(p, far, begin.Add(61*time.Minute), begin.Add(119*time.Minute))
	}
	a.u.Record(track)
	a.u.Rebuild()
	for _, s := range a.u.Stays() {
		names = append(names, s.Name)
		ids = append(ids, testkit.Value[int64](a.Backend, `SELECT coalesce(geocoding_id, 0) FROM timeline_stays WHERE id = $1`, s.ID))
	}
	return names, ids
}

func TestStoredAddressesCountForWhatIsNear(t *testing.T) {
	a := withAddresses(t)
	request := testkit.Place{Lat: 49.842, Lon: 24.031}
	result := request.Shift(0, 100)
	a.store(nil, "Known", request, result)
	for name, c := range map[string]struct {
		at    testkit.Place
		known bool
	}{
		"the request": {request, true}, "the result": {result, true}, "20 m from the request": {request.Shift(20, 0), true}, "20 m from the result": {result.Shift(20, 0), true},
		"40 m from the request": {request.Shift(-40, 0), false}, "between both": {request.Shift(0, 50), false},
	} {
		before := a.Geocoder.Calls()
		found, _ := a.at(a.u, c.at)
		if (found == "Known") != c.known || (a.Geocoder.Calls() == before) != c.known {
			t.Errorf("%s: %s, %d lookups", name, found, a.Geocoder.Calls()-before)
		}
		a.Exec(`DELETE FROM reverse_geocoding_location WHERE display_name <> 'Known'`)
	}
}

func TestOwnAddressBeforeTheSharedOne(t *testing.T) {
	a := withAddresses(t)
	ben, p := a.User("ben"), testkit.Place{Lat: 49.842, Lon: 20.031}
	own := a.store(a.u, "My name", p, p)
	shared := a.store(nil, "Shared name", p, p) // newer
	if name, id := a.at(a.u, p); name != "My name" || id != own {
		t.Errorf("the owner gets %s", name)
	}
	if name, id := a.at(ben, p); name != "Shared name" || id != shared {
		t.Errorf("somebody else gets %s", name)
	}
	if names, ids := a.stays(p); names[0] != "My name" || ids[0] != own {
		t.Errorf("the timeline has %v", names)
	}

	a.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Favorite', 'POINT', st_setsrid(st_makepoint($2, $3), 4326))`, a.u.ID, p.Lon, p.Lat)
	if name, id := a.at(a.u, p); name != "Favorite" || id != 0 {
		t.Errorf("at a favorite: %s, address %d", name, id)
	}
	if names, ids := a.stays(p); names[0] != "Favorite" || ids[0] != 0 {
		t.Errorf("the timeline at a favorite has %v", names)
	}
	if n := a.Geocoder.Calls(); n != 0 {
		t.Errorf("%d lookups", n)
	}
}

func TestAreaBeforePoint(t *testing.T) {
	a := withAddresses(t)
	p := testkit.Place{Lat: 51.5355, Lon: -0.0827}
	a.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Point', 'POINT', st_setsrid(st_makepoint($2, $3), 4326))`, a.u.ID, p.Lon, p.Lat)
	a.u.Area("Area", p, 200)
	if name, _ := a.at(a.u, p); name != "Area" {
		t.Errorf("got %s", name)
	}
	if names, _ := a.stays(p); names[0] != "Area" {
		t.Errorf("the timeline has %v", names)
	}
}

// Places that are new to the server in one rebuild.
func TestAddressesFoundDuringARebuild(t *testing.T) {
	a := withAddresses(t)
	a.Geocoder.Streets()
	first := testkit.Place{Lat: 49.8420, Lon: 22.0310}
	names, ids := a.stays(first, first.Shift(5, 0), first.Shift(65, 0))
	if len(names) != 3 || ids[0] == 0 || ids[0] != ids[1] || names[0] != names[1] {
		t.Errorf("5 m away: %v %v", names, ids)
	}
	if len(ids) == 3 && (ids[2] == ids[0] || names[2] == names[0]) {
		t.Errorf("65 m away: %v %v", names, ids)
	}
	if n := a.Geocoder.Calls(); n != 2 {
		t.Errorf("%d lookups", n)
	}
	if name, id := a.at(a.u, first.Shift(65, 0)); name != names[2] || id != ids[2] || a.Geocoder.Calls() != 2 {
		t.Errorf("alone it is %s %d", name, id)
	}

	// What is known is not asked again
	if again, _ := a.stays(first, first.Shift(5, 0), first.Shift(65, 0), testkit.Place{Lat: 49.835, Lon: 24.075}); !slices.Equal(again[:3], names) || a.Geocoder.Calls() != 3 {
		t.Errorf("%v after %d lookups", again, a.Geocoder.Calls())
	}
}

// What a provider answers for one place may already be the address of the next one: by the box around it, or by the place it has found.
func TestAnswersCountForLaterStays(t *testing.T) {
	a := withAddresses(t)
	first := testkit.Place{Lat: 49.842, Lon: 18.031}
	answers := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answers++
		lat, _ := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
		found, box := lat, `"49.8418", "49.8427"`
		if answers == 2 { // is found 66 m farther north
			found, box = lat+0.0006, ""
		}
		if box != "" {
			box = `"boundingbox": [` + box + `, "18.0308", "18.0312"],`
		}
		fmt.Fprintf(w, `{"lat": "%v", "lon": "18.031", %s "display_name": "Place %d", "address": {"city": "Ostrava"}}`, found, box, answers)
	}))
	t.Cleanup(server.Close)
	a.Exec(`INSERT INTO geocoding_provider_configs (id, name, display_name, type, url, enabled, created_at, updated_at)
		VALUES (nextval('geocoding_provider_configs_seq'), 'mine', 'Mine', 'nominatim', $1, true, now(), now())`, server.URL)
	a.Set("geocoding.primary-provider", "mine")
	inBox, outside := testkit.Place{Lat: 49.8425, Lon: 18.031}, testkit.Place{Lat: 49.8450, Lon: 18.031}
	names, ids := a.stays(first, inBox, outside, testkit.Place{Lat: 49.8456, Lon: 18.031})
	if want := []string{"Place 1", "Place 1", "Place 2", "Place 2"}; !slices.Equal(names, want) || ids[0] != ids[1] || ids[2] != ids[3] || ids[0] == ids[2] || answers != 2 {
		t.Errorf("%q with the addresses %v after %d requests", names, ids, answers)
	}
	if name, id := a.at(a.u, outside); name != "Place 2" || id != ids[2] {
		t.Errorf("alone it is %s", name)
	}
}

func TestAddressOfAWholeBuilding(t *testing.T) {
	a := withAddresses(t)
	a.Geocoder.Streets()
	p := testkit.Place{Lat: 49.842, Lon: 18.031}
	id := a.store(nil, "Park", p, p)
	a.Exec(`UPDATE reverse_geocoding_location SET bounding_box = st_makeenvelope($1, $2, $3, $4, 4326)`, p.Lon-0.0002, p.Lat-0.0002, p.Lon+0.0002, p.Lat+0.0007)
	inside := p.Shift(56, 0)
	names, ids := a.stays(inside)
	if name, found := a.at(a.u, inside); names[0] != "Park" || ids[0] != id || name != "Park" || found != id || a.Geocoder.Calls() != 0 {
		t.Errorf("%v %v, alone %s", names, ids, name)
	}
}

// A box counts only when it is as small as a building or a town. Some servers answer with that of the whole world.
func TestBoxesThatAreTooLarge(t *testing.T) {
	a := withAddresses(t)
	a.Geocoder.Streets()
	request, at := testkit.Place{Lat: 45.6, Lon: 12.3}, testkit.Place{Lat: 45.6786, Lon: 12.3456}
	set := func(west, south, east, north float64) {
		a.Exec(`UPDATE reverse_geocoding_location SET bounding_box = st_makeenvelope($1, $2, $3, $4, 4326) WHERE display_name = 'Known'`, west, south, east, north)
	}
	forget := func(which string) {
		a.Exec(`DELETE FROM timeline_stays`)
		a.Exec(`DELETE FROM reverse_geocoding_location WHERE display_name ` + which)
	}
	for _, owner := range []*testkit.User{nil, a.u} {
		forget(`IS NOT NULL`)
		a.store(owner, "Known", request, request)
		for name, c := range map[string]struct {
			box   [4]float64
			known bool
		}{
			"of a building": {[4]float64{at.Lon - 0.0001, at.Lat - 0.0001, at.Lon + 0.0001, at.Lat + 0.0001}, true}, "of a country": {[4]float64{11, 45, 13, 47}, false}, "of the world": {[4]float64{-180, -14.76, 180, 71.58}, false},
		} {
			set(c.box[0], c.box[1], c.box[2], c.box[3])
			alone, _ := a.at(a.u, at)
			forget(`<> 'Known'`)
			names, _ := a.stays(at)
			forget(`<> 'Known'`)
			if (alone == "Known") != c.known || (names[0] == "Known") != c.known {
				t.Errorf("%s: alone %s, in the timeline %s", name, alone, names[0])
			}
		}
	}
	a.store(nil, "Next door", at.Shift(1, 0), at.Shift(1, 0)) // is better than one with a box around it
	set(at.Lon-0.0001, at.Lat-0.0001, at.Lon+0.0001, at.Lat+0.0001)
	a.Exec(`UPDATE reverse_geocoding_location SET user_id = NULL`)
	if name, _ := a.at(a.u, at); name != "Next door" {
		t.Errorf("got %s", name)
	}
	if names, _ := a.stays(at); names[0] != "Next door" {
		t.Errorf("the timeline has %v", names)
	}
}

// Providers are slow and count requests, so nothing is asked twice when a rebuild fails. Its transaction does not contain what was found.
func TestAddressesSurviveARebuildThatFails(t *testing.T) {
	a := withAddresses(t)
	a.Geocoder.Streets()
	begin := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	a.u.Record(new(testkit.Track).Stay(testkit.Place{Lat: 50, Lon: 30}, begin, begin.Add(time.Hour)).Stay(testkit.Place{Lat: 51, Lon: 30}, begin.Add(3*time.Hour), begin.Add(5*time.Hour)))
	a.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$`)
	a.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON timeline_stays FOR EACH ROW EXECUTE FUNCTION refuse()`)
	if _, err := a.Timelines.RebuildAll(t.Context(), a.u.ID); err == nil {
		t.Fatal("the rebuild must fail")
	}
	calls := a.Geocoder.Calls()
	if n := testkit.Value[int](a.Backend, `SELECT count(*)::int FROM reverse_geocoding_location`); n != 2 || calls != 2 {
		t.Errorf("%d addresses are stored after %d lookups", n, calls)
	}
	a.Exec(`DROP TRIGGER refuse ON timeline_stays`)
	a.u.Rebuild()
	if names := a.u.Stays(); len(names) != 2 || a.Geocoder.Calls() != calls {
		t.Errorf("%v after %d more lookups", names, a.Geocoder.Calls()-calls)
	}
}

// The provider an administrator has added serves the timeline as well, first or instead of a broken one.
func TestTimelinesUseTheProvidersOfTheAdministrators(t *testing.T) {
	a := withAddresses(t)
	b := a.Backend
	b.Exec(`INSERT INTO geocoding_provider_configs (id, name, display_name, type, url, enabled, created_at, updated_at)
		VALUES (nextval('geocoding_provider_configs_seq'), 'mine', 'My Server', 'nominatim', $1, true, now(), now())`, a.Geocoder.URL())
	provider := func(primary, fallback string) string {
		b.Set("geocoding.primary-provider", primary)
		b.Set("geocoding.fallback-provider", fallback)
		b.Exec(`DELETE FROM timeline_stays`)
		b.Exec(`DELETE FROM reverse_geocoding_location`)
		_, ids := a.stays(testkit.Place{Lat: 50, Lon: 30})
		return testkit.Value[string](b, `SELECT coalesce(max(provider_name), 'none') FROM reverse_geocoding_location WHERE id = $1`, ids[0])
	}
	if got := provider("mine", ""); got != "My Server" {
		t.Errorf("got %s", got)
	}
	if got := provider("broken", "mine"); got != "My Server" {
		t.Errorf("got %s", got)
	}
}

// Rules of the user change the city of an address in a copy that is only for them.
func TestNormalizedAddresses(t *testing.T) {
	a := withAddresses(t)
	a.Geocoder.Streets()
	for _, rule := range []testkit.M{{"ruleType": "CITY", "sourceCity": "Kyiv", "targetCity": "Київ"}, {"ruleType": "COUNTRY", "sourceCountry": "Ukraine", "targetCountry": "Україна"}} {
		a.u.Post("/geocoding/normalization-rules", rule).Want(201)
	}
	_, ids := a.stays(testkit.Place{Lat: 50.45, Lon: 30.52}, testkit.Place{Lat: 50.35, Lon: 30.42})
	for _, id := range ids {
		if got := testkit.Value[string](a.Backend, `SELECT concat_ws(' ', city, country, user_id = $2) FROM reverse_geocoding_location WHERE id = $1`, id, a.u.ID); got != "Київ Україна t" {
			t.Errorf("address %d is %s", id, got)
		}
	}
	if n := testkit.Value[int](a.Backend, `SELECT count(*) FROM reverse_geocoding_location WHERE user_id IS NULL AND city = 'Kyiv'`); n != 2 || len(ids) != 2 {
		t.Errorf("%d shared addresses for %d stays", n, len(ids))
	}
}

func TestPauseBetweenLookups(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_DELAY_MS": "300"})
	a := &addresses{b, t, b.User("anna")}
	a.Geocoder.Streets()
	begin := time.Now()
	names, _ := a.stays(testkit.Place{Lat: 50.45, Lon: 30.52}, testkit.Place{Lat: 50.35, Lon: 30.42}, testkit.Place{Lat: 50.25, Lon: 30.32})
	if took := time.Since(begin); len(names) != 3 || a.Geocoder.Calls() != 3 || took < 600*time.Millisecond {
		t.Errorf("%d lookups for %v took %v", a.Geocoder.Calls(), names, took)
	}
}

// Every event of a real day tells why it begins and ends where it does.
func TestExplanationsOfARealDay(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	r := b.Recording("627")
	u := r.NewUser(b, "anna")
	u.Deliver(r.Messages)
	u.Rebuild()
	why := func(sql string, args ...any) (start, end string) {
		t.Helper()
		text := testkit.Value[string](b, `SELECT concat(explanation->'start', '|', explanation->'end') FROM (`+sql+`) e`, args...)
		start, end, _ = strings.Cut(text, "|")
		return start, end
	}
	code := func(what, reason string, wanted ...string) {
		t.Helper()
		if !slices.ContainsFunc(wanted, func(w string) bool { return containsCode(reason, w) }) {
			t.Errorf("%s: %s, want %v", what, reason, wanted)
		}
	}
	const stays, trips, gaps = `SELECT * FROM timeline_stays `, `SELECT * FROM timeline_trips `, `SELECT *, start_time AS timestamp FROM timeline_data_gaps `
	start, end := why(stays + `ORDER BY timestamp LIMIT 1`)
	code("first stay", start, "FIRST_POINT", "ARRIVAL")
	code("its end", end, "MOVED_AWAY")
	if ok := testkit.Value[bool](b, `SELECT explanation->'notes' @> '[{"code": "CONFIRMED"}]' AND (explanation#>>'{end,params,distanceMeters}')::float8 > (explanation#>>'{end,params,radiusMeters}')::float8
		FROM timeline_stays ORDER BY timestamp LIMIT 1`); !ok {
		t.Error("the first stay is not explained completely")
	}
	const morning = `WHERE timestamp > '2026-10-08' ORDER BY timestamp LIMIT 1`
	start, end = why(trips + morning)
	code("drive in the morning", start, "LEFT_STAY")
	code("its end", end, "ARRIVAL")
	if office, _ := why(stays + `WHERE timestamp = (SELECT timestamp + trip_duration * interval '1 second' FROM timeline_trips ` + morning + `)`); office != end {
		t.Errorf("the stay at the office begins with %s, and the drive ends with %s", office, end)
	}
	start, _ = why(gaps + `WHERE start_time = '2026-10-08T11:59:00Z'`)
	code("gap", start, "NO_POINTS")
	if !containsAll(start, "gapSeconds", "thresholdSeconds") {
		t.Errorf("gap: %s", start)
	}
	_, end = why(trips + `WHERE timestamp > '2026-10-08T11:00:00Z' ORDER BY timestamp LIMIT 1`)
	code("end of the drive home", end, "DATA_GAP")
	start, end = why(stays + `ORDER BY timestamp DESC LIMIT 1`)
	code("evening", start, "AFTER_DATA_GAP")
	code("its end", end, "LAST_POINT")
	start, _ = why(gaps + `ORDER BY start_time DESC LIMIT 1`)
	code("the gap that goes on", start, "NO_POINTS_SINCE_LAST")
}

func containsCode(reason, code string) bool {
	return containsAll(reason, fmt.Sprintf(`"code": "%s"`, code))
}

func containsAll(text string, parts ...string) bool {
	return !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(text, part) })
}
