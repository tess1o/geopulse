package memories

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
)

//openapi:schema MemoryEditionDto
//openapi:about A weekly edition of memories: moments of the seven days from its Sunday in earlier years.
type editionResponse struct {
	// The Sunday the edition starts on, in the profile timezone.
	Date day `json:"editionDate" example:"2026-12-13"`
	// Whether this is the edition of the current week.
	Current bool `json:"current"`
	Next    day  `json:"nextEditionDate" example:"2026-12-20"`
	// First recorded date in the profile timezone; absent without any history.
	History     *day      `json:"historyStart" example:"2019-03-02"`
	GeneratedAt time.Time `json:"generatedAt"`
	// How many memories of this edition the user's hide rules filtered out.
	Hidden int `json:"hiddenCount"`
	// At most five memories, best first.
	Cards []card `json:"cards"`
}

//openapi:schema MemoryCardDto
//openapi:about One memory of an edition.
type card struct {
	// Stable key of the memory within the edition.
	Key  string     `json:"key"`
	Type memoryType `json:"type"` // PAST_WEEK, FIRST_VISIT, ANNIVERSARY or REDISCOVER
	// What the headline names.
	Subject memorySubject `json:"subject"` // see subjects
	// Years between the memory and this edition.
	YearsAgo int `json:"yearsAgo" example:"3"`
	// Whether the memory starts in the edition's week, rather than only continuing into it.
	StartsInWeek bool `json:"startsInWeek"`
	// First local date where the user was.
	First day `json:"localStart" example:"2023-12-14"`
	// Last local date (inclusive).
	Last day `json:"localEnd" example:"2023-12-17"`
	// IANA timezone of the local dates.
	Timezone string `json:"timezone" example:"Europe/Lisbon"`
	// Whether the profile timezone was used because the location's was unknown.
	ZoneUnknown bool `json:"timezoneFallback"`
	// What the memory is called; absent for a WEEK, which has no name.
	Headline string `json:"headline,omitzero" example:"Lisbon"`
	// The address of a geocoded place, when its name came as "Name (address)".
	Address string `json:"addressLine,omitzero" example:"Rua Augusta 24"`
	// Whether the memory has enough of a story to be shown large when it comes first: a named trip or label, a note, a first visit, a journey with a night
	// away, a week, or a long visit.
	Lead   bool      `json:"lead"`
	Facts  facts     `json:"facts"`
	Note   *noteText `json:"note,omitzero"`
	Badges []badge   `json:"badges,omitzero"`
	// When the photos of this memory were taken; absent for a rediscovered place.
	Photos *window `json:"photoWindow,omitzero"`
	Action action  `json:"action"`
	// What the user can hide from this card.
	HideTargets []hideTarget `json:"hideTargets"`

	latest *candidate // the note
}

//openapi:schema MemoryFactsDto
//openapi:about Facts of a memory; only those that apply are present.
type facts struct {
	// Nights away.
	Nights *int `json:"nights,omitzero" example:"4"`
	// Whether the journey may have lasted longer than the nights counted.
	AtLeast *bool `json:"nightsAtLeast,omitzero"`
	// Distance of all recorded trips of the memory.
	Km *int64 `json:"distanceKm,omitzero" example:"212" openapi:"format=int32"`
	// Straight-line distance from the home at the time; of a WEEK, the farthest.
	KmFromHome *int64 `json:"distanceFromHomeKm,omitzero" example:"1650" openapi:"format=int32"`
	// A few named places of the memory, by time spent there.
	Places []string `json:"places,omitempty"`
	// The movement type that covered most of the distance.
	Movement string `json:"movementType,omitzero" example:"TRAIN"`
	// Time spent there.
	Minutes *int64 `json:"durationMinutes,omitzero" example:"180"`
	// Local dates with a visit.
	VisitDays  *int   `json:"visitDays,omitzero" example:"23"`
	FirstVisit *day   `json:"firstVisit,omitzero" example:"2021-04-03"`
	LastVisit  *day   `json:"lastVisit,omitzero" example:"2025-03-15"`
	City       string `json:"city,omitzero" example:"Lisbon"`
	Country    string `json:"country,omitzero" example:"Portugal"`
	// WEEK: how many places other than home were visited.
	PlaceCount *int `json:"placeCount,omitzero" example:"9"`
	// WEEK: the longest visit to a place that is not routine.
	Longest *visit `json:"longestVisit,omitzero"`
}

//openapi:schema MemoryVisitDto
//openapi:about One visit that stands out in a week.
type visit struct {
	Name    string `json:"name" example:"City Theatre"`
	Minutes int64  `json:"durationMinutes" example:"104"`
	// Local date it started on, in the profile timezone.
	Date day `json:"date" example:"2023-12-16"`
}

//openapi:schema MemoryNoteDto
//openapi:about A note written during the memory.
type noteText struct {
	ID      int64  `json:"id" example:"55"`
	Title   string `json:"title,omitzero"`
	Snippet string `json:"snippet,omitzero" example:"best pastel de nata"`
}

//openapi:schema MemoryBadgeDto
//openapi:about Something else this memory was, such as a first recorded visit.
type badge struct {
	Type badgeType `json:"type"`
	Name string    `json:"name" example:"Portugal"`
}

//openapi:schema MemoryPhotoWindowDto
//openapi:about The time range to look for photos in, half-open.
type window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

//openapi:schema MemoryActionDto
//openapi:about Where the card's main button leads.
type action struct {
	Type actionType `json:"type"` // TIMELINE, TRIP or PLACE
	// TIMELINE: first date in the profile timezone.
	Start *day `json:"start,omitzero" example:"2023-12-14"`
	// TIMELINE: last date in the profile timezone (inclusive).
	End *day `json:"end,omitzero" example:"2023-12-17"`
	// TIMELINE: the start of a stay to focus.
	Focus *time.Time `json:"focusTime,omitzero"`
	// TRIP: the named trip.
	TripID int64 `json:"tripId,omitzero"`
	// PLACE: favorite or geocoding.
	PlaceType string `json:"placeType,omitzero" example:"favorite"`
	// PLACE: the place id.
	PlaceID int64 `json:"placeId,omitzero"`
}

//openapi:schema MemoryHideTargetDto
//openapi:about One choice of a card's Hide menu, ready to send to POST /api/v1/memories/hidden.
type hideTarget struct {
	Kind       ruleKind `json:"kind"`
	SubjectKey string   `json:"subjectKey" example:"city:Portugal:Lisbon"`
	Label      string   `json:"label,omitzero" example:"Lisbon"`
	DateFrom   *day     `json:"dateFrom,omitzero"`
	DateTo     *day     `json:"dateTo,omitzero"`
}

//openapi:schema MemoryPhotosDto
//openapi:about A few photos of a memory, spread over its time; empty without Immich.
type photosResponse struct {
	Photos []immich.Photo `json:"photos"`
	// Photos found by the one search page the preview reads.
	Found int `json:"found" example:"42"`
	// Whether `found` is all the photos of that time; false when Immich has more.
	Complete bool `json:"complete"`
}

//openapi:schema MemoryType
type memoryType string

const (
	memoryTypePastWeek    memoryType = "PAST_WEEK"
	memoryTypeFirstVisit  memoryType = "FIRST_VISIT"
	memoryTypeAnniversary memoryType = "ANNIVERSARY"
	memoryTypeRediscover  memoryType = "REDISCOVER"
)

//openapi:schema MemorySubject
type memorySubject string

const (
	memorySubjectJourney      memorySubject = "JOURNEY"
	memorySubjectCityVisit    memorySubject = "CITY_VISIT"
	memorySubjectPlaceVisit   memorySubject = "PLACE_VISIT"
	memorySubjectLongTrip     memorySubject = "LONG_TRIP"
	memorySubjectNote         memorySubject = "NOTE"
	memorySubjectNamedTrip    memorySubject = "NAMED_TRIP"
	memorySubjectLabel        memorySubject = "LABEL"
	memorySubjectFirstCountry memorySubject = "FIRST_COUNTRY"
	memorySubjectFirstCity    memorySubject = "FIRST_CITY"
	memorySubjectPlace        memorySubject = "PLACE"
	memorySubjectWeek         memorySubject = "WEEK"
)

//openapi:schema Type1
type badgeType string

const (
	badgeTypeFirstCountry badgeType = "FIRST_COUNTRY"
	badgeTypeFirstCity    badgeType = "FIRST_CITY"
)

//openapi:schema Type
type actionType string

const (
	actionTypeTimeline actionType = "TIMELINE"
	actionTypeTrip     actionType = "TRIP"
	actionTypePlace    actionType = "PLACE"
)
