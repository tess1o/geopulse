package timeline

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type currentStatus struct {
	GeneratedAt time.Time    `json:"generatedAt"`
	Timezone    string       `json:"timezone"`
	State       string       `json:"state"`
	Stay        *currentStay `json:"stay"`
	Trip        *currentTrip `json:"trip"`
	DataGap     *activityAge `json:"dataGap"`
	LastPoint   *lastPoint   `json:"lastPoint"`
	Today       todaySummary `json:"today"`
}

type activityAge struct {
	Since    time.Time `json:"since"`
	Duration int64     `json:"durationSeconds" db:"-"`
}

type currentStay struct {
	activityAge
	Name        string  `json:"placeName"`
	FavoriteID  *int64  `json:"favoriteId"`
	GeocodingID *int64  `json:"geocodingId"`
	Source      *string `json:"locationSource"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	City        *string `json:"city"`
	Country     *string `json:"country"`
}

type currentTrip struct {
	activityAge
	Distance  int64   `json:"distanceMeters"`
	Movement  *string `json:"movementType"`
	Latitude  float64 `json:"startLatitude"`
	Longitude float64 `json:"startLongitude"`
}

type lastPoint struct {
	Timestamp  time.Time `json:"timestamp"`
	ReceivedAt time.Time `json:"receivedAt"`
	Age        int64     `json:"ageSeconds" db:"-"`
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	Accuracy   pg.Float  `json:"accuracy"`
	Battery    pg.Float  `json:"battery"`
	SourceType *string   `json:"sourceType"`
}

type todaySummary struct {
	Date         string `json:"date"`
	Distance     int64  `json:"distanceMeters"`
	TripCount    int64  `json:"tripCount"`
	StayCount    int64  `json:"stayCount"`
	UniquePlaces int64  `json:"uniquePlaces"`
	Moving       int64  `json:"movingSeconds"`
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
		out.State, out.DataGap = "DATA_GAP", &activityAge{*lastGap, elapsed(*lastGap, now)}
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
