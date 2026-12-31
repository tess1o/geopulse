package geonames_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestZonesOfCoordinates(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	zones := geonames.NewZones(b.DB, config.LocationZones{Enabled: true, MaxDistanceKm: 200})
	at := func(coordinates ...float64) string {
		t.Helper()
		var lats, lons []float64
		for i := 0; i < len(coordinates); i += 2 {
			lats, lons = append(lats, coordinates[i]), append(lons, coordinates[i+1])
		}
		found, err := zones.At(t.Context(), lats, lons)
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, z := range found {
			texts = append(texts, strings.TrimSpace(fmt.Sprintf("%s %s %s %s", z.Status, z.Timezone, z.NearestCity, z.CountryCode)))
		}
		return strings.Join(texts, ", ")
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %s, want %s", what, got, want)
		}
	}
	want("without cities", at(50.45, 30.52), "NO_GEONAMES_DATA")
	n := 0
	city := func(name, country, zone string, lat, lon float64) {
		n++
		b.Exec(`INSERT INTO geonames_city (geonameid, name, country_code, timezone, latitude, longitude) VALUES ($1, $2, $3, $4, $5, $6)`, n, name, country, zone, lat, lon)
	}
	city("Kyiv", "UA", "Europe/Kyiv", 50.4501, 30.5234)
	city("Lviv", "UA", "Europe/Kyiv", 49.8397, 24.0297)
	city("Volodymyr", "UA", "Europe/Kyiv", 50.85, 24.32)
	city("Hrubieszów", "PL", "Europe/Warsaw", 50.8049, 23.892)
	city("Sofia", "BG", "Europe/Sofia", 42.6977, 23.3219)
	city("Broken", "XX", "Not/AZone", -60, -60)
	for i := range 8 { // nearer in degrees than in meters
		city(fmt.Sprint("North ", i), "NO", "Europe/Oslo", 70.461+float64(i)*0.001, 20)
		city(fmt.Sprint("West ", i), "FJ", "Pacific/Fiji", 0, 178.99-float64(i)*0.01)
	}
	city("East", "FI", "Europe/Helsinki", 70, 20.6)
	city("Across", "KI", "Pacific/Tarawa", 0, -179.9)

	want("both sides of a border", at(50.81, 23.95, 50.85, 24.25), "RESOLVED Europe/Warsaw Hrubieszów PL, RESOLVED Europe/Kyiv Volodymyr UA")
	want("the order of the request", at(42.70, 23.32, 50.45, 30.52, 42.70, 23.32), "RESOLVED Europe/Sofia Sofia BG, RESOLVED Europe/Kyiv Kyiv UA, RESOLVED Europe/Sofia Sofia BG")
	want("an unknown zone", at(-60.01, -60.01), "INVALID_TIMEZONE  Broken XX")
	want("behind many that seem nearer", at(70, 20), "RESOLVED Europe/Helsinki East FI")
	want("across the date line", at(0, 179.9), "RESOLVED Pacific/Tarawa Across KI")
	want("nothing", at(), "")
	for zone, country := range map[string]string{"Europe/Kyiv": "UA", "Europe/Kiev": "UA", "Europe/Warsaw": "PL", "UTC": "", "": ""} {
		got, err := zones.Country(t.Context(), zone)
		if err != nil || got != country {
			t.Errorf("%s is in %q, %v", zone, got, err)
		}
	}
	plan := testkit.Value[bool](b, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE tablename = 'geonames_city' AND indexname = 'idx_geonames_city_geog_gist')`)
	if !plan {
		t.Error("without the index each lookup reads all cities")
	}
}
