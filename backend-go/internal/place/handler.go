package place

import (
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, places := handler{service}, r.API("Places")
	plans, analytics := r.API("Trip Planning"), r.API("Location Analytics")
	places.User("GET /places/{type}/{id}", "PlaceDetailsResource_getPlaceDetails", h.details)
	places.User("PUT /places/{type}/{id}", "PlaceDetailsResource_updatePlaceName", h.rename)
	places.User("GET /places/{type}/{id}/photo-search-window", "PlaceDetailsResource_getPlacePhotoSearchWindow", h.photoWindow, web.Internal)
	places.User("GET /places/{type}/{id}/visits", "PlaceDetailsResource_getPlaceVisits", h.placeVisits)
	places.User("GET /places/{type}/{id}/visits/export", "PlaceDetailsResource_exportPlaceVisits", h.placeExport, web.SendsText("text/csv"))
	plans.User("GET /trip-planning/searches", "PlanSearchResource_search", h.searchForPlan)
	plans.User("GET /trip-planning/suggestions", "PlanSuggestionResource_getPlanSuggestion", h.suggest, web.Internal)
	analytics.User("GET /location-analytics/search", "LocationAnalyticsResource_search", h.search)
	analytics.User("GET /location-analytics/map/places", "LocationAnalyticsResource_getMapPlaces", h.mapPlaces)
	analytics.User("GET /location-analytics/cities", "LocationAnalyticsResource_getCities", h.cities)
	analytics.User("GET /location-analytics/cities/{name}", "LocationAnalyticsResource_getCityDetails", h.city)
	analytics.User("GET /location-analytics/cities/{name}/visits", "LocationAnalyticsResource_getCityVisits", h.cityVisits)
	analytics.User("GET /location-analytics/cities/{name}/visits/export", "LocationAnalyticsResource_exportCityVisits", h.cityExport, web.SendsText("text/csv"))
	analytics.User("GET /location-analytics/countries", "LocationAnalyticsResource_getCountries", h.countries)
	analytics.User("GET /location-analytics/countries/{name}", "LocationAnalyticsResource_getCountryDetails", h.country)
	analytics.User("GET /location-analytics/countries/{name}/cities", "LocationAnalyticsResource_getCitiesInCountry", h.citiesIn)
	analytics.User("GET /location-analytics/countries/{name}/visits", "LocationAnalyticsResource_getCountryVisits", h.countryVisits)
	analytics.User("GET /location-analytics/countries/{name}/visits/export", "LocationAnalyticsResource_exportCountryVisits", h.countryExport, web.SendsText("text/csv"))
}

// Get place details
//
// Returns a place with its name, coordinates or area, and visit statistics such as the number of visits, total and average time spent, and first and
// last visit.
func (h handler) details(r *http.Request, userID uuid.UUID, q detailsRequest) (*Details, error) {
	return h.Details(r.Context(), userID, q.where(), q.IncludeZones)
}

// Rename a place
//
// Renames one version of a favorite place, keeping its city, country, location and period. Every visit named after this version gets the new name.
// Reverse-geocoded locations cannot be renamed here; edit them with `PUT /api/v1/geocoding/{id}`.
//
//openapi:answer Place name updated
func (h handler) rename(r *http.Request, userID uuid.UUID, q renamePlaceRequest) (web.None, error) {
	return web.None{}, h.Rename(r.Context(), userID, q.where(), strings.TrimSpace(q.Body.Name), q.Body.ExpectedRevision)
}

// Get the photo search window of a place
//
// Returns the earliest and latest visit times of stays at or near a place, and how many stays matched. Used to search Immich for photos taken there.
func (h handler) photoWindow(r *http.Request, userID uuid.UUID, q photoRequest) (*PhotoWindow, error) {
	return h.PhotoWindow(r.Context(), userID, q.where(), q.Radius)
}

// List visits to a place
//
// Returns the stays at a place one page at a time.
func (h handler) placeVisits(r *http.Request, userID uuid.UUID, q placeVisitsRequest) (visitPage, error) {
	return h.visits(r, userID, q.where(), q.visitRequest)
}

// List visits in a city
//
// Returns the stays in a city one page at a time.
func (h handler) cityVisits(r *http.Request, userID uuid.UUID, q cityVisitsRequest) (visitPage, error) {
	return h.visits(r, userID, Where{Kind: City, Name: q.Name}, q.visitRequest)
}

// List visits in a country
//
// Returns the stays in a country one page at a time.
func (h handler) countryVisits(r *http.Request, userID uuid.UUID, q countryVisitsRequest) (visitPage, error) {
	return h.visits(r, userID, Where{Kind: Country, Name: q.Name}, q.visitRequest)
}

func (h handler) visits(r *http.Request, userID uuid.UUID, where Where, q visitRequest) (visitPage, error) {
	page := Page{Number: q.Page, Size: q.Size, SortBy: q.SortBy, Ascending: strings.EqualFold(q.Direction, "asc")}
	visits, total, err := h.Visits(r.Context(), userID, where, &page, q.IncludeZones)
	if err != nil {
		return visitPage{}, err
	}
	return visitPage{visits, page.Number, page.Size, total, (total + int64(page.Size) - 1) / int64(page.Size)}, nil
}

// Export visits to a place as CSV
//
// Downloads all stays at a place as a CSV file with location, start and end time, duration, and day of week.
//
//openapi:answer Place visits CSV export
func (h handler) placeExport(r *http.Request, userID uuid.UUID, q placeExportRequest) (web.Raw, error) {
	return h.export(r, userID, q.where(), q.visitOrder)
}

// Export visits in a city as CSV
//
// Downloads all stays in a city as a CSV file with location, start and end time, duration, and day of week.
//
//openapi:answer City visits CSV export
func (h handler) cityExport(r *http.Request, userID uuid.UUID, q cityExportRequest) (web.Raw, error) {
	return h.export(r, userID, Where{Kind: City, Name: q.Name}, q.visitOrder)
}

// Export visits in a country as CSV
//
// Downloads all stays in a country as a CSV file with location, start and end time, duration, and day of week.
//
//openapi:answer Country visits CSV export
func (h handler) countryExport(r *http.Request, userID uuid.UUID, q countryExportRequest) (web.Raw, error) {
	return h.export(r, userID, Where{Kind: Country, Name: q.Name}, q.visitOrder)
}

func (h handler) export(r *http.Request, userID uuid.UUID, where Where, q visitOrder) (web.Raw, error) {
	file, err := h.Export(web.WithoutTimeout(r), userID, where, q.SortBy, strings.EqualFold(q.Direction, "asc"))
	if err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter) error {
		return web.WriteFile(w, file.Name, "text/csv; charset=utf-8", file.Write)
	}, nil
}

// Get city details
//
// Returns statistics for a city: visits, time spent, first and last visit, and the most visited places in it.
func (h handler) city(r *http.Request, userID uuid.UUID, q cityRequest) (*cityDetails, error) {
	region, err := h.Region(r.Context(), userID, Where{Kind: City, Name: q.Name})
	if err != nil {
		return nil, err
	}
	return &cityDetails{region.CityName, region.Country, region.Geometry, region.Statistics, region.TopPlaces}, nil
}

// Get country details
//
// Returns statistics for a country: visits, time spent, first and last visit, and the cities visited in it.
func (h handler) country(r *http.Request, userID uuid.UUID, q countryRequest) (*countryDetails, error) {
	region, err := h.Region(r.Context(), userID, Where{Kind: Country, Name: q.Name})
	if err != nil {
		return nil, err
	}
	return &countryDetails{region.CountryName, region.Geometry, region.Statistics, region.Cities, region.TopPlaces}, nil
}

// List visited cities
//
// Returns every city the signed-in user has stayed in, with visit counts and time spent.
func (h handler) cities(r *http.Request, userID uuid.UUID, _ web.None) ([]CitySummary, error) {
	return store{h.db, userID}.cities(r.Context())
}

// List visited countries
//
// Returns every country the signed-in user has stayed in, with visit counts, time spent, and number of cities.
func (h handler) countries(r *http.Request, userID uuid.UUID, _ web.None) ([]CountrySummary, error) {
	return store{h.db, userID}.countries(r.Context())
}

// List cities in a country
//
// Returns the cities the signed-in user has visited in a country, with visit counts and time spent.
func (h handler) citiesIn(r *http.Request, userID uuid.UUID, q countryRequest) (*[]CityInCountry, error) {
	country, err := h.Region(r.Context(), userID, Where{Kind: Country, Name: q.Name})
	if err != nil {
		return nil, err
	}
	return country.Cities, nil
}

// Search visited locations
//
// Searches the places, cities, and countries the signed-in user has visited by name.
func (h handler) search(r *http.Request, userID uuid.UUID, q searchRequest) ([]Match, error) {
	text, at, err := q.search()
	if err != nil {
		return nil, err
	}
	return h.Search(r.Context(), userID, text, q.Type, at)
}

// Get visited places for the map
//
// Returns visited places with their visit counts for drawing on a map, optionally limited to a time range and a map viewport. The viewport needs all
// four bounds.
func (h handler) mapPlaces(r *http.Request, userID uuid.UUID, q mapRequest) ([]MapPlace, error) {
	filter, err := q.filter()
	if err != nil {
		return nil, err
	}
	return h.MapPlaces(r.Context(), userID, filter)
}

// Search places to plan
//
// Searches by name for places to add to a trip plan: the user's favorites, previously geocoded locations, and results from the external geocoding
// provider. Pass coordinates to prefer results near them. The response says whether the external search worked, so a provider problem is not mistaken
// for no results.
func (h handler) searchForPlan(r *http.Request, userID uuid.UUID, q planSearchRequest) (*PlanPlaces, error) {
	text, limit := strings.TrimSpace(q.Text), usualPlanPlaces
	if q.Limit != nil {
		limit = *q.Limit
	}
	near, err := readPosition(q.Lat, q.Lon)
	switch {
	case tooShort(text):
		return nil, errPlanSearch("q must be at least 2 characters").With(map[string]any{"minLength": minSearch})
	case q.positionErr != nil:
		return nil, q.positionErr
	case err != nil:
		return nil, err
	}
	at, err := optionalInstant(q.At)
	if err != nil {
		return nil, errPlanSearch("at must be an ISO-8601 instant")
	}
	if at == nil {
		at = new(time.Now())
	}
	return h.SearchForPlan(r.Context(), userID, text, near, limit, *at)
}

// Suggest a plan item for a point
//
// Suggests a title for a plan item at a map point: the name of a favorite at that point if there is one, otherwise the reverse-geocoded address.
func (h handler) suggest(r *http.Request, userID uuid.UUID, q suggestRequest) (*PlanSuggestion, error) {
	at, err := readPosition(q.Lat, q.Lon)
	if err != nil {
		return nil, err
	}
	if at == nil {
		return nil, errPlanSearch("lat and lon are required")
	}
	return h.Suggest(r.Context(), userID, at.Lat, at.Lon)
}
