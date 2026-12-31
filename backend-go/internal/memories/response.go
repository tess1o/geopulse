package memories

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
)

type editionResponse struct {
	Date        day       `json:"editionDate"`
	Current     bool      `json:"current"`
	Next        day       `json:"nextEditionDate"`
	History     *day      `json:"historyStart"`
	GeneratedAt time.Time `json:"generatedAt"`
	Hidden      int       `json:"hiddenCount"`
	Cards       []card    `json:"cards"`
}

type card struct {
	Key          string       `json:"key"`
	Type         string       `json:"type"`    // PAST_WEEK, FIRST_VISIT, ANNIVERSARY or REDISCOVER
	Subject      string       `json:"subject"` // see subjects
	YearsAgo     int          `json:"yearsAgo"`
	StartsInWeek bool         `json:"startsInWeek"`
	First        day          `json:"localStart"`
	Last         day          `json:"localEnd"`
	Timezone     string       `json:"timezone"`
	ZoneUnknown  bool         `json:"timezoneFallback"`
	Headline     string       `json:"headline,omitzero"`
	Address      string       `json:"addressLine,omitzero"`
	Lead         bool         `json:"lead"`
	Facts        facts        `json:"facts"`
	Note         *noteText    `json:"note,omitzero"`
	Badges       []badge      `json:"badges,omitzero"`
	Photos       *window      `json:"photoWindow,omitzero"`
	Action       action       `json:"action"`
	HideTargets  []hideTarget `json:"hideTargets"`

	latest *candidate // the note
}

type facts struct {
	Nights     *int     `json:"nights,omitzero"`
	AtLeast    *bool    `json:"nightsAtLeast,omitzero"`
	Km         *int64   `json:"distanceKm,omitzero"`
	KmFromHome *int64   `json:"distanceFromHomeKm,omitzero"`
	Places     []string `json:"places,omitempty"`
	Movement   string   `json:"movementType,omitzero"`
	Minutes    *int64   `json:"durationMinutes,omitzero"`
	VisitDays  *int     `json:"visitDays,omitzero"`
	FirstVisit *day     `json:"firstVisit,omitzero"`
	LastVisit  *day     `json:"lastVisit,omitzero"`
	City       string   `json:"city,omitzero"`
	Country    string   `json:"country,omitzero"`
	PlaceCount *int     `json:"placeCount,omitzero"`
	Longest    *visit   `json:"longestVisit,omitzero"`
}

type visit struct {
	Name    string `json:"name"`
	Minutes int64  `json:"durationMinutes"`
	Date    day    `json:"date"`
}

type noteText struct {
	ID      int64  `json:"id"`
	Title   string `json:"title,omitzero"`
	Snippet string `json:"snippet,omitzero"`
}

type badge struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// action is where a click leads.
type action struct {
	Type      string     `json:"type"` // TIMELINE, TRIP or PLACE
	Start     *day       `json:"start,omitzero"`
	End       *day       `json:"end,omitzero"`
	Focus     *time.Time `json:"focusTime,omitzero"`
	TripID    int64      `json:"tripId,omitzero"`
	PlaceType string     `json:"placeType,omitzero"`
	PlaceID   int64      `json:"placeId,omitzero"`
}

type hideTarget struct {
	Kind       string `json:"kind"`
	SubjectKey string `json:"subjectKey"`
	Label      string `json:"label,omitzero"`
	DateFrom   *day   `json:"dateFrom,omitzero"`
	DateTo     *day   `json:"dateTo,omitzero"`
}

type photosResponse struct {
	Photos   []immich.Photo `json:"photos"`
	Found    int            `json:"found"`
	Complete bool           `json:"complete"`
}
