// Package geonames has the cities and countries of geonames.org. They tell the time zone of a coordinate.
package geonames

import (
	"context"
	"math"
	"strings"
	"sync"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// Status tells whether there is a time zone, and why not.
//
//openapi:schema Status
type Status string

const (
	Resolved Status = "RESOLVED"
	TooFar   Status = "BEYOND_MAX_DISTANCE" // from every city, such as the open sea
	NoData   Status = "NO_GEONAMES_DATA"
	Invalid  Status = "INVALID_TIMEZONE" // GeoNames has a name nobody knows
)

//openapi:schema LocationTimezoneDTO
//openapi:about Local timezone of a location, resolved from the nearest GeoNames city.
type Zone struct {
	// IANA timezone id. Absent when the timezone could not be resolved; clients then fall back to the profile timezone.
	Timezone string `json:"timezone,omitzero" example:"Europe/Warsaw"`
	// Whether the timezone was resolved, and why not if it wasn't.
	Status Status `json:"status"`
	// Nearest GeoNames city the timezone was taken from.
	NearestCity string `json:"nearestCity,omitzero" example:"Przemy\u015bl"`
	// ISO 3166-1 alpha-2 country code of the nearest city.
	CountryCode string `json:"countryCode,omitzero" example:"PL"`
	// Approximate distance to the nearest city, in kilometers.
	DistanceKm *float64 `json:"distanceKm,omitzero" example:"12.4"`
}

// Zones finds the time zones of coordinates. Clients that want to show local times ask for them.
type Zones struct {
	store   store
	cfg     config.LocationZones
	metrics *metrics.Registry

	countries sync.Map // that were found, by time zone
}

func NewZones(db pg.DB, cfg config.LocationZones) *Zones { return &Zones{store: store{db}, cfg: cfg} }

func (z *Zones) Measure(m *metrics.Registry) { z.metrics = m }

// Enabled tells whether an administrator wants location times at all.
func (z *Zones) Enabled() bool { return z.cfg.Enabled }

// Available tells whether there are cities to find time zones with.
func (z *Zones) Available(ctx context.Context) (bool, error) {
	if !z.cfg.Enabled {
		return false, nil
	}
	return z.store.hasCities(ctx)
}

// At returns the zone of each coordinate, or nil when this is switched off.
func (z *Zones) At(ctx context.Context, lats, lons []float64) ([]*Zone, error) {
	zones := make([]*Zone, len(lats))
	if !z.cfg.Enabled || len(lats) == 0 {
		return zones, nil
	}
	start := z.metrics.Start()
	cities, err := z.store.nearest(ctx, lats, lons)
	z.metrics.Since("geopulse_timezone_location_lookup_duration_seconds", start, "source", "location")
	if err != nil {
		return nil, err
	}
	for i := range cities {
		zones[i] = z.of(&cities[i])
	}
	if z.metrics != nil {
		counts := map[Status]int64{}
		for _, found := range zones {
			if found != nil && found.Status != Resolved {
				counts[found.Status]++
			}
		}
		for reason, count := range counts {
			z.metrics.Add("geopulse_timezone_location_unresolved_total", count, "source", "location", "reason", string(reason))
		}
	}
	return zones, nil
}

func (z *Zones) of(c *nearest) *Zone {
	if c.Name == nil {
		return &Zone{Status: NoData}
	}
	found := &Zone{NearestCity: *c.Name, CountryCode: strings.TrimSpace(c.CountryCode), DistanceKm: new(math.Round(c.Distance/100) / 10)}
	name := strings.TrimSpace(c.Timezone)
	switch _, err := zone.Load(name); {
	case c.Distance > z.cfg.MaxDistanceKm*1000:
		found.Status = TooFar
	case err != nil:
		found.Status = Invalid
	default:
		found.Status, found.Timezone = Resolved, name
	}
	return found
}

// Country returns the code of the country that has most cities in a time zone, or "". It tells places abroad from those at
// home.
func (z *Zones) Country(ctx context.Context, timezone string) (string, error) {
	timezone = strings.TrimSpace(timezone)
	if known, ok := z.countries.Load(timezone); ok {
		return known.(string), nil
	}
	names := []string{timezone}
	switch timezone { // was renamed; users and GeoNames may have either
	case "Europe/Kyiv":
		names = append(names, "Europe/Kiev")
	case "Europe/Kiev":
		names = append(names, "Europe/Kyiv")
	}
	code, err := z.store.country(ctx, names)
	if err == nil && code != "" { // the cities may only be on their way
		z.countries.Store(timezone, code)
	}
	return code, err
}

// NearestCity names the city near a position and its country, or returns "" when there is none within so many meters.
func (z *Zones) NearestCity(ctx context.Context, lat, lon, within float64) (city, country string, err error) {
	return z.store.city(ctx, lat, lon, within)
}
