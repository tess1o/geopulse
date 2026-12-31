package generation

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// What the tests need of the inside.

type Requested struct {
	From           time.Time
	OpenFrom       *time.Time
	WindowTo       *time.Time
	FailedAttempts int
	request        *request
}

func PendingRequest(ctx context.Context, db pg.DB, userID uuid.UUID) (*Requested, error) {
	r, err := pendingRequest(ctx, db, userID)
	if err != nil || r == nil {
		return nil, err
	}
	return &Requested{r.RebuildFrom.Time(), r.OpenFrom, r.WindowTo, r.FailedAttempts, r}, nil
}

func (r *Requested) Finish(ctx context.Context, tx pg.DB, userID uuid.UUID, windowOnly bool) error {
	return finishRequest(ctx, tx, userID, r.request, windowOnly)
}

func EachPoint(ctx context.Context, db pg.DB, userID uuid.UUID, from time.Time, size int, visit func(Point)) (int, error) {
	return eachPoint(ctx, db, userID, "", Micros(from.UnixMicro()), endOfTime, size, visit)
}

// BetweenSQL reads the points of a period.
var BetweenSQL = selectPoints("") + betweenSQL

// SortingOff comes before it.
const SortingOff = sortingOff
