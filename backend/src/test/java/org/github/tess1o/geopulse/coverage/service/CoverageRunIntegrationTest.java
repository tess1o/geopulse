package org.github.tess1o.geopulse.coverage.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;
import org.github.tess1o.geopulse.coverage.CoverageTestSupport;
import org.github.tess1o.geopulse.coverage.jobs.CoverageCalculationJob;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgress;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.repository.CoverageReference;
import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.EnumSource;
import org.mockito.invocation.InvocationOnMock;
import org.mockito.stubbing.Answer;

import java.lang.reflect.InvocationTargetException;
import java.time.Instant;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.FEBRUARY;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.JANUARY;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.MARCH;
import static org.mockito.AdditionalAnswers.delegatesTo;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.mock;

/**
 * Whole coverage runs against PostgreSQL, started and finished by {@link CoverageProcessingService} as in the
 * application, with what the status reports while they run and after they end: progress never stays behind as running
 * work, a stop at any point keeps what was saved, and a failure is reported, rolled back and picked up again. The run's
 * transactions are the real {@link CoverageBatchProcessor}; a delegating wrapper lets a test look between them, and
 * triggers pause or fail them from inside.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class CoverageRunIntegrationTest {

    private static final String JANUARY_TILES = "NEW.month = DATE '2026-01-01'";
    private static final String FEBRUARY_TILES = "NEW.month = DATE '2026-02-01'";
    /** The second grid pass, so the first pass of the same transaction has written its rows. */
    private static final String SECOND_GRID_PASS = "NEW.grid_m = 50";

    @Inject
    CoverageService coverageService;

    @Inject
    CoverageBatchProcessor coverageBatchProcessor;

    @Inject
    CoverageRepository coverageRepository;

    @Inject
    UserRepository userRepository;

    @Inject
    CoverageStatusRecoveryService recoveryService;

    @Inject
    CoverageCalculationJob coverageCalculationJob;

    @Inject
    EntityManager entityManager;

    @Inject
    CoverageTestSupport support;

    private UUID userId;
    private CoverageBatchProcessor batch;
    private ExecutorService executor;
    private CoverageProcessingService processing;

    @BeforeEach
    void setUp() {
        userId = support.userWithWalks("coverage-run");
        batch = mock(CoverageBatchProcessor.class, delegatesTo(coverageBatchProcessor));
        executor = Executors.newFixedThreadPool(4);
        processing = processingService(2);
    }

    @AfterEach
    void tearDown() throws InterruptedException {
        executor.shutdown();
        assertThat(executor.awaitTermination(1, TimeUnit.MINUTES)).as("runs ended").isTrue();
    }

    @Test
    void aFullBuildReportsEachStepAndEndsWithNothingLeft() {
        coverageService.setUserCoverageEnabled(userId, true);
        List<CoverageProgress> seen = new CopyOnWriteArrayList<>();
        doAnswer(before(() -> seen.add(progress()))).when(batch).planFullBuild(any(), any());
        doAnswer(before(() -> seen.add(progress()))).when(batch).rebuildMonth(any(), any(), any(), anyInt());
        doAnswer(before(() -> seen.add(progress()))).when(batch).rebuildLifetimeTiles(any(), any());

        processing.processUserCoverage(userId);

        assertThat(seen).containsExactly(
                new CoverageProgress(CoverageProgressPhase.PLANNING, 0, null),
                new CoverageProgress(CoverageProgressPhase.REBUILDING, 3, JANUARY),
                new CoverageProgress(CoverageProgressPhase.REBUILDING, 2, FEBRUARY),
                new CoverageProgress(CoverageProgressPhase.REBUILDING, 1, MARCH),
                new CoverageProgress(CoverageProgressPhase.UPDATING_MAP, 0, null));
        CoverageStatus done = support.awaitDone(userId);
        assertThat(done.processingStartedAt()).isNull();
        assertThat(done.hasCells()).isTrue();
        assertThat(done.revision()).isPositive();
        support.assertMatchesReference(userId);
    }

    @Test
    void pointsArrivingDuringAFullBuildAreReportedAsAddedNotAsUpdatingTheMap() {
        coverageService.setUserCoverageEnabled(userId, true);
        doAnswer(after(() -> support.addPoint(userId, support.lastPoint(userId).getTimestamp().plusSeconds(20), 1)))
                .when(batch).planFullBuild(any(), any());
        List<CoverageStatus> whileAppending = new CopyOnWriteArrayList<>();
        doAnswer(before(() -> whileAppending.add(coverageService.getCoverageStatus(userId))))
                .when(batch).appendChunk(any(), any(), any(), any(), anyInt());

        processing.processUserCoverage(userId);

        assertThat(whileAppending).isNotEmpty().allSatisfy(status -> {
            assertThat(status.processing()).isTrue();
            assertThat(status.progress().phase()).isEqualTo(CoverageProgressPhase.APPENDING);
        });
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void aRunWaitingForAFreeSlotIsReportedAsWaiting() {
        processing = processingService(1);
        UUID other = support.userWithWalks("coverage-run-waiting");
        coverageService.setUserCoverageEnabled(userId, true);
        coverageService.setUserCoverageEnabled(other, true);

        try (CoverageTestSupport.Pause pause = support.pauseInserts("coverage_tile_months", userId, JANUARY_TILES)) {
            processing.startProcessingAsync(userId);
            pause.awaitReached();
            assertThat(processing.startProcessingAsync(other)).isTrue();

            // The run records that it waits once it finds no free slot, on its own thread.
            CoverageStatus waiting = support.awaitStatus(other, "waiting for a free slot", status ->
                    status.progress() != null && status.progress().phase() == CoverageProgressPhase.WAITING);
            assertThat(waiting.processing()).isTrue();

            pause.release();
            support.awaitDone(userId);
            support.awaitDone(other);
        }
        support.assertMatchesReference(userId);
        support.assertMatchesReference(other);
    }

    /**
     * Turning coverage off and on again starts a run with nothing to do. With no other account processing, its slot
     * is free at once, so it must never be reported as waiting for runs of other accounts.
     */
    @Test
    void aRunWithAFreeSlotIsNotReportedAsWaiting() {
        enableAndBuild();
        List<CoverageStatus> whileRunning = new CopyOnWriteArrayList<>();
        // The hook runs on the run's worker thread, which has no request context of its own.
        doAnswer(before(() -> whileRunning.add(QuarkusTransaction.requiringNew()
                .call(() -> coverageService.getCoverageStatus(userId)))))
                .when(batch).findNextDirtyMonth(any());

        // What the settings endpoint does: turn coverage off, then on, which starts a run and returns the status.
        coverageService.setUserCoverageEnabled(userId, false);
        coverageService.setUserCoverageEnabled(userId, true);
        assertThat(processing.startProcessingAsync(userId)).isTrue();
        whileRunning.add(coverageService.getCoverageStatus(userId));
        support.awaitDone(userId);

        assertThat(whileRunning).isNotEmpty().allSatisfy(status -> assertThat(status.progress())
                .satisfiesAnyOf(
                        progress -> assertThat(progress).isNull(),
                        progress -> assertThat(progress.phase()).isNotEqualTo(CoverageProgressPhase.WAITING)));
    }

    @Test
    void aFailedRunIsReportedWhereItFailedAndARetryFinishesTheBuild() {
        coverageService.setUserCoverageEnabled(userId, true);
        try (CoverageTestSupport.Fault ignored = support.failInserts("coverage_tile_months", userId, FEBRUARY_TILES)) {
            processing.processUserCoverage(userId);
        }

        CoverageStatus failed = support.awaitSettled(userId);
        assertThat(failed.processing()).isFalse();
        assertThat(failed.lastFailure()).isNotNull();
        assertThat(failed.lastFailure().phase()).isEqualTo(CoverageProgressPhase.REBUILDING);
        assertThat(failed.lastFailure().month()).isEqualTo(FEBRUARY);
        assertThat(failed.lastFailure().failedAt()).isNotNull();
        assertThat(failed.progress()).as("what is left is kept")
                .isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING, 2, null));
        assertThat(support.monthsWithTiles(userId)).containsExactly(JANUARY);
        assertThat(support.dirtyMonths(userId)).containsExactly(FEBRUARY, MARCH);

        // What the Coverage page's retry does: turn coverage on, which starts a run for what is left.
        coverageService.setUserCoverageEnabled(userId, true);
        assertThat(processing.startProcessingAsync(userId)).isTrue();
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void aFailedMonthRollsBackToItsPreviousTiles() {
        enableAndBuild();
        List<String> monthTiles = support.monthTileRows(userId);
        List<String> lifetimeTiles = CoverageReference.lifetimeCells(entityManager, userId);
        long revision = coverageService.getCoverageStatus(userId).revision();
        movePoint("2026-02-10T10:02:00Z");

        try (CoverageTestSupport.Fault ignored = support.failInserts("coverage_tile_months", userId,
                FEBRUARY_TILES + " AND " + SECOND_GRID_PASS)) {
            processing.processUserCoverage(userId);
        }

        CoverageStatus failed = support.awaitSettled(userId);
        assertThat(failed.lastFailure().phase()).isEqualTo(CoverageProgressPhase.REBUILDING);
        assertThat(failed.lastFailure().month()).isEqualTo(FEBRUARY);
        assertThat(failed.revision()).isEqualTo(revision);
        assertThat(support.monthTileRows(userId)).as("the deleted and half-written month is rolled back")
                .isEqualTo(monthTiles);
        assertThat(CoverageReference.lifetimeCells(entityManager, userId)).isEqualTo(lifetimeTiles);
        assertThat(support.dirtyMonths(userId)).containsExactly(FEBRUARY, MARCH);

        processing.processUserCoverage(userId);
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void aFailedAppendRollsBackAndKeepsTheCursor() {
        enableAndBuild();
        CoverageProcessingCursor cursor = coverageBatchProcessor.findProcessingCursor(userId);
        List<String> monthTiles = support.monthTileRows(userId);
        Instant last = support.lastPoint(userId).getTimestamp();
        for (int i = 1; i <= 3; i++) {
            support.addPoint(userId, last.plusSeconds(20L * i), i);
        }

        try (CoverageTestSupport.Fault ignored = support.failInserts("coverage_tile_months", userId,
                SECOND_GRID_PASS)) {
            processing.processUserCoverage(userId);
        }

        CoverageStatus failed = support.awaitSettled(userId);
        assertThat(failed.lastFailure().phase()).isEqualTo(CoverageProgressPhase.APPENDING);
        assertThat(failed.lastFailure().month()).isNull();
        assertThat(coverageBatchProcessor.findProcessingCursor(userId)).isEqualTo(cursor);
        assertThat(support.monthTileRows(userId)).isEqualTo(monthTiles);

        processing.processUserCoverage(userId);
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void aFailedMapUpdateKeepsThePreviousMapAndStaysPending() {
        enableAndBuild();
        List<String> lifetimeTiles = CoverageReference.lifetimeCells(entityManager, userId);
        coverageService.requestFullBuild(userId);

        try (CoverageTestSupport.Fault ignored = support.failInserts("coverage_tiles", userId, "true")) {
            processing.processUserCoverage(userId);
        }

        CoverageStatus failed = support.awaitSettled(userId);
        assertThat(failed.lastFailure().phase()).isEqualTo(CoverageProgressPhase.UPDATING_MAP);
        assertThat(failed.rebuilding()).isTrue();
        assertThat(failed.progress()).isEqualTo(new CoverageProgress(CoverageProgressPhase.UPDATING_MAP, 0, null));
        assertThat(CoverageReference.lifetimeCells(entityManager, userId)).as("the previous map is kept")
                .isEqualTo(lifetimeTiles);

        processing.processUserCoverage(userId);
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void aFailedRunIsNotRetriedInALoopButTheSchedulerPicksItUp() throws InterruptedException {
        coverageService.setUserCoverageEnabled(userId, true);
        try (CoverageTestSupport.Fault ignored = support.failInserts("coverage_tile_months", userId, FEBRUARY_TILES)) {
            assertThat(processing.startProcessingAsync(userId)).isTrue();
            support.awaitStatus(userId, "failed", status -> status.lastFailure() != null && !status.processing());
            Thread.sleep(300);
            assertThat(coverageService.getCoverageStatus(userId).processing()).as("no retry by itself").isFalse();
        }

        coverageCalculationJob.processCoverage();

        // The scheduler runs in the background; the failure stays reported until a run ends without one.
        support.awaitStatus(userId, "retried", status -> status.lastFailure() == null && !status.processing());
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    /** Where a run is held while coverage is turned off. */
    enum Unit {
        PLANNING("coverage_dirty_months", "true"),
        REBUILDING("coverage_tile_months", JANUARY_TILES),
        APPENDING("coverage_tile_months", "NEW.month = DATE '2026-03-01'"),
        UPDATING_MAP("coverage_tiles", "true");

        final String table;
        final String condition;

        Unit(String table, String condition) {
            this.table = table;
            this.condition = condition;
        }
    }

    @ParameterizedTest
    @EnumSource(Unit.class)
    void turningCoverageOffDuringATransactionStopsAfterItAndTurningItOnFinishes(Unit unit) {
        GpsPointEntity newest = null;
        if (unit == Unit.APPENDING) {
            enableAndBuild();
            Instant last = support.lastPoint(userId).getTimestamp();
            for (int i = 1; i <= 3; i++) {
                newest = support.addPoint(userId, last.plusSeconds(20L * i), i);
            }
        } else {
            coverageService.setUserCoverageEnabled(userId, true);
        }

        try (CoverageTestSupport.Pause pause = support.pauseInserts(unit.table, userId, unit.condition)) {
            assertThat(processing.startProcessingAsync(userId)).isTrue();
            pause.awaitReached();
            CoverageStatus running = coverageService.getCoverageStatus(userId);
            assertThat(running.processing()).isTrue();
            assertThat(running.progress().phase()).isEqualTo(CoverageProgressPhase.valueOf(unit.name()));

            coverageService.setUserCoverageEnabled(userId, false);
            CoverageStatus stopping = coverageService.getCoverageStatus(userId);
            assertThat(stopping.userEnabled()).isFalse();
            assertThat(stopping.processing()).as("stopping until the transaction ends").isTrue();

            pause.release();
            CoverageStatus stopped = support.awaitStatus(userId, "stopped", status -> !status.processing());
            assertThat(stopped.lastFailure()).isNull();
            switch (unit) {
                case PLANNING -> {
                    assertThat(stopped.progress()).isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING,
                            3, null));
                    assertThat(support.monthsWithTiles(userId)).isEmpty();
                }
                case REBUILDING -> {
                    assertThat(stopped.progress()).isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING,
                            2, null));
                    assertThat(support.monthsWithTiles(userId)).containsExactly(JANUARY);
                }
                case APPENDING -> {
                    assertThat(stopped.progress()).isNull();
                    assertThat(stopped.lastProcessed()).isEqualTo(newest.getTimestamp());
                }
                case UPDATING_MAP -> {
                    assertThat(stopped.progress()).as("the map update in progress finished").isNull();
                    assertThat(stopped.rebuilding()).isFalse();
                }
            }
        }

        coverageService.setUserCoverageEnabled(userId, true);
        processing.startProcessingAsync(userId);
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void turningCoverageBackOnWhileItIsStoppingContinuesWithoutAnotherRequest() {
        coverageService.setUserCoverageEnabled(userId, true);
        try (CoverageTestSupport.Pause pause = support.pauseInserts("coverage_tile_months", userId, JANUARY_TILES)) {
            processing.startProcessingAsync(userId);
            pause.awaitReached();
            coverageService.setUserCoverageEnabled(userId, false);

            // The settings endpoint turns coverage on and asks for a run, which the stopping run hands on.
            coverageService.setUserCoverageEnabled(userId, true);
            assertThat(processing.startProcessingAsync(userId)).as("a run holds the flag").isFalse();
            pause.release();
            support.awaitDone(userId);
        }
        support.assertMatchesReference(userId);
    }

    @Test
    void aMonthChangedWhileItIsRebuiltIsRebuiltAgain() {
        enableAndBuild();
        support.addPoint(userId, Instant.parse("2026-01-10T10:03:30Z"), -5);

        GpsPointEntity late;
        try (CoverageTestSupport.Pause pause = support.pauseInserts("coverage_tile_months", userId, JANUARY_TILES)) {
            processing.startProcessingAsync(userId);
            pause.awaitReached();
            late = support.addPoint(userId, Instant.parse("2026-01-10T10:05:30Z"), -3);
            assertThat(support.dirtyMonths(userId)).contains(JANUARY);
            pause.release();
            support.awaitDone(userId);
        }
        assertThat(late).isNotNull();
        assertThat(support.dirtyMonths(userId)).isEmpty();
        support.assertMatchesReference(userId);
    }

    @Test
    void aRunCutShortByARestartIsReleasedOnStartupAndContinuedByTheScheduler() {
        coverageService.setUserCoverageEnabled(userId, true);
        UUID lease = coverageRepository.tryStartProcessing(userId);
        coverageBatchProcessor.startPhase(userId, lease, CoverageProgressPhase.PLANNING);
        coverageBatchProcessor.planFullBuild(userId, lease);
        coverageBatchProcessor.startMonth(userId, lease, JANUARY);
        coverageBatchProcessor.rebuildMonth(userId, lease, coverageBatchProcessor.findNextDirtyMonth(userId), 1_000);
        coverageBatchProcessor.startMonth(userId, lease, FEBRUARY);
        // The process ends here, holding the flag.
        CoverageStatus interrupted = coverageService.getCoverageStatus(userId);
        assertThat(interrupted.processing()).isTrue();
        assertThat(interrupted.progress()).isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING, 2,
                FEBRUARY));
        assertThat(coverageRepository.findUsersWithPendingCoverage(CoverageDefaults.MAX_ACCURACY_METERS))
                .as("the scheduler leaves a held flag alone").doesNotContain(userId);

        recoveryService.onStartup(null);

        CoverageStatus recovered = coverageService.getCoverageStatus(userId);
        assertThat(recovered.processing()).isFalse();
        assertThat(recovered.processingStartedAt()).isNull();
        assertThat(recovered.lastFailure()).isNull();
        assertThat(recovered.progress()).isEqualTo(new CoverageProgress(CoverageProgressPhase.REBUILDING, 2, null));
        assertThat(recovered.lastProcessed()).isEqualTo(support.lastPoint(userId).getTimestamp());
        assertThat(support.monthsWithTiles(userId)).containsExactly(JANUARY);
        assertThat(coverageRepository.findUsersWithPendingCoverage(CoverageDefaults.MAX_ACCURACY_METERS))
                .contains(userId);

        coverageCalculationJob.processCoverage();

        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    @Test
    void aUserWithoutPointsFinishesWithEmptyCoverage() {
        UUID empty = support.userWithWalks("coverage-run-empty");
        support.execute("DELETE FROM gps_points WHERE user_id = '" + empty + "'");
        coverageService.setUserCoverageEnabled(empty, true);

        processing.processUserCoverage(empty);

        CoverageStatus done = support.awaitDone(empty);
        assertThat(done.hasCells()).isFalse();
        assertThat(done.lastProcessed()).isNull();
    }

    private void enableAndBuild() {
        coverageService.setUserCoverageEnabled(userId, true);
        processing.processUserCoverage(userId);
        support.awaitDone(userId);
    }

    /** Moves a February point 100 m north, which marks February and March. */
    private void movePoint(String timestamp) {
        support.execute("UPDATE gps_points SET coordinates = ST_Translate(coordinates, 0, 0.0009) "
                + "WHERE user_id = '" + userId + "' AND timestamp = TIMESTAMPTZ '" + timestamp + "'");
    }

    private CoverageProgress progress() {
        return coverageService.getCoverageStatus(userId).progress();
    }

    /** A processing service like the application's, running the wrapped transactions. */
    private CoverageProcessingService processingService(int maxConcurrentRuns) {
        CoverageService service = new CoverageService(coverageRepository, userRepository, batch);
        service.batchSize = 50_000;
        service.monthChunkPoints = 1_000;
        CoverageProcessingService created = new CoverageProcessingService(coverageRepository, service, executor);
        created.maxConcurrentTasks = maxConcurrentRuns;
        created.init();
        return created;
    }

    /** Runs {@code hook}, then the real transaction. */
    private Answer<Object> before(Runnable hook) {
        return invocation -> {
            hook.run();
            return callReal(invocation);
        };
    }

    /** Runs the real transaction, then {@code hook}. */
    private Answer<Object> after(Runnable hook) {
        return invocation -> {
            Object result = callReal(invocation);
            hook.run();
            return result;
        };
    }

    private Object callReal(InvocationOnMock invocation) throws Throwable {
        try {
            return invocation.getMethod().invoke(coverageBatchProcessor, invocation.getArguments());
        } catch (InvocationTargetException e) {
            throw e.getCause();
        }
    }
}
