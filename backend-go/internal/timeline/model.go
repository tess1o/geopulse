package timeline

import (
	"encoding/json/jsontext"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geonames"
)

// Timeline is the response of GET /timeline. The store fills Stay, Trip and DataGap by matching column names to field
// names (stay_duration goes to StayDuration), so a new column needs only a field here and the column in the query.
type Timeline struct {
	UserID        uuid.UUID  `json:"userId"`
	Stays         []Stay     `json:"stays"`
	Trips         []Trip     `json:"trips"`
	DataGaps      []DataGap  `json:"dataGaps"`
	LastUpdated   *time.Time `json:"lastUpdated"`
	StaysCount    int        `json:"staysCount"`
	TripsCount    int        `json:"tripsCount"`
	DataGapsCount int        `json:"dataGapsCount"`
}

type Stay struct {
	ID               int64          `json:"id"`
	Timestamp        time.Time      `json:"timestamp"`
	FavoriteID       *int64         `json:"favoriteId"`
	GeocodingID      *int64         `json:"geocodingId"`
	LocationName     string         `json:"locationName"`
	VisitName        *string        `json:"visitName"`
	ActiveEditCount  int            `json:"activeEditCount"`
	City             *string        `json:"city"`
	Country          *string        `json:"country"`
	Explanation      *reasons       `json:"explanation,omitzero"`
	StayDuration     int64          `json:"stayDuration"` // seconds
	Latitude         float64        `json:"latitude"`
	Longitude        float64        `json:"longitude"`
	LocationTimezone *geonames.Zone `json:"locationTimezone,omitzero" db:"-"`
}

type Trip struct {
	ID                    int64          `json:"id"`
	Timestamp             time.Time      `json:"timestamp"`
	Latitude              float64        `json:"latitude"`
	Longitude             float64        `json:"longitude"`
	EndLatitude           float64        `json:"endLatitude"`
	EndLongitude          float64        `json:"endLongitude"`
	TripDuration          int64          `json:"tripDuration"` // seconds
	DistanceMeters        int64          `json:"distanceMeters"`
	ManualRoute           jsontext.Value `json:"manualRoute"`
	MovementType          *string        `json:"movementType"`
	MovementTypeSource    string         `json:"movementTypeSource"`
	ActiveEditCount       int            `json:"activeEditCount"`
	Explanation           *reasons       `json:"explanation,omitzero"`
	Path                  *struct{}      `json:"path" db:"-"` // always null: the map loads GPS points separately
	StartLocationTimezone *geonames.Zone `json:"startLocationTimezone,omitzero" db:"-"`
	EndLocationTimezone   *geonames.Zone `json:"endLocationTimezone,omitzero" db:"-"`
}

type DataGap struct {
	ID                    int64          `json:"id"`
	StartTime             time.Time      `json:"startTime"`
	EndTime               time.Time      `json:"endTime"`
	DurationSeconds       int64          `json:"durationSeconds" db:"-"`
	DurationMinutes       int64          `json:"durationMinutes" db:"-"`
	Ongoing               bool           `json:"ongoing"`
	ActiveEditCount       int            `json:"activeEditCount"`
	LikelyPlaceName       *string        `json:"likelyPlaceName,omitzero"`
	Explanation           *reasons       `json:"explanation,omitzero"`
	StartLocationTimezone *geonames.Zone `json:"startLocationTimezone,omitzero" db:"-"`
	EndLocationTimezone   *geonames.Zone `json:"endLocationTimezone,omitzero" db:"-"`
}

type Count struct {
	Stays      int64 `json:"stays"`
	Trips      int64 `json:"trips"`
	DataGaps   int64 `json:"dataGaps"`
	TotalItems int64 `json:"totalItems"`
	Limit      int   `json:"limit"`
}
