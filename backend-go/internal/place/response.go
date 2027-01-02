package place

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/favorite"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Details is a favorite or an address with the visits to it.
//
//openapi:schema PlaceDetailsDTO
type Details struct {
	Type             Kind              `json:"type" openapi:"as=string"`
	ID               int64             `json:"id"`
	LocationName     string            `json:"locationName"`
	CanEdit          bool              `json:"canEdit"`
	City             *string           `json:"city"`
	Country          *string           `json:"country"`
	ProviderName     *string           `json:"providerName"` // of an address
	Geometry         Geometry          `json:"geometry"`
	Statistics       PlaceStatistics   `json:"statistics"`
	RelatedFavorite  *RelatedFavorite  `json:"relatedFavorite"` // of an address without visits
	History          *favorite.History `json:"history,omitzero"`
	LocationTimezone *geonames.Zone    `json:"locationTimezone,omitzero"`
}

// Geometry has latitudes before longitudes in its lists.
//
//openapi:schema PlaceGeometryDTO
type Geometry struct {
	Type        string       `json:"type"` // point or area
	Latitude    float64      `json:"latitude"`
	Longitude   float64      `json:"longitude"`
	NorthEast   *[2]float64  `json:"northEast"`
	SouthWest   *[2]float64  `json:"southWest"`
	Coordinates placeOutline `json:"coordinates"` // the outline of an area
}

// Statistics has durations in seconds. Weeks, months and years are the last 7, 30 and 365 days.
type Statistics struct {
	TotalVisits     int64      `json:"totalVisits"`
	VisitsThisWeek  int64      `json:"visitsThisWeek"`
	VisitsThisMonth int64      `json:"visitsThisMonth"`
	VisitsThisYear  int64      `json:"visitsThisYear"`
	TotalDuration   int64      `json:"totalDuration"`
	AverageDuration int64      `json:"averageDuration"`
	MinDuration     int64      `json:"minDuration"`
	MaxDuration     int64      `json:"maxDuration"`
	FirstVisit      *time.Time `json:"firstVisit"`
	LastVisit       *time.Time `json:"lastVisit"`
}

//openapi:schema PlaceStatisticsDTO
type PlaceStatistics struct {
	Statistics
	VisitPatterns *Patterns `json:"visitPatterns"` // nil when there are too few visits
}

//openapi:schema LocationStatisticsDTO
type RegionStatistics struct {
	Statistics
	UniquePlaces          int64 `json:"uniquePlaces" openapi:"format=int32"`
	TotalDistanceTraveled int64 `json:"totalDistanceTraveled"` // always 0, as in Java
}

//openapi:schema FavoriteRelationDTO
type RelatedFavorite struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	DistanceMeters float64 `json:"distanceMeters"`
	Reason         string  `json:"reason"`
	TotalVisits    int64   `json:"totalVisits"`
}

//openapi:schema PlacePhotoSearchWindowDTO
type PhotoWindow struct {
	MinVisit        *time.Time `json:"minVisit"`
	MaxVisit        *time.Time `json:"maxVisit"`
	NearbyStayCount int64      `json:"nearbyStayCount"`
	RadiusMeters    float64    `json:"radiusMeters"`
}

//openapi:schema PlaceVisitDTO
type Visit struct {
	ID               int64          `json:"id"`
	Timestamp        time.Time      `json:"timestamp"`
	StayDuration     int64          `json:"stayDuration"`
	Latitude         float64        `json:"latitude"`
	Longitude        float64        `json:"longitude"`
	LocationName     string         `json:"locationName"`
	City             *string        `json:"city"` // only in lists of cities and countries
	LocationTimezone *geonames.Zone `json:"locationTimezone,omitzero" db:"-"`
}

// Region is a city or a country with the visits to it.
type Region struct {
	CityName    string           `json:"cityName,omitzero"`
	CountryName string           `json:"countryName,omitzero"`
	Country     *string          `json:"country,omitzero"` // of a city
	Geometry    Geometry         `json:"geometry"`         // the middle of all visits
	Statistics  RegionStatistics `json:"statistics"`
	Cities      *[]CityInCountry `json:"cities,omitzero"` // of a country
	TopPlaces   []TopPlace       `json:"topPlaces"`
}

//openapi:schema CitySummaryDTO
type CitySummary struct {
	CityName      string  `json:"cityName"`
	Country       *string `json:"country"`
	VisitCount    int64   `json:"visitCount"`
	TotalDuration int64   `json:"totalDuration"`
	UniquePlaces  int64   `json:"uniquePlaces" openapi:"format=int32"`
}

//openapi:schema CountrySummaryDTO
type CountrySummary struct {
	CountryName   string `json:"countryName"`
	VisitCount    int64  `json:"visitCount"`
	TotalDuration int64  `json:"totalDuration"`
	CityCount     int64  `json:"cityCount" openapi:"format=int32"`
	UniquePlaces  int64  `json:"uniquePlaces" openapi:"format=int32"`
}

//openapi:schema CityInCountryDTO
type CityInCountry struct {
	CityName      string  `json:"cityName"`
	VisitCount    int64   `json:"visitCount"`
	TotalDuration int64   `json:"totalDuration"`
	UniquePlaces  int64   `json:"uniquePlaces" openapi:"format=int32"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
}

//openapi:schema TopPlaceInLocationDTO
type TopPlace struct {
	Type          Kind    `json:"type" openapi:"as=string"`
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	VisitCount    int64   `json:"visitCount"`
	TotalDuration int64   `json:"totalDuration"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
}

// Match is what a search has found.
//
//openapi:schema LocationSearchResultDTO
type Match struct {
	Type        string     `json:"type"` // place, city or country
	Name        string     `json:"name"`
	Latitude    *float64   `json:"latitude"`
	Longitude   *float64   `json:"longitude"`
	DisplayName string     `json:"displayName"`
	Category    *Kind      `json:"category" openapi:"as=string"` // of a place: favorite or geocoding
	ID          *int64     `json:"id"`                           // of a place
	Country     *string    `json:"country"`
	VisitCount  int64      `json:"visitCount" openapi:"format=int32"`
	ValidFrom   *time.Time `json:"validFrom"`
	ValidUntil  *time.Time `json:"validUntil"`
}

//openapi:schema LocationAnalyticsMapPlaceDTO
type MapPlace struct {
	Type         Kind      `json:"type" openapi:"as=string"`
	ID           int64     `json:"id"`
	LocationName string    `json:"locationName"`
	VisitCount   int64     `json:"visitCount"`
	LastVisit    time.Time `json:"lastVisit"`
	Latitude     float64   `json:"latitude"` // the middle of all visits
	Longitude    float64   `json:"longitude"`
	City         *string   `json:"city"`
	Country      *string   `json:"country"`
}

//openapi:schema PageResponsePlaceVisitDTO
type visitPage struct {
	Items         []Visit `json:"items"`
	Page          int     `json:"page"`
	Size          int     `json:"size"`
	TotalElements int64   `json:"totalElements"`
	TotalPages    int64   `json:"totalPages" openapi:"format=int32"`
}

//openapi:schema CityDetailsDTO
type cityDetails struct {
	CityName   string           `json:"cityName,omitzero"`
	Country    *string          `json:"country,omitzero"`
	Geometry   Geometry         `json:"geometry"`
	Statistics RegionStatistics `json:"statistics"`
	TopPlaces  []TopPlace       `json:"topPlaces"`
}

//openapi:schema CountryDetailsDTO
type countryDetails struct {
	CountryName string           `json:"countryName,omitzero"`
	Geometry    Geometry         `json:"geometry"`
	Statistics  RegionStatistics `json:"statistics"`
	Cities      *[]CityInCountry `json:"cities,omitzero"`
	TopPlaces   []TopPlace       `json:"topPlaces"`
}

type placeOutline = web.JSON[*[][]float64]
