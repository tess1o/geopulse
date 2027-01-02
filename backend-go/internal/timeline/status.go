package timeline

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

//openapi:schema CurrentStatusDTO
type currentStatus struct {
	GeneratedAt time.Time `json:"generatedAt"`
	// The user's timezone; `today` uses it.
	Timezone  string       `json:"timezone"`
	State     currentState `json:"state"`
	Stay      *currentStay `json:"stay"`
	Trip      *currentTrip `json:"trip"`
	DataGap   *gapAge      `json:"dataGap"`
	LastPoint *lastPoint   `json:"lastPoint"`
	Today     todaySummary `json:"today"`
}

//openapi:schema DataGapStatus
type gapAge struct {
	// Time of the last GPS point before the gap.
	Since    time.Time `json:"since"`
	Duration int64     `json:"durationSeconds"`
}

//openapi:schema StayStatus
type currentStay struct {
	Name string `json:"placeName"`
	// Set when the place is one of the user's favorites.
	FavoriteID  *int64 `json:"favoriteId"`
	GeocodingID *int64 `json:"geocodingId"`
	// `FAVORITE` or `GEOCODING`.
	Source *string   `json:"locationSource"`
	Since  time.Time `json:"since"`
	// Seconds since the stay started, counted to now.
	Duration  int64   `json:"durationSeconds" db:"-"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	City      *string `json:"city"`
	Country   *string `json:"country"`
}

//openapi:schema TripStatus
type currentTrip struct {
	Since time.Time `json:"since"`
	// Seconds since the trip started, counted to now.
	Duration int64 `json:"durationSeconds" db:"-"`
	// Distance covered as of the last timeline update.
	Distance  int64   `json:"distanceMeters"`
	Movement  *string `json:"movementType"`
	Latitude  float64 `json:"startLatitude"`
	Longitude float64 `json:"startLongitude"`
}

//openapi:schema LastPointStatus
type lastPoint struct {
	Timestamp time.Time `json:"timestamp"`
	// When GeoPulse received the point.
	ReceivedAt time.Time `json:"receivedAt"`
	Age        int64     `json:"ageSeconds" db:"-"`
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	Accuracy   pg.Float  `json:"accuracy"`
	Battery    pg.Float  `json:"battery"`
	SourceType *string   `json:"sourceType"`
}

//openapi:schema TodaySummary
type todaySummary struct {
	Date string `json:"date" openapi:"as=LocalDate"`
	// Distance of trips that started today.
	Distance  int64 `json:"distanceMeters"`
	TripCount int64 `json:"tripCount"`
	StayCount int64 `json:"stayCount"`
	// Distinct places of stays that started today.
	UniquePlaces int64 `json:"uniquePlaces"`
	// Duration of trips that started today.
	Moving int64 `json:"movingSeconds"`
}

func (s *Store) statusAt(ctx context.Context, userID uuid.UUID, now time.Time) (*currentStatus, error) {
	timezone, err := s.profileTimezone(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := &currentStatus{GeneratedAt: now, State: "NO_DATA"}
	loc, err := zone.Load(timezone)
	if err != nil {
		loc, timezone = time.UTC, "Z"
	}
	out.Timezone = timezone
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	if out.Today, err = s.activityTotals(ctx, userID, start, now); err != nil {
		return nil, err
	}
	out.Today.Date = start.Format(time.DateOnly)
	if out.LastPoint, err = s.lastPoint(ctx, userID); err != nil || out.LastPoint == nil {
		return out, err
	}
	out.LastPoint.Age = elapsed(out.LastPoint.Timestamp, now)
	lastGap, err := s.lastGapStart(ctx, userID)
	if err != nil {
		return nil, err
	}
	if lastGap != nil && lastGap.Equal(out.LastPoint.Timestamp) {
		out.State, out.DataGap = "DATA_GAP", &gapAge{*lastGap, elapsed(*lastGap, now)}
		return out, nil
	}
	stay, err := s.currentStay(ctx, userID, now)
	if err != nil {
		return nil, err
	}
	trip, err := s.currentTrip(ctx, userID, now)
	if err != nil {
		return nil, err
	}
	switch {
	case trip != nil && (stay == nil || trip.Since.After(stay.Since)):
		trip.Duration = elapsed(trip.Since, now)
		out.State, out.Trip = "TRIP", trip
	case stay != nil:
		stay.Duration = elapsed(stay.Since, now)
		out.State, out.Stay = "STAY", stay
	default:
		out.State = "UNKNOWN"
	}
	return out, nil
}

func elapsed(from, to time.Time) int64 {
	return int64(max(0, to.Sub(from)) / time.Second)
}

//openapi:schema CurrentActivityState
type currentState string

const (
	staying         currentState = "STAY"
	traveling       currentState = "TRIP"
	inGap           currentState = "DATA_GAP"
	unknownActivity currentState = "UNKNOWN"
	noActivityData  currentState = "NO_DATA"
)
