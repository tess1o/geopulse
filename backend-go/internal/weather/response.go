package weather

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type Status struct {
	Enabled        bool   `json:"enabled"`
	Configured     bool   `json:"configured"`
	Provider       string `json:"provider"`
	AttributionURL string `json:"attributionUrl"`
}

type Sample struct {
	ID                  int64     `json:"id"`
	Provider            string    `json:"provider"`
	Source              string    `json:"source"`
	Latitude            float64   `json:"latitude"`
	Longitude           float64   `json:"longitude"`
	ObservedAt          time.Time `json:"observedAt"`
	FetchedAt           time.Time `json:"fetchedAt"`
	WeatherCode         *int      `json:"weatherCode"`
	Temperature         pg.Float  `json:"temperature"`
	ApparentTemperature pg.Float  `json:"apparentTemperature"`
	Humidity            pg.Float  `json:"humidity"`
	Precipitation       pg.Float  `json:"precipitation"`
	Rain                pg.Float  `json:"rain"`
	Snowfall            pg.Float  `json:"snowfall"`
	CloudCover          pg.Float  `json:"cloudCover"`
	WindSpeed           pg.Float  `json:"windSpeed"`
	WindGust            pg.Float  `json:"windGust"`
	WindDirection       pg.Float  `json:"windDirection"`
	Pressure            pg.Float  `json:"pressure"`
}

type sampleList struct {
	Status
	Units   map[string]string `json:"units"`
	Samples []Sample          `json:"samples"`
}

var units = map[string]string{
	"temperature": "°C", "apparentTemperature": "°C", "humidity": "%", "precipitation": "mm", "rain": "mm",
	"snowfall": "cm", "cloudCover": "%", "windSpeed": "km/h", "windGust": "km/h", "windDirection": "°", "pressure": "hPa",
}

// report is what administrators see.
type report struct {
	Enabled         bool             `json:"enabled"`
	Configured      bool             `json:"configured"`
	Provider        string           `json:"provider"`
	DailyLimit      int              `json:"dailyRequestLimit"`
	Reserve         int              `json:"ongoingReserve"`
	Used            int              `json:"requestsUsedToday"`
	Remaining       int              `json:"requestsRemainingToday"`
	Targets         map[string]int64 `json:"targetsByStatus"`
	Claimable       int64            `json:"claimablePendingTargets"`
	Blocked         *string          `json:"fetchBlockedReason"`
	Oldest          *time.Time       `json:"oldestPendingTargetAt"`
	Newest          *time.Time       `json:"newestPendingTargetAt"`
	Reconciliation  ranges           `json:"reconciliation"`
	Processing      processing       `json:"processing"`
	LastCompletedAt *time.Time       `json:"lastCompletedAt"`
	Health          *health.State    `json:"providerHealth"`
}

type ranges struct {
	Pending         int64      `json:"pendingUserRanges"`
	Eligible        int64      `json:"eligibleUserRanges"`
	OldestStart     *time.Time `json:"oldestRangeStart"`
	OldestCursor    *time.Time `json:"oldestCursorAt"`
	NewestEnd       *time.Time `json:"newestRangeEnd"`
	EligibleThrough time.Time  `json:"eligibleThrough"`
}

type processing struct {
	Running   bool       `json:"running"`
	Waiting   int        `json:"waitingWorkers"`
	Phase     string     `json:"phase"`
	Trigger   *string    `json:"trigger"`
	Reason    *string    `json:"reason"`
	StartedAt *time.Time `json:"startedAt"`
}

type accepted struct {
	Accepted       bool  `json:"accepted"`
	AlreadyRunning bool  `json:"alreadyRunning"`
	Queued         int64 `json:"queuedUserRanges"`
}
