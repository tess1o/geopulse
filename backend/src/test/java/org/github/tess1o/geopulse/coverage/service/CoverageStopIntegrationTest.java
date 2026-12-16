package org.github.tess1o.geopulse.coverage.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgress;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.time.LocalDate;
import java.util.List;
import java.util.UUID;
import java.util.function.Consumer;
import java.util.function.Predicate;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * Turning coverage off is how a user stops a long calculation (#709): a run that finds coverage off stops after the
 * month or chunk it is saving, everything committed is kept, what is left stays marked, and turning coverage back on
 * continues from there.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class CoverageStopIntegrationTest {

    private static final double START_LAT = 50.4501;
    private static final double START_LON = 30.5234;
    /** About 20 m of longitude at this latitude. */
    private static final double LON_STEP = 0.000282;
    private static final int POINTS_PER_WALK = 21;
    /** A walk a month, each about 1 km further north. */
    private static final List<Instant> WALKS = List.of(
            Instant.parse("2026-01-10T10:00:00Z"),
            Instant.parse("2026-02-10T10:00:00Z"),
            Instant.parse("2026-03-10T10:00:00Z"));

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

    private UUID userId;
    private GpsPointEntity lastPoint;

    @BeforeEach
    void setUp() {
        userId = userWithWalks("coverage-stop");
        lastPoint = QuarkusTransaction.requiringNew().call(() -> entityManager.createQuery(
                        "FROM GpsPointEntity WHERE user.id = :userId ORDER BY timestamp DESC, id DESC",
                        GpsPointEntity.class)
                .setParameter("userId", userId)
                .setMaxResults(1)
                .getSingleResult());
    }

    @Test
    void turningCoverageOffStopsBetweenMonthsAndTurningItBackOnContinues() {
        coverageService.setUserCoverageEnabled(userId, true);
        assertThat(coverageService.getCoverageStatus(userId).rebuilding()).as("enabling requests a full build").isTrue();
        assertThat(coverageService.getCoverageStatus(userId).progress().phase())
                .isEqualTo(CoverageProgressPhase.PLANNING);
        underLease(lease -> {
            coverageBatchProcessor.planFullBuild(userId, lease);
            CoverageDirtyMonth january = coverageBatchProcessor.findNextDirtyMonth(userId);
            coverageBatchProcessor.startMonth(userId, lease, january.month());
            coverageBatchProcessor.rebuildMonth(userId, lease, january, 1_000);
        });

        coverageService.setUserCoverageEnabled(userId, false);
        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isFalse();

        CoverageStatus stopped = coverageService.getCoverageStatus(userId);
        assertThat(stopped.progress()).as("progress is kept while stopped")
                .isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING, 2, null));
        assertThat(stopped.rebuilding()).isTrue();
        assertThat(monthsWithTiles()).containsExactly(LocalDate.parse("2026-01-01"));
        assertThatThrownBy(() -> coverageService.getCoverageSummary(userId, 20))
                .isInstanceOf(CoverageRebuildingException.class);

        coverageService.setUserCoverageEnabled(userId, true);
        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isTrue();

        CoverageStatus done = coverageService.getCoverageStatus(userId);
        assertThat(done.progress()).isNull();
        assertThat(done.rebuilding()).isFalse();
        assertThat(done.hasCells()).isTrue();
        assertThat(done.revision()).isPositive();
        assertThat(coverageBatchProcessor.findProcessingCursor(userId))
                .isEqualTo(new CoverageProcessingCursor(lastPoint.getTimestamp(), lastPoint.getId()));
        assertThat(coverageService.getCoverageSummary(userId, 20).totalCells())
                .isEqualTo(cellsBuiltInOneGo());
    }

    @Test
    void reenablingCatchesUpWithChangesMadeWhileCoverageWasOff() {
        enableAndBuild();
        long cells = coverageService.getCoverageSummary(userId, 20).totalCells();
        long revision = coverageService.getCoverageStatus(userId).revision();
        coverageService.setUserCoverageEnabled(userId, false);

        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "DELETE FROM gps_points WHERE user_id = :userId AND timestamp < '2026-02-01'")
                .setParameter("userId", userId)
                .executeUpdate());
        coverageService.setUserCoverageEnabled(userId, true);

        assertThat(coverageService.getCoverageStatus(userId).progress())
                .as("only the changed months, no full build")
                .isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING, 2, null));
        assertThat(coverageService.getCoverageSummary(userId, 20).totalCells())
                .as("the summary stays available").isEqualTo(cells);

        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isTrue();

        assertThat(monthsWithTiles()).containsExactly(LocalDate.parse("2026-02-01"), LocalDate.parse("2026-03-01"));
        assertThat(coverageService.getCoverageSummary(userId, 20).totalCells()).isLessThan(cells);
        assertThat(coverageService.getCoverageStatus(userId).revision()).isGreaterThan(revision);
    }

    @Test
    void clearedTokenRollsTheMonthBackAndLeavesItMarked() {
        coverageService.setUserCoverageEnabled(userId, true);
        underLease(lease -> {
            coverageBatchProcessor.planFullBuild(userId, lease);
            CoverageDirtyMonth january = coverageBatchProcessor.findNextDirtyMonth(userId);
            QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                            "UPDATE coverage_state SET processing_token = NULL WHERE user_id = :userId")
                    .setParameter("userId", userId)
                    .executeUpdate());

            assertThatThrownBy(() -> coverageBatchProcessor.rebuildMonth(userId, lease, january, 1_000))
                    .isInstanceOf(CoverageLeaseLostException.class);
            assertThat(coverageBatchProcessor.findNextDirtyMonth(userId)).isEqualTo(january);
        });

        assertThat(monthsWithTiles()).isEmpty();
    }

    @Test
    void pointsArrivingDuringAnAppendPassWaitForTheNextRun() {
        enableAndBuild();
        GpsPointEntity first = addPoint(lastPoint.getTimestamp().plusSeconds(20), 1);
        GpsPointEntity[] later = new GpsPointEntity[1];

        underLease(lease -> {
            CoverageProcessingCursor cursor = coverageBatchProcessor.findProcessingCursor(userId);
            CoverageProcessingCursor upper = coverageBatchProcessor.findAppendUpperBound(userId, cursor);
            later[0] = addPoint(lastPoint.getTimestamp().plusSeconds(40), 2);
            while ((cursor = coverageBatchProcessor.appendChunk(userId, lease, cursor, upper, 1)) != null) {
                assertThat(cursor.isAfter(upper)).isFalse();
            }
        });
        assertThat(coverageBatchProcessor.findProcessingCursor(userId))
                .isEqualTo(new CoverageProcessingCursor(first.getTimestamp(), first.getId()));

        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isTrue();
        assertThat(coverageBatchProcessor.findProcessingCursor(userId))
                .isEqualTo(new CoverageProcessingCursor(later[0].getTimestamp(), later[0].getId()));
    }

    @Test
    void requestedFullBuildWaitsWhileCoverageIsOffAndRunsWhenItIsTurnedBackOn() {
        enableAndBuild();
        long cells = coverageService.getCoverageSummary(userId, 20).totalCells();
        coverageService.setUserCoverageEnabled(userId, false);
        coverageService.requestFullBuild(userId);

        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isFalse();
        assertThat(coverageBatchProcessor.isFullBuildNeeded(userId)).as("still requested").isTrue();
        assertThat(monthsWithTiles()).as("nothing was deleted").hasSize(3);

        coverageService.setUserCoverageEnabled(userId, true);
        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isTrue();

        assertThat(coverageBatchProcessor.isFullBuildNeeded(userId)).isFalse();
        assertThat(coverageService.getCoverageSummary(userId, 20).totalCells()).isEqualTo(cells);
    }

    @Test
    void coverageIsOffForAUserThatNoLongerExists() {
        assertThat(coverageService.isCoverageEnabled(UUID.randomUUID())).isFalse();
    }

    private void enableAndBuild() {
        coverageService.setUserCoverageEnabled(userId, true);
        assertThat(withLease(lease -> coverageService.processUserCoverage(userId, lease))).isTrue();
    }

    /** Cells of the same walks built in one uninterrupted run, by a second user. */
    private long cellsBuiltInOneGo() {
        UUID other = userWithWalks("coverage-stop-copy");
        coverageService.setUserCoverageEnabled(other, true);
        UUID lease = coverageRepository.tryStartProcessing(other);
        try {
            coverageService.processUserCoverage(other, lease);
        } finally {
            coverageRepository.finishProcessing(other, lease, false);
        }
        return coverageService.getCoverageSummary(other, 20).totalCells();
    }

    private UUID userWithWalks(String prefix) {
        return QuarkusTransaction.requiringNew().call(() -> {
            UserEntity user = seed.user(prefix, "UTC");
            for (int w = 0; w < WALKS.size(); w++) {
                for (int i = 0; i < POINTS_PER_WALK; i++) {
                    seed.gpsPoint(user, WALKS.get(w).plusSeconds(i * 20L), START_LAT + w * 0.01,
                            START_LON + i * LON_STEP, 5.0);
                }
            }
            return user.getId();
        });
    }

    private GpsPointEntity addPoint(Instant timestamp, int stepsFurther) {
        return QuarkusTransaction.requiringNew().call(() -> seed.gpsPoint(entityManager.find(UserEntity.class, userId),
                timestamp, START_LAT + (WALKS.size() - 1) * 0.01,
                START_LON + (POINTS_PER_WALK + stepsFurther) * LON_STEP, 5.0));
    }

    @SuppressWarnings("unchecked")
    private List<LocalDate> monthsWithTiles() {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object>) entityManager.createNativeQuery(
                        "SELECT DISTINCT month FROM coverage_tile_months WHERE user_id = :userId ORDER BY month")
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(value -> value instanceof LocalDate date ? date : ((java.sql.Date) value).toLocalDate())
                .toList());
    }

    /** Runs {@code run} holding the user's processing flag, as {@link CoverageProcessingService} does. */
    private boolean withLease(Predicate<UUID> run) {
        UUID lease = coverageRepository.tryStartProcessing(userId);
        assertThat(lease).as("processing flag is free").isNotNull();
        try {
            return run.test(lease);
        } finally {
            coverageRepository.finishProcessing(userId, lease, false);
        }
    }

    private void underLease(Consumer<UUID> run) {
        withLease(lease -> {
            run.accept(lease);
            return true;
        });
    }
}
