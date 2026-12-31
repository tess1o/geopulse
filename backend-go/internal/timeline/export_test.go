package timeline

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// StatusAt is what "GET /users/me/status" answers at a certain time.
func StatusAt(ctx context.Context, db pg.DB, userID uuid.UUID, now time.Time) ([]byte, error) {
	status, err := NewStore(db).statusAt(ctx, userID, now)
	if err != nil {
		return nil, err
	}
	return json.Marshal(status)
}
