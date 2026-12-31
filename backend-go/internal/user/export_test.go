package user

import (
	"context"
	"uuid"
)

// Fail reports that a step did not work which had begun with this revision.
func (w *Deleter) Fail(ctx context.Context, id uuid.UUID, revision int64, cause error) error {
	return w.fail(ctx, id, revision, cause)
}
