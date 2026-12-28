package org.github.tess1o.geopulse.importdata.service;

import org.github.tess1o.geopulse.streaming.model.TimelineJobType;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.model.ImportPhase;
import org.github.tess1o.geopulse.insight.service.BadgeRecalculationService;
import org.github.tess1o.geopulse.streaming.exception.TimelineGenerationException;
import org.github.tess1o.geopulse.streaming.exception.TimelineGenerationLockException;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.streaming.service.StreamingTimelineGenerationService;
import org.github.tess1o.geopulse.streaming.service.TimelineJobProgressService;

import java.time.Instant;
import java.util.UUID;


/**
 * Helper service for handling timeline generation after bulk imports.
 * Uses the new simplified background service with priority queues.
 */
@ApplicationScoped
@Slf4j
public class TimelineImportHelper {

    @Inject
    StreamingTimelineGenerationService timelineGenerationService;

    @Inject
    TimelineJobProgressService jobProgressService;

    @Inject
    TimelineRebuildRequestRepository rebuildRequestRepository;

    @Inject
    BadgeRecalculationService badgeRecalculationService;

    /**
     * Trigger timeline generation for imported GPS data with job tracking.
     * Implements retry mechanism to handle concurrent timeline generation from RealTimeTimelineJob.
     * IMPORTANT: Sets the timeline job ID on the import job IMMEDIATELY to avoid race conditions.
     *
     * @param job               The import job
     * @param firstGpsPointDate Starting timestamp for timeline regeneration
     * @return UUID of the created timeline job, or null if creation failed
     */
    public UUID triggerTimelineGenerationForImportedGpsData(ImportJob job, Instant firstGpsPointDate) {
        log.info("Triggering timeline generation after bulk import for user {}", job.getUserId());

        // Create timeline job for progress tracking
        UUID timelineJobId = jobProgressService.createJob(job.getUserId(), TimelineJobType.IMPORT);
        log.info("Created timeline job {} for import {}", timelineJobId, job.getJobId());

        // CRITICAL: Set timeline job ID on import job IMMEDIATELY before triggering generation
        // This ensures frontend can see the timeline job ID even during the retry loop
        job.setTimelineJobId(timelineJobId);
        job.setPhase(ImportPhase.TIMELINE_GENERATION);

        // Update import progress immediately so frontend sees the change
        job.updateProgress(75, "Timeline generation in progress...");

        // The imported points commit with the import's transaction, which also runs the generation below. This
        // request commits on its own: if the points are kept but the generation fails, it makes the real-time job
        // retry it instead of leaving the timeline without them; a successful generation clears it.
        rebuildRequestRepository.requestIndependently(job.getUserId(), firstGpsPointDate);

        int maxRetries = 10;
        int baseDelayMs = 1000; // Start with 1 second

        for (int attempt = 1; attempt <= maxRetries; attempt++) {
            try {
                timelineGenerationService.generateTimelineFromTimestamp(job.getUserId(), firstGpsPointDate, timelineJobId, "import");
                log.info("Successfully regenerated timeline for user {} after bulk import starting from date {} (attempt {})",
                        job.getUserId(), firstGpsPointDate, attempt);
                return timelineJobId; // Success - return job ID

            } catch (TimelineGenerationLockException e) {
                // Timeline generation lock conflict - retry with exponential backoff
                if (attempt < maxRetries) {
                    int delayMs = baseDelayMs * (1 << (attempt - 1)); // Exponential backoff: 1s, 2s, 4s, 8s, 16s, ...
                    log.info("Timeline generation already in progress for user {} - retrying in {}ms (attempt {}/{})",
                            job.getUserId(), delayMs, attempt, maxRetries);

                    try {
                        Thread.sleep(delayMs);
                    } catch (InterruptedException ie) {
                        Thread.currentThread().interrupt();
                        log.warn("Timeline generation retry interrupted for user {}", job.getUserId(), ie);
                        jobProgressService.failJob(timelineJobId, "Timeline generation retry interrupted");
                        throw new TimelineGenerationException("Timeline generation retry interrupted", ie); // NOPMD - preserves the nested InterruptedException
                    }
                } else {
                    log.error("Failed to trigger timeline generation for bulk import for user {} after {} attempts: {}",
                            job.getUserId(), maxRetries, e.getMessage());
                    jobProgressService.failJob(timelineJobId, "Failed to acquire timeline lock after " + maxRetries + " retries");
                    throw e;
                }
            } catch (Exception e) {
                // Other types of exceptions - don't retry
                log.error("Failed to trigger timeline generation for bulk import for user {}: {}",
                        job.getUserId(), e.getMessage(), e);
                jobProgressService.failJob(timelineJobId, "Timeline generation failed: " + e.getMessage());
                throw new TimelineGenerationException("Timeline generation failed after import", e);
            }
        }

        throw new IllegalStateException("Timeline generation failed after import");
    }

    /**
     * Complete timeline job with badge recalculation and progress updates.
     * Must be called OUTSIDE @Transactional method to avoid transaction issues.
     */
    public void finishTimelineJob(UUID timelineJobId, ImportJob job) {
        UUID userId = job.getUserId();
        try {
            // Badge recalculation (99%)
            jobProgressService.updateProgress(timelineJobId, TimelineJobProgressService.step("recalculatingBadges", "Recalculating achievement badges", null), 9, 99, null);

            // Note: BadgeRecalculationService has its own @Transactional
            badgeRecalculationService.recalculateAllBadgesForUser(userId);
            log.info("Triggered badge recalculation for user {} after timeline import", userId);
        } catch (Exception e) {
            log.error("Failed to recalculate badges for user {} after timeline import: {}",
                    userId, e.getMessage(), e);
            // Don't fail the timeline job if badge calculation fails
        }

        // Mark as completed (100%)
        jobProgressService.updateProgress(timelineJobId, TimelineJobProgressService.step("completed", "Timeline generation completed", null), 9, 100, null);
        jobProgressService.completeJob(timelineJobId);
    }

    public void failTimelineJob(UUID timelineJobId, String message) {
        jobProgressService.failJob(timelineJobId, message);
    }

}
