package generation

import (
	"context"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Lock waits until no rebuild of the user's timeline is running, and keeps others from starting until the transaction ends. Whoever deletes what stays
// refer to calls it first.
func Lock(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	return lockTimeline(ctx, tx, userID)
}

// LockGeocodingEdit serializes edits to a user's geocoding results with timeline builds.
func (s *Service) LockGeocodingEdit(ctx context.Context, tx pg.DB, userID uuid.UUID) error {
	return lockTimeline(ctx, tx, userID)
}

func (s *Service) ChangeGeocodingReference(ctx context.Context, tx pg.DB, userID uuid.UUID, oldID, newID int64, name string) error {
	return changeGeocodingReference(ctx, tx, userID, oldID, newID, name)
}

// KeepAddresses is called before IDs of addresses are read that will be stored. Until the transaction ends, addresses nobody
// uses are not deleted, because one of them may be meant. See geocode.PurgeUnused.
func KeepAddresses(ctx context.Context, tx pg.DB) error { return keepAddresses(ctx, tx) }

func (t *Session) KeepAddresses(ctx context.Context) error { return keepAddresses(ctx, t.Tx) }
