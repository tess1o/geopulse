package place_test

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

// fixture has users with places and stays, without points: stays are what this package reads.
type fixture struct {
	*testkit.Backend
	t *testing.T
}

func start(t *testing.T, env ...testkit.Env) *fixture {
	t.Parallel()
	return &fixture{testkit.Start(t, env...), t}
}

func (f *fixture) favorite(u *testkit.User, name, city, country string, lat, lon float64) int64 {
	return testkit.Value[int64](f.Backend, `INSERT INTO favorite_locations (user_id, name, type, city, country, geometry)
		VALUES ($1, $2, 'POINT', nullif($3, ''), nullif($4, ''), st_setsrid(st_makepoint($5, $6), 4326)) RETURNING id`, u.ID, name, city, country, lon, lat)
}

// address belongs to a user, or to everybody when that is nil.
func (f *fixture) address(u *testkit.User, name, city, country string, lat, lon float64) int64 {
	var owner any
	if u != nil {
		owner = u.ID
	}
	return testkit.Value[int64](f.Backend, `INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, city, country,
			request_coordinates, created_at, last_accessed_at)
		VALUES (nextval('reverse_geocoding_location_seq'), $1, $2, 'test-provider', nullif($3, ''), nullif($4, ''), st_setsrid(st_makepoint($5, $6), 4326), now(), now())
		RETURNING id`, owner, name, city, country, lon, lat)
}

// stay is at the location of its favorite or address, and has its name.
func (f *fixture) stay(u *testkit.User, kind string, id int64, begin string, seconds int) {
	column, table, name, location := "favorite_id", "favorite_locations", "name", "geometry"
	if kind == "geocoding" {
		column, table, name, location = "geocoding_id", "reverse_geocoding_location", "display_name", "request_coordinates"
	}
	f.Exec(fmt.Sprintf(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, %s, location_name, location, created_at, last_updated)
		SELECT $1, $2::text::timestamptz, $3, id, %s, st_pointonsurface(%s), now(), now() FROM %s WHERE id = $4`, column, name, location, table), u.ID, begin, seconds, id)
}

func (f *fixture) equal(what string, got, want any) {
	f.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		f.t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func get(u *testkit.User, path string) M { return testkit.JSON[M](u.Get(path).Want(200)) }

// fields joins values of an object, for short comparisons.
func fields(object any, names ...string) string {
	var values []string
	for _, name := range names {
		values = append(values, fmt.Sprint(object.(M)[name]))
	}
	return strings.Join(values, " ")
}

func list(items any, names ...string) string {
	var lines []string
	for _, item := range items.([]any) {
		lines = append(lines, fields(item, names...))
	}
	return strings.Join(lines, ", ")
}

const statistics = "totalVisits totalDuration averageDuration minDuration maxDuration firstVisit lastVisit"

// visited has a favorite with three visits, an address with two and a favorite without any.
func visited(f *fixture, u *testkit.User) (home, museum, unvisited int64) {
	home = f.favorite(u, "Home", "Kyiv", "Ukraine", 50.4501, 30.5234)
	museum = f.address(u, "Museum", "Kyiv", "Ukraine", 50.46, 30.53)
	unvisited = f.favorite(u, "Unvisited", "", "", 50.5, 30.6)
	f.stay(u, "favorite", home, "2026-01-05T08:00:00Z", 3600)
	f.stay(u, "favorite", home, "2026-01-06T08:00:00Z", 7200)
	f.stay(u, "favorite", home, "2026-01-07T08:00:00Z", 1800)
	f.stay(u, "geocoding", museum, "2026-01-08T09:00:00Z", 1000)
	f.stay(u, "geocoding", museum, "2026-01-08T15:00:00Z", 3000)
	return home, museum, unvisited
}

func TestDetailsHaveStatistics(t *testing.T) {
	f := start(t)
	anna, ben := f.User("anna"), f.User("ben")
	home, museum, unvisited := visited(f, anna)
	other := f.favorite(ben, "Other home", "", "", 48.8566, 2.3522)
	f.stay(ben, "favorite", other, "2026-01-05T08:00:00Z", 500)

	details := get(anna, fmt.Sprint("/places/favorite/", home))
	f.equal("favorite", fields(details, "type", "locationName", "canEdit", "city", "country"), "favorite Home true Kyiv Ukraine")
	f.equal("location", fields(details["geometry"], "type", "latitude", "longitude", "northEast", "coordinates"), "point 50.4501 30.5234 <nil> <nil>")
	f.equal("statistics", fields(details["statistics"], strings.Fields(statistics)...), "3 12600 4200 1800 7200 2026-01-05T08:00:00Z 2026-01-07T08:00:00Z")
	f.equal("habits after three visits", details["statistics"].(M)["visitPatterns"], nil)
	if versions := details["history"].(M)["versions"].([]any); len(versions) != 1 {
		t.Errorf("the history has %d versions", len(versions))
	}

	details = get(anna, fmt.Sprint("/places/geocoding/", museum))
	f.equal("address", fields(details, "type", "locationName", "canEdit", "providerName"), "geocoding Museum false test-provider")
	f.equal("statistics", fields(details["statistics"], strings.Fields(statistics)...), "2 4000 2000 1000 3000 2026-01-08T09:00:00Z 2026-01-08T15:00:00Z")
	if _, ok := details["history"]; ok {
		t.Error("an address has a history")
	}

	details = get(anna, fmt.Sprint("/places/favorite/", unvisited))
	f.equal("statistics without visits", fields(details["statistics"], strings.Fields(statistics)...), "0 0 0 0 0 <nil> <nil>")

	anna.Get(fmt.Sprint("/places/favorite/", other)).WantProblem(404, "PLACE_NOT_FOUND")
	f.equal("visits to the place of another user", list(get(anna, fmt.Sprint("/places/favorite/", other, "/visits"))["items"], "id"), "")
}

func TestRecentVisits(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	home := f.favorite(anna, "Home", "Kyiv", "Ukraine", 50.45, 30.52)
	for _, days := range []int{1, 6, 8, 29, 31, 364, 366} {
		f.stay(anna, "favorite", home, time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339), 60)
	}
	want := "2 4 6"
	f.equal("place", fields(get(anna, fmt.Sprint("/places/favorite/", home))["statistics"], "visitsThisWeek", "visitsThisMonth", "visitsThisYear"), want)
	f.equal("city", fields(get(anna, "/location-analytics/cities/Kyiv")["statistics"], "visitsThisWeek", "visitsThisMonth", "visitsThisYear"), want)
}

func TestHabitsUseTheTimezoneOfTheUser(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	home := f.favorite(anna, "Home", "", "", 50.45, 30.52)
	for week := range 9 { // Sundays, 23:30 in UTC
		f.stay(anna, "favorite", home, time.Date(2026, 1, 4+7*week, 23, 30, 0, 0, time.UTC).Format(time.RFC3339), 60)
	}
	path := fmt.Sprint("/places/favorite/", home)
	f.equal("nine visits", get(anna, path)["statistics"].(M)["visitPatterns"], nil)

	f.stay(anna, "favorite", home, "2026-03-09T12:00:00Z", 60)
	for zone, want := range map[string]string{"UTC": "Sunday 9 Night 9 10", "Asia/Tokyo": "Monday 10 Morning 9 10", "+09:00": "Monday 10 Morning 9 10", "Nowhere": "Sunday 9 Night 9 10"} {
		f.Exec(`UPDATE users SET timezone = $2 WHERE id = $1`, anna.ID, zone)
		patterns := get(anna, path)["statistics"].(M)["visitPatterns"]
		f.equal(zone, fields(patterns, "mostCommonDayOfWeek", "mostCommonDayVisitCount", "mostCommonArrivalPeriod", "mostCommonArrivalPeriodVisitCount", "minimumVisitsRequired"), want)
		if days := patterns.(M)["averageDaysBetweenVisits"].(float64); math.Abs(days-(63+12.5/24)/9) > 1e-9 {
			t.Errorf("%v days between visits", days)
		}
	}
}

func TestVisitsArePagedAndSorted(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	home, _, _ := visited(f, anna)
	path := fmt.Sprint("/places/favorite/", home, "/visits")

	first := get(anna, path+"?size=2")
	f.equal("first page", list(first["items"], "timestamp"), "2026-01-07T08:00:00Z, 2026-01-06T08:00:00Z")
	f.equal("size", fields(first, "page", "size", "totalElements", "totalPages"), "0 2 3 2")
	f.equal("second page", list(get(anna, path+"?size=2&page=1")["items"], "timestamp"), "2026-01-05T08:00:00Z")
	f.equal("page after the last one", list(get(anna, path+"?size=200&page=2147483647")["items"], "timestamp"), "")
	f.equal("by duration", list(get(anna, path+"?sortBy=stayDuration&sortDirection=ASC")["items"], "stayDuration", "locationName"), "1800 Home, 3600 Home, 7200 Home")
	f.equal("limits of the size", fields(get(anna, path+"?size=1000"), "size")+fields(get(anna, path+"?size=0"), "size"), "2001")
	f.equal("unknown type", fields(get(anna, "/places/restaurant/1/visits"), "totalElements"), "0")

	f.equal("country by name", list(get(anna, "/location-analytics/countries/Ukraine/visits?sortBy=locationName&sortDirection=asc&size=4")["items"], "locationName", "city"),
		"Home Kyiv, Home Kyiv, Home Kyiv, Museum Kyiv")
	f.equal("city", fields(get(anna, "/location-analytics/cities/Kyiv/visits"), "page", "size", "totalElements", "totalPages"), "0 50 5 1")
}

func TestTimezonesOfPlacesAndVisits(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	home, _, _ := visited(f, anna)
	f.Exec(`INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES (1, 'Kyiv', 50.45, 30.52, 'UA', 'Europe/Kyiv')`)
	path := fmt.Sprint("/places/favorite/", home)
	if _, ok := get(anna, path)["locationTimezone"]; ok {
		t.Error("nobody asked for the time zone")
	}
	f.equal("place", fields(get(anna, path+"?includeLocationTimezones=true")["locationTimezone"], "timezone"), "Europe/Kyiv")
	for _, path := range []string{path, "/location-analytics/cities/Kyiv", "/location-analytics/countries/Ukraine"} {
		for _, visit := range get(anna, path+"/visits?includeLocationTimezones=true")["items"].([]any) {
			f.equal("visit of "+path, fields(visit.(M)["locationTimezone"], "timezone"), "Europe/Kyiv")
		}
	}
}

func TestAddressesAreShownToWhomTheyBelong(t *testing.T) {
	f := start(t)
	anna, ben := f.User("anna"), f.User("ben")
	private := f.address(anna, "Private home", "", "", 50.45, 30.52)
	shared := f.address(nil, "Shared place", "", "", 50.46, 30.53)
	f.stay(anna, "geocoding", shared, "2026-01-08T09:00:00Z", 600)
	for _, id := range []int64{private, shared} {
		for _, end := range []string{"", "/visits/export", "/photo-search-window"} {
			path := fmt.Sprint("/places/geocoding/", id, end)
			anna.Get(path).Want(200)
			ben.Get(path).WantProblem(404, "PLACE_NOT_FOUND")
		}
	}
	f.equal("search of the owner", list(testkit.JSON[any](anna.Get("/location-analytics/search?q=place").Want(200)), "name"), "Shared place")
	f.equal("search of somebody else", list(testkit.JSON[any](ben.Get("/location-analytics/search?q=place").Want(200)), "name"), "")
}

func TestRename(t *testing.T) {
	f := start(t)
	anna, ben := f.User("anna"), f.User("ben")
	home, museum, _ := visited(f, anna)
	path := fmt.Sprint("/places/favorite/", home)

	anna.Put(path, M{"name": "  Flat "}).Want(204)
	details := get(anna, path)
	f.equal("renamed", fields(details, "locationName", "city", "country"), "Flat Kyiv Ukraine")
	f.equal("visits", list(get(anna, path+"/visits?size=1")["items"], "locationName"), "Flat")
	revision := details["history"].(M)["revision"].(float64)
	anna.Put(path, M{"name": "Den", "expectedRevision": revision - 1}).WantProblem(409, "FAVORITE_HISTORY_CHANGED")
	anna.Put(path, M{"name": "Den", "expectedRevision": revision}).Want(204)
	if anna.PendingRebuild() != nil {
		t.Error("a new name does not need a rebuild")
	}

	anna.Put(path, M{"name": "   "}).WantProblem(400, "VALIDATION_FAILED")
	anna.Put(path, M{"name": strings.Repeat("x", 101)}).WantProblem(400, "VALIDATION_FAILED")
	ben.Put(path, M{"name": "Hijacked"}).WantProblem(409, "PLACE_RENAME_NOT_ALLOWED")
	anna.Put("/places/favorite/999999999", M{"name": "Nothing"}).WantProblem(409, "PLACE_RENAME_NOT_ALLOWED")
	anna.Put(fmt.Sprint("/places/geocoding/", museum), M{"name": "New name"}).WantProblem(409, "PLACE_RENAME_NOT_ALLOWED")
	f.equal("name", fields(get(anna, path), "locationName"), "Den")
}

func TestPlacesThatDoNotExist(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	for _, path := range []string{"favorite/999999999", "geocoding/999999999", "restaurant/1"} {
		for _, end := range []string{"", "/visits/export", "/photo-search-window"} {
			anna.Get("/places/"+path+end).WantProblem(404, "PLACE_NOT_FOUND")
		}
	}
	anna.Get("/places/favorite/abc").WantProblem(404, "NOT_FOUND")
	anna.Get("/places/favorite/1/visits?page=-1").WantProblem(400, "INVALID_PAGE")
}

func TestAreas(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	area := testkit.Value[int64](f.Backend, `INSERT INTO favorite_locations (user_id, name, type, geometry)
		VALUES ($1, 'Park', 'AREA', st_makeenvelope(10, 50, 10.001, 50.002, 4326)) RETURNING id`, anna.ID)
	geometry := get(anna, fmt.Sprint("/places/favorite/", area))["geometry"]
	f.equal("area", fields(geometry, "type", "northEast", "southWest", "coordinates"),
		"area [50.002 10.001] [50 10] [[50 10] [50.002 10] [50.002 10.001] [50 10.001] [50 10]]")
	lat, lon := geometry.(M)["latitude"].(float64), geometry.(M)["longitude"].(float64)
	if !(lat > 50 && lat < 50.002 && lon > 10 && lon < 10.001) {
		t.Errorf("%v %v is not in the area", lat, lon)
	}
}

func TestAddressesWithoutVisitsNameTheFavoriteInstead(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	area := testkit.Value[int64](f.Backend, `INSERT INTO favorite_locations (user_id, name, type, geometry)
		VALUES ($1, 'Park', 'AREA', st_makeenvelope(10, 50, 10.001, 50.001, 4326)) RETURNING id`, anna.ID)
	point := f.favorite(anna, "Kiosk", "", "", 51, 11)
	f.stay(anna, "favorite", area, "2026-01-08T09:00:00Z", 600)

	for _, c := range []struct {
		name           string
		lat, lon       float64
		nearLat        float64
		nearLon        float64
		favorite       int64
		reason, visits string
	}{
		{"inside", 50.0005, 10.0005, 50.0005, 10.0005, area, "contains_point", "1"},
		{"east, where a degree is short", 50.0005, 10.00114, 50.0005, 10.001, area, "nearby", "1"},
		{"north", 50.0011, 10.0005, 50.001, 10.0005, area, "nearby", "1"},
		{"near a point", 51.0002, 11.0002, 51, 11, point, "nearby", "0"},
	} {
		details := get(anna, fmt.Sprint("/places/geocoding/", f.address(anna, c.name, "", "", c.lat, c.lon)))
		related, _ := details["relatedFavorite"].(M)
		if related == nil {
			t.Errorf("%s: no favorite", c.name)
			continue
		}
		f.equal(c.name, fields(related, "id", "reason", "totalVisits"), fmt.Sprint(c.favorite, " ", c.reason, " ", c.visits))
		if want := geo.Distance(c.lat, c.lon, c.nearLat, c.nearLon); math.Abs(related["distanceMeters"].(float64)-want) > 0.01 {
			t.Errorf("%s: %v m, want %v m", c.name, related["distanceMeters"], want)
		}
	}
	f.equal("far away", get(anna, fmt.Sprint("/places/geocoding/", f.address(anna, "far", "", "", 40, 10)))["relatedFavorite"], nil)
}

func TestPhotoWindow(t *testing.T) {
	f := start(t)
	anna, ben := f.User("anna"), f.User("ben")
	home := f.favorite(anna, "Home", "", "", 50.45, 30.52)
	near := f.address(anna, "Across the street", "", "", 50.4505, 30.52) // 56 m away
	f.stay(anna, "favorite", home, "2026-01-05T08:00:00Z", 3600)
	f.stay(anna, "geocoding", near, "2026-01-06T08:00:00Z", 600)
	f.stay(ben, "geocoding", near, "2026-02-06T08:00:00Z", 600)
	path := fmt.Sprint("/places/favorite/", home, "/photo-search-window")
	for query, want := range map[string]string{
		"":                 "2026-01-05T08:00:00Z 2026-01-06T08:10:00Z 2 100",
		"?radiusMeters=20": "2026-01-05T08:00:00Z 2026-01-05T09:00:00Z 1 20",
	} {
		f.equal(query, fields(get(anna, path+query), "minVisit", "maxVisit", "nearbyStayCount", "radiusMeters"), want)
	}
	f.equal("no stays", fields(get(anna, fmt.Sprint("/places/favorite/", f.favorite(anna, "Far", "", "", 0, 0), "/photo-search-window")), "minVisit", "maxVisit", "nearbyStayCount"), "<nil> <nil> 0")
	for _, radius := range []string{"0", "-1", "5001", "NaN"} {
		anna.Get(path+"?radiusMeters="+radius).WantProblem(400, "INVALID_PLACE_REQUEST")
	}
}

func TestExportOfAPlace(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	f.Exec(`UPDATE users SET timezone = 'Asia/Tokyo' WHERE id = $1`, anna.ID)
	home := f.favorite(anna, `Café "Home", 2`, "", "", 50.4501, 30.5234)
	f.stay(anna, "favorite", home, "2026-01-05T14:30:00Z", 45)
	f.stay(anna, "favorite", home, "2026-01-06T15:30:00Z", 450)
	f.stay(anna, "favorite", home, "2026-01-07T15:30:00Z", 7500)
	f.stay(anna, "favorite", home, "2026-01-08T15:30:00Z", 7200)
	f.stay(anna, "favorite", home, "2026-01-09T15:30:00Z", 100_000)
	r := anna.Get(fmt.Sprint("/places/favorite/", home, "/visits/export?sortDirection=asc")).Want(200)
	today := time.Now().UTC().Add(9 * time.Hour).Format(time.DateOnly)
	f.equal("type", r.Header.Get("Content-Type"), "text/csv; charset=utf-8")
	f.equal("name", r.Header.Get("Content-Disposition"), `attachment; filename="caf___home___2_visits_`+today+`.csv"`)
	const place = `"Café ""Home"", 2",50.450100,30.523400,`
	f.equal("file", string(r.Body), "Location Name,Latitude,Longitude,Visit Date,Visit Time,End Date,End Time,Duration (hours),Duration (formatted),Day of Week\n"+
		place+"2026-01-05,23:30:00,2026-01-05,23:30:45,0.01,45s,Monday\n"+
		place+"2026-01-07,00:30:00,2026-01-07,00:37:30,0.13,7m,Wednesday\n"+
		place+"2026-01-08,00:30:00,2026-01-08,02:35:00,2.08,2h 5m,Thursday\n"+
		place+"2026-01-09,00:30:00,2026-01-09,02:30:00,2.00,2h,Friday\n"+
		place+"2026-01-10,00:30:00,2026-01-11,04:16:40,27.78,1d 3h,Saturday\n")
}

func TestExportOfCitiesAndCountries(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	home := f.favorite(anna, "Home", "São Paulo", "Brazil", -23.55, -46.63)
	f.stay(anna, "favorite", home, "2026-01-05T14:30:00Z", 100_000)
	today := time.Now().UTC().Format(time.DateOnly)
	for path, file := range map[string]string{"cities/" + url.PathEscape("São Paulo"): "city_S_o_Paulo", "countries/Brazil": "country_Brazil"} {
		r := anna.Get("/location-analytics/" + path + "/visits/export").Want(200)
		f.equal("name", r.Header.Get("Content-Disposition"), `attachment; filename="`+file+`_visits_`+today+`.csv"`)
		if _, row, _ := strings.Cut(string(r.Body), "\n"); row != "Home,-23.550000,-46.630000,2026-01-05,14:30:00,2026-01-06,18:16:40,27.78,27:46:40,MONDAY\n" {
			t.Errorf("%s: %q", path, row)
		}
	}
	anna.Get("/location-analytics/cities/Nowhere/visits/export").WantProblem(404, "LOCATION_VISITS_NOT_FOUND")
	anna.Get("/location-analytics/countries/Nowhere/visits/export").WantProblem(404, "LOCATION_VISITS_NOT_FOUND")
}
