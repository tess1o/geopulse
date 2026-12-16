package org.github.tess1o.geopulse.coverage.service;

import io.smallrye.common.annotation.Identifier;
import jakarta.annotation.PostConstruct;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;

import java.util.Set;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Semaphore;

/**
 * Starts coverage runs. One run per user holds the user's processing flag; a caller that finds it held leaves a
 * request for one more run, which the holder starts when it finishes. The request lives in memory only: everything
 * a run would pick up is also found by the scheduler. However a run starts (the scheduler, a follow-up, settings, an
 * import or a GPS edit), it waits for one of {@code max-concurrent-tasks} permits before it does any work.
 */
@ApplicationScoped
@Slf4j
public class CoverageProcessingService {

    private final CoverageRepository coverageRepository;
    private final CoverageService coverageService;
    private final ExecutorService executorService;
    private final Set<UUID> followUpRequested = ConcurrentHashMap.newKeySet();

    @ConfigProperty(name = "geopulse.coverage.processing.max-concurrent-tasks", defaultValue = "2")
    int maxConcurrentTasks = 2;

    private Semaphore permits = new Semaphore(maxConcurrentTasks);

    @Inject
    public CoverageProcessingService(CoverageRepository coverageRepository,
                                     CoverageService coverageService,
                                     @Identifier("coverage-processing") ExecutorService executorService) {
        this.coverageRepository = coverageRepository;
        this.coverageService = coverageService;
        this.executorService = executorService;
    }

    @PostConstruct
    void init() {
        permits = new Semaphore(maxConcurrentTasks);
    }

    /**
     * Starts a run in the background, or asks the run that holds the flag to start another one when it finishes.
     *
     * @return true when a run was started here
     */
    public boolean startProcessingAsync(UUID userId) {
        UUID token = coverageRepository.tryStartProcessing(userId);
        if (token == null) {
            followUpRequested.add(userId);
            // The holder may have released the flag before it saw the request.
            token = coverageRepository.tryStartProcessing(userId);
            if (token == null) {
                return false;
            }
            followUpRequested.remove(userId);
        }

        UUID runToken = token;
        try {
            CompletableFuture.runAsync(() -> runProcessing(userId, runToken), executorService)
                    .exceptionally(throwable -> {
                        log.error("Failed to process coverage for user {}: {}", userId, throwable.getMessage(), throwable);
                        return null;
                    });
        } catch (RuntimeException e) {
            coverageRepository.finishProcessing(userId, runToken, true);
            log.error("Failed to submit coverage processing task for user {}: {}", userId, e.getMessage(), e);
            return false;
        }

        return true;
    }

    /**
     * Brings coverage up to date after the user's GPS points changed, if coverage is on. The triggers on
     * {@code gps_points} have already marked the months that need rebuilding; the run rebuilds them and appends newer
     * points.
     *
     * @return whether coverage is on, so an update was started or will follow the run in progress
     */
    public boolean requestUpdateAsync(UUID userId) {
        if (!coverageService.isCoverageEnabled(userId)) {
            return false;
        }
        startProcessingAsync(userId);
        return true;
    }

    /** Requests a rebuild of all of the user's coverage and starts it, or leaves it to the run in progress. */
    public void startFullBuildAsync(UUID userId) {
        coverageService.requestFullBuild(userId);
        startProcessingAsync(userId);
    }

    /** Runs coverage for the user in the calling thread, unless a run already holds the flag. */
    public void processUserCoverage(UUID userId) {
        UUID token = coverageRepository.tryStartProcessing(userId);
        if (token == null) {
            return;
        }
        runProcessing(userId, token);
    }

    private void runProcessing(UUID userId, UUID token) {
        RunOutcome outcome = RunOutcome.FAILED;
        boolean admitted = false;
        try {
            admitted = permits.tryAcquire();
            if (!admitted) {
                // Only now is the run waiting for runs of other accounts to free a slot.
                coverageRepository.setWaiting(userId, token, true);
                permits.acquire();
                admitted = true;
                coverageRepository.setWaiting(userId, token, false);
            }
            outcome = coverageService.processUserCoverage(userId, token) ? RunOutcome.COMPLETED : RunOutcome.STOPPED;
        } catch (InterruptedException e) {
            // The application is stopping; the next start continues the work.
            outcome = RunOutcome.INTERRUPTED;
            Thread.currentThread().interrupt();
            log.warn("Interrupted while waiting to process coverage for user {}", userId);
        } catch (CoverageLeaseLostException e) {
            outcome = RunOutcome.FAILED;
            log.warn("{}; this run stops", e.getMessage());
        } catch (Exception e) {
            outcome = RunOutcome.FAILED;
            log.error("Failed to process coverage for user {}: {}", userId, e.getMessage(), e);
        } finally {
            if (admitted) {
                permits.release();
            }
            coverageRepository.finishProcessing(userId, token, outcome == RunOutcome.FAILED);
        }
        startFollowUp(userId, outcome);
    }

    enum RunOutcome { COMPLETED, STOPPED, FAILED, INTERRUPTED }

    /**
     * After a run releases the flag: start another one if a caller asked for it while this one ran, if months were
     * marked meanwhile, or if this run stopped but the user turned coverage back on while it was finishing its last
     * transaction, too late for this run to notice and too early for the settings request to start a new one. New
     * points alone wait for the scheduler, so a live tracker does not keep runs going back to back. A failed run
     * leaves everything to the scheduler or the user, so a persistent error is not retried in a loop; the status
     * reports the failure meanwhile.
     */
    void startFollowUp(UUID userId, RunOutcome outcome) {
        boolean requested = followUpRequested.remove(userId);
        if (outcome == RunOutcome.FAILED || outcome == RunOutcome.INTERRUPTED
                || !coverageService.isCoverageEnabled(userId)) {
            return;
        }
        if (requested || outcome == RunOutcome.STOPPED || coverageService.hasPendingRebuild(userId)) {
            startProcessingAsync(userId);
        }
    }
}
