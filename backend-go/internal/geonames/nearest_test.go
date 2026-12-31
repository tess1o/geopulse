package geonames_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestNearestCity(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	zones := geonames.NewZones(b.DB, config.LocationZones{})
	type city struct {
		name       string
		lat, lon   float64
		population int
	}
	north := func(count int) (cities []city) { // nearer in degrees than in meters
		for i := range count {
			cities = append(cities, city{fmt.Sprint("North ", i), 70.461 + float64(i)*0.001, 20, 1000})
		}
		return cities
	}
	villages := func(count int) (cities []city) {
		for i := range count {
			cities = append(cities, city{fmt.Sprint("Village ", i), 70, 20.5, 600})
		}
		return cities
	}
	west := func(count int) (cities []city) {
		for i := range count {
			cities = append(cities, city{fmt.Sprint("West ", i), 0, 178.99 - float64(i)*0.01, 1000})
		}
		return cities
	}
	for name, c := range map[string]struct {
		cities           []city
		lat, lon, within float64
		want             string
	}{
		"meters, not degrees":             {[]city{{"East", 70, 20.5, 1000}, {"North", 70.3, 20, 1000}}, 70, 20, 50_000, "East"},
		"too far away":                    {[]city{{"East", 70, 20.5, 1000}}, 70, 20, 10_000, ""},
		"just near enough":                {[]city{{"East", 70, 20.5, 1000}}, 70, 20, 20_000, "East"},
		"just too far":                    {[]city{{"East", 70, 20.5, 1000}}, 70, 20, 18_000, ""},
		"without a limit":                 {[]city{{"East", 70, 20.5, 1000}}, 70, 20, math.Inf(1), "East"},
		"the larger of two":               {[]city{{"Village", 70, 20.5, 600}, {"Town", 70, 20.5, 9000}}, 70, 20, 50_000, "Town"},
		"the largest of many":             {append(villages(12), city{"Town", 70, 20.5, 9000}), 70, 20, 50_000, "Town"},
		"behind many that only seem near": {append(north(8), city{"East", 70, 20.6, 1000}), 70, 20, 50_000, "East"},
		"across the date line":            {append(west(8), city{"Across", 0, -179.9, 1000}), 0, 179.9, 50_000, "Across"},
		"no cities":                       {nil, 0, 0, 1e6, ""},
	} {
		b.Exec(`DELETE FROM geonames_city`)
		for i, c := range c.cities {
			b.Exec(`INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, population) VALUES ($1, $2, $3, $4, 'NO', $5)`, i+1, c.name, c.lat, c.lon, c.population)
		}
		got, country, err := zones.NearestCity(t.Context(), c.lat, c.lon, c.within)
		if err != nil || got != c.want || (country == "NO") != (c.want != "") {
			t.Errorf("%s: got %q in %q, %v, want %q", name, got, country, err, c.want)
		}
	}
}
