package org.github.tess1o.geopulse.coverage.repository;

import io.quarkus.narayana.jta.QuarkusTransaction;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;

import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/**
 * Coverage as the per-cell implementation before the tiles computed it, for comparison: one statement per grid over
 * the whole history, which gives the same cells and counts as its cursor batches did. Cells are
 * {@code "grid,x,y,count"} strings in {@code (grid, x, y)} order.
 */
public final class CoverageReference {

    private CoverageReference() {
    }

    /** The cells of every grid computed from the user's points the way the per-cell implementation did. */
    @SuppressWarnings("unchecked")
    public static List<String> expectedCells(EntityManager entityManager, UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> {
            entityManager.createNativeQuery("SELECT set_config('jit', 'off', true)").getSingleResult();
            List<String> cells = new ArrayList<>();
            for (int grid : CoverageDefaults.GRID_SIZES_METERS_ORDERED) {
                List<Object[]> rows = entityManager.createNativeQuery(REFERENCE_CELLS_SQL)
                        .setParameter("userId", userId)
                        .setParameter("gridMeters", grid)
                        .setParameter("radiusMeters", CoverageDefaults.RADIUS_METERS)
                        .setParameter("segmentizeMeters", CoverageDefaults.SEGMENTIZE_METERS)
                        .setParameter("maxGapSeconds", CoverageDefaults.MAX_GAP_SECONDS)
                        .setParameter("maxSpeedMps", CoverageDefaults.MAX_SPEED_MPS)
                        .setParameter("maxAccuracy", CoverageDefaults.MAX_ACCURACY_METERS)
                        .getResultList();
                rows.forEach(row -> cells.add(grid + "," + row[0] + "," + row[1] + "," + row[2]));
            }
            return cells;
        });
    }

    /** The cells of the user's lifetime tiles. */
    @SuppressWarnings("unchecked")
    public static List<String> lifetimeCells(EntityManager entityManager, UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object[]>) entityManager.createNativeQuery("""
                        SELECT t.grid_m, (t.tile_x << 6) | CAST(u.idx >> 6 AS bigint) AS cell_x,
                               (t.tile_y << 6) | CAST(u.idx & 63 AS bigint) AS cell_y, u.cnt
                        FROM coverage_tiles t
                        CROSS JOIN LATERAL unnest(t.cell_idx, t.cell_count) AS u(idx, cnt)
                        WHERE t.user_id = :userId
                        ORDER BY 1, 2, 3
                        """)
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(row -> row[0] + "," + row[1] + "," + row[2] + "," + row[3])
                .toList());
    }

    /** The cells of the user's month tiles summed over all months, which the lifetime tiles must equal. */
    @SuppressWarnings("unchecked")
    static List<String> summedMonthCells(EntityManager entityManager, UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object[]>) entityManager.createNativeQuery("""
                        SELECT t.grid_m, (t.tile_x << 6) | CAST(u.idx >> 6 AS bigint) AS cell_x,
                               (t.tile_y << 6) | CAST(u.idx & 63 AS bigint) AS cell_y, sum(u.cnt)
                        FROM coverage_tile_months t
                        CROSS JOIN LATERAL unnest(t.cell_idx, t.cell_count) AS u(idx, cnt)
                        WHERE t.user_id = :userId
                        GROUP BY 1, 2, 3
                        ORDER BY 1, 2, 3
                        """)
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(row -> row[0] + "," + row[1] + "," + row[2] + "," + row[3])
                .toList());
    }

    /**
     * The per-grid statement of the per-cell implementation, reading the whole history and returning its cells. It
     * still computes the first and last visit, as the old statement did, so it also serves as the temp-space baseline
     * in the query plan test.
     */
    static final String REFERENCE_CELLS_SQL = """
            WITH anchor AS (
                SELECT gp.timestamp, gp.id, gp.coordinates
                FROM gps_points gp
                WHERE gp.user_id = :userId
                  AND gp.coordinates IS NOT NULL
                  AND gp.timestamp IS NOT NULL
                  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                  AND false
                ORDER BY gp.timestamp DESC, gp.id DESC
                LIMIT 1
            ),
            new_points AS (
                SELECT gp.timestamp,
                       gp.id,
                       ST_Transform(gp.coordinates, 3857) AS geom
                FROM gps_points gp
                WHERE gp.user_id = :userId
                  AND gp.timestamp IS NOT NULL
                  AND gp.coordinates IS NOT NULL
                  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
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
                    timestamp AS ts,
                    next_ts,
                    ST_MakeLine(geom, next_geom) AS seg,
                    ST_Distance(geom, next_geom) AS dist_m,
                    EXTRACT(EPOCH FROM (next_ts - timestamp)) AS dt_s
                FROM ordered
                WHERE next_ts IS NOT NULL
            ),
            filtered AS (
                SELECT ts, next_ts, seg
                FROM segments
                WHERE dt_s > 0
                  AND dt_s <= :maxGapSeconds
                  AND (dist_m / dt_s) <= :maxSpeedMps
            ),
            segment_samples AS (
                SELECT ts, next_ts, (ST_DumpPoints(ST_Segmentize(seg, :segmentizeMeters))).geom AS pt
                FROM filtered
            ),
            segment_cells AS (
                SELECT
                    floor((ST_X(pt) - :radiusMeters) / :gridMeters)::bigint AS min_x,
                    floor((ST_X(pt) + :radiusMeters) / :gridMeters)::bigint AS max_x,
                    floor((ST_Y(pt) - :radiusMeters) / :gridMeters)::bigint AS min_y,
                    floor((ST_Y(pt) + :radiusMeters) / :gridMeters)::bigint AS max_y,
                    ts,
                    next_ts
                FROM segment_samples
            ),
            segment_expanded AS (
                SELECT x AS cell_x, y AS cell_y, ts, next_ts
                FROM segment_cells
                JOIN LATERAL generate_series(min_x, max_x) AS x ON true
                JOIN LATERAL generate_series(min_y, max_y) AS y ON true
            ),
            point_cells AS (
                SELECT
                    floor((ST_X(geom) - :radiusMeters) / :gridMeters)::bigint AS min_x,
                    floor((ST_X(geom) + :radiusMeters) / :gridMeters)::bigint AS max_x,
                    floor((ST_Y(geom) - :radiusMeters) / :gridMeters)::bigint AS min_y,
                    floor((ST_Y(geom) + :radiusMeters) / :gridMeters)::bigint AS max_y,
                    timestamp AS ts,
                    timestamp AS next_ts
                FROM new_points
            ),
            point_expanded AS (
                SELECT x AS cell_x, y AS cell_y, ts, next_ts
                FROM point_cells
                JOIN LATERAL generate_series(min_x, max_x) AS x ON true
                JOIN LATERAL generate_series(min_y, max_y) AS y ON true
            ),
            all_cells AS (
                SELECT * FROM segment_expanded
                UNION ALL
                SELECT * FROM point_expanded
            ),
            aggregated AS (
                SELECT
                    cell_x,
                    cell_y,
                    MIN(ts) AS first_seen,
                    MAX(next_ts) AS last_seen,
                    COUNT(*) AS seen_count
                FROM all_cells
                GROUP BY cell_x, cell_y
            )
            SELECT cell_x, cell_y, seen_count, first_seen, last_seen
            FROM aggregated
            ORDER BY cell_x, cell_y
            """;
}
