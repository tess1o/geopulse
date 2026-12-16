package org.github.tess1o.geopulse.importdata.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.admin.deletion.UserDeletionService;
import org.github.tess1o.geopulse.admin.service.BackupMaintenanceService;
import org.github.tess1o.geopulse.coverage.CoverageTestSupport;
import org.github.tess1o.geopulse.coverage.service.CoverageProcessingService;
import org.github.tess1o.geopulse.coverage.service.CoverageService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.importdata.model.ImportCoverageUpdate;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.model.ImportOptions;
import org.github.tess1o.geopulse.importdata.model.ImportStatus;
import org.github.tess1o.geopulse.insight.service.BadgeRecalculationService;
import org.github.tess1o.geopulse.notifications.service.DataJobNotificationService;
import org.github.tess1o.geopulse.streaming.model.TimelineJobProgress;
import org.github.tess1o.geopulse.streaming.service.TimelineJobProgressService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import java.util.Arrays;
import java.util.Locale;
import java.util.Optional;
import java.util.UUID;
import java.util.stream.Collectors;
import java.util.stream.IntStream;

import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.FEBRUARY;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.JANUARY;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.LON_STEP;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.MARCH;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.START_LAT;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.START_LON;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * Imports into a user with coverage, from the uploaded file to the coverage run that brings the map up to date: the
 * import does not wait for coverage, and the months it changed are rebuilt whatever happened to the rest of the import.
 * The import scheduler is off in tests, so each test drives its own {@link ImportJobService} over the real services.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class ImportCoverageIntegrationTest {

    /** A walk in February, before the cursor, and one after the newest seeded point. */
    private static final Instant BACKDATED_WALK = Instant.parse("2026-02-20T08:00:00Z");
    private static final Instant NEW_WALK = Instant.parse("2026-03-20T08:00:00Z");
    private static final int GPX_POINTS = 15;

    @Inject
    ImportDataService importDataService;

    @Inject
    BadgeRecalculationService badgeRecalculationService;

    @Inject
    BackupMaintenanceService backupMaintenanceService;

    @Inject
    TimelineJobProgressService timelineJobProgressService;

    @Inject
    CoverageProcessingService coverageProcessingService;

    @Inject
    CoverageService coverageService;

    @Inject
    DataJobNotificationService dataJobNotificationService;

    @Inject
    UserDeletionService userDeletionService;

    @Inject
    CoverageTestSupport support;

    private UUID userId;

    @BeforeEach
    void setUp() {
        userId = support.userWithWalks("import-coverage");
        coverageService.setUserCoverageEnabled(userId, true);
        coverageProcessingService.processUserCoverage(userId);
        support.awaitDone(userId);
    }

    @Test
    void anImportCompletesWhileCoverageIsBusyAndTheRunInProgressPicksItsChangesUp() {
        support.addPoint(userId, Instant.parse("2026-01-10T10:03:30Z"), -10);
        try (CoverageTestSupport.Pause pause = support.pauseInserts(
                "coverage_tile_months", userId, "NEW.month = DATE '" + JANUARY + "'")) {
            assertThat(coverageProcessingService.requestUpdateAsync(userId)).isTrue();
            pause.awaitReached();

            ImportJob job = runImport(importJobs(timelineJobProgressService), gpx(BACKDATED_WALK, NEW_WALK), false);

            assertThat(job.getStatus()).isEqualTo(ImportStatus.COMPLETED);
            assertThat(job.getCoverageUpdate()).isEqualTo(ImportCoverageUpdate.UPDATING);
            assertThat(coverageService.getCoverageStatus(userId).processing()).as("coverage is still busy").isTrue();
            assertThat(support.dirtyMonths(userId)).contains(FEBRUARY, MARCH);

            pause.release();
            support.awaitStatus(userId, "the import's points are processed",
                    status -> !status.processing() && status.progress() == null
                            && newestImportedPoint().equals(status.lastProcessed()));
        }
        support.awaitDone(userId);
        assertThat(support.dirtyMonths(userId)).isEmpty();
        support.assertMatchesReference(userId);
    }

    @Test
    void anImportWhoseTimelineFailsStillUpdatesCoverage() {
        TimelineJobProgressService failedTimeline = mock(TimelineJobProgressService.class);
        when(failedTimeline.getJobProgress(any())).thenReturn(Optional.of(TimelineJobProgress.builder()
                .status(TimelineJobProgress.JobStatus.FAILED)
                .errorMessage("injected timeline failure")
                .build()));

        ImportJob job = runImport(importJobs(failedTimeline), gpx(BACKDATED_WALK, NEW_WALK), false);

        assertThat(job.getStatus()).isEqualTo(ImportStatus.FAILED);
        assertThat(job.getCoverageUpdate()).as("the GPS points were saved").isEqualTo(ImportCoverageUpdate.UPDATING);
        support.awaitStatus(userId, "the import's points are processed",
                status -> !status.processing() && status.progress() == null
                        && newestImportedPoint().equals(status.lastProcessed()));
        support.assertMatchesReference(userId);
    }

    @Test
    void anImportWhileCoverageIsOffIsBuiltWhenItIsTurnedOn() {
        coverageService.setUserCoverageEnabled(userId, false);

        ImportJob job = runImport(importJobs(timelineJobProgressService), gpx(BACKDATED_WALK, NEW_WALK), false);

        assertThat(job.getStatus()).isEqualTo(ImportStatus.COMPLETED);
        assertThat(job.getCoverageUpdate()).isEqualTo(ImportCoverageUpdate.OFF);
        assertThat(support.dirtyMonths(userId)).as("tracked while off").containsExactly(FEBRUARY, MARCH);

        coverageService.setUserCoverageEnabled(userId, true);
        coverageProcessingService.startProcessingAsync(userId);
        support.awaitDone(userId);
        assertThat(support.dirtyMonths(userId)).isEmpty();
        support.assertMatchesReference(userId);
    }

    @Test
    void aReplaceImportRebuildsTheMonthsItReplaced() {
        ImportJob job = runImport(importJobs(timelineJobProgressService),
                gpx(Instant.parse("2026-02-10T09:59:00Z")), true);

        assertThat(job.getStatus()).isEqualTo(ImportStatus.COMPLETED);
        assertThat(job.getCoverageUpdate()).isEqualTo(ImportCoverageUpdate.UPDATING);
        support.awaitDone(userId);
        assertThat(support.dirtyMonths(userId)).isEmpty();
        support.assertMatchesReference(userId);
    }

    private ImportJobService importJobs(TimelineJobProgressService timelineJobs) {
        ImportJobService service = new ImportJobService();
        service.importDataService = importDataService;
        service.badgeRecalculationService = badgeRecalculationService;
        service.backupMaintenanceService = backupMaintenanceService;
        service.timelineJobProgressService = timelineJobs;
        service.coverageProcessingService = coverageProcessingService;
        service.dataJobNotificationService = dataJobNotificationService;
        service.userDeletionService = userDeletionService;
        service.schedulerEnabled = true;
        return service;
    }

    /** Uploads {@code gpx} and drives the import until it ends. */
    private ImportJob runImport(ImportJobService importJobs, String gpx, boolean replace) {
        ImportOptions options = new ImportOptions();
        options.setImportFormat("gpx");
        options.setClearDataBeforeImport(replace);
        ImportJob job = importJobs.createImportJob(userId, options, "walks.gpx", gpx.getBytes(StandardCharsets.UTF_8));
        Instant deadline = Instant.now().plus(Duration.ofMinutes(1));
        while (job.getStatus() != ImportStatus.COMPLETED && job.getStatus() != ImportStatus.FAILED) {
            assertThat(Instant.now()).as("import finished; job %s", job).isBefore(deadline);
            importJobs.processImportJobs();
            sleep();
        }
        return job;
    }

    private Instant newestImportedPoint() {
        return NEW_WALK.plusSeconds((GPX_POINTS - 1) * 20L);
    }

    /** One walk of {@link #GPX_POINTS} points every 20 s from each start, 2 km south of the seeded walks. */
    private static String gpx(Instant... starts) {
        String points = Arrays.stream(starts)
                .flatMap(start -> IntStream.range(0, GPX_POINTS).mapToObj(i -> String.format(Locale.ROOT,
                        "<trkpt lat=\"%.6f\" lon=\"%.6f\"><time>%s</time></trkpt>",
                        START_LAT - 0.02, START_LON + i * LON_STEP, start.plusSeconds(i * 20L))))
                .collect(Collectors.joining("\n"));
        return """
                <gpx version="1.1" creator="GeoPulseTest">
                  <trk><trkseg>
                %s
                  </trkseg></trk>
                </gpx>
                """.formatted(points);
    }

    private static void sleep() {
        try {
            Thread.sleep(100);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new IllegalStateException(e);
        }
    }
}
