package geocode

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestProviderCandidatesPreserveOrderAndSkipMissingCoordinates(t *testing.T) {
	at := &Position{54.245793, -1.061154}
	for _, c := range []struct {
		protocol               protocol
		name, category, answer string
	}{
		{photon{}, "Custom Photon", "cafe", `{"features":[{},
			{"properties":{"name":"First","osm_value":"cafe","street":"High Street"},"geometry":{"coordinates":[-1.061,54.246]}},
			{"properties":{"name":"Second"},"geometry":{"coordinates":[-1.062,54.247]}}]}`},
		{google{}, "GoogleMaps", "street_address", `{"results":[{},
			{"formatted_address":"First","types":["street_address"],"geometry":{"location":{"lat":54.246,"lng":-1.061}}},
			{"formatted_address":"Second","geometry":{"location":{"lat":54.247,"lng":-1.062}}}]}`},
		{mapbox{}, "Mapbox", "cafe", `{"features":[{},
			{"place_name":"First","properties":{"category":"cafe"},"geometry":{"coordinates":[-1.061,54.246]}},
			{"place_name":"Second","geometry":{"coordinates":[-1.062,54.247]}}]}`},
		{geoapify{}, "Geoapify JSON", "", `{"results":[{},{"formatted":"First","lon":-1.061,"lat":54.246},
			{"formatted":"Second","lon":-1.062,"lat":54.247}]}`},
		{geoapify{}, "Geoapify GeoJSON", "", `{"features":[{},
			{"properties":{"formatted":"First"},"geometry":{"coordinates":[-1.061,54.246]}},
			{"properties":{"formatted":"Second"},"geometry":{"coordinates":[-1.062,54.247]}}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := provider{name: c.name, protocol: c.protocol}
			places, err := p.protocol.read([]byte(c.answer))
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.complete(places, at, true)
			if err != nil || len(got) != 2 || text(got[0].Category) != c.category ||
				got[1].Name != "Second" || got[1].Provider != c.name || *got[1].ResultLatitude != 54.247 || *got[1].ResultLongitude != -1.062 {
				t.Fatalf("unexpected candidates: %+v (%v)", got, err)
			}
			if c.name == "Custom Photon" && got[0].Name != "First (High Street)" {
				t.Errorf("Photon name did not use the street: %q", got[0].Name)
			}
		})
	}
}

func TestGeoapifyMapsAddressAndBoundsInBothFormats(t *testing.T) {
	p := provider{name: "Geoapify", protocol: geoapify{}}
	at := &Position{52.520008, 13.404954}
	for _, reply := range []string{
		`{"results":[{"formatted":"Brandenburg Gate, Berlin","city":"Berlin","country":"Germany","lat":52.520008,"lon":13.404954,
			"bbox":{"lon1":13.404,"lat1":52.519,"lon2":13.406,"lat2":52.521}}]}`,
		`{"features":[{"properties":{"formatted":"Brandenburg Gate, Berlin","city":"Berlin","country":"Germany"},
			"geometry":{"coordinates":[13.404954,52.520008]},"bbox":[13.404,52.519,13.406,52.521]}]}`,
	} {
		places, err := p.protocol.read([]byte(reply))
		if err != nil {
			t.Fatal(err)
		}
		a, err := p.complete(places, at, false)
		if err != nil || len(a) != 1 || a[0].Provider != p.name || a[0].Name != "Brandenburg Gate, Berlin" ||
			text(a[0].City) != "Berlin" || text(a[0].Country) != "Germany" ||
			*a[0].ResultLatitude != at.Lat || *a[0].ResultLongitude != at.Lon ||
			!slices.Equal(a[0].Box, []float64{13.404, 52.519, 13.406, 52.521}) {
			t.Fatalf("unexpected address: %+v (%v)", a, err)
		}
	}
}

func TestProviderReverseRequestParameters(t *testing.T) {
	at := Position{49, 24}
	for _, p := range []provider{
		{name: "Photon", language: "en", protocol: photon{}},
		{name: "Geoapify", language: "uk", apiKey: "key", protocol: geoapify{}},
		{name: "GoogleMaps", language: "uk", apiKey: "key", protocol: google{}},
		{name: "Mapbox", apiKey: "token", protocol: mapbox{}},
	} {
		t.Run(p.name, func(t *testing.T) {
			for _, count := range []int{1, 10} {
				path, query := p.protocol.reverse(&p, at.Lat, at.Lon, count)
				switch p.name {
				case "Photon":
					if path != "/reverse" || query.Get("lat") != "49" || query.Get("lon") != "24" ||
						p.protocol.headers(&p)["Accept-Language"] != "en" || query.Has("limit") != (count == 10) {
						t.Fatalf("%s?%s", path, query.Encode())
					}
				case "Geoapify":
					if path != "/v1/geocode/reverse" || query.Get("lat") != "49" || query.Get("lon") != "24" ||
						query.Get("apiKey") != "key" || query.Get("lang") != "uk" || query.Has("limit") != (count == 10) {
						t.Fatalf("%s?%s", path, query.Encode())
					}
				case "GoogleMaps":
					if path != "/geocode/json" || query.Get("latlng") != "49.000000,24.000000" ||
						query.Get("result_type") != "street_address|establishment" || query.Get("key") != "key" || query.Get("language") != "uk" {
						t.Fatalf("%s?%s", path, query.Encode())
					}
				case "Mapbox":
					if path != "/geocoding/v5/mapbox.places/24,49.json" || query.Get("access_token") != "token" || query.Get("types") != "poi,address" {
						t.Fatalf("%s?%s", path, query.Encode())
					}
				}
			}
		})
	}
}

func TestNominatimNames(t *testing.T) {
	const place = `{"lat":"40.7484","lon":"-73.9857","name":%q,"display_name":"Times Square, Broadway, New York, United States","address":{%s"city":"New York","country":"United States"}}`
	for _, c := range [][2]string{
		{fmt.Sprintf(place, "Times Square", `"road":"Broadway",`), "Times Square (Broadway)"},
		{fmt.Sprintf(place, "Times Square", `"road":"Broadway","house_number":"1234",`), "Times Square (Broadway 1234)"},
		{fmt.Sprintf(place, "Times Square", ""), "Times Square, Broadway, New York, United States"},
		{fmt.Sprintf(place, "", `"road":"Broadway",`), "Broadway"},
		{fmt.Sprintf(place, "  ", `"road":"Broadway",`), "Broadway"},
		{`{"error":"Unable to geocode"}`, "Address not found (-73.9857, 40.7484)"},
	} {
		p := provider{name: "Nominatim", protocol: nominatim{}}
		places, err := p.protocol.read([]byte(c[0]))
		if err != nil {
			t.Fatal(err)
		}
		if a, err := p.complete(places, &Position{40.7484, -73.9857}, false); err != nil || a[0].Name != c[1] {
			t.Errorf("got %+v, %v, want %s", a, err, c[1])
		}
	}
}

func TestAnswersWithoutAddresses(t *testing.T) {
	for _, c := range []struct {
		protocol protocol
		answer   string
	}{
		{geoapify{}, `{"results":[]}`}, {geoapify{}, `{}`}, {photon{}, `{"features":[]}`}, {photon{}, `{}`}, {mapbox{}, `{"features":[]}`}, {google{}, `{"status":"ZERO_RESULTS","results":[]}`}, {nominatim{}, `[]`},
	} {
		p := provider{name: "Test", protocol: c.protocol}
		places, err := p.protocol.read([]byte(c.answer))
		if err != nil {
			continue // that is a failure as well
		}
		if got, err := p.complete(places, &Position{50, 30}, true); len(got) != 0 || got == nil || err != nil {
			t.Errorf("%T %s: %+v, %v", c.protocol, c.answer, got, err)
		}
	}
}

func TestPhotonIsNotAskedForLanguagesItDoesNotKnow(t *testing.T) {
	for language, want := range map[string]string{"": "", "en-US": "", "uk": "", "en": "en", " DE ": "de"} {
		p := provider{name: "Photon", language: language, protocol: photon{}}
		_, search := p.protocol.search(&p, "Hong Kong", nil, 10)
		_, reverse := p.protocol.reverse(&p, 50, 30, 1)
		if search.Get("lang") != want || search.Has("lang") != (want != "") || p.protocol.headers(&p)["Accept-Language"] != want || reverse.Get("lang") != "" && want == "" || search.Get("q") != "Hong Kong" || search.Get("limit") != "10" {
			t.Errorf("%q: %v, %v, %v", language, search, reverse, p.protocol.headers(&p))
		}
	}
}

// What was wrong is known, but users are not told.
func TestFailuresHaveACause(t *testing.T) {
	cause := errors.New("connection refused by 10.0.0.1")
	err := error(failure{message: "Mapbox geocoding failed", cause: cause})
	if !errors.Is(err, cause) || strings.Contains(err.Error(), "10.0.0.1") {
		t.Error(err)
	}
}
