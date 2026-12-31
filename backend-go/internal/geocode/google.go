package geocode

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

type google struct{}

func (google) headers(*provider) map[string]string { return nil }

func (google) reverse(p *provider, lat, lon float64, _ int) (string, url.Values) {
	return p.google(url.Values{"latlng": {position(lat, lon)}, "result_type": {"street_address|establishment"}})
}

func (google) search(p *provider, text string, near *Position, _ int) (string, url.Values) {
	query := url.Values{"address": {text}}
	if near != nil {
		south, west, north, east := around(near)
		query.Set("bounds", position(south, west)+"|"+position(north, east))
	}
	return p.google(query)
}

func (p *provider) google(query url.Values) (string, url.Values) {
	query.Set("key", p.apiKey)
	if p.language != "" {
		query.Set("language", p.language)
	}
	return "/geocode/json", query
}

// googleCities are the parts of an address that may be the city, the best first.
var googleCities = []string{"locality", "postal_town", "administrative_area_level_3", "administrative_area_level_2", "administrative_area_level_1"}

type googlePart struct {
	LongName string   `json:"long_name"`
	Types    []string `json:"types"`
}

func (google) read(answer []byte) (results []found, err error) {
	type corner struct {
		Lat float64 `json:"lat"`
		Lng float64 `json:"lng"`
	}
	type rectangle struct {
		NorthEast *corner `json:"northeast"`
		SouthWest *corner `json:"southwest"`
	}
	var a struct {
		Status  string `json:"status"`
		Results []struct {
			Address  string       `json:"formatted_address"`
			Types    []string     `json:"types"`
			Parts    []googlePart `json:"address_components"`
			Geometry struct {
				Location *corner    `json:"location"`
				Bounds   *rectangle `json:"bounds"`
				Viewport *rectangle `json:"viewport"`
			} `json:"geometry"`
		} `json:"results"`
	}
	if err := lenient.Unmarshal(answer, &a); err != nil {
		return nil, err
	}
	if a.Status != "" && a.Status != "OK" && a.Status != "ZERO_RESULTS" {
		return nil, failure{message: "Google Maps returned status: " + a.Status}
	}
	for _, r := range a.Results {
		f := found{name: r.Address, description: r.Address, category: strings.Join(r.Types, ", "), country: googleNamed(r.Parts, "country"),
			city: googleNamed(r.Parts, googleCities...)}
		if strings.TrimSpace(f.name) == "" {
			f.name = unknownName
		}
		if at := r.Geometry.Location; at != nil {
			f.lat, f.lon = &at.Lat, &at.Lng
		}
		if b := cmp.Or(r.Geometry.Bounds, r.Geometry.Viewport); b != nil && b.NorthEast != nil && b.SouthWest != nil {
			f.box = box(b.SouthWest.Lat, b.NorthEast.Lat, b.SouthWest.Lng, b.NorthEast.Lng)
		}
		results = append(results, f)
	}
	return results, nil
}

const unknownName = "Unknown location"

// googleNamed returns the name of the first part of one of these types.
func googleNamed(parts []googlePart, types ...string) string {
	for _, t := range types {
		for _, p := range parts {
			if slices.Contains(p.Types, t) && strings.TrimSpace(p.LongName) != "" {
				return p.LongName
			}
		}
	}
	return ""
}
