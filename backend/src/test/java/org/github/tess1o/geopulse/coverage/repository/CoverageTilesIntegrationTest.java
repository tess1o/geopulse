package org.github.tess1o.geopulse.coverage.repository;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;
import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.service.CoverageBatchProcessor;
import org.github.tess1o.geopulse.coverage.service.CoverageService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.time.LocalDate;
import java.util.ArrayList;
import java.util.List;
import java.util.Random;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Coverage stored as month and lifetime tiles must equal what the per-cell implementation computed: the same cells
 * with the same counts in every grid ({@link CoverageReference}), however the history is built, appended to or
 * changed, and the lifetime tiles must equal the sum of the month tiles.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class CoverageTilesIntegrationTest {

    private static final double METERS_PER_DEG_LAT = 111_320.0;
    /** A day that ends a month, so segments and gaps cross into the next one. */
    private static final Instant MONTH_END = Instant.parse("2026-03-31T23:30:00Z");

    @Inject
    CoverageService coverageService;

    @Inject
    CoverageBatchProcessor coverageBatchProcessor;

    @Inject
    CoverageRepository coverageRepository;

    @Inject
    TimelineSeeder seed;

    @Inject
    EntityManager entityManager;

    @Test
    void fullBuildMatchesThePerCellImplementation() {
        UUID userId = userWith(history(MONTH_END, 50.4501, 30.5234, 1));

        run(userId);

        assertMatchesReference(userId);
        assertThat(months(userId)).containsExactly(LocalDate.parse("2026-03-01"), LocalDate.parse("2026-04-01"));
        assertThat(dirtyMonths(userId)).isEmpty();
    }

    @Test
    void negativeCoordinatesMatch() {
        UUID userId = userWith(history(MONTH_END, -33.8688, -70.6693, 2));

        run(userId);

        assertMatchesReference(userId);
    }

    @Test
    void smallChunksMatchOneLargeChunk() {
        UUID userId = userWith(history(MONTH_END, 50.4501, 30.5234, 3));
        UUID lease = coverageRepository.tryStartProcessing(userId);
        try {
            coverageBatchProcessor.planFullBuild(userId, lease);
            CoverageDirtyMonth month;
            while ((month = coverageBatchProcessor.findNextDirtyMonth(userId)) != null) {
                coverageBatchProcessor.rebuildMonth(userId, lease, month, 37);
            }
            coverageBatchProcessor.rebuildLifetimeTiles(userId, lease);
        } finally {
            coverageRepository.finishProcessing(userId, lease, false);
        }

        assertMatchesReference(userId);
    }

    @Test
    void appendingInSmallChunksAcrossTheMonthEndMatches() {
        List<SeedPoint> history = history(MONTH_END, 50.4501, 30.5234, 4);
        UUID userId = userWith(history.subList(0, 100));
        run(userId);
        addPoints(userId, history.subList(100, history.size()));

        UUID lease = coverageRepository.tryStartProcessing(userId);
        try {
            CoverageProcessingCursor cursor = coverageBatchProcessor.findProcessingCursor(userId);
            CoverageProcessingCursor upper = coverageBatchProcessor.findAppendUpperBound(userId, cursor);
            while ((cursor = nextChunk(userId, lease, cursor, upper)) != null) {
                assertThat(CoverageReference.lifetimeCells(entityManager, userId))
                        .as("the lifetime tiles follow each appended chunk")
                        .containsExactlyElementsOf(CoverageReference.summedMonthCells(entityManager, userId));
            }
        } finally {
            coverageRepository.finishProcessing(userId, lease, false);
        }

        assertMatchesReference(userId);
        assertThat(dirtyMonths(userId)).as("appending marks nothing").isEmpty();
    }

    @Test
    void editsDeletesAndBackdatedPointsRebuildOnlyTheirMonths() {
        Instant february = Instant.parse("2026-02-10T08:00:00Z");
        List<SeedPoint> history = new ArrayList<>(history(february, 50.4501, 30.5234, 5));
        history.addAll(history(MONTH_END, 50.4501, 30.5234, 6));
        UUID userId = userWith(history);
        run(userId);
        long februaryRowVersion = monthRowVersion(userId, LocalDate.parse("2026-02-01"));

        QuarkusTransaction.requiringNew().run(() -> {
            // The last point of March, whose successor is in April, and a point in the middle of April.
            entityManager.createNativeQuery("""
                            DELETE FROM gps_points WHERE id IN (
                                (SELECT id FROM gps_points WHERE user_id = :userId AND timestamp < '2026-04-01'
                                 ORDER BY timestamp DESC, id DESC LIMIT 1),
                                (SELECT id FROM gps_points WHERE user_id = :userId AND timestamp > '2026-04-01 00:05'
                                 ORDER BY timestamp, id LIMIT 1))
                            """)
                    .setParameter("userId", userId)
                    .executeUpdate();
            entityManager.createNativeQuery("""
                            UPDATE gps_points SET coordinates = ST_Translate(coordinates, 0.001, 0.001)
                            WHERE id = (SELECT id FROM gps_points WHERE user_id = :userId
                                        AND timestamp >= '2026-03-31 23:40' ORDER BY timestamp, id LIMIT 1)
                            """)
                    .setParameter("userId", userId)
                    .executeUpdate();
        });
        assertThat(dirtyMonths(userId)).containsExactly(LocalDate.parse("2026-03-01"), LocalDate.parse("2026-04-01"),
                LocalDate.parse("2026-05-01"));

        run(userId);

        assertMatchesReference(userId);
        assertThat(monthRowVersion(userId, LocalDate.parse("2026-02-01")))
                .as("February was not touched").isEqualTo(februaryRowVersion);

        addPoints(userId, history(Instant.parse("2026-01-05T08:00:00Z"), 50.46, 30.53, 7));
        assertThat(dirtyMonths(userId)).as("a back-dated import marks its month and the next")
                .containsExactly(LocalDate.parse("2026-01-01"), LocalDate.parse("2026-02-01"));

        run(userId);

        assertMatchesReference(userId);
    }

    @Test
    void manyChangedMonthsRebuildTheLifetimeTilesOnceAtTheEnd() {
        List<SeedPoint> history = new ArrayList<>();
        for (int month = 0; month < 14; month++) {
            history.addAll(history(Instant.parse("2025-01-10T08:00:00Z").plus(java.time.Duration.ofDays(31L * month)),
                    50.45 + month * 0.01, 30.52, 20 + month));
        }
        UUID userId = userWith(history);
        run(userId);
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery("""
                        DELETE FROM gps_points WHERE id IN (
                            SELECT DISTINCT ON (date_trunc('month', timestamp)) id FROM gps_points
                            WHERE user_id = :userId ORDER BY date_trunc('month', timestamp), timestamp)
                        """)
                .setParameter("userId", userId)
                .executeUpdate());
        assertThat(dirtyMonths(userId)).hasSizeGreaterThan(CoverageDefaults.MAX_MONTHS_FOR_INCREMENTAL_ROLLUP);

        UUID lease = coverageRepository.tryStartProcessing(userId);
        try {
            coverageBatchProcessor.startMonth(userId, lease, dirtyMonths(userId).getFirst());
            assertThat(coverageBatchProcessor.isRollupRebuildNeeded(userId))
                    .as("more than %d months switch to one rebuild at the end",
                            CoverageDefaults.MAX_MONTHS_FOR_INCREMENTAL_ROLLUP).isTrue();
        } finally {
            coverageRepository.finishProcessing(userId, lease, false);
        }
        run(userId);

        assertThat(coverageBatchProcessor.isRollupRebuildNeeded(userId)).isFalse();
        assertMatchesReference(userId);
    }

    @Test
    void deletingEveryPointOfAMonthRemovesItsTiles() {
        List<SeedPoint> history = new ArrayList<>(history(Instant.parse("2026-01-10T08:00:00Z"), 50.45, 30.52, 8));
        history.addAll(history(Instant.parse("2026-03-10T08:00:00Z"), 50.45, 30.52, 9));
        UUID userId = userWith(history);
        run(userId);
        assertThat(months(userId)).contains(LocalDate.parse("2026-01-01"));

        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "DELETE FROM gps_points WHERE user_id = :userId AND timestamp < '2026-02-01'")
                .setParameter("userId", userId)
                .executeUpdate());
        run(userId);

        assertThat(months(userId)).containsExactly(LocalDate.parse("2026-03-01"));
        assertMatchesReference(userId);
    }

    @Test
    void deletingTheWholeHistoryEmptiesCoverage() {
        UUID userId = userWith(history(MONTH_END, 50.4501, 30.5234, 10));
        run(userId);

        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "DELETE FROM gps_points WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate());
        run(userId);

        assertThat(months(userId)).isEmpty();
        assertThat(CoverageReference.lifetimeCells(entityManager, userId)).isEmpty();
    }

    @Test
    void fullBuildOfAnEmptyHistoryFinishesTheRebuild() {
        UUID userId = userWith(List.of());

        run(userId);

        assertThat(QuarkusTransaction.requiringNew().call(() -> coverageRepository.isRebuilding(userId))).isFalse();
        assertThat(QuarkusTransaction.requiringNew().call(() -> coverageRepository.isFullBuildNeeded(userId)))
                .as("tracked from now on").isFalse();
    }

    @Test
    void recalculationRebuildsWhatWasLostOrChangedBehindTheTriggers() {
        UUID userId = userWith(history(MONTH_END, 50.4501, 30.5234, 11));
        run(userId);
        List<String> built = CoverageReference.lifetimeCells(entityManager, userId);
        QuarkusTransaction.requiringNew().run(() -> {
            entityManager.createNativeQuery("DELETE FROM coverage_tile_months WHERE user_id = :userId AND month = '2026-04-01'")
                    .setParameter("userId", userId)
                    .executeUpdate();
            entityManager.createNativeQuery("DELETE FROM coverage_tiles WHERE user_id = :userId")
                    .setParameter("userId", userId)
                    .executeUpdate();
        });

        coverageService.requestFullBuild(userId);
        run(userId);

        assertThat(CoverageReference.lifetimeCells(entityManager, userId)).containsExactlyElementsOf(built);
    }

    @Test
    void segmentsAcrossTheMonthEndAtTheGapLimitFollowEdits() {
        double startLat = 50.45;
        double metersPerDegLon = METERS_PER_DEG_LAT * Math.cos(Math.toRadians(startLat));
        List<SeedPoint> points = new ArrayList<>();
        Instant walk = Instant.parse("2026-01-31T23:50:00Z");
        for (int i = 0; i < 16; i++) {
            points.add(point(walk.plusSeconds(30L * i), 20.0 * i, 0, startLat, 30.52, metersPerDegLon, 5.0));
        }
        // 300 s after the last January point: the segment counts, in February, the month of its later point.
        points.add(point(Instant.parse("2026-02-01T00:02:30Z"), 350, 0, startLat, 30.52, metersPerDegLon, 5.0));
        // 301 s later: no segment.
        Instant afterGap = Instant.parse("2026-02-01T00:07:31Z");
        for (int i = 0; i < 6; i++) {
            points.add(point(afterGap.plusSeconds(30L * i), 380 + 20.0 * i, 0, startLat, 30.52, metersPerDegLon,
                    5.0));
        }
        UUID userId = userWith(points);
        run(userId);
        assertThat(months(userId)).containsExactly(LocalDate.parse("2026-01-01"), LocalDate.parse("2026-02-01"));
        assertMatchesReference(userId);

        execute(userId, "UPDATE gps_points SET coordinates = ST_Translate(coordinates, 0, 0.0003) "
                + "WHERE user_id = :userId AND timestamp = TIMESTAMPTZ '2026-01-31T23:57:30Z'");
        assertThat(dirtyMonths(userId)).containsExactly(LocalDate.parse("2026-01-01"), LocalDate.parse("2026-02-01"));
        run(userId);
        assertMatchesReference(userId);

        execute(userId, "DELETE FROM gps_points WHERE user_id = :userId "
                + "AND timestamp = TIMESTAMPTZ '2026-02-01T00:02:30Z'");
        run(userId);
        assertMatchesReference(userId);
    }

    @Test
    void deletingOrMovingPointsAroundTheCursorKeepsCoverageExact() {
        UUID userId = userWith(history(Instant.parse("2026-02-10T08:00:00Z"), 50.45, 30.52, 12));
        run(userId);

        execute(userId, "DELETE FROM gps_points WHERE id = (SELECT id FROM gps_points WHERE user_id = :userId "
                + "ORDER BY timestamp DESC, id DESC LIMIT 1)");
        addPoints(userId, history(Instant.parse("2026-02-10T10:00:00Z"), 50.46, 30.53, 13));
        run(userId);
        assertMatchesReference(userId);

        addPoints(userId, history(Instant.parse("2026-03-05T08:00:00Z"), 50.47, 30.54, 14));
        // An old point moves past the cursor, and a point not processed yet moves back before it.
        execute(userId, "UPDATE gps_points SET timestamp = TIMESTAMPTZ '2026-03-06T12:00:00Z' WHERE id = "
                + "(SELECT id FROM gps_points WHERE user_id = :userId ORDER BY timestamp, id LIMIT 1)");
        execute(userId, "UPDATE gps_points SET timestamp = TIMESTAMPTZ '2026-02-10T07:30:00Z' WHERE id = "
                + "(SELECT id FROM gps_points WHERE user_id = :userId AND timestamp >= '2026-03-05' "
                + "ORDER BY timestamp, id LIMIT 1)");
        run(userId);
        assertMatchesReference(userId);
    }

    private void execute(UUID userId, String sql) {
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(sql)
                .setParameter("userId", userId)
                .executeUpdate());
    }

    private CoverageProcessingCursor nextChunk(UUID userId, UUID lease, CoverageProcessingCursor cursor,
                                               CoverageProcessingCursor upper) {
        return upper == null ? null : coverageBatchProcessor.appendChunk(userId, lease, cursor, upper, 37);
    }

    private void run(UUID userId) {
        UUID lease = coverageRepository.tryStartProcessing(userId);
        assertThat(lease).isNotNull();
        try {
            assertThat(coverageService.processUserCoverage(userId, lease)).isTrue();
        } finally {
            coverageRepository.finishProcessing(userId, lease, false);
        }
    }

    private void assertMatchesReference(UUID userId) {
        List<String> expected = CoverageReference.expectedCells(entityManager, userId);
        for (int grid : CoverageDefaults.GRID_SIZES_METERS_ORDERED) {
            assertThat(expected).as("grid %d has cells", grid).anyMatch(cell -> cell.startsWith(grid + ","));
        }
        assertThat(CoverageReference.lifetimeCells(entityManager, userId)).containsExactlyElementsOf(expected);
        assertThat(CoverageReference.summedMonthCells(entityManager, userId)).containsExactlyElementsOf(expected);
    }

    @SuppressWarnings("unchecked")
    private List<LocalDate> months(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object>) entityManager.createNativeQuery(
                        "SELECT DISTINCT month FROM coverage_tile_months WHERE user_id = :userId ORDER BY month")
                .setParameter("userId", userId)
                .getResultList())
                .stream().map(CoverageTilesIntegrationTest::toLocalDate).toList());
    }

    @SuppressWarnings("unchecked")
    private List<LocalDate> dirtyMonths(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object>) entityManager.createNativeQuery(
                        "SELECT month FROM coverage_dirty_months WHERE user_id = :userId ORDER BY month")
                .setParameter("userId", userId)
                .getResultList())
                .stream().map(CoverageTilesIntegrationTest::toLocalDate).toList());
    }

    /** The newest transaction that wrote a row of the month: unchanged when the month was not rewritten. */
    private long monthRowVersion(UUID userId, LocalDate month) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT max(CAST(CAST(xmin AS text) AS bigint)) FROM coverage_tile_months " +
                                "WHERE user_id = :userId AND month = :month")
                .setParameter("userId", userId)
                .setParameter("month", month)
                .getSingleResult()).longValue());
    }

    private static LocalDate toLocalDate(Object value) {
        return value instanceof LocalDate date ? date : ((java.sql.Date) value).toLocalDate();
    }

    private UUID userWith(List<SeedPoint> points) {
        UUID userId = QuarkusTransaction.requiringNew().call(() -> {
            UserEntity user = seed.user("coverage-tiles", "UTC");
            user.setCoverageEnabled(true);
            return user.getId();
        });
        addPoints(userId, points);
        return userId;
    }

    private void addPoints(UUID userId, List<SeedPoint> points) {
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = entityManager.find(UserEntity.class, userId);
            for (SeedPoint p : points) {
                seed.gpsPoint(user, p.timestamp(), p.lat(), p.lon(), p.accuracy());
            }
        });
    }

    /**
     * A tracker-like hour: a walk, a stay with jitter, a gap longer than {@code MAX_GAP_SECONDS}, a car trip whose
     * segments are longer than the sampling step, a speed spike, two points with the same timestamp, and points
     * without or above the accuracy limit.
     */
    private static List<SeedPoint> history(Instant start, double startLat, double startLon, long randomSeed) {
        Random random = new Random(randomSeed);
        double metersPerDegLon = METERS_PER_DEG_LAT * Math.cos(Math.toRadians(startLat));
        List<SeedPoint> points = new ArrayList<>();
        Instant t = start;
        double east = 0;
        double north = 0;

        for (int i = 0; i < 120; i++) {
            t = t.plusSeconds(10);
            east += 14 + random.nextGaussian() * 3;
            north += random.nextGaussian() * 4;
            points.add(point(t, east, north, startLat, startLon, metersPerDegLon,
                    i % 17 == 0 ? null : 5.0 + random.nextDouble() * 20));
        }
        points.add(point(t, east + 3, north + 3, startLat, startLon, metersPerDegLon, 8.0));

        for (int i = 0; i < 40; i++) {
            t = t.plusSeconds(30);
            points.add(point(t, east + random.nextGaussian() * 8, north + random.nextGaussian() * 8,
                    startLat, startLon, metersPerDegLon, i % 9 == 0 ? CoverageDefaults.MAX_ACCURACY_METERS + 30 : 12.0));
        }

        t = t.plusSeconds(CoverageDefaults.MAX_GAP_SECONDS + 300);
        east += 400;
        for (int i = 0; i < 80; i++) {
            t = t.plusSeconds(15);
            east += 250 + random.nextGaussian() * 30;
            north += 120 + random.nextGaussian() * 30;
            points.add(point(t, east, north, startLat, startLon, metersPerDegLon, 10.0));
            if (i == 40) {
                t = t.plusSeconds(10);
                points.add(point(t, east + 5_000, north, startLat, startLon, metersPerDegLon, 10.0));
            }
        }

        for (int i = 0; i < 60; i++) {
            t = t.plusSeconds(8);
            east -= 10 + random.nextGaussian() * 3;
            north -= 6 + random.nextGaussian() * 3;
            points.add(point(t, east, north, startLat, startLon, metersPerDegLon, 6.0));
        }
        return points;
    }

    private static SeedPoint point(Instant t, double eastMeters, double northMeters, double startLat, double startLon,
                                   double metersPerDegLon, Double accuracy) {
        return new SeedPoint(t, startLat + northMeters / METERS_PER_DEG_LAT, startLon + eastMeters / metersPerDegLon,
                accuracy);
    }

    private record SeedPoint(Instant timestamp, double lat, double lon, Double accuracy) {
    }
}
