package geonames

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func Routes(r *web.Router, zones *Zones) {
	r.User("GET /location-timezones/status", zones.status)
}

func (z *Zones) status(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	ctx := r.Context()
	available, err := z.Available(ctx)
	if err != nil {
		return err
	}
	response := struct {
		Enabled            bool   `json:"enabled"`
		Available          bool   `json:"available"`
		ProfileCountryCode string `json:"profileCountryCode,omitzero"`
	}{Enabled: z.Enabled(), Available: available}
	if available {
		name, err := z.store.profileTimezone(ctx, userID)
		if err != nil {
			return err
		}
		if response.ProfileCountryCode, err = z.Country(ctx, name); err != nil {
			return err
		}
	}
	return web.WriteJSON(w, response)
}
