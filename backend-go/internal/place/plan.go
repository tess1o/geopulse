package place

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
)

// PlanPlace is a place that can become a stop of a planned trip.
//
//openapi:schema PlanSearchResultDto
type PlanPlace struct {
	SourceType     string     `json:"sourceType"` // favorite-point, favorite-area, geocoding or external-search
	Title          string     `json:"title"`
	Subtitle       *string    `json:"subtitle"`
	Latitude       float64    `json:"latitude"`
	Longitude      float64    `json:"longitude"`
	FavoriteID     *int64     `json:"favoriteId"`
	FavoriteType   *string    `json:"favoriteType"`
	GeocodingID    *int64     `json:"geocodingId"`
	ProviderName   *string    `json:"providerName"`
	ValidFrom      *time.Time `json:"validFrom"`
	ValidUntil     *time.Time `json:"validUntil"`
	FavoriteStatus *string    `json:"favoriteStatus"` // at the time of the visit
}

// PlanPlaces also tells why nothing came from the geocoding provider, which is not the same as that it has found nothing.
//
//openapi:schema PlanSearchResponseDto
type PlanPlaces struct {
	Results          []PlanPlace    `json:"results"`
	ExternalStatus   externalStatus `json:"externalStatus"` // OK, DISABLED or FAILED
	ExternalProvider string         `json:"externalProvider"`
	ExternalMessage  *string        `json:"externalMessage"`
}

const (
	usualPlanPlaces = 8
	mostPlanPlaces  = 20
	samePlaceMeters = 75
)

// SearchForPlan finds places by a part of their name: favorites first, then addresses the user knows, then what the geocoding provider finds. Near is where to
// look first, or nil. At is when the place will be visited; favorites that apply then come first.
func (s *Service) SearchForPlan(ctx context.Context, userID uuid.UUID, text string, near *geocode.Position, limit int, at time.Time) (*PlanPlaces, error) {
	limit = min(max(limit, 1), mostPlanPlaces)
	most := min(2*limit, mostPlanPlaces)
	found, err := store{s.db, userID}.forPlan(ctx, text, at, most)
	if err != nil {
		return nil, err
	}
	out := &PlanPlaces{Results: []PlanPlace{}, ExternalStatus: "OK"}
	if out.ExternalProvider, err = s.addresses.Primary(ctx); err != nil {
		return nil, err
	}
	candidates, err := s.addresses.Search(ctx, text, near, most)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.Warn("no places from the geocoding provider", "provider", out.ExternalProvider, "error", err)
		out.ExternalStatus, out.ExternalMessage = explainFailure(err)
	}
	for _, c := range candidates {
		if c.ResultLatitude == nil || c.ResultLongitude == nil {
			continue
		}
		found = append(found, PlanPlace{SourceType: "external-search", Title: c.Name, Subtitle: joined(c.City, c.Country, &c.Provider),
			Latitude: *c.ResultLatitude, Longitude: *c.ResultLongitude, ProviderName: &c.Provider})
	}
	for i := range found {
		p := &found[i]
		if p.Title = strings.TrimSpace(p.Title); p.Title == "" {
			p.Title = fmt.Sprintf("Planned place (%.5f, %.5f)", p.Latitude, p.Longitude)
		}
		if len(out.Results) < limit && !p.isIn(out.Results) {
			out.Results = append(out.Results, *p)
		}
	}
	return out, nil
}

func explainFailure(err error) (status externalStatus, message *string) {
	unusable, onPublicServer := geocode.Unusable(err)
	switch {
	case geocode.Paused(err):
		return "FAILED", new("The place search provider is temporarily unavailable (circuit open). Try again shortly.")
	case onPublicServer:
		return "DISABLED", new("Forward search is disabled on the public Nominatim host. Enable 'geocoding.nominatim.public-host-forward-search-enabled', " +
			"or configure a self-hosted or fallback provider in Admin → Settings → Geocoding.")
	case unusable:
		return "DISABLED", new("No geocoding provider is available for place search. Enable one in Admin → Settings → Geocoding (a fallback provider is recommended).")
	}
	return "FAILED", new("Could not reach the place search provider. Check the geocoding provider settings and connectivity.")
}

// isIn tells whether a place is already there: with the same name and close by. Two favorites are always two places, because they can be versions for different
// times.
func (p *PlanPlace) isIn(places []PlanPlace) bool {
	name := func(p *PlanPlace) string { return strings.ToLower(strings.Join(strings.Fields(p.Title), " ")) }
	for i := range places {
		other := &places[i]
		if p.FavoriteID != nil && other.FavoriteID != nil {
			continue
		}
		if name(p) == name(other) && geo.Distance(p.Latitude, p.Longitude, other.Latitude, other.Longitude) <= samePlaceMeters {
			return true
		}
	}
	return false
}

func joined(parts ...*string) *string {
	var given []string
	for _, part := range parts {
		if part != nil && strings.TrimSpace(*part) != "" {
			given = append(given, strings.TrimSpace(*part))
		}
	}
	if len(given) == 0 {
		return nil
	}
	return new(strings.Join(given, " • "))
}

// PlanSuggestion is what a coordinate could be called.
//
//openapi:schema PlanSuggestionDto
type PlanSuggestion struct {
	Title        *string `json:"title"`
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	SourceType   string  `json:"sourceType"` // favorite-point, favorite-area, geocoding or coordinates
	FavoriteID   *int64  `json:"favoriteId"`
	FavoriteType *string `json:"favoriteType"`
	GeocodingID  *int64  `json:"geocodingId"`
}

// Suggest names a coordinate like a stay there would be named.
func (s *Service) Suggest(ctx context.Context, userID uuid.UUID, lat, lon float64) (*PlanSuggestion, error) {
	suggestion := &PlanSuggestion{Latitude: lat, Longitude: lon, SourceType: "coordinates"}
	known, err := s.timeline.PlaceOf(ctx, userID, lat, lon, time.Now())
	switch {
	case err != nil:
		return nil, err
	case known.FavoriteID != 0:
		p, err := store{s.db, userID}.place(ctx, Where{Kind: Favorite, ID: known.FavoriteID})
		if err != nil || p == nil {
			return suggestion, err
		}
		kind := "point"
		if p.IsArea {
			kind = "area"
		}
		suggestion.Title, suggestion.SourceType, suggestion.FavoriteID, suggestion.FavoriteType = &p.Name, "favorite-"+kind, &known.FavoriteID, &kind
	case known.GeocodingID != 0: // else there is no address, or no provider that answers
		suggestion.Title, suggestion.SourceType, suggestion.GeocodingID = &known.Name, "geocoding", &known.GeocodingID
	}
	return suggestion, nil
}

//openapi:schema PlanSearchExternalStatus
type externalStatus string

const (
	externalOK       externalStatus = "OK"
	externalDisabled externalStatus = "DISABLED"
	externalFailed   externalStatus = "FAILED"
)
