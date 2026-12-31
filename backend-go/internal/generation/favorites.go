package generation

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// What package favorite does to the timeline. All of it runs in the transaction that changes the favorite.

// RequestRebuild asks for a rebuild from a moment on.
func (s *Service) RequestRebuild(ctx context.Context, tx pg.DB, userID uuid.UUID, from time.Time) error {
	return Request(ctx, tx, userID, from)
}

// FavoriteRenamed gives the stays at a favorite its new name. While the timeline is being rebuilt that would be lost, so
// it is then left to the next run of the job.
func (s *Service) FavoriteRenamed(ctx context.Context, tx pg.DB, userID uuid.UUID, favoriteID int64) error {
	if err := markRenamed(ctx, tx, favoriteID); err != nil {
		return err
	}
	if locked, err := tryLockTimeline(ctx, tx, userID); err != nil || !locked {
		return err
	}
	return renamePlaces(ctx, tx, userID)
}

// ForgetFavorite removes the stays at a favorite that is about to be deleted; the rebuild makes them again. It returns when
// the timeline first refers to the favorite, or nil if it does not. That may be at a time when the favorite does not
// apply, because a correction can choose any.
//
// It waits for the end of a rebuild that is running, and keeps others from starting until the transaction ends: they
// save stays that refer to the favorite.
func (s *Service) ForgetFavorite(ctx context.Context, tx pg.DB, userID uuid.UUID, favoriteID int64) (usedSince *time.Time, err error) {
	if err := lockTimeline(ctx, tx, userID); err != nil {
		return nil, err
	}
	if usedSince, err = favoriteUsedSince(ctx, tx, userID, favoriteID); err != nil {
		return nil, err
	}
	return usedSince, deleteStaysAt(ctx, tx, userID, favoriteID)
}
