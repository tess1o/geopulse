package label

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// maxName is the longest name of a label. That of a trip may be longer.
const maxName = 100

func labelName(trip string) string {
	if letters := []rune(trip); len(letters) > maxName {
		return string(letters[:maxName])
	}
	return trip
}

// ForTrips keeps the labels of trips in line with them. All of it runs in the transaction that changes the trip.
type ForTrips struct{}

// CreateForTrip makes the label of a new trip and returns its ID.
func (ForTrips) CreateForTrip(ctx context.Context, tx pg.DB, userID uuid.UUID, name string, start, end time.Time, color *string) (int64, error) {
	return store{tx}.insertForTrip(ctx, userID, labelName(name), start, end, color)
}

// FollowTrip changes a label with its trip. It returns false when OwnTracks is recording the label, which must not be changed then.
func (ForTrips) FollowTrip(ctx context.Context, tx pg.DB, labelID int64, name string, start, end time.Time, color *string) (bool, error) {
	return store{tx}.followTrip(ctx, labelID, labelName(name), start, end, color)
}

func (ForTrips) DeleteForTrip(ctx context.Context, tx pg.DB, labelID int64) error {
	return store{tx}.delete(ctx, labelID)
}

// Period returns a label a trip can be made from, or nil.
func (ForTrips) Period(ctx context.Context, tx pg.DB, userID uuid.UUID, labelID int64) (name string, start time.Time, end *time.Time, color *string, found bool, err error) {
	l, err := store{tx}.lock(ctx, userID, labelID)
	if err != nil || l == nil {
		return "", start, nil, nil, false, err
	}
	return l.Name, l.StartTime, l.EndTime, l.Color, true, nil
}
