package place_test

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func all(u *testkit.User, path string) any {
	return testkit.JSON[any](u.Get("/location-analytics/" + path).Want(200))
}

// traveller has been to three cities in two countries.
func traveller(f *fixture) (u *testkit.User, home, museum int64) {
	u = f.User("anna")
	home = f.favorite(u, "Home geo", "Alpha geo", "Geoland", 38.72, -9.14)
	cafe := f.favorite(u, "Cafe geo", "Alpha geo", "Geoland", 38.73, -9.15)
	museum = f.address(u, "Museum geo", "Beta geo", "Geoland", 41.15, -8.61)
	harbor := f.address(u, "Harbor geo", "Gamma geo", "Geostan", 36.14, -5.35)
	f.stay(u, "favorite", home, "2026-01-05T08:00:00Z", 3600)
	f.stay(u, "favorite", home, "2026-01-06T08:00:00Z", 7200)
	f.stay(u, "favorite", cafe, "2026-01-05T12:00:00Z", 1800)
	f.stay(u, "geocoding", museum, "2026-01-07T10:00:00Z", 5400)
	f.stay(u, "geocoding", harbor, "2026-02-01T10:00:00Z", 600)

	ben := f.User("ben")
	f.stay(ben, "favorite", f.favorite(ben, "Other geo", "Alpha geo", "Geoland", 38.721, -9.141), "2026-01-05T09:00:00Z", 9999)
	return u, home, museum
}

func TestCitiesAndCountries(t *testing.T) {
	f := start(t)
	anna, home, _ := traveller(f)
	f.equal("cities", list(all(anna, "cities"), "cityName", "country", "visitCount", "totalDuration", "uniquePlaces"),
		"Alpha geo Geoland 3 12600 2, Beta geo Geoland 1 5400 1, Gamma geo Geostan 1 600 1")
	f.equal("countries", list(all(anna, "countries"), "countryName", "visitCount", "cityCount", "totalDuration", "uniquePlaces"),
		"Geoland 4 2 18000 3, Geostan 1 1 600 1")

	city := all(anna, "cities/Alpha%20geo").(M)
	f.equal("city", fields(city, "cityName", "country"), "Alpha geo Geoland")
	f.equal("statistics", fields(city["statistics"], "totalVisits", "totalDuration", "averageDuration", "minDuration", "maxDuration", "firstVisit", "lastVisit", "uniquePlaces", "totalDistanceTraveled"),
		"3 12600 4200 1800 7200 2026-01-05T08:00:00Z 2026-01-06T08:00:00Z 2 0")
	f.equal("top places", list(city["topPlaces"], "type", "name", "visitCount", "totalDuration", "latitude", "longitude"),
		"favorite Home geo 2 10800 38.72 -9.14, favorite Cafe geo 1 1800 38.73 -9.15")
	f.equal("first place", city["topPlaces"].([]any)[0].(M)["id"], home)

	country := all(anna, "countries/Geoland").(M)
	f.equal("country", fields(country, "countryName"), "Geoland")
	f.equal("statistics", fields(country["statistics"], "totalVisits", "totalDuration", "averageDuration", "minDuration", "maxDuration", "firstVisit", "lastVisit", "uniquePlaces"),
		"4 18000 4500 1800 7200 2026-01-05T08:00:00Z 2026-01-07T10:00:00Z 3")
	const cities = "Alpha geo 3 12600 2, Beta geo 1 5400 1"
	f.equal("its cities", list(country["cities"], "cityName", "visitCount", "totalDuration", "uniquePlaces"), cities)
	f.equal("the list of its cities", list(all(anna, "countries/Geoland/cities"), "cityName", "visitCount", "totalDuration", "uniquePlaces"), cities)
	f.equal("where Beta is", fields(country["cities"].([]any)[1], "latitude", "longitude"), "41.15 -8.61")

	anna.Get("/location-analytics/cities/Nowhere").WantProblem(404, "CITY_NOT_FOUND")
	anna.Get("/location-analytics/countries/Nowhere").WantProblem(404, "COUNTRY_NOT_FOUND")
	anna.Get("/location-analytics/countries/Nowhere/cities").WantProblem(404, "COUNTRY_NOT_FOUND")
	anna.Get("/location-analytics/cities/Nowhere/visits?page=-1").WantProblem(400, "INVALID_PAGE")
}

// Favorites and addresses are numbered separately. Java counts a favorite and an address with the same number once.
func TestAFavoriteAndAnAddressWithTheSameNumberAreTwoPlaces(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	home := f.favorite(anna, "Home", "Kyiv", "Ukraine", 50.45, 30.52)
	museum := f.address(anna, "Museum", "Kyiv", "Ukraine", 50.46, 30.53)
	f.Exec(`UPDATE reverse_geocoding_location SET id = $1 WHERE id = $2`, home, museum)
	f.stay(anna, "favorite", home, "2026-01-05T08:00:00Z", 60)
	f.stay(anna, "geocoding", home, "2026-01-06T08:00:00Z", 60)
	f.equal("places", list(all(anna, "cities"), "uniquePlaces"), "2")
}

func TestCitiesWithSpecialNamesAndWithoutCountry(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	for i, name := range []string{"Saint-Étienne", "Rivière/Nord", "100% Town", "O'Fallon & Co?"} {
		f.stay(anna, "favorite", f.favorite(anna, fmt.Sprint("Place ", i), name, "", 45, float64(i)), "2026-01-05T08:00:00Z", 60)
		f.equal(name, fields(all(anna, "cities/"+url.PathEscape(name)), "cityName", "country"), name+" <nil>")
		f.equal("visits to "+name, fields(all(anna, "cities/"+url.PathEscape(name)+"/visits"), "totalElements"), "1")
	}
	f.equal("search", list(all(anna, "search?type=city&q=Saint"), "displayName", "country"), "Saint-Étienne <nil>")
}

func TestSearch(t *testing.T) {
	f := start(t)
	anna, home, museum := traveller(f)
	f.equal("everything", list(all(anna, "search?q=geo"), "type", "displayName", "visitCount"),
		"country Geoland 4, city Alpha geo, Geoland 3, place Home geo 2, place Cafe geo 1, place Harbor geo 1, place Museum geo 1, city Beta geo, Geoland 1, city Gamma geo, Geostan 1, country Geostan 1")
	f.equal("cities", list(all(anna, "search?q=GEO&type=City"), "name", "country"), "Alpha geo Geoland, Beta geo Geoland, Gamma geo Geostan")
	f.equal("a favorite", list(all(anna, "search?q=home%20geo&type=place"), "category", "id", "latitude", "longitude", "country"), fmt.Sprint("favorite ", home, " 38.72 -9.14 Geoland"))
	f.equal("an address", list(all(anna, "search?q=Museum&type=place"), "category", "id", "latitude", "longitude", "country"), fmt.Sprint("geocoding ", museum, " 41.15 -8.61 Geoland"))
	f.equal("unknown type", list(all(anna, "search?q=geo&type=planet"), "name"), "")
	f.equal("a backslash", list(all(anna, `search?q=geo%5C`), "name"), "")
	for _, query := range []string{"", "?q=K", "?q=%20K%20", "?q=geo&at=yesterday"} {
		anna.Get("/location-analytics/search"+query).WantProblem(400, "INVALID_LOCATION_SEARCH")
	}
}

func TestSearchPrefersFavoritesThatAppliedThen(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	old, now := f.favorite(anna, "Shop old", "", "", 50, 30), f.favorite(anna, "Shop new", "", "", 50, 30)
	f.Exec(`UPDATE favorite_locations SET valid_until = '2026-01-10' WHERE id = $1`, old)
	f.Exec(`UPDATE favorite_locations SET valid_from = '2026-01-10' WHERE id = $1`, now)
	f.stay(anna, "favorite", now, "2026-01-11T08:00:00Z", 60)
	for i := range 10 { // more than a search shows, and first in the alphabet
		id := f.favorite(anna, fmt.Sprint("Shop ", i), "", "", 50, 30)
		f.Exec(`UPDATE favorite_locations SET valid_until = '2020-01-01' WHERE id = $1`, id)
	}
	first := func(query string) string {
		return fields(all(anna, "search?q=shop"+query).([]any)[0], "name", "validFrom", "validUntil")
	}
	f.equal("before", first("&at=2026-01-09T00:00:00Z"), "Shop old <nil> 2026-01-10T00:00:00Z")
	f.equal("at the change", first("&at=2026-01-10T00:00:00Z"), "Shop new 2026-01-10T00:00:00Z <nil>")
	f.equal("without a time", first(""), "Shop 0 <nil> 2020-01-01T00:00:00Z")
}

func TestMapPlaces(t *testing.T) {
	f := start(t)
	anna, home, _ := traveller(f)
	names := func(query string) string { return list(all(anna, "map/places"+query), "locationName") }
	f.equal("all", names(""), "Harbor geo, Museum geo, Home geo, Cafe geo")
	f.equal("a place", list(all(anna, "map/places?minVisits=2"), "type", "id", "locationName", "visitCount", "lastVisit", "latitude", "longitude", "city", "country"),
		fmt.Sprint("favorite ", home, " Home geo 2 2026-01-06T08:00:00Z 38.72 -9.14 Alpha geo Geoland"))
	f.equal("from", names("?from=2026-01-07T10:00:00Z"), "Harbor geo, Museum geo")
	f.equal("to", names("?to=2026-01-05T12:00:00Z"), "Cafe geo, Home geo")
	f.equal("limit", names("?limit=1"), "Harbor geo")
	f.equal("view", names("?minLat=38&maxLat=42&minLon=-9.145&maxLon=-8"), "Museum geo, Home geo")
	f.equal("the same after moving around the world", names("?minLat=38&maxLat=42&minLon=350.855&maxLon=352"), "Museum geo, Home geo")
	f.equal("the whole world", names("?minLat=-90&maxLat=90&minLon=-300&maxLon=300"), "Harbor geo, Museum geo, Home geo, Cafe geo")

	f.stay(anna, "favorite", f.favorite(anna, "Fiji", "", "", -17, 179.5), "2026-03-01T10:00:00Z", 60)
	f.stay(anna, "favorite", f.favorite(anna, "Samoa", "", "", -13, -172), "2026-03-02T10:00:00Z", 60)
	f.equal("across the 180th meridian", names("?minLat=-90&maxLat=90&minLon=170&maxLon=190"), "Samoa, Fiji")

	for query, code := range map[string]string{
		"?from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z": "INVALID_DATE_RANGE",
		"?from=nonsense":                                "INVALID_DATE_RANGE",
		"?minLat=40&minLon=-74":                         "INVALID_BOUNDING_BOX",
		"?minLat=200&maxLat=41&minLon=-74&maxLon=-73":   "INVALID_BOUNDING_BOX",
		"?minLat=40&maxLat=41&minLon=-73&maxLon=-74":    "INVALID_BOUNDING_BOX",
		"?minLat=NaN&maxLat=41&minLon=-74&maxLon=-73":   "INVALID_BOUNDING_BOX",
		"?minLat=40&maxLat=41&minLon=-74&maxLon=%2BInf": "INVALID_BOUNDING_BOX",
	} {
		anna.Get("/location-analytics/map/places"+query).WantProblem(400, code)
	}
}
