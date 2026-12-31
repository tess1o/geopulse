package search

import "time"

type Capabilities struct {
	Weather         bool `json:"weather"`
	Photos          bool `json:"photos"`
	PhotoTextSearch bool `json:"photoTextSearch"`
}

// Result is a page of days, the latest first.
type Result struct {
	Query       *Query  `json:"query"`
	Timezone    string  `json:"timezone"`
	Days        []Day   `json:"days"`
	NextCursor  string  `json:"nextCursor,omitzero"`
	Sources     Sources `json:"sourceStatus"`
	Complete    bool    `json:"complete"`    // false when Immich was too slow for the whole page
	Approximate bool    `json:"approximate"` // the photos are those that fit best, not all
	RetryCursor string  `json:"retryCursor,omitzero"`
	LimitDay    *date   `json:"sourceLimitDay,omitzero"` // the day with too many photos to tell
}

type Sources struct {
	Weather weatherStatus `json:"weather"`
	Photos  photoStatus   `json:"photos"`
}

type weatherStatus string

const (
	weatherOK       weatherStatus = "OK"
	weatherDisabled weatherStatus = "DISABLED"
)

type photoStatus string

const (
	photosOK          photoStatus = "OK"
	notConfigured     photoStatus = "NOT_CONFIGURED"
	unavailable       photoStatus = "UNAVAILABLE"
	authFailed        photoStatus = "AUTH_FAILED"
	smartNotAvailable photoStatus = "SMART_SEARCH_UNAVAILABLE"
	sourceLimit       photoStatus = "SOURCE_LIMIT"
)

type Day struct {
	Date     date          `json:"date"`
	Start    time.Time     `json:"startUtc"`
	End      time.Time     `json:"endUtc"`
	Counts   Counts        `json:"counts"`
	Evidence []Evidence    `json:"evidence"`
	HasMore  map[kind]bool `json:"hasMore"`
}

type Counts struct {
	Stays  int64 `json:"stays"`
	Trips  int64 `json:"trips"`
	Notes  int64 `json:"notes"`
	Photos *int  `json:"photos,omitzero"` // nil when Immich did not tell
}

type kind string

const (
	aStay   kind = "STAY"
	aTrip   kind = "TRIP"
	aNote   kind = "NOTE"
	aLabel  kind = "LABEL"
	aSample kind = "WEATHER"
	aPhoto  kind = "PHOTO"
)

// Evidence is something that happened on a day. Matched names the parts of the query it fits.
type Evidence struct {
	Kind      kind       `json:"kind"`
	ID        *int64     `json:"id,omitzero"`
	AssetID   string     `json:"assetId,omitzero"`
	Matched   []string   `json:"matched"`
	Start     time.Time  `json:"startUtc"`
	End       *time.Time `json:"endUtc,omitzero"`
	Title     *string    `json:"title,omitzero"`
	Snippet   *string    `json:"snippet,omitzero"`
	Latitude  *float64   `json:"latitude,omitzero"`
	Longitude *float64   `json:"longitude,omitzero"`
	Metrics   *Metrics   `json:"metrics,omitzero"`
}

// Metrics are of the whole stay or trip, except the clipped duration, which is the part on this day.
type Metrics struct {
	Seconds        *int64   `json:"durationSeconds,omitzero"`
	ClippedSeconds *int64   `json:"clippedDurationSeconds,omitzero"`
	Meters         *int64   `json:"distanceMeters,omitzero"`
	Temperature    *float64 `json:"temperatureC,omitzero"`
	Rain           *float64 `json:"rain,omitzero"`
	Snowfall       *float64 `json:"snowfall,omitzero"`
	WeatherCode    *int     `json:"weatherCode,omitzero"`
}
