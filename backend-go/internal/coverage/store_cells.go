package coverage

import (
	"context"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// box are cells of a grid, with both ends.
type box struct {
	grid                   int
	minX, maxX, minY, maxY int64
}

// cell has its position and how often it was visited.
type cell [3]int64

// cells returns those in a box ordered by their position, at most limit if that is not 0. The tiles are a range of the primary key.
func (s store) cells(ctx context.Context, b box, limit int) ([]cell, error) {
	rows, err := s.db.Query(ctx, `
		SELECT x, y, count FROM (
			SELECT (t.tile_x << 6) | (u.idx >> 6)::bigint AS x, (t.tile_y << 6) | (u.idx & 63)::bigint AS y, u.count
			FROM coverage_tiles t CROSS JOIN LATERAL unnest(t.cell_idx, t.cell_count) AS u(idx, count)
			WHERE t.user_id = @user AND t.grid_m = @grid
			  AND t.tile_x BETWEEN @minX::bigint >> 6 AND @maxX::bigint >> 6 AND t.tile_y BETWEEN @minY::bigint >> 6 AND @maxY::bigint >> 6
		) cells
		WHERE x BETWEEN @minX::bigint AND @maxX::bigint AND y BETWEEN @minY::bigint AND @maxY::bigint
		ORDER BY x, y LIMIT nullif(@limit::bigint, 0)`,
		pg.Args{"user": s.userID, "grid": b.grid, "minX": b.minX, "maxX": b.maxX, "minY": b.minY, "maxY": b.maxY, "limit": limit})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cells := []cell{}
	for rows.Next() {
		var c cell
		if err := rows.Scan(&c[0], &c[1], &c[2]); err != nil {
			return nil, err
		}
		cells = append(cells, c)
	}
	return cells, rows.Err()
}

func (s store) countCells(ctx context.Context, grid int) (count int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(sum(cardinality(cell_idx)), 0)::bigint FROM coverage_tiles WHERE user_id = @user AND grid_m = @grid`, pg.Args{"user": s.userID, "grid": grid}).Scan(&count)
	return count, err
}
