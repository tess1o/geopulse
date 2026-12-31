package geocode

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

type nominatim struct{}

const publicNominatim = "nominatim.openstreetmap.org"

func (nominatim) headers(p *provider) map[string]string {
	return map[string]string{"Accept-Language": p.language}
}

func (nominatim) reverse(_ *provider, lat, lon float64, _ int) (string, url.Values) {
	return "/reverse", url.Values{"format": {"json"}, "lat": {number(lat)}, "lon": {number(lon)}}
}

func (nominatim) search(_ *provider, text string, near *Position, most int) (string, url.Values) {
	query := url.Values{"format": {"jsonv2"}, "q": {text}, "limit": {strconv.Itoa(most)}, "addressdetails": {"1"}, "bounded": {"0"}}
	if near != nil {
		south, west, north, east := around(near)
		query.Set("viewbox", position(west, south)+","+position(east, north))
	}
	return "/search", query
}

type nominatimPlace struct {
	Lat         string   `json:"lat"`
	Lon         string   `json:"lon"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	DisplayName string   `json:"display_name"`
	BoundingBox []string `json:"boundingbox"` // south, north, west, east
	Address     *struct {
		Road        string `json:"road"`
		HouseNumber string `json:"house_number"`
		City        string `json:"city"`
		Town        string `json:"town"`
		Country     string `json:"country"`
	} `json:"address"`
}

// read understands a single place, which is the answer for a coordinate, and a list of them, for a search.
func (nominatim) read(answer []byte) (results []found, err error) {
	var places []nominatimPlace
	if strings.HasPrefix(strings.TrimSpace(string(answer)), "[") {
		err = lenient.Unmarshal(answer, &places)
	} else {
		places = make([]nominatimPlace, 1)
		err = lenient.Unmarshal(answer, &places[0])
	}
	for _, p := range places {
		f := found{category: p.Type, description: p.DisplayName, unknown: p.Address == nil}
		if lat, lon, ok := twoNumbers(p.Lat, p.Lon); ok {
			f.lat, f.lon = &lat, &lon
		}
		if len(p.BoundingBox) >= 4 {
			south, north, ok1 := twoNumbers(p.BoundingBox[0], p.BoundingBox[1])
			west, east, ok2 := twoNumbers(p.BoundingBox[2], p.BoundingBox[3])
			if ok1 && ok2 {
				f.box = box(south, north, west, east)
			}
		}
		if p.Address != nil {
			if f.city = p.Address.City; strings.TrimSpace(f.city) == "" {
				f.city = p.Address.Town
			}
			f.country = p.Address.Country
			if f.name = nameWithStreet(p.Name, p.Address.Road, p.Address.HouseNumber); p.Address.Road == "" && strings.TrimSpace(p.DisplayName) != "" {
				f.name = p.DisplayName
			}
		}
		results = append(results, f)
	}
	return results, err
}

func twoNumbers(a, b string) (x, y float64, ok bool) {
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	return x, y, err1 == nil && err2 == nil
}
