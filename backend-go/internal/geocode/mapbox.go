package geocode

import (
	"cmp"
	"net/url"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

type mapbox struct{}

func (mapbox) headers(*provider) map[string]string { return nil }

const mapboxPlaces = "/geocoding/v5/mapbox.places/"

func (mapbox) reverse(p *provider, lat, lon float64, _ int) (string, url.Values) {
	return mapboxPlaces + number(lon) + "," + number(lat) + ".json", url.Values{"access_token": {p.apiKey}, "types": {"poi,address"}}
}

func (mapbox) search(p *provider, text string, near *Position, most int) (string, url.Values) {
	query := url.Values{"access_token": {p.apiKey}, "types": {"poi,address,place,postcode"}, "limit": {strconv.Itoa(most)}}
	if near != nil {
		query.Set("proximity", position(near.Lon, near.Lat))
	}
	return mapboxPlaces + url.PathEscape(text) + ".json", query
}

type mapboxPart struct {
	ID   string `json:"id"` // like place.123
	Text string `json:"text"`
}

func (mapbox) read(answer []byte) (results []found, err error) {
	var a struct {
		Features []struct {
			PlaceName  string       `json:"place_name"`
			PlaceType  []string     `json:"place_type"`
			Geometry   geometry     `json:"geometry"`
			Box        []float64    `json:"bbox"` // west, south, east, north
			Context    []mapboxPart `json:"context"`
			Properties struct {
				Category string `json:"category"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := lenient.Unmarshal(answer, &a); err != nil {
		return nil, err
	}
	for _, feature := range a.Features {
		f := found{name: cmp.Or(feature.PlaceName, unknownName), description: feature.PlaceName, country: mapboxNamed(feature.Context, "country."),
			city:     mapboxNamed(feature.Context, "place.", "locality.", "district."),
			category: cmp.Or(feature.Properties.Category, strings.Join(feature.PlaceType, ", "))}
		f.lat, f.lon = feature.Geometry.position()
		if b := feature.Box; len(b) >= 4 {
			f.box = box(b[1], b[3], b[0], b[2])
		}
		results = append(results, f)
	}
	return results, nil
}

// mapboxNamed returns the first part of one of these kinds.
func mapboxNamed(parts []mapboxPart, kinds ...string) string {
	for _, p := range parts {
		for _, kind := range kinds {
			if strings.HasPrefix(p.ID, kind) {
				return p.Text
			}
		}
	}
	return ""
}
