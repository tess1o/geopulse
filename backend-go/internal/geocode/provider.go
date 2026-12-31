package geocode

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Address is what a provider knows about a place. City and country are nil when it does not know them.
type Address struct {
	Provider        string // as users see it
	Name            string
	City, Country   *string
	ResultLatitude  *float64 // where the provider has the place; nil only in old rows
	ResultLongitude *float64
	Box             []float64 // west, south, east, north, or nil
}

// Candidate is an address with what helps users to choose between several.
type Candidate struct {
	Address
	Category    *string // like cafe
	Description *string
}

// protocol is how one kind of server is asked and understood. Several providers may be servers of the same kind.
type protocol interface {
	// reverse asks for the addresses of a coordinate, at most so many.
	reverse(p *provider, lat, lon float64, most int) (path string, query url.Values)
	// search asks for places with a name, those near a position first if there is one.
	search(p *provider, text string, near *Position, most int) (path string, query url.Values)
	// headers returns those for a request besides the usual ones.
	headers(p *provider) map[string]string
	// read understands the answer to both. The best address comes first.
	read(answer []byte) ([]found, error)
}

// found is an address in an answer. Without a position of its own it has that of the request.
type found struct {
	name          string
	unknown       bool // the server knows no address there, but says so with an answer
	city, country string
	lat, lon      *float64
	box           []float64
	category      string
	description   string
}

type Position struct{ Lat, Lon float64 }

// provider is a geocoding server as it is configured now.
type provider struct {
	key      string // of the built-in ones: as in the settings; else the name the administrator gave it
	name     string // as users see it, and in the addresses it finds
	kind     string // like photon
	custom   bool
	enabled  bool
	url      string
	apiKey   string
	language string
	extra    map[string]string // headers of a custom one
	protocol protocol
}

// id is what the API calls a provider.
func (p *provider) id() string {
	if p.custom {
		return p.key
	}
	return p.name
}

// builtIn are the providers every installation knows, in the order users see them.
type builtInConfig struct {
	key, name string
	protocol  protocol
	apiKey    string // the setting with it, or "" when it needs none
	atOnce    int    // requests
}

var builtIn = []builtInConfig{
	{"nominatim", "Nominatim", nominatim{}, "", 1},
	{"googlemaps", "GoogleMaps", google{}, "api-key", 5},
	{"mapbox", "Mapbox", mapbox{}, "access-token", 3},
	{"photon", "Photon", photon{}, "", 2},
	{"geoapify", "Geoapify", geoapify{}, "api-key", 5},
	{"chibigeo", "ChibiGeo", photon{}, "api-key", 2},
}

func builtInIndex(key string) int {
	return slices.IndexFunc(builtIn, func(b builtInConfig) bool { return b.key == key })
}

func (g *Geocoder) builtInProvider(v settings.Values, b builtInConfig) (*provider, error) {
	option := func(name string) string { return "geocoding." + b.key + "." + name }
	p := &provider{key: b.key, name: b.name, kind: b.key, enabled: v.Bool(option("enabled")), protocol: b.protocol}
	if b.apiKey != "" && p.enabled {
		var err error
		if p.apiKey, err = v.Secret(option(b.apiKey)); err != nil {
			return nil, err
		}
		p.enabled = strings.TrimSpace(p.apiKey) != ""
	}
	if b.key != "mapbox" {
		p.language = strings.Trim(strings.TrimSpace(v.String(option("language"))), `"`)
	}
	switch b.key {
	case "googlemaps":
		p.url = g.cfg.GoogleURL
	case "mapbox":
		p.url = g.cfg.MapboxURL
	case "geoapify":
		p.url = g.cfg.GeoapifyURL
	default:
		p.url = cmp.Or(v.String(option("url")), defaultURLs[b.key])
	}
	return p, nil
}

// defaultURLs are for administrators who have emptied the setting.
var defaultURLs = map[string]string{
	"nominatim": "https://nominatim.openstreetmap.org", "photon": "https://photon.komoot.io", "chibigeo": "https://app.chibigeo.com/v1/photon",
}

// provider returns the one with a name, in upper or lower case. It fails when it must not be used.
func (g *Geocoder) provider(ctx context.Context, v settings.Values, name string) (*provider, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	index := builtInIndex(key)
	if index < 0 {
		c, err := store{g.db}.customByName(ctx, key)
		if err != nil {
			return nil, err
		}
		if c == nil || !c.Enabled {
			return nil, failure{message: "Unknown provider: " + name, settings: true}
		}
		return g.customProvider(c)
	}
	p, err := g.builtInProvider(v, builtIn[index])
	if err != nil {
		return nil, err
	}
	if !p.enabled {
		return nil, failure{message: p.name + " provider is disabled or not configured", settings: true}
	}
	return p, nil
}

func (g *Geocoder) customProvider(c *Custom) (*provider, error) {
	headers, err := g.headersOf(c)
	if err != nil {
		return nil, err
	}
	p := &provider{key: c.Name, name: cmp.Or(strings.TrimSpace(c.DisplayName), c.Name), kind: c.Type, custom: true, enabled: c.Enabled, url: c.URL, extra: headers,
		protocol: nominatim{}}
	if c.Language != nil {
		p.language = *c.Language
	}
	if c.Type == "photon" {
		p.protocol = photon{}
	}
	return p, nil
}

// enabled returns the providers that can be used: the built-in ones first, then those of the administrators by name.
func (g *Geocoder) enabled(ctx context.Context, v settings.Values) ([]*provider, error) {
	var providers []*provider
	for _, b := range builtIn {
		p, err := g.builtInProvider(v, b)
		if err != nil {
			slog.Warn("geocoding provider credentials unreadable", "provider", b.key, "error", err)
			continue
		}
		if p.enabled {
			providers = append(providers, p)
		}
	}
	custom, err := store{g.db}.custom(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range custom {
		if c.Enabled {
			providers = append(providers, &provider{key: c.Name, name: c.DisplayName, kind: c.Type, custom: true, enabled: true, url: c.URL})
		}
	}
	return providers, nil
}

// complete turns what an answer has into candidates. Requested is the position that was asked for, or nil after a search.
// With all, addresses without a usable position are left out; without it, only the first address is wanted, and it may have
// the position of the request.
func (p *provider) complete(answers []found, requested *Position, all bool) ([]Candidate, error) {
	const most = 20
	candidates := []Candidate{}
	for _, f := range answers {
		at := requested
		if f.lat != nil && f.lon != nil {
			at = &Position{*f.lat, *f.lon}
		} else if all {
			continue
		}
		if at == nil || !valid(at.Lat, at.Lon) {
			if all {
				continue
			}
			return nil, failure{message: p.name + " has answered with an impossible position"}
		}
		name := f.name
		if f.unknown && requested != nil {
			name = "Address not found (" + javaDecimal(requested.Lon) + ", " + javaDecimal(requested.Lat) + ")"
		}
		candidates = append(candidates, Candidate{
			Address: Address{Provider: p.name, Name: name, City: optional(f.city), Country: optional(countryName(f.country)),
				ResultLatitude: new(geo.Round(at.Lat)), ResultLongitude: new(geo.Round(at.Lon)), Box: f.box},
			Category: optional(f.category), Description: optional(f.description),
		})
		if len(candidates) == most {
			break
		}
	}
	return candidates, nil
}

func valid(lat, lon float64) bool { return math.Abs(lat) <= 90 && math.Abs(lon) <= 180 }

// box returns nil when the edges are not those of a rectangle on the map.
func box(south, north, west, east float64) []float64 {
	if !valid(south, west) || !valid(north, east) || south >= north || west >= east {
		return nil
	}
	return []float64{west, south, east, north}
}

// javaDecimal writes a number as the Java backend does, because it is part of a stored name: 50.0 and not 50.
func javaDecimal(n float64) string {
	text := number(n)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

func number(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func optional(text string) *string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return &text
}

// position writes a coordinate for providers that want both numbers in one parameter.
func position(first, second float64) string { return fmt.Sprintf("%.6f,%.6f", first, second) }

// around returns a rectangle of some 40 km around a position, to prefer places there: south, west, north and east.
func around(p *Position) (south, west, north, east float64) {
	const reach = 0.35
	return max(-90, p.Lat-reach), max(-180, p.Lon-reach), min(90, p.Lat+reach), min(180, p.Lon+reach)
}

// nameWithStreet is like "Opera (Main Street 5)".
func nameWithStreet(name, street, number string) string {
	if number = strings.TrimSpace(number); number != "" {
		street += " " + number
	}
	switch {
	case strings.TrimSpace(name) == "":
		return street
	case strings.TrimSpace(street) == "":
		return name
	}
	return name + " (" + street + ")"
}

// photonLanguages are those Photon knows. It refuses requests with others.
var photonLanguages = []string{"de", "pl", "el", "en", "es", "fa", "fr", "it", "ja", "ko"}

func photonLanguage(p *provider) string {
	language := strings.ToLower(strings.TrimSpace(p.language))
	if language != "" && !slices.Contains(photonLanguages, language) {
		slog.Warn("Photon does not know this language, using none", "provider", p.name, "language", p.language, "known", photonLanguages)
		return ""
	}
	return language
}
