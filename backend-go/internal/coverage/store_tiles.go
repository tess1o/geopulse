package coverage

import (
	"context"
	"fmt"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// The statements in this file are those of the Java backend. How they are written decides about the memory and the temporary files
// of a batch: measure both before changing them. The limits are written into them: points count when they are accurate to 50 m, they cover 20 m
// around them, lines between two of them are sampled every 10 m, and there is no line after more than 300 s or faster than 60 m/s.

// grids are the sizes of cells in meters.
var grids = []int{20, 50, 250, 1000, 5000, 20000, 40000}

// passes are the grids that are merged together. The finest one has most of the cells, so it has a statement of its own, and a batch never
// needs more than that. The others share one pass.
var passes = [2]string{
	fmt.Sprintf(mergeTiles, "SELECT "+boundsOf("20")+", s.month FROM samples s", "", "20"),
	fmt.Sprintf(mergeTiles, `SELECT b.grid_m, b.min_x, b.max_x, b.min_y, b.max_y, s.month
			FROM samples s
			CROSS JOIN LATERAL (
				SELECT g.grid_m, `+boundsOf("g.grid_m")+`
				FROM (VALUES (50), (250), (1000), (5000), (20000), (40000)) AS g(grid_m)
				OFFSET 0
			) AS b`, "grid_m, ", "grid_m"),
}

// boundsOf are the first and last cell of a sample on each axis.
func boundsOf(grid string) string {
	return `floor((s.x - 20) / ` + grid + `)::bigint AS min_x, floor((s.x + 20) / ` + grid + `)::bigint AS max_x,
				floor((s.y - 20) / ` + grid + `)::bigint AS min_y, floor((s.y + 20) / ` + grid + `)::bigint AS max_y`
}

// mergeTiles adds the points after one cursor up to another to the tiles of their months. The line between two points counts in the month of the
// later one. The first line begins at the last point before (anchor). Samples that mark the same cells are counted once with their number, and
// they stream through the grids without being stored: OFFSET 0 keeps the planner from scanning them again for each grid. The offsets of cells are a
// list, because generate_series is taken for 1,000 rows. A tile has 64 x 64 cells: tile = cell >> 6, idx = (cell_x & 63) << 6 | cell_y & 63.
const mergeTiles = `
	WITH anchor AS (
		SELECT gp.timestamp, gp.id, gp.coordinates
		FROM gps_points gp
		WHERE gp.user_id = @user
		  AND gp.coordinates IS NOT NULL
		  AND gp.timestamp IS NOT NULL
		  AND (gp.accuracy IS NULL OR gp.accuracy <= 50)
		  AND @after::timestamptz IS NOT NULL
		  AND (gp.timestamp, gp.id) <= (@after::timestamptz,
										COALESCE(@afterID::bigint, 9223372036854775807))
		ORDER BY gp.timestamp DESC, gp.id DESC
		LIMIT 1
	),
	new_points AS (
		SELECT gp.timestamp,
			   gp.id,
			   ST_Transform(gp.coordinates, 3857) AS geom
		FROM gps_points gp
		WHERE gp.user_id = @user
		  AND gp.timestamp IS NOT NULL
		  AND (gp.timestamp, gp.id) > (COALESCE(@after::timestamptz, CAST('-infinity' AS timestamptz)),
									   COALESCE(@afterID::bigint, -1))
		  AND (gp.timestamp, gp.id) <= (@last::timestamptz, @lastID::bigint)
		  AND gp.coordinates IS NOT NULL
		  AND (gp.accuracy IS NULL OR gp.accuracy <= 50)
	),
	points_for_segments AS (
		SELECT timestamp, id, geom FROM new_points
		UNION ALL
		SELECT a.timestamp, a.id, ST_Transform(a.coordinates, 3857) AS geom FROM anchor a
	),
	ordered AS (
		SELECT
			timestamp,
			id,
			geom,
			LEAD(timestamp) OVER (ORDER BY timestamp, id) AS next_ts,
			LEAD(geom) OVER (ORDER BY timestamp, id) AS next_geom
		FROM points_for_segments
	),
	segments AS (
		SELECT
			next_ts,
			ST_MakeLine(geom, next_geom) AS seg,
			ST_Distance(geom, next_geom) AS dist_m,
			EXTRACT(EPOCH FROM (next_ts - timestamp)) AS dt_s
		FROM ordered
		WHERE next_ts IS NOT NULL
	),
	filtered AS (
		SELECT CAST(date_trunc('month', next_ts AT TIME ZONE 'UTC') AS date) AS month, seg
		FROM segments
		WHERE dt_s > 0
		  AND dt_s <= 300
		  AND (dist_m / dt_s) <= 60
	),
	samples AS (
		SELECT ST_X(d.geom) AS x, ST_Y(d.geom) AS y, f.month
		FROM filtered f
		CROSS JOIN LATERAL ST_DumpPoints(ST_Segmentize(f.seg, 10)) AS d
		UNION ALL
		SELECT ST_X(geom), ST_Y(geom), CAST(date_trunc('month', timestamp AT TIME ZONE 'UTC') AS date)
		FROM new_points
	),
	sample_bounds AS (
		%[1]s
	),
	weighted AS (
		SELECT month, %[2]smin_x, max_x, min_y, max_y, COUNT(*) AS samples
		FROM sample_bounds
		GROUP BY month, %[2]smin_x, max_x, min_y, max_y
	),
	expanded AS (
		SELECT b.month, %[2]sb.min_x + ox.o AS cell_x, b.min_y + oy.o AS cell_y, b.samples
		FROM weighted b
		JOIN (VALUES (0), (1), (2)) AS ox(o) ON b.min_x + ox.o <= b.max_x
		JOIN (VALUES (0), (1), (2)) AS oy(o) ON b.min_y + oy.o <= b.max_y
	),
	aggregated AS (
		SELECT month, %[2]scell_x, cell_y, SUM(samples) AS hits
		FROM expanded
		GROUP BY month, %[2]scell_x, cell_y
	),
	merged AS (
		INSERT INTO coverage_tile_months AS t (user_id, month, grid_m, tile_x, tile_y, cell_idx, cell_count)
		SELECT @user::uuid, month, %[3]s, cell_x >> 6, cell_y >> 6,
			   array_agg(CAST(((cell_x & 63) << 6) | (cell_y & 63) AS smallint) ORDER BY cell_x, cell_y),
			   array_agg(CAST(hits AS integer) ORDER BY cell_x, cell_y)
		FROM aggregated
		GROUP BY month, %[2]scell_x >> 6, cell_y >> 6
		ORDER BY 2, 3, 4, 5
		ON CONFLICT (user_id, month, grid_m, tile_x, tile_y) DO UPDATE
		SET (cell_idx, cell_count) = (SELECT m.cell_idx, m.cell_count
									  FROM coverage_merge_cells(t.cell_idx, t.cell_count,
																EXCLUDED.cell_idx, EXCLUDED.cell_count) AS m)
		RETURNING grid_m, tile_x, tile_y
	)
	SELECT DISTINCT grid_m, tile_x, tile_y FROM merged`

func (s store) mergeMonthTiles(ctx context.Context, after *cursor, last cursor, pass string) ([]tileKey, error) {
	return pg.List[tileKey](ctx, s.db, pass, s.between(after, &last))
}

// between are the parameters for the points after one cursor (nil for the beginning) up to another (nil for the end).
func (s store) between(after, last *cursor) pg.Args {
	args := pg.Args{"user": s.userID, "after": nil, "afterID": nil, "last": nil, "lastID": nil}
	if after != nil {
		args["after"], args["afterID"] = after.Timestamp, after.ID
	}
	if last != nil {
		args["last"], args["lastID"] = last.Timestamp, last.ID
	}
	return args
}

const usable = ` coordinates IS NOT NULL AND (accuracy IS NULL OR accuracy <= 50) `

// batchEnd returns the last of the next points, or nil when there is none. It reads only as many as the batch has.
func (s store) batchEnd(ctx context.Context, after *cursor, last *cursor, size int) (*cursor, error) {
	args := s.between(after, last)
	args["size"] = size
	return pg.One[cursor](ctx, s.db, `
		SELECT timestamp, id FROM (
			SELECT timestamp, id FROM gps_points
			WHERE user_id = @user AND`+usable+`
			  AND (timestamp, id) > (coalesce(@after::timestamptz, '-infinity'), coalesce(@afterID::bigint, -1))
			  AND (timestamp, id) <= (coalesce(@last::timestamptz, 'infinity'), coalesce(@lastID::bigint, 9223372036854775807))
			ORDER BY timestamp, id LIMIT @size::int
		) batch ORDER BY timestamp DESC, id DESC LIMIT 1`, args)
}

// newest returns the latest point after a cursor, or nil.
func (s store) newest(ctx context.Context, after *cursor) (*cursor, error) {
	return pg.One[cursor](ctx, s.db, `
		SELECT timestamp, id FROM gps_points
		WHERE user_id = @user AND`+usable+`
		  AND (timestamp, id) > (coalesce(@after::timestamptz, '-infinity'), coalesce(@afterID::bigint, -1))
		ORDER BY timestamp DESC, id DESC LIMIT 1`, s.between(after, nil))
}

// monthEnd returns the latest point of a month that is not after a cursor, or nil.
func (s store) monthEnd(ctx context.Context, month time.Time, last *cursor) (*cursor, error) {
	if last == nil {
		return nil, nil
	}
	args := s.between(nil, last)
	args["month"], args["next"] = month, month.AddDate(0, 1, 0)
	return pg.One[cursor](ctx, s.db, `
		SELECT timestamp, id FROM gps_points
		WHERE user_id = @user AND`+usable+`AND timestamp >= @month::timestamptz AND timestamp < @next::timestamptz
		  AND (timestamp, id) <= (@last::timestamptz, coalesce(@lastID::bigint, 9223372036854775807))
		ORDER BY timestamp DESC, id DESC LIMIT 1`, args)
}

// tileKey names a tile of all time.
type tileKey struct {
	GridM        int
	TileX, TileY int64
}

func (s store) deleteMonthTiles(ctx context.Context, month time.Time) ([]tileKey, error) {
	return pg.List[tileKey](ctx, s.db, `DELETE FROM coverage_tile_months WHERE user_id = @user AND month = @month::date RETURNING grid_m, tile_x, tile_y`, pg.Args{"user": s.userID, "month": month})
}

func (s store) monthTiles(ctx context.Context, month time.Time) ([]tileKey, error) {
	return pg.List[tileKey](ctx, s.db, `SELECT grid_m, tile_x, tile_y FROM coverage_tile_months WHERE user_id = @user AND month = @month::date`, pg.Args{"user": s.userID, "month": month})
}

// sumOfMonths adds up the months of tile k. It has one row, with nulls when there is no month.
const sumOfMonths = `
	SELECT array_agg(c.idx ORDER BY c.idx) AS cell_idx, array_agg(c.cnt ORDER BY c.idx) AS cell_count
	FROM (
		SELECT u.idx, sum(u.cnt) AS cnt
		FROM coverage_tile_months m
		CROSS JOIN LATERAL unnest(m.cell_idx, m.cell_count) AS u(idx, cnt)
		WHERE m.user_id = @user AND m.grid_m = k.grid_m AND m.tile_x = k.tile_x AND m.tile_y = k.tile_y
		GROUP BY u.idx
	) c`

// recompute makes tiles of all time from their months again. It returns how many have changed.
func (s store) recompute(ctx context.Context, keys map[tileKey]bool) (changed int, err error) {
	if len(keys) == 0 {
		return 0, nil
	}
	grids, xs, ys := make([]int, 0, len(keys)), make([]int64, 0, len(keys)), make([]int64, 0, len(keys))
	for k := range keys {
		grids, xs, ys = append(grids, k.GridM), append(xs, k.TileX), append(ys, k.TileY)
	}
	err = s.db.QueryRow(ctx, `
	WITH keys AS (
		SELECT DISTINCT k.grid_m, k.tile_x, k.tile_y
		FROM unnest(@grids::integer[], @xs::bigint[], @ys::bigint[])
			AS k(grid_m, tile_x, tile_y)
	),
	summed AS (
		SELECT k.grid_m, k.tile_x, k.tile_y, s.cell_idx, s.cell_count
		FROM keys k
		CROSS JOIN LATERAL (`+sumOfMonths+`
		) s
	),
	gone AS (
		DELETE FROM coverage_tiles t
		USING summed s
		WHERE t.user_id = @user
		  AND t.grid_m = s.grid_m AND t.tile_x = s.tile_x AND t.tile_y = s.tile_y
		  AND s.cell_idx IS NULL
		RETURNING 1
	),
	saved AS (
		INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count)
		SELECT @user::uuid, grid_m, tile_x, tile_y, cell_idx, cell_count
		FROM summed
		WHERE cell_idx IS NOT NULL
		ORDER BY 2, 3, 4
		ON CONFLICT (user_id, grid_m, tile_x, tile_y) DO UPDATE
		SET cell_idx = EXCLUDED.cell_idx, cell_count = EXCLUDED.cell_count
		WHERE (coverage_tiles.cell_idx, coverage_tiles.cell_count)
			  IS DISTINCT FROM (EXCLUDED.cell_idx, EXCLUDED.cell_count)
		RETURNING 1
	)
	SELECT (SELECT count(*) FROM gone) + (SELECT count(*) FROM saved)`, pg.Args{"user": s.userID, "grids": grids, "xs": xs, "ys": ys}).Scan(&changed)
	return changed, err
}

// rebuildTiles makes all tiles of all time again, in the order of their key.
func (s store) rebuildTiles(ctx context.Context) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM coverage_tiles WHERE user_id = @user`, pg.Args{"user": s.userID}); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count)
		SELECT @user::uuid, k.grid_m, k.tile_x, k.tile_y, s.cell_idx, s.cell_count
		FROM (SELECT DISTINCT grid_m, tile_x, tile_y FROM coverage_tile_months WHERE user_id = @user) k
		CROSS JOIN LATERAL (`+sumOfMonths+`) s
		ORDER BY 2, 3, 4`, pg.Args{"user": s.userID})
	return err
}
