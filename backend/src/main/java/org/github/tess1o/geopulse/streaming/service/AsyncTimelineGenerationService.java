package org.github.tess1o.geopulse.streaming.service;

import org.github.tess1o.geopulse.streaming.model.TimelineJobType;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.smallrye.common.annotation.Identifier;
import io.quarkus.scheduler.Scheduled;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.admin.service.BackupMaintenanceService;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.user.model.TimelineStatus;
import org.github.tess1o.geopulse.user.repository.UserRepository;

import java.time.Instant;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;

/**
 * Service for executing timeline generation asynchronously.
 * This allows the REST endpoint to return immediately with a job ID
 * while the timeline generation runs in the background.
 */
@ApplicationScoped
@Slf4j
public class AsyncTimelineGenerationService {

    /** OpenAPI note for endpoints that return the job ID from {@link #requestFullRegeneration(UUID)}. */
    public static final String ALREADY_RUNNING_JOB_NOTE = " If a timeline job is already running, its job ID is "
            + "returned instead and the regeneration runs after it finishes.";

    @Inject
    @Identifier("timeline-processing")
    ExecutorService executorService;

    @Inject
    StreamingTimelineGenerationService timelineGenerationService;

    @Inject
    BackupMaintenanceService backupMaintenanceService;

    @Inject
    TimelineJobProgressService jobProgressService;

    @Inject
    TimelineRebuildRequestRepository rebuildRequestRepository;

    @Inject
    UserRepository userRepository;

    private final ConcurrentHashMap<UUID, Instant> pendingRegenerationStartTimes = new ConcurrentHashMap<>();

    public record TimelineSchedulingResult(
            UUID jobId,
            boolean scheduled,
            boolean queued
    ) {
    }

    /**
     * Full regeneration after a change that affects the whole timeline (a favorite, timeline settings).
     * <p>
     * A rebuild request is committed first, so the timeline still catches up when the job cannot start now (another
     * job is running for the user) or fails: the real-time job then runs it. A job that completes clears it. When
     * another job is running, the regeneration is also queued, so it starts as soon as that job ends.
     *
     * @return the job to follow: the new job, or the job that was already running for the user (the change is applied
     * after it finishes); null only when neither exists
     */
    public UUID requestFullRegeneration(UUID userId) {
        return requestRegeneration(userId, StreamingTimelineGenerationService.DEFAULT_START_DATE).jobId();
    }

    /**
     * Regeneration from {@code from} on, after a change that affects the timeline from then (a favorite that applies
     * from a date), as {@link #requestFullRegeneration} does for the whole timeline.
     *
     * @return the job to follow and whether it is a job that was already running (the change is applied after it);
     * no job when neither exists
     */
    public RegenerationRequest requestRegeneration(UUID userId, Instant from) {
        boolean full = !from.isAfter(StreamingTimelineGenerationService.DEFAULT_START_DATE);
        rebuildRequestRepository.requestIndependently(userId, from);
        // A second attempt covers the running job finishing between the failed start and the lookup.
        for (int attempt = 0; attempt < 2; attempt++) {
            try {
                return new RegenerationRequest(full ? regenerateTimelineAsync(userId)
                        : regenerateTimelineFromTimestampAsync(userId, from), false);
            } catch (IllegalStateException e) {
                var activeJob = jobProgressService.getUserActiveJob(userId);
                if (activeJob.isPresent()) {
                    UUID activeJobId = activeJob.get().getJobId();
                    log.info("Timeline job {} is already running for user {}; the regeneration runs after it",
                            activeJobId, userId);
                    queuePendingRegeneration(userId, from);
                    return new RegenerationRequest(activeJobId, true);
                }
            }
        }
        log.info("Could not start a regeneration job for user {} now; the real-time job will run it", userId);
        return new RegenerationRequest(null, true);
    }

    /**
     * @param jobId  the job to follow, or null when the real-time job applies the change later
     * @param queued whether the change waits for another job or the real-time job instead of running in its own
     */
    public record RegenerationRequest(UUID jobId, boolean queued) {
    }

    /**
     * Start timeline regeneration asynchronously.
     * Creates a job, returns the job ID immediately, and runs the generation in the background.
     *
     * @param userId The user ID
     * @return The job ID for tracking progress
     * @throws IllegalStateException if a job is already running for this user
     */
    public UUID regenerateTimelineAsync(UUID userId) {
        return createAndRunAsyncJob(userId, TimelineJobType.FULL_REBUILD, jobId -> {
            log.info("Starting async full timeline regeneration for job {}", jobId);
            executeRegenerationWithTransaction(userId, jobId);
            finalizeJobAfterTimelineGeneration(jobId);
            log.info("Async full timeline regeneration completed for job {}", jobId);
        });
    }

    /**
     * Start timeline regeneration asynchronously from a specific timestamp.
     *
     * @param userId                    The user ID
     * @param earliestAffectedTimestamp The earliest timestamp that should be regenerated
     * @return The job ID for tracking progress
     * @throws IllegalStateException if a job is already running for this user
     */
    public UUID regenerateTimelineFromTimestampAsync(UUID userId, Instant earliestAffectedTimestamp) {
        return createAndRunAsyncJob(userId, TimelineJobType.PARTIAL_REBUILD, jobId -> {
            log.info("Starting async partial timeline regeneration for job {} from {}", jobId, earliestAffectedTimestamp);
            executeRegenerationFromTimestampWithTransaction(userId, earliestAffectedTimestamp, jobId);
            finalizeJobAfterTimelineGeneration(jobId);
            log.info("Async partial timeline regeneration completed for job {}", jobId);
        });
    }

    /**
     * Rebuilds what saved, undone or restored corrections left pending (see
     * {@link StreamingTimelineGenerationService#regeneratePending}). When the user's timeline is busy the request
     * stays recorded and the real-time job picks it up.
     */
    public TimelineSchedulingResult scheduleCorrectionRebuild(UUID userId) {
        if (jobProgressService.getUserActiveJob(userId).isPresent() || timelineProcessing(userId)) {
            return new TimelineSchedulingResult(null, true, true);
        }
        try {
            UUID jobId = createAndRunAsyncJob(userId, TimelineJobType.CORRECTION, id -> {
                executeCorrectionRebuildWithTransaction(userId, id);
                finalizeJobAfterTimelineGeneration(id);
            });
            return new TimelineSchedulingResult(jobId, true, false);
        } catch (IllegalStateException e) {
            return new TimelineSchedulingResult(null, true, true);
        }
    }

    @Transactional
    protected void executeCorrectionRebuildWithTransaction(UUID userId, UUID jobId) {
        timelineGenerationService.regeneratePending(userId, jobId, "correction");
    }

    public TimelineSchedulingResult scheduleTimelineRegenerationFromTimestamp(UUID userId, Instant earliestAffectedTimestamp) {
        if (earliestAffectedTimestamp == null) {
            return new TimelineSchedulingResult(null, false, false);
        }

        if (jobProgressService.getUserActiveJob(userId).isPresent() || timelineProcessing(userId)) {
            queuePendingRegeneration(userId, earliestAffectedTimestamp);
            return new TimelineSchedulingResult(null, true, true);
        }

        try {
            UUID jobId = regenerateTimelineFromTimestampAsync(userId, earliestAffectedTimestamp);
            return new TimelineSchedulingResult(jobId, true, false);
        } catch (IllegalStateException e) {
            queuePendingRegeneration(userId, earliestAffectedTimestamp);
            return new TimelineSchedulingResult(null, true, true);
        }
    }

    /** A regeneration holds the user's timeline row in PROCESSING even when its job entry is not visible yet. */
    private boolean timelineProcessing(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> userRepository.findByIdOptional(userId)
                .map(user -> user.getTimelineStatus() == TimelineStatus.PROCESSING)
                .orElse(false));
    }

    private UUID createAndRunAsyncJob(UUID userId, TimelineJobType type, TimelineJobRunner runner) {
        var existingJob = jobProgressService.getUserActiveJob(userId);
        if (existingJob.isPresent()) {
            UUID existingJobId = existingJob.get().getJobId();
            log.warn("User {} already has an active timeline generation job: {}", userId, existingJobId);
            throw new IllegalStateException("A timeline generation job is already running. Job ID: " + existingJobId);
        }

        UUID jobId = jobProgressService.createJob(userId, type);
        log.info("Created async timeline generation job {} for user {}", jobId, userId);

        CompletableFuture.runAsync(() -> {
            try {
                runner.run(jobId);
            } catch (Exception e) {
                log.error("Async timeline generation failed for job {}: {}", jobId, e.getMessage(), e);
                try {
                    jobProgressService.failJob(jobId, "Unexpected error: " + e.getMessage());
                } catch (Exception failError) {
                    log.error("Failed to mark job {} as failed: {}", jobId, failError.getMessage(), failError);
                }
            } finally {
                drainPendingRegeneration(userId);
            }
        }, executorService);

        return jobId;
    }

    @Scheduled(every = "2s")
    void drainPendingRegenerations() {
        if (backupMaintenanceService != null && backupMaintenanceService.isRestoreBlocked()) {
            log.info("Skipping queued timeline regeneration drain while full backup restore is running");
            return;
        }
        for (UUID userId : pendingRegenerationStartTimes.keySet()) {
            drainPendingRegeneration(userId);
        }
    }

    private void queuePendingRegeneration(UUID userId, Instant earliestAffectedTimestamp) {
        pendingRegenerationStartTimes.merge(userId, earliestAffectedTimestamp,
                (existing, requested) -> requested.isBefore(existing) ? requested : existing);
        log.info("Queued pending timeline regeneration for user {} from timestamp {}", userId, earliestAffectedTimestamp);
    }

    private void drainPendingRegeneration(UUID userId) {
        Instant pendingStart = pendingRegenerationStartTimes.get(userId);
        if (pendingStart == null || jobProgressService.getUserActiveJob(userId).isPresent()) {
            return;
        }

        if (!pendingRegenerationStartTimes.remove(userId, pendingStart)) {
            return;
        }

        try {
            UUID jobId = regenerateTimelineFromTimestampAsync(userId, pendingStart);
            log.info("Started queued timeline regeneration job {} for user {} from timestamp {}", jobId, userId, pendingStart);
        } catch (IllegalStateException e) {
            queuePendingRegeneration(userId, pendingStart);
        }
    }

    private void finalizeJobAfterTimelineGeneration(UUID jobId) {
        var currentStatus = jobProgressService.getJobProgress(jobId);
        if (currentStatus.isPresent() && currentStatus.get().isTerminal()) {
            return;
        }

        jobProgressService.updateProgress(jobId, TimelineJobProgressService.step("completed", "Timeline generation completed", null), 9, 100, null);
        jobProgressService.completeJob(jobId);
    }

    /**
     * Execute the regeneration in a new transaction context.
     * This is necessary because the async execution runs outside the original request transaction.
     */
    @Transactional
    protected void executeRegenerationWithTransaction(UUID userId, UUID jobId) {
        timelineGenerationService.generateTimelineFromTimestamp(userId, StreamingTimelineGenerationService.DEFAULT_START_DATE, jobId, "manual");
    }

    @Transactional
    protected void executeRegenerationFromTimestampWithTransaction(UUID userId, Instant earliestAffectedTimestamp, UUID jobId) {
        timelineGenerationService.generateTimelineFromTimestamp(userId, earliestAffectedTimestamp, jobId, "manual");
    }

    @FunctionalInterface
    private interface TimelineJobRunner {
        void run(UUID jobId);
    }
}
