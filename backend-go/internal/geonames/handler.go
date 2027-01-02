package geonames

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, zones *Zones) {
	api := r.API("Geocoding")
	api.User("GET /location-timezones/status", "LocationTimezoneResource_getStatus", zones.status, web.Internal)
}

//openapi:schema LocationTimezoneStatusDTO
//openapi:about Whether location-local times are available on this server.
type timezoneStatus struct {
	// The feature is enabled on this server (`geopulse.timezone.location.enabled`).
	Enabled bool `json:"enabled"`
	// Enabled, and GeoNames cities are loaded so timezones can be resolved.
	Available bool `json:"available"`
	// ISO 3166-1 alpha-2 country of your profile timezone, used to tell places abroad from home. Absent when it can't be determined (for example a UTC
	// profile timezone).
	ProfileCountryCode string `json:"profileCountryCode,omitzero" example:"UA"`
}

// Get location timezone availability
//
// Whether this server can show times in the local timezone of each location: the feature is enabled and GeoNames cities are loaded.
func (z *Zones) status(r *http.Request, userID uuid.UUID, _ web.None) (response timezoneStatus, err error) {
	ctx := r.Context()
	available, err := z.Available(ctx)
	if err != nil {
		return response, err
	}
	response.Enabled, response.Available = z.Enabled(), available
	if available {
		name, err := z.store.profileTimezone(ctx, userID)
		if err != nil {
			return response, err
		}
		if response.ProfileCountryCode, err = z.Country(ctx, name); err != nil {
			return response, err
		}
	}
	return response, nil
}
