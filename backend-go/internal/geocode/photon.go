package geocode

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

// photon is also the protocol of ChibiGeo, which wants an API key.
type photon struct{}

func (photon) headers(p *provider) map[string]string {
	return map[string]string{"Accept-Language": photonLanguage(p), "X-Api-Key": p.apiKey}
}

func (photon) reverse(_ *provider, lat, lon float64, most int) (string, url.Values) {
	query := url.Values{"lat": {number(lat)}, "lon": {number(lon)}}
	if most > 1 {
		query.Set("limit", strconv.Itoa(most))
	}
	return "/reverse", query
}

func (photon) search(p *provider, text string, near *Position, most int) (string, url.Values) {
	query := url.Values{"q": {text}, "limit": {strconv.Itoa(most)}}
	if near != nil {
		query.Set("lat", number(near.Lat))
		query.Set("lon", number(near.Lon))
		query.Set("zoom", "12")
	}
	if language := photonLanguage(p); language != "" {
		query.Set("lang", language)
	}
	return "/api", query
}

func (photon) read(answer []byte) (results []found, err error) {
	var a struct {
		Features []struct {
			Geometry   geometry `json:"geometry"`
			Properties *struct {
				Name        string    `json:"name"`
				Street      string    `json:"street"`
				HouseNumber string    `json:"housenumber"`
				City        string    `json:"city"`
				Country     string    `json:"country"`
				Type        string    `json:"type"`
				Value       string    `json:"osm_value"`
				Extent      []float64 `json:"extent"` // west, north, east, south
			} `json:"properties"`
		} `json:"features"`
	}
	if err := lenient.Unmarshal(answer, &a); err != nil {
		return nil, err
	}
	for _, feature := range a.Features {
		p := feature.Properties
		if p == nil {
			continue
		}
		f := found{city: p.City, country: p.Country, category: p.Value}
		f.lat, f.lon = feature.Geometry.position()
		if len(p.Extent) >= 4 {
			f.box = box(p.Extent[3], p.Extent[1], p.Extent[0], p.Extent[2])
		}
		if f.city == "" && p.Type == "city" {
			f.city = p.Name
		}
		if f.name = p.Name; strings.TrimSpace(p.Street) != "" {
			f.name = nameWithStreet(p.Name, p.Street, p.HouseNumber)
		}
		f.description = f.name
		results = append(results, f)
	}
	return results, nil
}

// geometry is a point in GeoJSON.
type geometry struct {
	Coordinates []float64 `json:"coordinates"` // longitude, latitude
}

func (g geometry) position() (lat, lon *float64) {
	if len(g.Coordinates) < 2 {
		return nil, nil
	}
	return &g.Coordinates[1], &g.Coordinates[0]
}
