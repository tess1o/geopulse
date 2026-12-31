package water

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// What the tests need of the inside.

type Result = result

func (s *Service) RepairNext(ctx context.Context, userID uuid.UUID, version string, size int) (Result, error) {
	return s.repairNext(ctx, userID, version, size)
}

func (s *Service) RepairInBackground(ctx context.Context, userID uuid.UUID, version string) (bool, error) {
	return s.repair(ctx, userID, version, nil)
}

func (s *Service) Ready(ctx context.Context, userID uuid.UUID, version string) (bool, error) {
	return s.ready(ctx, userID, version)
}

func (s *Service) CountPending(ctx context.Context, userID uuid.UUID, version string) (int64, error) {
	return s.countPending(ctx, userID, version)
}

func (s *Service) Unready(ctx context.Context, version string) ([]uuid.UUID, error) {
	return s.unready(ctx, version, s.byDefault(), 1000)
}

func (s *Service) Forget(ctx context.Context) error { return s.forget(ctx, 1000) }

func (s *Service) ClassifyPoints(ctx context.Context, tx pg.DB, userID uuid.UUID, version string, times ...time.Time) error {
	return store{tx}.classifyPoints(ctx, userID, version, times)
}

func (s *Service) ClassifyWith(ctx context.Context, tx pg.DB, userID uuid.UUID, version string, from, until time.Time) (replaced bool, err error) {
	return s.classify(ctx, tx, userID, version, from, until, nil)
}

// Hurry makes waiting for others short.
func (s *Service) Hurry() { s.poll = 10 * time.Millisecond }

func ReplaceSurfaces(ctx context.Context, tx pg.DB, data io.Reader, prepared bool) (int, error) {
	return store{tx}.replaceSurfaces(ctx, data, prepared)
}
