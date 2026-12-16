package org.github.tess1o.geopulse.coverage.service;

import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.InOrder;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.UUID;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.inOrder;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.timeout;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
@Tag("unit")
class CoverageProcessingServiceTest {

    @Mock
    CoverageRepository coverageRepository;

    @Mock
    CoverageService coverageService;

    private static final UUID TOKEN = UUID.randomUUID();
    private static final UUID NEXT_TOKEN = UUID.randomUUID();

    private final UUID userId = UUID.randomUUID();

    private ExecutorService executorService;

    @AfterEach
    void tearDown() {
        if (executorService != null) {
            executorService.shutdownNow();
        }
    }

    private CoverageProcessingService newService() {
        executorService = Executors.newSingleThreadExecutor();
        return new CoverageProcessingService(coverageRepository, coverageService, executorService);
    }

    @Test
    void runsStartedAnyWayShareTheConcurrencyLimit() throws Exception {
        executorService = Executors.newCachedThreadPool();
        CoverageProcessingService service =
                new CoverageProcessingService(coverageRepository, coverageService, executorService);
        service.maxConcurrentTasks = 1;
        service.init();
        UUID otherUser = UUID.randomUUID();
        CountDownLatch firstRunning = new CountDownLatch(1);
        CountDownLatch releaseFirst = new CountDownLatch(1);
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN);
        when(coverageRepository.tryStartProcessing(otherUser)).thenReturn(NEXT_TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenAnswer(invocation -> {
            firstRunning.countDown();
            return releaseFirst.await(5, TimeUnit.SECONDS);
        });
        when(coverageService.processUserCoverage(otherUser, NEXT_TOKEN)).thenReturn(true);

        service.startProcessingAsync(userId);
        assertTrue(firstRunning.await(5, TimeUnit.SECONDS));
        service.startProcessingAsync(otherUser);
        Thread.sleep(200);
        verify(coverageService, never()).processUserCoverage(otherUser, NEXT_TOKEN);
        verify(coverageRepository).setWaiting(otherUser, NEXT_TOKEN, true);
        verify(coverageRepository, never()).setWaiting(eq(userId), any(), anyBoolean());

        releaseFirst.countDown();
        verify(coverageService, timeout(5_000)).processUserCoverage(otherUser, NEXT_TOKEN);
        InOrder waiting = inOrder(coverageRepository, coverageService);
        waiting.verify(coverageRepository).setWaiting(otherUser, NEXT_TOKEN, true);
        waiting.verify(coverageRepository).setWaiting(otherUser, NEXT_TOKEN, false);
        waiting.verify(coverageService).processUserCoverage(otherUser, NEXT_TOKEN);
    }

    @Test
    void startFullBuildAsync_recordsTheRequestBeforeStartingARun() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenReturn(true);

        service.startFullBuildAsync(userId);

        verify(coverageRepository, timeout(1_000)).finishProcessing(userId, TOKEN, false);
        InOrder order = inOrder(coverageService, coverageRepository);
        order.verify(coverageService).requestFullBuild(userId);
        order.verify(coverageRepository).tryStartProcessing(userId);
    }

    @Test
    void requestUpdateAsync_coverageOff_startsNothing() {
        CoverageProcessingService service = newService();
        when(coverageService.isCoverageEnabled(userId)).thenReturn(false);

        assertFalse(service.requestUpdateAsync(userId));

        verify(coverageRepository, never()).tryStartProcessing(any());
    }

    @Test
    void requestUpdateAsync_whileARunHoldsTheFlag_isPickedUpWhenThatRunFinishes() {
        CoverageProcessingService service = newService();
        when(coverageService.isCoverageEnabled(userId)).thenReturn(true);
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(null, null, NEXT_TOKEN);
        when(coverageService.processUserCoverage(userId, NEXT_TOKEN)).thenReturn(true);

        assertTrue(service.requestUpdateAsync(userId));
        service.startFollowUp(userId, CoverageProcessingService.RunOutcome.COMPLETED);

        verify(coverageService, timeout(1_000)).processUserCoverage(userId, NEXT_TOKEN);
        verify(coverageRepository, timeout(1_000)).finishProcessing(userId, NEXT_TOKEN, false);
    }

    @Test
    void startProcessingAsync_flagReleasedBetweenAttempts_startsTheRunItself() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(null, TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenReturn(true);

        assertTrue(service.startProcessingAsync(userId));

        verify(coverageRepository, timeout(1_000)).finishProcessing(userId, TOKEN, false);
        verify(coverageRepository, times(2)).tryStartProcessing(userId);
    }

    @Test
    void completedRun_withMonthsMarkedMeanwhile_startsAnother() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN, NEXT_TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenReturn(true);
        when(coverageService.processUserCoverage(userId, NEXT_TOKEN)).thenReturn(true);
        when(coverageService.isCoverageEnabled(userId)).thenReturn(true);
        when(coverageService.hasPendingRebuild(userId)).thenReturn(true, false);

        service.processUserCoverage(userId);

        verify(coverageService, timeout(1_000)).processUserCoverage(userId, NEXT_TOKEN);
        verify(coverageRepository, timeout(1_000)).finishProcessing(userId, NEXT_TOKEN, false);
    }

    @Test
    void completedRun_withOnlyNewPoints_leavesThemToTheScheduler() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenReturn(true);
        when(coverageService.isCoverageEnabled(userId)).thenReturn(true);
        when(coverageService.hasPendingRebuild(userId)).thenReturn(false);

        service.processUserCoverage(userId);

        verify(coverageRepository, times(1)).tryStartProcessing(userId);
    }

    @Test
    void failedRun_leavesFollowUpsToTheScheduler() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenThrow(new IllegalStateException("boom"));

        service.processUserCoverage(userId);

        verify(coverageRepository).finishProcessing(userId, TOKEN, true);
        verify(coverageRepository, times(1)).tryStartProcessing(userId);
        verify(coverageService, never()).hasPendingRebuild(any());
    }

    @Test
    void stoppedRunWhileCoverageStaysOff_isNotRestarted() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenReturn(false);
        when(coverageService.isCoverageEnabled(userId)).thenReturn(false);

        service.processUserCoverage(userId);

        verify(coverageRepository, times(1)).tryStartProcessing(userId);
    }

    @Test
    void coverageTurnedBackOnWhileStopping_resumesProcessing() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN, NEXT_TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenReturn(false);
        when(coverageService.processUserCoverage(userId, NEXT_TOKEN)).thenReturn(true);
        when(coverageService.isCoverageEnabled(userId)).thenReturn(true);

        service.processUserCoverage(userId);

        verify(coverageService, timeout(1_000)).processUserCoverage(userId, NEXT_TOKEN);
    }

    @Test
    void runThatLostTheFlag_releasesOnlyItsOwnTokenAndDoesNotRestart() {
        CoverageProcessingService service = newService();
        when(coverageRepository.tryStartProcessing(userId)).thenReturn(TOKEN);
        when(coverageService.processUserCoverage(userId, TOKEN)).thenThrow(new CoverageLeaseLostException(userId));

        service.processUserCoverage(userId);

        verify(coverageRepository).finishProcessing(userId, TOKEN, true);
        verify(coverageRepository, times(1)).tryStartProcessing(userId);
    }
}
