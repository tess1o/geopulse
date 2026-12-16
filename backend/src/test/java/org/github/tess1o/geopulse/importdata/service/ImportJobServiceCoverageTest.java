package org.github.tess1o.geopulse.importdata.service;

import org.github.tess1o.geopulse.admin.deletion.UserDeletionService;
import org.github.tess1o.geopulse.coverage.service.CoverageProcessingService;
import org.github.tess1o.geopulse.importdata.model.ImportCoverageUpdate;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.model.ImportOptions;
import org.github.tess1o.geopulse.importdata.model.ImportStatus;
import org.github.tess1o.geopulse.insight.service.BadgeRecalculationService;
import org.github.tess1o.geopulse.notifications.service.DataJobNotificationService;
import org.github.tess1o.geopulse.streaming.model.TimelineJobProgress;
import org.github.tess1o.geopulse.streaming.service.TimelineJobProgressService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.InjectMocks;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.List;
import java.util.Optional;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
@Tag("unit")
class ImportJobServiceCoverageTest {

    @Mock
    ImportDataService importDataService;

    @Mock
    BadgeRecalculationService badgeRecalculationService;

    @Mock
    TimelineJobProgressService timelineJobProgressService;

    @Mock
    CoverageProcessingService coverageProcessingService;

    @Mock
    DataJobNotificationService dataJobNotificationService;

    @Mock
    UserDeletionService userDeletionService;

    @InjectMocks
    ImportJobService importJobService;

    UUID userId;
    UUID timelineJobId;

    @BeforeEach
    void setUp() {
        importJobService.schedulerEnabled = true;
        userId = UUID.randomUUID();
        timelineJobId = UUID.randomUUID();
    }

    @Test
    void processImportJobs_completesWithoutWaitingAndStartsACoverageUpdate() {
        ImportJob job = jobWithCompletedTimeline(true);
        when(coverageProcessingService.requestUpdateAsync(userId)).thenReturn(true);

        importJobService.processImportJobs();

        assertThat(job.getStatus()).isEqualTo(ImportStatus.COMPLETED);
        assertThat(job.getProgress()).isEqualTo(100);
        assertThat(job.getCoverageUpdate()).isEqualTo(ImportCoverageUpdate.UPDATING);
        verify(coverageProcessingService, times(1)).requestUpdateAsync(userId);
        verifyNoInteractions(badgeRecalculationService);
        verify(dataJobNotificationService, times(1)).importFinished(job);
    }

    @Test
    void processImportJobs_coverageOff_reportsIt() {
        ImportJob job = jobWithCompletedTimeline(true);
        when(coverageProcessingService.requestUpdateAsync(userId)).thenReturn(false);

        importJobService.processImportJobs();

        assertThat(job.getStatus()).isEqualTo(ImportStatus.COMPLETED);
        assertThat(job.getCoverageUpdate()).isEqualTo(ImportCoverageUpdate.OFF);
    }

    @Test
    void processImportJobs_noGpsData_leavesCoverageAlone() {
        ImportJob job = jobWithCompletedTimeline(false);

        importJobService.processImportJobs();

        assertThat(job.getStatus()).isEqualTo(ImportStatus.COMPLETED);
        assertThat(job.getCoverageUpdate()).isNull();
        verify(coverageProcessingService, never()).requestUpdateAsync(userId);
    }

    @Test
    void processImportJobs_failedAfterClearingPoints_stillStartsACoverageUpdate() throws Exception {
        ImportJob job = importJobService.createImportJob(userId, importOptions(), "locations.json", "{}".getBytes());
        job.setStatus(ImportStatus.PROCESSING);
        job.setDetectedDataTypes(List.of("rawgps"));
        doAnswer(invocation -> {
            job.setGpsDataChanged(true);
            throw new IllegalStateException("injected failure after clearing");
        }).when(importDataService).processImportData(job);
        when(coverageProcessingService.requestUpdateAsync(userId)).thenReturn(true);

        importJobService.processImportJobs();

        assertThat(job.getStatus()).isEqualTo(ImportStatus.FAILED);
        assertThat(job.getCoverageUpdate()).isEqualTo(ImportCoverageUpdate.UPDATING);
        verify(coverageProcessingService, times(1)).requestUpdateAsync(userId);
    }

    private ImportJob jobWithCompletedTimeline(boolean gpsDataChanged) {
        ImportJob job = importJobService.createImportJob(
                userId,
                importOptions(),
                "locations.json",
                "{}".getBytes()
        );
        job.setStatus(ImportStatus.PROCESSING);
        job.setDetectedDataTypes(List.of("rawgps"));
        job.setDataProcessingCompleted(true);
        job.setGpsDataChanged(gpsDataChanged);
        job.setTimelineJobId(timelineJobId);
        // ImportDataService ran finishTimelineJob for this timeline job, which recalculates badges.
        job.setBadgesRecalculatedAfterImport(true);

        TimelineJobProgress timelineJob = TimelineJobProgress.builder()
                .jobId(timelineJobId)
                .userId(userId)
                .status(TimelineJobProgress.JobStatus.COMPLETED)
                .currentStep(TimelineJobProgressService.step("completed", "Timeline generation completed", null))
                .progressPercentage(100)
                .build();
        when(timelineJobProgressService.getJobProgress(timelineJobId))
                .thenReturn(Optional.of(timelineJob));
        return job;
    }

    @Test
    void processImportJobs_doesNotRegressImportProgressFromTimelineUpdate() {
        ImportJob job = importJobService.createImportJob(
                userId,
                importOptions(),
                "locations.json",
                "{}".getBytes()
        );
        job.setStatus(ImportStatus.PROCESSING);
        job.setDetectedDataTypes(List.of("rawgps"));
        job.setDataProcessingCompleted(true);
        job.setProgress(90);
        job.setTimelineJobId(timelineJobId);

        TimelineJobProgress timelineJob = TimelineJobProgress.builder()
                .jobId(timelineJobId)
                .userId(userId)
                .status(TimelineJobProgress.JobStatus.RUNNING)
                .currentStep(TimelineJobProgressService.step("geocodingLocationProgress", "Geocoding location 1/10", null))
                .progressPercentage(20)
                .build();
        when(timelineJobProgressService.getJobProgress(timelineJobId))
                .thenReturn(Optional.of(timelineJob));

        importJobService.processImportJobs();

        assertThat(job.getProgress()).isEqualTo(90);
        assertThat(job.getProgressMessage()).isEqualTo("Timeline generation: Geocoding location 1/10");
    }

    private ImportOptions importOptions() {
        ImportOptions options = new ImportOptions();
        options.setImportFormat("owntracks");
        options.setDataTypes(List.of("rawgps"));
        return options;
    }
}
