package timeline

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
)

const lookupRadius = 100
const lookupBoundary = 15
const lookupLimit = 5

//openapi:schema LocationLookupResponseDTO
type lookupResponse struct {
	Latitude         float64          `json:"latitude"`
	Longitude        float64          `json:"longitude"`
	MatchRadius      int              `json:"matchRadiusMeters"`
	FavoriteMatches  []lookupFavorite `json:"favoriteMatches"`
	VisitMatches     []*lookupMatch   `json:"visitMatches"`
	NearestStays     []lookupVisit    `json:"nearestStays"`
	LocationTimezone *geonames.Zone   `json:"locationTimezone,omitzero"`
}

//openapi:schema LocationLookupFavoriteDTO
type lookupFavorite struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Latitude  float64    `json:"latitude"`
	Longitude float64    `json:"longitude"`
	Type      string     `json:"type"`
	Relation  string     `json:"relation"`
	Distance  float64    `json:"distanceMeters"`
	From      *time.Time `json:"validFrom"`
	Until     *time.Time `json:"validUntil"`
	HistoryID uuid.UUID  `json:"historyId"`
}

//openapi:schema LocationLookupVisitDTO
type lookupVisit struct {
	ID           int64     `json:"id"`
	Timestamp    time.Time `json:"timestamp"`
	StayDuration int64     `json:"stayDuration"`
	Latitude     float64   `json:"latitude"`
	Longitude    float64   `json:"longitude"`
	LocationName string    `json:"locationName"`
	Distance     float64   `json:"distanceMeters"`
	FavoriteID   *int64    `json:"favoriteId"`
	GeocodingID  *int64    `json:"geocodingId"`
	AreaID       *int64    `json:"-"`
	FavoriteName *string   `json:"-"`
}

//openapi:schema LocationLookupMatchDTO
type lookupMatch struct {
	SourceType  string        `json:"sourceType"`
	FavoriteID  *int64        `json:"favoriteId"`
	GeocodingID *int64        `json:"geocodingId"`
	Name        string        `json:"name"`
	MatchReason string        `json:"matchReason"`
	Distance    float64       `json:"nearestDistanceMeters"`
	VisitCount  int           `json:"visitCount" openapi:"format=int64"`
	FirstVisit  time.Time     `json:"firstVisit"`
	LastVisit   time.Time     `json:"lastVisit"`
	Visits      []lookupVisit `json:"visits"`
}

func (h *Handler) locate(ctx context.Context, userID uuid.UUID, lat, lon float64, includeZone bool) (*lookupResponse, error) {
	queryLat, queryLon := geo.Round(lat), geo.Round(lon)
	favorites, err := h.store.lookupFavorites(ctx, userID, queryLat, queryLon)
	if err != nil {
		return nil, err
	}
	for i := range favorites {
		f := &favorites[i]
		if f.Type == "point" {
			f.Distance = geo.Distance(lat, lon, f.Latitude, f.Longitude)
		}
	}
	visits, err := h.store.lookupVisits(ctx, userID, queryLat, queryLon)
	if err != nil {
		return nil, err
	}
	out := &lookupResponse{Latitude: lat, Longitude: lon, MatchRadius: lookupRadius,
		FavoriteMatches: favorites, VisitMatches: groupVisits(visits), NearestStays: []lookupVisit{}}
	if len(visits) == 0 {
		if out.NearestStays, err = h.store.nearestVisits(ctx, userID, queryLat, queryLon); err != nil {
			return nil, err
		}
	}
	if includeZone {
		zones, err := h.zones.At(ctx, []float64{lat}, []float64{lon})
		if err != nil {
			return nil, err
		}
		out.LocationTimezone = zones[0]
	}
	return out, nil
}

func groupVisits(visits []lookupVisit) []*lookupMatch {
	type key struct {
		source string
		id     int64
	}
	matches := []*lookupMatch{}
	byPlace := map[key]*lookupMatch{}
	for _, visit := range visits {
		favorite, geocoding := visit.FavoriteID, visit.GeocodingID
		reason, name := "Nearby recorded stay", visit.LocationName
		if visit.AreaID != nil {
			favorite, geocoding, reason = visit.AreaID, nil, "Inside favorite area"
		}
		place := key{"stay", visit.ID}
		if favorite != nil {
			place = key{"favorite", *favorite}
			if visit.FavoriteName != nil {
				name = *visit.FavoriteName
			}
		} else if geocoding != nil {
			place = key{"geocoding", *geocoding}
		}
		match := byPlace[place]
		if match == nil {
			match = &lookupMatch{SourceType: place.source, FavoriteID: favorite, GeocodingID: geocoding, Name: name,
				MatchReason: reason, Distance: visit.Distance, FirstVisit: visit.Timestamp, LastVisit: visit.Timestamp}
			matches = append(matches, match)
			byPlace[place] = match
		}
		match.VisitCount++
		if visit.Timestamp.Before(match.FirstVisit) {
			match.FirstVisit = visit.Timestamp
		}
		if visit.Timestamp.After(match.LastVisit) {
			match.LastVisit = visit.Timestamp
		}
		match.Visits = append(match.Visits, visit)
		slices.SortStableFunc(match.Visits, func(a, b lookupVisit) int { return b.Timestamp.Compare(a.Timestamp) })
		match.Visits = match.Visits[:min(len(match.Visits), lookupLimit)]
	}
	return matches
}
