package org.github.tess1o.geopulse.coverage.repository;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.persistence.NoResultException;
import jakarta.persistence.Query;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;
import org.github.tess1o.geopulse.coverage.model.CoverageBatchBound;
import org.github.tess1o.geopulse.coverage.model.CoverageCells;
import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageFailure;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgress;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.model.CoverageStatusSnapshot;
import org.github.tess1o.geopulse.coverage.model.CoverageTileKey;
import org.github.tess1o.geopulse.coverage.model.CoverageTileRange;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;

import java.sql.Date;
import java.time.LocalDate;
import java.time.ZoneOffset;
import java.util.Collection;
import java.util.Collections;
import java.util.List;
import java.util.UUID;
import java.util.function.Function;
import java.util.stream.Collectors;
import java.util.stream.IntStream;

/**
 * Coverage storage: tiles of 64 x 64 cells per UTC month ({@code coverage_tile_months}), their lifetime sums
 * ({@code coverage_tiles}), the months marked for rebuilding ({@code coverage_dirty_months}) and the per-user state
 * ({@code coverage_state}). Writes made on behalf of a run end with a statement fenced by the run's processing token;
 * when it updates nothing the run no longer holds the flag and the caller rolls back.
 */
@ApplicationScoped
public class CoverageRepository {

    private final EntityManager entityManager;

    @Inject
    public CoverageRepository(EntityManager entityManager) {
        this.entityManager = entityManager;
    }

    public CoverageProcessingCursor findProcessingCursor(UUID userId) {
        try {
            Object[] result = (Object[]) entityManager.createNativeQuery(
                            "SELECT last_processed, last_processed_point_id FROM coverage_state WHERE user_id = :userId")
                    .setParameter("userId", userId)
                    .getSingleResult();
            if (result[0] == null) {
                return null;
            }
            return new CoverageProcessingCursor(
                    TimestampUtils.getInstantSafe(result[0]),
                    result[1] == null ? null : ((Number) result[1]).longValue()
            );
        } catch (NoResultException e) {
            return null;
        }
    }

    /** Whether the user has coverage turned on; false for a user that no longer exists. */
    public boolean isCoverageEnabled(UUID userId) {
        List<?> results = entityManager.createNativeQuery("SELECT coverage_enabled FROM users WHERE id = :userId")
                .setParameter("userId", userId)
                .getResultList();
        return !results.isEmpty() && Boolean.TRUE.equals(results.getFirst());
    }

    /**
     * Whether the next run must plan a full build: one was requested, or the user's GPS changes are not tracked yet
     * (coverage was never built, or was reset by an upgrade).
     */
    public boolean isFullBuildNeeded(UUID userId) {
        List<?> results = entityManager.createNativeQuery(
                        "SELECT full_build_requested OR NOT tracking FROM coverage_state WHERE user_id = :userId")
                .setParameter("userId", userId)
                .getResultList();
        return results.isEmpty() || Boolean.TRUE.equals(results.getFirst());
    }

    /**
     * Whether the lifetime tiles are incomplete until a whole rebuild finishes: one is pending, or a full build that
     * ends with one is requested.
     */
    public boolean isRebuilding(UUID userId) {
        List<?> results = entityManager.createNativeQuery(
                        "SELECT rollup_rebuild_needed OR full_build_requested FROM coverage_state " +
                                "WHERE user_id = :userId")
                .setParameter("userId", userId)
                .getResultList();
        return !results.isEmpty() && Boolean.TRUE.equals(results.getFirst());
    }

    public boolean isRollupRebuildNeeded(UUID userId) {
        List<?> results = entityManager.createNativeQuery(
                        "SELECT rollup_rebuild_needed FROM coverage_state WHERE user_id = :userId")
                .setParameter("userId", userId)
                .getResultList();
        return !results.isEmpty() && Boolean.TRUE.equals(results.getFirst());
    }

    /** Whether marked months, a full build or a lifetime-tile rebuild are waiting for a run. */
    public boolean hasPendingRebuild(UUID userId) {
        Object result = entityManager.createNativeQuery("""
                        SELECT EXISTS (SELECT 1 FROM coverage_dirty_months d WHERE d.user_id = :userId)
                            OR EXISTS (SELECT 1 FROM coverage_state cs
                                       WHERE cs.user_id = :userId
                                         AND (cs.full_build_requested OR cs.rollup_rebuild_needed))
                        """)
                .setParameter("userId", userId)
                .getSingleResult();
        return Boolean.TRUE.equals(result);
    }

    /** Requests a full build, which the next run plans; it survives restarts and turning coverage off. */
    @Transactional
    public void requestFullBuild(UUID userId) {
        entityManager.createNativeQuery(
                        "INSERT INTO coverage_state (user_id, full_build_requested, updated_at) " +
                                "VALUES (:userId, true, NOW()) " +
                                "ON CONFLICT (user_id) DO UPDATE SET full_build_requested = true, updated_at = NOW()")
                .setParameter("userId", userId)
                .executeUpdate();
    }

    /** Requests a full build unless the user's coverage is already tracked, as when coverage is turned on. */
    @Transactional
    public void requestFullBuildIfUntracked(UUID userId) {
        entityManager.createNativeQuery(
                        "INSERT INTO coverage_state (user_id, full_build_requested, updated_at) " +
                                "VALUES (:userId, true, NOW()) " +
                                "ON CONFLICT (user_id) DO UPDATE SET full_build_requested = true, updated_at = NOW() " +
                                "WHERE NOT coverage_state.tracking")
                .setParameter("userId", userId)
                .executeUpdate();
    }

    /**
     * Takes the user's processing flag when it is free. There is no takeover: a run releases the flag when it ends,
     * and startup clears flags left by a crash.
     *
     * @return the token that fences this run's writes, or null when another run holds the flag
     */
    @Transactional
    public UUID tryStartProcessing(UUID userId) {
        UUID token = UUID.randomUUID();
        int updated = entityManager.createNativeQuery(
                        "INSERT INTO coverage_state " +
                                "(user_id, updated_at, processing, processing_started_at, processing_token, progress_phase) " +
                                "VALUES (:userId, NOW(), true, NOW(), :token, NULL) " +
                                "ON CONFLICT (user_id) DO UPDATE SET " +
                                "processing = true, " +
                                "processing_started_at = NOW(), " +
                                "processing_token = EXCLUDED.processing_token, " +
                                "progress_phase = NULL, " +
                                "progress_month = NULL, " +
                                "updated_at = NOW() " +
                                "WHERE NOT coverage_state.processing")
                .setParameter("userId", userId)
                .setParameter("token", token)
                .executeUpdate();

        return updated > 0 ? token : null;
    }

    /**
     * Releases the processing flag, unless its token was cleared, as account deletion does, and records how the run
     * ended: a failed run keeps what it was doing as the last failure, any other run clears the last failure.
     */
    @Transactional
    public void finishProcessing(UUID userId, UUID token, boolean failed) {
        entityManager.createNativeQuery(
                        "UPDATE coverage_state " +
                                "SET processing = false, " +
                                "processing_started_at = NULL, " +
                                "processing_token = NULL, " +
                                "last_failure_at = CASE WHEN :failed THEN NOW() END, " +
                                "last_failure_phase = CASE WHEN :failed THEN progress_phase END, " +
                                "last_failure_month = CASE WHEN :failed THEN progress_month END, " +
                                "progress_phase = NULL, " +
                                "progress_month = NULL, " +
                                "updated_at = NOW() " +
                                "WHERE user_id = :userId AND processing_token = :token")
                .setParameter("userId", userId)
                .setParameter("token", token)
                .setParameter("failed", failed)
                .executeUpdate();
    }

    /**
     * Records that the run holding the flag waits for a free slot because runs for other accounts hold them all, or,
     * with {@code waiting} false, that it got one. Only a run that has not started a phase yet is affected.
     */
    @Transactional
    public void setWaiting(UUID userId, UUID token, boolean waiting) {
        entityManager.createNativeQuery(
                        "UPDATE coverage_state " +
                                "SET progress_phase = CASE WHEN :waiting THEN 'WAITING' END, " +
                                "updated_at = NOW() " +
                                "WHERE user_id = :userId AND processing_token = :token " +
                                "AND (progress_phase IS NULL OR progress_phase = 'WAITING')")
                .setParameter("userId", userId)
                .setParameter("token", token)
                .setParameter("waiting", waiting)
                .executeUpdate();
    }

    @Transactional
    public int resetStuckProcessingStates() {
        return entityManager.createNativeQuery(
                        "UPDATE coverage_state " +
                                "SET processing = false, " +
                                "processing_started_at = NULL, " +
                                "processing_token = NULL, " +
                                "progress_phase = NULL, " +
                                "progress_month = NULL, " +
                                "updated_at = NOW() " +
                                "WHERE processing = true")
                .executeUpdate();
    }

    /**
     * Plans a full build: the cursor moves to the newest usable point, and every month from the first usable point to
     * it is marked, together with every month that still has tiles, so months whose points are all gone are cleared.
     * The lifetime tiles are rebuilt once at the end, and from here on GPS changes before the cursor mark their months.
     * One statement, so the marked months and the cursor come from the same snapshot: a point committed in between
     * cannot end up behind the cursor in a month that was not marked.
     *
     * @return false when {@code token} no longer holds the processing flag; the caller must roll back
     */
    public boolean planFullBuild(UUID userId, UUID token) {
        return entityManager.createNativeQuery(PLAN_FULL_BUILD_SQL)
                .setParameter("userId", userId)
                .setParameter("token", token)
                .setParameter("maxAccuracy", CoverageDefaults.MAX_ACCURACY_METERS)
                .executeUpdate() > 0;
    }

    /**
     * Newest and oldest are index probes. Months are UTC. The marks are written even when the token check fails; the
     * caller then rolls back.
     */
    static final String PLAN_FULL_BUILD_SQL = """
            WITH newest AS (
                SELECT gp.timestamp, gp.id
                FROM gps_points gp
                WHERE gp.user_id = :userId
                  AND gp.timestamp IS NOT NULL
                  AND gp.coordinates IS NOT NULL
                  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                ORDER BY gp.timestamp DESC, gp.id DESC
                LIMIT 1
            ),
            oldest AS (
                SELECT gp.timestamp
                FROM gps_points gp
                WHERE gp.user_id = :userId
                  AND gp.timestamp IS NOT NULL
                  AND gp.coordinates IS NOT NULL
                  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                ORDER BY gp.timestamp, gp.id
                LIMIT 1
            ),
            months AS (
                SELECT CAST(m AS date) AS month
                FROM oldest, newest,
                     generate_series(date_trunc('month', oldest.timestamp AT TIME ZONE 'UTC'),
                                     date_trunc('month', newest.timestamp AT TIME ZONE 'UTC'),
                                     INTERVAL '1 month') AS m
                UNION
                SELECT DISTINCT t.month FROM coverage_tile_months t WHERE t.user_id = :userId
            ),
            marked AS (
                INSERT INTO coverage_dirty_months (user_id, month, version)
                SELECT :userId, month, nextval('coverage_dirty_seq')
                FROM months
                ORDER BY month
                ON CONFLICT (user_id, month) DO UPDATE SET version = EXCLUDED.version
                RETURNING 1
            )
            UPDATE coverage_state SET
                last_processed = (SELECT timestamp FROM newest),
                last_processed_point_id = (SELECT id FROM newest),
                tracking = true,
                full_build_requested = false,
                rollup_rebuild_needed = true,
                updated_at = NOW()
            WHERE user_id = :userId AND processing_token = :token
            """;

    /** The earliest month marked for rebuilding, or null. */
    public CoverageDirtyMonth findNextDirtyMonth(UUID userId) {
        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(
                        "SELECT month, version FROM coverage_dirty_months WHERE user_id = :userId " +
                                "ORDER BY month LIMIT 1")
                .setParameter("userId", userId)
                .getResultList();
        if (results.isEmpty()) {
            return null;
        }
        Object[] row = results.getFirst();
        return new CoverageDirtyMonth(toLocalDate(row[0]), ((Number) row[1]).longValue());
    }

    /** The current version of a marked month, or null when it is not marked. */
    public Long findDirtyMonthVersion(UUID userId, LocalDate month) {
        List<?> results = entityManager.createNativeQuery(
                        "SELECT version FROM coverage_dirty_months WHERE user_id = :userId AND month = :month")
                .setParameter("userId", userId)
                .setParameter("month", month)
                .getResultList();
        return results.isEmpty() ? null : ((Number) results.getFirst()).longValue();
    }

    /** Unmarks a month, unless it was marked again since {@code version} was read. */
    public void unmarkMonth(UUID userId, LocalDate month, long version) {
        entityManager.createNativeQuery(
                        "DELETE FROM coverage_dirty_months " +
                                "WHERE user_id = :userId AND month = :month AND version = :version")
                .setParameter("userId", userId)
                .setParameter("month", month)
                .setParameter("version", version)
                .executeUpdate();
    }

    /**
     * Records the month about to be rebuilt, for progress, in a short transaction of its own; with more than
     * {@link CoverageDefaults#MAX_MONTHS_FOR_INCREMENTAL_ROLLUP} months marked, the lifetime tiles are left to be
     * rebuilt once at the end.
     *
     * @return false when {@code token} no longer holds the processing flag
     */
    public boolean startMonth(UUID userId, UUID token, LocalDate month) {
        return entityManager.createNativeQuery("""
                        UPDATE coverage_state SET
                            progress_phase = 'REBUILDING',
                            progress_month = :month,
                            rollup_rebuild_needed = rollup_rebuild_needed
                                OR (SELECT count(*) FROM coverage_dirty_months d WHERE d.user_id = :userId)
                                   > :maxMonths,
                            updated_at = NOW()
                        WHERE user_id = :userId AND processing_token = :token
                        """)
                .setParameter("userId", userId)
                .setParameter("token", token)
                .setParameter("month", month)
                .setParameter("maxMonths", CoverageDefaults.MAX_MONTHS_FOR_INCREMENTAL_ROLLUP)
                .executeUpdate() > 0;
    }

    /**
     * Records what the run does next, for progress, in a short transaction of its own.
     *
     * @return false when {@code token} no longer holds the processing flag
     */
    public boolean startPhase(UUID userId, UUID token, CoverageProgressPhase phase) {
        return entityManager.createNativeQuery("""
                        UPDATE coverage_state SET progress_phase = :phase, progress_month = NULL, updated_at = NOW()
                        WHERE user_id = :userId AND processing_token = :token
                        """)
                .setParameter("userId", userId)
                .setParameter("token", token)
                .setParameter("phase", phase.name())
                .executeUpdate() > 0;
    }

    /** Deletes a month's tiles and returns the tiles it had, whose lifetime sums must be recomputed. */
    public List<CoverageTileKey> deleteMonthTiles(UUID userId, LocalDate month) {
        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery("""
                        WITH deleted AS (
                            DELETE FROM coverage_tile_months
                            WHERE user_id = :userId AND month = :month
                            RETURNING grid_m, tile_x, tile_y
                        )
                        SELECT grid_m, tile_x, tile_y FROM deleted
                        """)
                .setParameter("userId", userId)
                .setParameter("month", month)
                .getResultList();
        return toTileKeys(results);
    }

    public List<CoverageTileKey> findMonthTileKeys(UUID userId, LocalDate month) {
        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(
                        "SELECT grid_m, tile_x, tile_y FROM coverage_tile_months " +
                                "WHERE user_id = :userId AND month = :month")
                .setParameter("userId", userId)
                .setParameter("month", month)
                .getResultList();
        return toTileKeys(results);
    }

    /**
     * The newest usable point of a UTC month that is not past {@code cursor}: where a rebuild of the month stops.
     * Null when the month has no such point.
     */
    public CoverageProcessingCursor findMonthUpperBound(UUID userId, LocalDate month, CoverageProcessingCursor cursor) {
        if (cursor == null) {
            return null;
        }
        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery("""
                        SELECT gp.timestamp, gp.id
                        FROM gps_points gp
                        WHERE gp.user_id = :userId
                          AND gp.coordinates IS NOT NULL
                          AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                          AND gp.timestamp >= CAST(:monthStart AS timestamptz)
                          AND gp.timestamp < CAST(:monthEnd AS timestamptz)
                          AND (gp.timestamp, gp.id) <= (CAST(:cursorTs AS timestamptz),
                                                        COALESCE(CAST(:cursorPointId AS bigint), 9223372036854775807))
                        ORDER BY gp.timestamp DESC, gp.id DESC
                        LIMIT 1
                        """)
                .setParameter("userId", userId)
                .setParameter("maxAccuracy", CoverageDefaults.MAX_ACCURACY_METERS)
                .setParameter("monthStart", month.atStartOfDay(ZoneOffset.UTC).toInstant())
                .setParameter("monthEnd", month.plusMonths(1).atStartOfDay(ZoneOffset.UTC).toInstant())
                .setParameter("cursorTs", cursor.timestamp())
                .setParameter("cursorPointId", cursor.pointId())
                .getResultList();
        return results.isEmpty() ? null : toCursor(results.getFirst());
    }

    /** A cursor just before every point of a UTC month: a rebuild of the month processes the points after it. */
    public static CoverageProcessingCursor monthStartCursor(LocalDate month) {
        return new CoverageProcessingCursor(month.atStartOfDay(ZoneOffset.UTC).toInstant(), Long.MIN_VALUE);
    }

    /** The newest usable point after {@code lowerBound}, or null: where an append pass stops. */
    public CoverageProcessingCursor findProcessingUpperBound(UUID userId,
                                                             CoverageProcessingCursor lowerBound,
                                                             double maxAccuracyMeters) {
        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(
                        "SELECT gp.timestamp, gp.id " +
                                "FROM gps_points gp " +
                                "WHERE gp.user_id = :userId " +
                                "  AND gp.coordinates IS NOT NULL " +
                                "  AND gp.timestamp IS NOT NULL " +
                                "  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy) " +
                                "  AND (gp.timestamp, gp.id) > (COALESCE(CAST(:lowerTs AS timestamptz), CAST('-infinity' AS timestamptz)), " +
                                "                               COALESCE(CAST(:lowerPointId AS bigint), -1)) " +
                                "ORDER BY gp.timestamp DESC, gp.id DESC " +
                                "LIMIT 1")
                .setParameter("userId", userId)
                .setParameter("maxAccuracy", maxAccuracyMeters)
                .setParameter("lowerTs", lowerBound == null ? null : lowerBound.timestamp())
                .setParameter("lowerPointId", lowerBound == null ? null : lowerBound.pointId())
                .getResultList();

        return results.isEmpty() ? null : toCursor(results.getFirst());
    }

    /**
     * The last of the next {@code batchSize} usable points after {@code lowerBound}, not past {@code target} (no limit
     * when null), and how many points the batch holds. The count is taken over the limited rows only.
     */
    public CoverageBatchBound findBatchUpperBound(UUID userId,
                                                  CoverageProcessingCursor lowerBound,
                                                  CoverageProcessingCursor target,
                                                  double maxAccuracyMeters,
                                                  int batchSize) {
        Query query = entityManager.createNativeQuery(BATCH_UPPER_BOUND_SQL);
        bindBatchUpperBound(query, userId, lowerBound, target, maxAccuracyMeters, batchSize);
        @SuppressWarnings("unchecked")
        List<Object[]> results = query.getResultList();

        if (results.isEmpty()) {
            return null;
        }

        Object[] row = results.getFirst();
        return new CoverageBatchBound(toCursor(row), ((Number) row[2]).longValue());
    }

    static void bindBatchUpperBound(Query query,
                                    UUID userId,
                                    CoverageProcessingCursor lowerBound,
                                    CoverageProcessingCursor target,
                                    double maxAccuracyMeters,
                                    int batchSize) {
        query.setParameter("userId", userId)
                .setParameter("maxAccuracy", maxAccuracyMeters)
                .setParameter("lowerTs", lowerBound == null ? null : lowerBound.timestamp())
                .setParameter("lowerPointId", lowerBound == null ? null : lowerBound.pointId())
                .setParameter("targetTs", target == null ? null : target.timestamp())
                .setParameter("targetPointId", target == null ? null : target.pointId())
                .setParameter("batchSize", batchSize);
    }

    /**
     * The next {@code :batchSize} usable points after the cursor, up to the target, read in index order; the count
     * window runs over those limited rows only, then the last of them is the batch's upper bound.
     */
    static final String BATCH_UPPER_BOUND_SQL = """
            SELECT b.timestamp, b.id, b.points
            FROM (
                SELECT sub.timestamp, sub.id, COUNT(*) OVER () AS points
                FROM (
                    SELECT gp.timestamp, gp.id
                    FROM gps_points gp
                    WHERE gp.user_id = :userId
                      AND gp.coordinates IS NOT NULL
                      AND gp.timestamp IS NOT NULL
                      AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                      AND (gp.timestamp, gp.id) > (COALESCE(CAST(:lowerTs AS timestamptz), CAST('-infinity' AS timestamptz)),
                                                   COALESCE(CAST(:lowerPointId AS bigint), -1))
                      AND (gp.timestamp, gp.id) <= (COALESCE(CAST(:targetTs AS timestamptz), CAST('infinity' AS timestamptz)),
                                                    COALESCE(CAST(:targetPointId AS bigint), 9223372036854775807))
                    ORDER BY gp.timestamp ASC, gp.id ASC
                    LIMIT :batchSize
                ) sub
            ) b
            ORDER BY b.timestamp DESC, b.id DESC
            LIMIT 1
            """;

    /**
     * Settings for a coverage write transaction, set with {@code is_local} so they end with it. JIT compilation costs
     * more than these statements gain from it.
     */
    public void configureBatchSession() {
        entityManager.createNativeQuery("SELECT set_config('jit', 'off', true)").getSingleResult();
    }

    /** As {@link #configureBatchSession()}, with {@code work_mem} raised for a month or lifetime-tile rebuild. */
    public void configureRebuildSession(String workMem) {
        configureBatchSession();
        entityManager.createNativeQuery("SELECT set_config('work_mem', :workMem, true)")
                .setParameter("workMem", workMem)
                .getSingleResult();
    }

    /**
     * Adds the coverage of the points after {@code lowerBound} up to {@code upperBound} to the month tiles of
     * {@code gridSizes}, one of {@link CoverageDefaults#GRID_SIZE_PASSES}. Each sample counts in the UTC month of the
     * later point of its segment.
     *
     * @return the tiles written
     */
    public List<CoverageTileKey> mergeMonthTiles(UUID userId,
                                                 CoverageProcessingCursor lowerBound,
                                                 CoverageProcessingCursor upperBound,
                                                 List<Integer> gridSizes) {
        Query query = entityManager.createNativeQuery(mergeTilesSql(gridSizes));
        bindMergeTiles(query, userId, lowerBound, upperBound);
        @SuppressWarnings("unchecked")
        List<Object[]> results = query.getResultList();
        return toTileKeys(results);
    }

    static void bindMergeTiles(Query query,
                               UUID userId,
                               CoverageProcessingCursor lowerBound,
                               CoverageProcessingCursor upperBound) {
        query.setParameter("userId", userId)
                .setParameter("lowerTs", lowerBound == null ? null : lowerBound.timestamp())
                .setParameter("lowerPointId", lowerBound == null ? null : lowerBound.pointId())
                .setParameter("upperTs", upperBound.timestamp())
                .setParameter("upperPointId", upperBound.pointId())
                .setParameter("radiusMeters", CoverageDefaults.RADIUS_METERS)
                .setParameter("segmentizeMeters", CoverageDefaults.SEGMENTIZE_METERS)
                .setParameter("maxGapSeconds", CoverageDefaults.MAX_GAP_SECONDS)
                .setParameter("maxSpeedMps", CoverageDefaults.MAX_SPEED_MPS)
                .setParameter("maxAccuracy", CoverageDefaults.MAX_ACCURACY_METERS);
    }

    /**
     * The merge for {@code gridSizes}. A single grid is a literal, so the rows the aggregate holds and spills are as
     * narrow as they can be; several grids come from a {@code VALUES} list joined to each sample, and the grid becomes
     * part of the group key.
     */
    static String mergeTilesSql(List<Integer> gridSizes) {
        String sampleBounds;
        String gridKey;
        String gridValue;
        if (gridSizes.size() == 1) {
            String grid = String.valueOf(gridSizes.getFirst());
            sampleBounds = "SELECT " + SAMPLE_BOUNDS.replace("{grid}", grid) + ", s.month\n"
                    + "                FROM samples s";
            gridKey = "";
            gridValue = grid;
        } else {
            String gridRows = gridSizes.stream()
                    .map(grid -> "(" + grid + ")")
                    .collect(Collectors.joining(", "));
            sampleBounds = "SELECT b.grid_m, b.min_x, b.max_x, b.min_y, b.max_y, s.month\n"
                    + "                FROM samples s\n"
                    + "                CROSS JOIN LATERAL (\n"
                    + "                    SELECT g.grid_m, " + SAMPLE_BOUNDS.replace("{grid}", "g.grid_m") + "\n"
                    + "                    FROM (VALUES " + gridRows + ") AS g(grid_m)\n"
                    + "                    OFFSET 0\n"
                    + "                ) AS b";
            gridKey = "grid_m, ";
            gridValue = "grid_m";
        }
        return MERGE_TILES_SQL
                .replace("{sampleBounds}", sampleBounds)
                .replace("{gridKey}", gridKey)
                .replace("{gridValue}", gridValue)
                .replace("{cellOffsets}", CELL_OFFSET_ROWS);
    }

    /** First and last cell per axis within the radius of sample {@code s}, in the grid {@code {grid}}. */
    private static final String SAMPLE_BOUNDS =
            "floor((s.x - :radiusMeters) / {grid})::bigint AS min_x, "
                    + "floor((s.x + :radiusMeters) / {grid})::bigint AS max_x, "
                    + "floor((s.y - :radiusMeters) / {grid})::bigint AS min_y, "
                    + "floor((s.y + :radiusMeters) / {grid})::bigint AS max_y";

    /**
     * {@code (VALUES (0), (1), ...)} rows of cell offsets. A sample marks the cells within the radius, which span at
     * most {@code ceil(2 * radius / grid)} cells past the first one per axis.
     */
    private static final String CELL_OFFSET_ROWS = IntStream.rangeClosed(0, (int) Math.ceil(
                    2.0 * CoverageDefaults.RADIUS_METERS / Collections.min(CoverageDefaults.GRID_SIZES_METERS_ORDERED)))
            .mapToObj(offset -> "(" + offset + ")")
            .collect(Collectors.joining(", "));

    /**
     * Segments between consecutive points (anchored to the last usable point at or before the lower bound) are
     * sampled every {@code segmentizeMeters}; each sample and each point marks the cells within {@code radiusMeters} in
     * every grid of the statement (see {@link #mergeTilesSql}). A segment's samples count in the UTC month of its later
     * point, a point's in its own month. Samples that mark the same cells (same month, grid and cell range, as a stay
     * or a coarse grid produces over and over) are counted once with their number and expanded once, which gives the
     * same counts for a fraction of the work. The samples stream through the grid expansion and are never stored: the
     * {@code OFFSET 0} keeps the lateral grid list from being flattened into a join that could rescan the samples per
     * grid. Cursor bounds are row comparisons, which stay index ranges in generic plans. Cell offsets come from a small
     * {@code VALUES} list instead of {@code generate_series}, whose 1000-row estimate made the planner cost the
     * statement in the billions.
     * <p>
     * Cells are packed into tiles of 64 x 64 ({@code tile = cell >> 6}, {@code idx = (cell_x & 63) << 6 | cell_y & 63},
     * which also holds for negative cells) and merged into the month tiles in key order.
     */
    private static final String MERGE_TILES_SQL = """
            WITH anchor AS (
                SELECT gp.timestamp, gp.id, gp.coordinates
                FROM gps_points gp
                WHERE gp.user_id = :userId
                  AND gp.coordinates IS NOT NULL
                  AND gp.timestamp IS NOT NULL
                  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                  AND CAST(:lowerTs AS timestamptz) IS NOT NULL
                  AND (gp.timestamp, gp.id) <= (CAST(:lowerTs AS timestamptz),
                                                COALESCE(CAST(:lowerPointId AS bigint), 9223372036854775807))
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
                  AND (gp.timestamp, gp.id) > (COALESCE(CAST(:lowerTs AS timestamptz), CAST('-infinity' AS timestamptz)),
                                               COALESCE(CAST(:lowerPointId AS bigint), -1))
                  AND (gp.timestamp, gp.id) <= (CAST(:upperTs AS timestamptz), CAST(:upperPointId AS bigint))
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
                  AND dt_s <= :maxGapSeconds
                  AND (dist_m / dt_s) <= :maxSpeedMps
            ),
            samples AS (
                SELECT ST_X(d.geom) AS x, ST_Y(d.geom) AS y, f.month
                FROM filtered f
                CROSS JOIN LATERAL ST_DumpPoints(ST_Segmentize(f.seg, :segmentizeMeters)) AS d
                UNION ALL
                SELECT ST_X(geom), ST_Y(geom), CAST(date_trunc('month', timestamp AT TIME ZONE 'UTC') AS date)
                FROM new_points
            ),
            sample_bounds AS (
                {sampleBounds}
            ),
            weighted AS (
                SELECT month, {gridKey}min_x, max_x, min_y, max_y, COUNT(*) AS samples
                FROM sample_bounds
                GROUP BY month, {gridKey}min_x, max_x, min_y, max_y
            ),
            expanded AS (
                SELECT b.month, {gridKey}b.min_x + ox.o AS cell_x, b.min_y + oy.o AS cell_y, b.samples
                FROM weighted b
                JOIN (VALUES {cellOffsets}) AS ox(o) ON b.min_x + ox.o <= b.max_x
                JOIN (VALUES {cellOffsets}) AS oy(o) ON b.min_y + oy.o <= b.max_y
            ),
            aggregated AS (
                SELECT month, {gridKey}cell_x, cell_y, SUM(samples) AS hits
                FROM expanded
                GROUP BY month, {gridKey}cell_x, cell_y
            ),
            merged AS (
                INSERT INTO coverage_tile_months AS t (user_id, month, grid_m, tile_x, tile_y, cell_idx, cell_count)
                SELECT :userId, month, {gridValue}, cell_x >> 6, cell_y >> 6,
                       array_agg(CAST(((cell_x & 63) << 6) | (cell_y & 63) AS smallint) ORDER BY cell_x, cell_y),
                       array_agg(CAST(hits AS integer) ORDER BY cell_x, cell_y)
                FROM aggregated
                GROUP BY month, {gridKey}cell_x >> 6, cell_y >> 6
                ORDER BY 2, 3, 4, 5
                ON CONFLICT (user_id, month, grid_m, tile_x, tile_y) DO UPDATE
                SET (cell_idx, cell_count) = (SELECT m.cell_idx, m.cell_count
                                              FROM coverage_merge_cells(t.cell_idx, t.cell_count,
                                                                        EXCLUDED.cell_idx, EXCLUDED.cell_count) AS m)
                RETURNING grid_m, tile_x, tile_y
            )
            SELECT DISTINCT grid_m, tile_x, tile_y FROM merged
            """;

    /**
     * Recomputes the lifetime tiles {@code keys} as the sum of their month tiles, deleting those with no month tiles
     * left. Tiles whose sum did not change are not written.
     *
     * @return the number of lifetime tiles written or deleted
     */
    public int recomputeLifetimeTiles(UUID userId, Collection<CoverageTileKey> keys) {
        if (keys.isEmpty()) {
            return 0;
        }
        Object result = entityManager.createNativeQuery(RECOMPUTE_TILES_SQL)
                .setParameter("userId", userId)
                .setParameter("grids", arrayLiteral(keys, key -> String.valueOf(key.gridMeters())))
                .setParameter("tileXs", arrayLiteral(keys, key -> String.valueOf(key.tileX())))
                .setParameter("tileYs", arrayLiteral(keys, key -> String.valueOf(key.tileY())))
                .getSingleResult();
        return ((Number) result).intValue();
    }

    /** The sum of the month tiles of lifetime tile {@code k}, as one row of sorted cells, or nulls when there are none. */
    private static final String SUM_MONTH_TILES = """
            SELECT array_agg(c.idx ORDER BY c.idx) AS cell_idx, array_agg(c.cnt ORDER BY c.idx) AS cell_count
            FROM (
                SELECT u.idx, sum(u.cnt) AS cnt
                FROM coverage_tile_months m
                CROSS JOIN LATERAL unnest(m.cell_idx, m.cell_count) AS u(idx, cnt)
                WHERE m.user_id = :userId AND m.grid_m = k.grid_m AND m.tile_x = k.tile_x AND m.tile_y = k.tile_y
                GROUP BY u.idx
            ) c
            """;

    /** Keys arrive as array literals; each tile is summed on its own, so the work per tile is bounded. */
    static final String RECOMPUTE_TILES_SQL = """
            WITH keys AS (
                SELECT DISTINCT k.grid_m, k.tile_x, k.tile_y
                FROM unnest(CAST(:grids AS integer[]), CAST(:tileXs AS bigint[]), CAST(:tileYs AS bigint[]))
                    AS k(grid_m, tile_x, tile_y)
            ),
            summed AS (
                SELECT k.grid_m, k.tile_x, k.tile_y, s.cell_idx, s.cell_count
                FROM keys k
                CROSS JOIN LATERAL (
            """ + SUM_MONTH_TILES + """
                ) s
            ),
            gone AS (
                DELETE FROM coverage_tiles t
                USING summed s
                WHERE t.user_id = :userId
                  AND t.grid_m = s.grid_m AND t.tile_x = s.tile_x AND t.tile_y = s.tile_y
                  AND s.cell_idx IS NULL
                RETURNING 1
            ),
            saved AS (
                INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count)
                SELECT :userId, grid_m, tile_x, tile_y, cell_idx, cell_count
                FROM summed
                WHERE cell_idx IS NOT NULL
                ORDER BY 2, 3, 4
                ON CONFLICT (user_id, grid_m, tile_x, tile_y) DO UPDATE
                SET cell_idx = EXCLUDED.cell_idx, cell_count = EXCLUDED.cell_count
                WHERE (coverage_tiles.cell_idx, coverage_tiles.cell_count)
                      IS DISTINCT FROM (EXCLUDED.cell_idx, EXCLUDED.cell_count)
                RETURNING 1
            )
            SELECT (SELECT count(*) FROM gone) + (SELECT count(*) FROM saved)
            """;

    /** Replaces all of the user's lifetime tiles with the sums of their month tiles, written in key order. */
    public void rebuildLifetimeTiles(UUID userId) {
        entityManager.createNativeQuery("DELETE FROM coverage_tiles WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate();
        entityManager.createNativeQuery(REBUILD_TILES_SQL)
                .setParameter("userId", userId)
                .executeUpdate();
    }

    static final String REBUILD_TILES_SQL = """
            INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count)
            SELECT :userId, k.grid_m, k.tile_x, k.tile_y, s.cell_idx, s.cell_count
            FROM (
                SELECT DISTINCT grid_m, tile_x, tile_y
                FROM coverage_tile_months
                WHERE user_id = :userId
            ) k
            CROSS JOIN LATERAL (
            """ + SUM_MONTH_TILES + """
            ) s
            ORDER BY 2, 3, 4
            """;

    /**
     * The last statement of a run's write transaction: moves the cursor when {@code cursor} is given, clears the
     * lifetime-tile rebuild flag when asked, and bumps the revision when the lifetime tiles changed.
     *
     * @return false when {@code token} no longer holds the processing flag; the caller must roll back
     */
    public boolean commitRunState(UUID userId,
                                  UUID token,
                                  CoverageProcessingCursor cursor,
                                  boolean lifetimeTilesChanged,
                                  boolean lifetimeTilesRebuilt) {
        return entityManager.createNativeQuery("""
                        UPDATE coverage_state SET
                            last_processed = CASE WHEN :moveCursor THEN CAST(:lastProcessed AS timestamptz)
                                                  ELSE last_processed END,
                            last_processed_point_id = CASE WHEN :moveCursor THEN CAST(:lastProcessedPointId AS bigint)
                                                           ELSE last_processed_point_id END,
                            rollup_rebuild_needed = rollup_rebuild_needed AND NOT :rebuilt,
                            revision = revision + CASE WHEN :changed THEN 1 ELSE 0 END,
                            updated_at = NOW()
                        WHERE user_id = :userId AND processing_token = :token
                        """)
                .setParameter("userId", userId)
                .setParameter("token", token)
                .setParameter("moveCursor", cursor != null)
                .setParameter("lastProcessed", cursor == null ? null : cursor.timestamp())
                .setParameter("lastProcessedPointId", cursor == null ? null : cursor.pointId())
                .setParameter("changed", lifetimeTilesChanged)
                .setParameter("rebuilt", lifetimeTilesRebuilt)
                .executeUpdate() > 0;
    }

    public List<UUID> findUsersWithPendingCoverage(double maxAccuracyMeters) {
        @SuppressWarnings("unchecked")
        List<Object> results = entityManager.createNativeQuery(USERS_WITH_PENDING_COVERAGE_SQL)
                .setParameter("maxAccuracy", maxAccuracyMeters)
                .getResultList();

        return results.stream()
                .map(row -> UUID.fromString(row.toString()))
                .toList();
    }

    /**
     * Enabled, idle users with work: a usable point after their cursor, a marked month, a pending full build or
     * lifetime-tile rebuild, or coverage that was never built. The new-point check is one probe of the
     * {@code (user_id, timestamp, id)} index from the cursor; the lateral {@code LIMIT 1} keeps PostgreSQL from
     * turning it into a semi join over every user's points, which an {@code EXISTS} allows.
     */
    static final String USERS_WITH_PENDING_COVERAGE_SQL = """
            SELECT u.id
            FROM users u
            LEFT JOIN coverage_state cs ON cs.user_id = u.id
            LEFT JOIN LATERAL (
                SELECT 1 AS found
                FROM gps_points gp
                WHERE gp.user_id = u.id
                  AND (gp.timestamp, gp.id) > (COALESCE(cs.last_processed, CAST('-infinity' AS timestamptz)),
                                               COALESCE(cs.last_processed_point_id, -1))
                  AND gp.coordinates IS NOT NULL
                  AND (gp.accuracy IS NULL OR gp.accuracy <= :maxAccuracy)
                ORDER BY gp.timestamp, gp.id
                LIMIT 1
            ) new_point ON true
            WHERE u.is_active = true
              AND u.coverage_enabled = true
              AND (new_point.found IS NOT NULL
                   OR cs.user_id IS NULL
                   OR NOT cs.tracking
                   OR cs.full_build_requested
                   OR cs.rollup_rebuild_needed
                   OR EXISTS (SELECT 1 FROM coverage_dirty_months d WHERE d.user_id = u.id))
              AND (cs.processing IS NULL OR cs.processing = false)
            """;

    public CoverageStatusSnapshot findCoverageStatusSnapshot(UUID userId) {
        try {
            Object[] result = (Object[]) entityManager.createNativeQuery("""
                            SELECT u.coverage_enabled,
                                   COALESCE(cs.processing, false),
                                   EXISTS (SELECT 1 FROM coverage_tiles t WHERE t.user_id = u.id),
                                   cs.last_processed,
                                   cs.processing_started_at,
                                   COALESCE(cs.full_build_requested, false),
                                   COALESCE(cs.rollup_rebuild_needed, false),
                                   cs.progress_month,
                                   (SELECT count(*) FROM coverage_dirty_months d WHERE d.user_id = u.id),
                                   COALESCE(cs.revision, 0),
                                   cs.progress_phase,
                                   cs.last_failure_at,
                                   cs.last_failure_phase,
                                   cs.last_failure_month
                            FROM users u
                            LEFT JOIN coverage_state cs ON cs.user_id = u.id
                            WHERE u.id = :userId
                            """)
                    .setParameter("userId", userId)
                    .getSingleResult();

            boolean processing = Boolean.TRUE.equals(result[1]);
            boolean fullBuildRequested = Boolean.TRUE.equals(result[5]);
            boolean rebuilding = Boolean.TRUE.equals(result[6]);
            long monthsRemaining = ((Number) result[8]).longValue();
            return new CoverageStatusSnapshot(
                    Boolean.TRUE.equals(result[0]),
                    processing,
                    Boolean.TRUE.equals(result[2]),
                    TimestampUtils.getInstantSafe(result[3]),
                    TimestampUtils.getInstantSafe(result[4]),
                    progress(processing, toPhase(result[10]), fullBuildRequested, rebuilding, monthsRemaining,
                            toLocalDate(result[7])),
                    ((Number) result[9]).longValue(),
                    rebuilding || fullBuildRequested,
                    result[11] == null ? null : new CoverageFailure(TimestampUtils.getInstantSafe(result[11]),
                            toPhase(result[12]), toLocalDate(result[13]))
            );
        } catch (NoResultException e) {
            return new CoverageStatusSnapshot(false, false, false, null, null, null, 0, false, null);
        }
    }

    /**
     * While a run holds the flag, progress is what it recorded it is doing. Otherwise it is derived from what is left
     * to do, so it survives stops and restarts without being repaired.
     */
    static CoverageProgress progress(boolean processing,
                                     CoverageProgressPhase runPhase,
                                     boolean fullBuildRequested,
                                     boolean rebuilding,
                                     long monthsRemaining,
                                     LocalDate progressMonth) {
        if (processing && runPhase != null) {
            return new CoverageProgress(runPhase, monthsRemaining,
                    runPhase == CoverageProgressPhase.REBUILDING ? progressMonth : null);
        }
        if (fullBuildRequested) {
            return new CoverageProgress(CoverageProgressPhase.PLANNING, monthsRemaining, null);
        }
        if (monthsRemaining > 0) {
            return new CoverageProgress(CoverageProgressPhase.REBUILDING, monthsRemaining, progressMonth);
        }
        if (rebuilding) {
            return new CoverageProgress(CoverageProgressPhase.UPDATING_MAP, 0, null);
        }
        // A run that has not started a phase yet, such as one with nothing to do: no progress to report.
        return null;
    }

    /**
     * Cells inside the bounding box, in {@code (cell_x, cell_y)} order. At most {@code limit} cells are returned;
     * {@code truncated} says whether the box holds more.
     */
    public CoverageCells findCoverageCells(UUID userId,
                                           double minLon,
                                           double minLat,
                                           double maxLon,
                                           double maxLat,
                                           int gridMeters,
                                           int limit) {
        Query query = entityManager.createNativeQuery(CELLS_SQL);
        bindCellsQuery(query, userId, minLon, minLat, maxLon, maxLat, gridMeters, limit + 1);

        @SuppressWarnings("unchecked")
        List<Object[]> results = query.getResultList();

        List<long[]> cells = results.stream()
                .limit(limit)
                .map(row -> new long[]{
                        ((Number) row[0]).longValue(),
                        ((Number) row[1]).longValue(),
                        ((Number) row[2]).longValue()
                })
                .toList();
        return new CoverageCells(gridMeters, results.size() > limit, cells);
    }

    static void bindCellsQuery(Query query,
                               UUID userId,
                               double minLon,
                               double minLat,
                               double maxLon,
                               double maxLat,
                               int gridMeters,
                               int limit) {
        query.setParameter("userId", userId)
                .setParameter("gridMeters", gridMeters)
                .setParameter("minLon", minLon)
                .setParameter("minLat", minLat)
                .setParameter("maxLon", maxLon)
                .setParameter("maxLat", maxLat)
                .setParameter("limit", limit);
    }

    /** The cells of a map tile, which {@link CoverageTileRange} bounds, so no limit is needed. */
    public List<long[]> findTileCells(UUID userId, CoverageTileRange range) {
        Query query = entityManager.createNativeQuery(TILE_CELLS_SQL);
        bindTileCellsQuery(query, userId, range);

        @SuppressWarnings("unchecked")
        List<Object[]> results = query.getResultList();
        return results.stream()
                .map(row -> new long[]{
                        ((Number) row[0]).longValue(),
                        ((Number) row[1]).longValue(),
                        ((Number) row[2]).longValue()
                })
                .toList();
    }

    static void bindTileCellsQuery(Query query, UUID userId, CoverageTileRange range) {
        query.setParameter("userId", userId)
                .setParameter("gridMeters", range.gridMeters())
                .setParameter("minCellX", range.minCellX())
                .setParameter("maxCellX", range.maxCellX())
                .setParameter("minCellY", range.minCellY())
                .setParameter("maxCellY", range.maxCellY());
    }

    /**
     * The lifetime tiles that intersect the box are a primary-key range; their cells are unpacked and kept when they
     * fall inside the box. The box bounds are scalar subqueries, so they reach the index as range conditions. A
     * {@code box} CTE with the cell range {@code min_x}, {@code max_x}, {@code min_y}, {@code max_y} comes first.
     */
    private static final String CELLS_IN_BOX_SQL = """
            SELECT c.cell_x, c.cell_y, c.cnt
            FROM (
                SELECT (t.tile_x << 6) | CAST(u.idx >> 6 AS bigint) AS cell_x,
                       (t.tile_y << 6) | CAST(u.idx & 63 AS bigint) AS cell_y,
                       u.cnt
                FROM coverage_tiles t
                CROSS JOIN LATERAL unnest(t.cell_idx, t.cell_count) AS u(idx, cnt)
                WHERE t.user_id = :userId
                  AND t.grid_m = :gridMeters
                  AND t.tile_x BETWEEN (SELECT min_x >> 6 FROM box) AND (SELECT max_x >> 6 FROM box)
                  AND t.tile_y BETWEEN (SELECT min_y >> 6 FROM box) AND (SELECT max_y >> 6 FROM box)
            ) c
            WHERE c.cell_x BETWEEN (SELECT min_x FROM box) AND (SELECT max_x FROM box)
              AND c.cell_y BETWEEN (SELECT min_y FROM box) AND (SELECT max_y FROM box)
            ORDER BY c.cell_x, c.cell_y
            """;

    static final String CELLS_SQL = """
            WITH box AS (
                SELECT CAST(floor(ST_X(b.min_pt) / :gridMeters) AS bigint) AS min_x,
                       CAST(floor(ST_X(b.max_pt) / :gridMeters) AS bigint) AS max_x,
                       CAST(floor(ST_Y(b.min_pt) / :gridMeters) AS bigint) AS min_y,
                       CAST(floor(ST_Y(b.max_pt) / :gridMeters) AS bigint) AS max_y
                FROM (
                    SELECT ST_Transform(ST_SetSRID(ST_MakePoint(:minLon, :minLat), 4326), 3857) AS min_pt,
                           ST_Transform(ST_SetSRID(ST_MakePoint(:maxLon, :maxLat), 4326), 3857) AS max_pt
                ) b
            )
            """ + CELLS_IN_BOX_SQL + "LIMIT :limit\n";

    static final String TILE_CELLS_SQL = """
            WITH box AS (
                SELECT CAST(:minCellX AS bigint) AS min_x,
                       CAST(:maxCellX AS bigint) AS max_x,
                       CAST(:minCellY AS bigint) AS min_y,
                       CAST(:maxCellY AS bigint) AS max_y
            )
            """ + CELLS_IN_BOX_SQL;

    public long countCoverageCells(UUID userId, int gridMeters) {
        Object result = entityManager.createNativeQuery(
                        "SELECT COALESCE(sum(cardinality(cell_idx)), 0) FROM coverage_tiles " +
                                "WHERE user_id = :userId AND grid_m = :gridMeters")
                .setParameter("userId", userId)
                .setParameter("gridMeters", gridMeters)
                .getSingleResult();

        return result == null ? 0L : ((Number) result).longValue();
    }

    private static List<CoverageTileKey> toTileKeys(List<Object[]> rows) {
        return rows.stream()
                .map(row -> new CoverageTileKey(
                        ((Number) row[0]).intValue(),
                        ((Number) row[1]).longValue(),
                        ((Number) row[2]).longValue()))
                .toList();
    }

    private static CoverageProcessingCursor toCursor(Object[] row) {
        return new CoverageProcessingCursor(
                TimestampUtils.getInstantSafe(row[0]),
                row[1] == null ? null : ((Number) row[1]).longValue());
    }

    private static CoverageProgressPhase toPhase(Object value) {
        return value == null ? null : CoverageProgressPhase.valueOf(value.toString());
    }

    private static LocalDate toLocalDate(Object value) {
        if (value == null) {
            return null;
        }
        if (value instanceof LocalDate date) {
            return date;
        }
        return ((Date) value).toLocalDate();
    }

    /** A PostgreSQL array literal such as {@code {1,2,3}}, cast to an array type in the statement. */
    private static String arrayLiteral(Collection<CoverageTileKey> keys, Function<CoverageTileKey, String> value) {
        return keys.stream().map(value).collect(Collectors.joining(",", "{", "}"));
    }
}
