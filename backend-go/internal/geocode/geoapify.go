package geocode

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

type geoapify struct{}

func (geoapify) headers(*provider) map[string]string { return nil }

func (geoapify) reverse(p *provider, lat, lon float64, most int) (string, url.Values) {
	query := p.geoapify(url.Values{"lat": {number(lat)}, "lon": {number(lon)}})
	if most > 1 {
		query.Set("limit", strconv.Itoa(most))
	}
	return "/v1/geocode/reverse", query
}

func (geoapify) search(p *provider, text string, near *Position, most int) (string, url.Values) {
	query := p.geoapify(url.Values{"text": {text}, "limit": {strconv.Itoa(most)}})
	if near != nil {
		query.Set("bias", "proximity:"+position(near.Lon, near.Lat))
	}
	return "/v1/geocode/search", query
}

func (p *provider) geoapify(query url.Values) url.Values {
	query.Set("apiKey", p.apiKey)
	if p.language != "" {
		query.Set("lang", p.language)
	}
	return query
}

type geoapifyPlace struct {
	Type         string   `json:"result_type"`
	Formatted    string   `json:"formatted"`
	Name         string   `json:"name"`
	Street       string   `json:"street"`
	HouseNumber  string   `json:"housenumber"`
	City         string   `json:"city"`
	Town         string   `json:"town"`
	Village      string   `json:"village"`
	Municipality string   `json:"municipality"`
	State        string   `json:"state"`
	Country      string   `json:"country"`
	Lat          *float64 `json:"lat"`
	Lon          *float64 `json:"lon"`
	Box          *struct {
		Lon1 *float64 `json:"lon1"`
		Lat1 *float64 `json:"lat1"`
		Lon2 *float64 `json:"lon2"`
		Lat2 *float64 `json:"lat2"`
	} `json:"bbox"`
}

// read understands both forms Geoapify can send: a plain list, and GeoJSON.
func (geoapify) read(answer []byte) (results []found, err error) {
	var a struct {
		Results  []geoapifyPlace `json:"results"`
		Features []struct {
			Properties geoapifyPlace `json:"properties"`
			Geometry   geometry      `json:"geometry"`
			Box        []float64     `json:"bbox"` // two corners
		} `json:"features"`
	}
	if err := lenient.Unmarshal(answer, &a); err != nil {
		return nil, err
	}
	for _, place := range a.Results {
		results = append(results, place.found(nil))
	}
	if len(results) > 0 {
		return results, nil
	}
	for _, feature := range a.Features {
		f := feature.Properties.found(feature.Box)
		if lat, lon := feature.Geometry.position(); f.lat == nil || f.lon == nil {
			f.lat, f.lon = lat, lon
		}
		results = append(results, f)
	}
	return results, nil
}

func (p *geoapifyPlace) found(corners []float64) found {
	city := firstText(p.City, p.Town, p.Village, p.Municipality)
	street := joined(" ", p.Street, p.HouseNumber)
	f := found{city: city, country: p.Country, lat: p.Lat, lon: p.Lon, category: p.Type, description: p.Formatted,
		name: firstText(p.Formatted, nameWithStreet(p.Name, street, ""), joined(", ", city, p.State, p.Country))}
	if b := p.Box; b != nil {
		if b.Lon1 != nil && b.Lat1 != nil && b.Lon2 != nil && b.Lat2 != nil {
			corners = []float64{*b.Lon1, *b.Lat1, *b.Lon2, *b.Lat2}
		} else {
			corners = nil
		}
	}
	if len(corners) >= 4 {
		f.box = box(min(corners[1], corners[3]), max(corners[1], corners[3]), min(corners[0], corners[2]), max(corners[0], corners[2]))
	}
	return f
}

func firstText(texts ...string) string {
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func joined(separator string, texts ...string) string {
	var parts []string
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, separator)
}
