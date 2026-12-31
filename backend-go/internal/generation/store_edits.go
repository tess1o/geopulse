package generation

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const editColumns = `e.id, e.group_id, e.seq, e.kind, e.anchor_start, e.anchor_end, e.affected_from, e.affected_to, e.payload,
	e.before_values, e.status, e.superseded_by, e.place_favorite_id, e.place_geocoding_id, e.place_latitude, e.place_longitude,
	e.place_name, f.name AS favorite_name, g.display_name AS geocoding_name`

// loadEdits returns edits in the order they are applied.
func loadEdits(ctx context.Context, tx pg.DB, where string, args pg.Args) ([]*Edit, error) {
	rows, err := tx.Query(ctx, `SELECT `+editColumns+` FROM timeline_edits e
		LEFT JOIN favorite_locations f ON f.id = e.place_favorite_id
		LEFT JOIN reverse_geocoding_location g ON g.id = e.place_geocoding_id
		WHERE e.user_id = @user AND `+where+` ORDER BY e.seq`, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[Edit])
}
