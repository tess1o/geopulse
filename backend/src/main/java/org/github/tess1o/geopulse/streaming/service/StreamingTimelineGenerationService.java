package org.github.tess1o.geopulse.streaming.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Event;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;
import org.github.tess1o.geopulse.streaming.config.TimelineConfig;
import org.github.tess1o.geopulse.streaming.engine.StreamingTimelineProcessor;
import org.github.tess1o.geopulse.streaming.engine.TimelineEventFinalizationService;
import org.github.tess1o.geopulse.streaming.events.TimelineDataChangedEvent;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditResult;
import org.github.tess1o.geopulse.streaming.repository.TimelineCorrectionEffectRepository;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditService;
import org.github.tess1o.geopulse.streaming.exception.TimelineGenerationException;
import org.github.tess1o.geopulse.streaming.exception.TimelineGenerationLockException;
import org.github.tess1o.geopulse.streaming.iterator.CountingIterable;
import org.github.tess1o.geopulse.streaming.iterator.StreamingGpsIterable;
import org.github.tess1o.geopulse.streaming.model.domain.DataGap;
import org.github.tess1o.geopulse.streaming.model.domain.RawTimeline;
import org.github.tess1o.geopulse.streaming.model.domain.Trip;
import org.github.tess1o.geopulse.streaming.model.domain.Stay;
import org.github.tess1o.geopulse.streaming.model.domain.TimelineEvent;
import org.github.tess1o.geopulse.streaming.model.domain.TimelineExplanation;
import org.github.tess1o.geopulse.streaming.model.domain.TimelineReason;
import org.github.tess1o.geopulse.streaming.model.domain.TimelineReasons;
import org.github.tess1o.geopulse.streaming.model.TimelineRebuildRequest;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.streaming.service.trips.StreamingTripPostProcessor;
import org.github.tess1o.geopulse.streaming.service.boat.BoatSetupService;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.streaming.merge.MovementTimelineMerger;
import org.github.tess1o.geopulse.streaming.repository.TimelineDataGapRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository;
import org.github.tess1o.geopulse.trips.service.TripVisitAutoMatchService;
import org.github.tess1o.geopulse.notes.service.TimelineNoteService;
import org.github.tess1o.geopulse.user.model.TimelineStatus;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.insight.service.BadgeRecalculationService;

import java.time.Duration;
import java.time.Instant;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.TimeUnit;

@ApplicationScoped
@Slf4j
public class StreamingTimelineGenerationService {

    public static final Instant DEFAULT_START_DATE = Instant.parse("1970-01-01T00:00:00Z");
    /** GPS points read to review corrections inside a request. */
    public static final String CORRECTION_REVIEW_GPS_POINTS = "geopulse.timeline.correction.review.gps_points";

    /** Where a partial regeneration restarts, relative to the earliest affected time. */
    public enum RestartPoint {
        /** At the latest stay before the affected time; everything before it is kept. */
        LATEST_STAY,
        /**
         * At the stay before the latest stay before the affected time, keeping that stay's start; everything before
         * is kept. With fewer stays, everything is regenerated.
         * <p>
         * The parts a regeneration keeps are never revisited, and a restart at the latest stay drifts from a full
         * rebuild in two ways, both seen when replaying recorded and generated days:
         * <ul>
         *     <li>Whether a trip between two stays is real, or noise between two stays at the same place that a full
         *     rebuild merges, often only becomes clear once the second stay has grown. Keeping the stay before it in
         *     the regenerated part leaves that decision open.</li>
         *     <li>A blank start at the restart stay misreads it. A stay's first points can be the last, still moving
         *     fixes of the arrival; a full rebuild reaches them in trip mode and counts them to the stay, a blank start
         *     may not. So the trip into the restart stay is replayed from where the stay before it was left (see
         *     {@link StreamingTimelineProcessor.TripReplay}), which gives the restart stay exactly the points a full
         *     rebuild gives it. Where that point is not known, generation starts blank and the restart stay keeps the
         *     start it had: everything new lies after it, and its start was decided when it was the latest stay, with
         *     the trip into it in view.</li>
         * </ul>
         * The restart stay itself is where the regenerated part begins: post-processing keeps a short trip only when a
         * stay comes before it.
         * <p>
         * Used by the real-time job, which regenerates the same recent stretch again and again, and by the safety net,
         * which compares the result with what was stored.
         */
        BEFORE_PREVIOUS_STAY
    }


    @Inject
    TimelineConfigurationProvider configurationProvider;

    @Inject
    StreamingTimelineProcessor processor;

    @Inject
    TimelineEventFinalizationService finalization;

    @Inject
    StreamingPersistenceManager persistenceManager;

    @Inject
    TimelineStayRepository timelineStayRepository;

    @Inject
    TimelineTripRepository timelineTripRepository;

    @Inject
    TimelineDataGapRepository timelineDataGapRepository;

    @Inject
    MovementTimelineMerger timelineMerger;

    @Inject
    StreamingTripPostProcessor tripPostProcessor;

    @Inject
    StreamingDataGapService dataGapService;

    @Inject
    TimelineNoteService timelineNoteService;

    @Inject
    BadgeRecalculationService badgeRecalculationService;

    @Inject
    GpsPointRepository gpsPointRepository;

    @Inject
    BoatSetupService boatSetupService;

    @Inject
    TimelineJobProgressService jobProgressService;

    @Inject
    TripVisitAutoMatchService tripVisitAutoMatchService;

    @Inject
    TimelineRebuildRequestRepository rebuildRequestRepository;

    @Inject
    TimelineEditService timelineEditService;

    @Inject
    TimelineCorrectionEffectRepository correctionEffects;

    @Inject
    Event<TimelineDataChangedEvent> timelineDataChangedEvent;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    @Inject
    TimelineMemoryDiagnostics memoryDiagnostics;

    @ConfigProperty(name = "geopulse.trip.visit-matching.auto-apply-on-timeline-regeneration", defaultValue = "true")
    boolean autoApplyVisitMatchingOnRegeneration;

    /**
     * Regenerates timeline starting from the earliest affected GPS point timestamp.
     * This method finds the latest stay before the affected timestamp, deletes all timeline
     * events after that point, and regenerates the timeline.
     *
     * @param userId                    The user ID
     * @param earliestAffectedTimestamp The timestamp of the earliest GPS point that was affected (edited/deleted)
     */
    @Transactional
    public void generateTimelineFromTimestamp(UUID userId, Instant earliestAffectedTimestamp) {
        generateTimelineFromTimestamp(userId, earliestAffectedTimestamp, null, "unknown");
    }

    /**
     * Regenerates timeline starting from the earliest affected GPS point timestamp with progress tracking.
     * This method finds the latest stay before the affected timestamp, deletes all timeline
     * events after that point, and regenerates the timeline.
     *
     * @param userId                    The user ID
     * @param earliestAffectedTimestamp The timestamp of the earliest GPS point that was affected (edited/deleted)
     * @param jobId                     Optional job ID for progress tracking
     */
    @Transactional
    public void generateTimelineFromTimestamp(UUID userId, Instant earliestAffectedTimestamp, UUID jobId) {
        generateTimelineFromTimestamp(userId, earliestAffectedTimestamp, jobId, "unknown");
    }

    @Transactional
    public void generateTimelineFromTimestamp(UUID userId, Instant earliestAffectedTimestamp, String trigger) {
        generateTimelineFromTimestamp(userId, earliestAffectedTimestamp, null, trigger);
    }

    @Transactional
    public void generateTimelineFromTimestamp(UUID userId, Instant earliestAffectedTimestamp, UUID jobId, String trigger) {
        generateTimelineFromTimestamp(userId, earliestAffectedTimestamp, jobId, trigger, true, RestartPoint.LATEST_STAY);
    }

    @Transactional
    public void generateTimelineFromTimestamp(UUID userId, Instant requestedFrom, UUID jobId, String trigger,
                                              boolean includePendingRebuild) {
        generateTimelineFromTimestamp(userId, requestedFrom, jobId, trigger, includePendingRebuild,
                RestartPoint.LATEST_STAY);
    }

    /**
     * Regenerates the timeline from {@code restartPoint} relative to {@code requestedFrom}.
     * <p>
     * With {@code includePendingRebuild}, the user's pending rebuild request (see
     * {@link TimelineRebuildRequestRepository}) is covered too: generation starts from whichever is earlier, and the
     * covered changes are cleared on success, keeping any changes saved while this generation ran. The real-time
     * job passes false to keep the latest stays updating while a request keeps failing.
     */
    @Transactional
    public void generateTimelineFromTimestamp(UUID userId, Instant requestedFrom, UUID jobId, String trigger,
                                              boolean includePendingRebuild, RestartPoint restartPoint) {
        log.info("Starting timeline regeneration for user {} from timestamp {}", userId, requestedFrom);
        long startTime = System.currentTimeMillis();
        long metricsStart = metricsStart();
        String result = "success";
        memoryDiagnostics.watchTransaction(userId, jobId);
        memoryDiagnostics.checkpoint(userId, jobId, "start");

        // Step 1: Acquiring lock (5%)
        updateProgress(jobId, "acquiringLock", "Acquiring timeline lock", 1, 5, null);

        long stageStart = metricsStart();
        if (!acquireLock(userId)) {
            result = "locked";
            recordTimelineStage(stageStart, trigger, "lock", result);
            log.warn("Could not acquire lock for user {}. Timeline regeneration already in progress.", userId);
            failJob(jobId, "Timeline regeneration already in progress");
            countTimelineRun(trigger, result);
            recordTimelineDuration(metricsStart, trigger, result);
            throw new TimelineGenerationLockException(userId);
        }
        recordTimelineStage(stageStart, trigger, "lock", "success");

        // Read after taking the lock, so a generation that finished just before is already reflected.
        TimelineRebuildRequest pendingRebuild = includePendingRebuild
                ? rebuildRequestRepository.find(userId).orElse(null)
                : null;
        boolean extendedByPendingRebuild = pendingRebuild != null && pendingRebuild.rebuildFrom().isBefore(requestedFrom);
        Instant earliestAffectedTimestamp = extendedByPendingRebuild ? pendingRebuild.rebuildFrom() : requestedFrom;
        if (extendedByPendingRebuild) {
            log.info("Timeline regeneration for user {} also covers its pending rebuild from {}", userId,
                    earliestAffectedTimestamp);
        }
        boolean pendingRebuildFinished = false;

        try {
            // Step 2: Cleaning up old data (10%)
            updateProgress(jobId, "cleaningUp", "Cleaning up old timeline data", 2, 10, null);

            // Clean up from the restart point (see RestartPoint)
            stageStart = metricsStart();
            Restart restart = deleteFromRestartPoint(userId, earliestAffectedTimestamp, restartPoint);
            Instant regenerationStartTime = restart.from();
            recordTimelineStage(stageStart, trigger, "cleanup", "success");
            memoryDiagnostics.checkpoint(userId, jobId, "cleanup_end");

            stageStart = metricsStart();
            TimelineConfig config = configurationProvider.getConfigurationForUser(userId);
            recordTimelineStage(stageStart, trigger, "config", "success");

            // Step 3: Prepare GPS data processing (check count and create streaming iterator)
            updateProgress(jobId, "preparingGpsProcessing", "Preparing GPS data processing", 3, 25, null);

            stageStart = metricsStart();
            Long estimatedCount = gpsPointRepository.estimatePointCount(userId, restart.pointsFrom());
            recordTimelineStage(stageStart, trigger, "count_points", "success");
            // Dates only: the length of the rebuilt history, not when the user was where
            jobProgressService.recordSummary(jobId, Map.of(
                    "rebuiltFrom", regenerationStartTime.equals(DEFAULT_START_DATE) ? "all"
                            : regenerationStartTime.atZone(java.time.ZoneOffset.UTC).toLocalDate().toString(),
                    "gpsPoints", estimatedCount == null ? 0L : estimatedCount));

            Instant correctionEnd = timelineEditService.activeEnd(userId);
            log.info("Estimated {} GPS points to process for user {} using streaming iterator", estimatedCount, userId);
            countTimelineGpsPoints(trigger, estimatedCount);

            stageStart = metricsStart();
            String environmentDatasetVersion = prepareBoatEvidence(userId, config, jobId, restart.pointsFrom(), null);
            recordTimelineStage(stageStart, trigger, "boat_prepare", "success");
            memoryDiagnostics.checkpoint(userId, jobId, "boat_prepare_end", Map.of("estimatedGpsPoints", estimatedCount));

            // Create streaming iterable (memory-efficient - no loading all points!)
            StreamingGpsIterable gpsStream = new StreamingGpsIterable(
                    gpsPointRepository,
                    userId,
                    restart.pointsFrom(),
                    10_000,
                    environmentDatasetVersion
            );

            updateProgress(jobId, "readyToProcess", "Ready to process " + estimatedCount + " GPS points", 3, 35,
                    Map.of("totalGpsPoints", estimatedCount));

            // Step 4: Process GPS points using streaming approach (loads and processes in chunks)
            updateProgress(jobId, "processingStateMachine", "Processing GPS points through state machine", 4, 40, null);

            // Process points using streaming iterator - loads data lazily in 10K chunks
            long stateMachineStartNanos = System.nanoTime();
            List<TimelineEvent> rawEvents = processor.detectEvents(gpsStream, config, userId, jobId, restart.replay());
            recordTimelineStage(stateMachineStartNanos, trigger, "state_machine", "success");
            countTimelineEvents(trigger, "raw", rawEvents.size());
            memoryDiagnostics.checkpoint(userId, jobId, "state_machine_end", Map.of("rawEvents", rawEvents.size()));
            log.info("Timeline state-machine processing completed for user {} in {} ms (rawEvents={})",
                    userId, elapsedMillis(stateMachineStartNanos), rawEvents.size());

            // Place names: favorites, the geocoding cache, then the provider. A stage of its own, as it can take as
            // long as detection. Progress updates happen inside LocationPointResolver.
            stageStart = metricsStart();
            finalization.populateStayLocations(rawEvents, userId, jobId);
            recordTimelineStage(stageStart, trigger, "location_resolution", "success");
            memoryDiagnostics.checkpoint(userId, jobId, "location_resolution_end", Map.of("rawEvents", rawEvents.size()));

            // Step 5: Post-processing trips (70%)
            updateProgress(jobId, "postProcessingTrips", "Post-processing trips and validating detections", 5, 70, null);

            long tripPostProcessingStartNanos = System.nanoTime();
            List<TimelineEvent> events = keepRestartStayStartReason(keepRestartStayStart(userId,
                    tripPostProcessor.postProcessTrips(
                            userId,
                            rawEvents,
                            config,
                            environmentDatasetVersion
                    ), restart), restart);
            recordTimelineStage(tripPostProcessingStartNanos, trigger, "trip_postprocess", "success");
            countTimelineEvents(trigger, "postprocessed", events.size());
            memoryDiagnostics.checkpoint(userId, jobId, "trip_postprocess_end", Map.of("events", events.size()));
            log.info("Timeline trip post-processing completed for user {} in {} ms (events={})",
                    userId, elapsedMillis(tripPostProcessingStartNanos), events.size());

            RawTimeline generatedTimeline = null;

            // Step 6: Merging and simplification (75%)
            // Apply optional merge pass on the ordered events (includes same-location integrity merge behavior)
            // when merge is enabled by configuration.
            if (config.getIsMergeEnabled() && !events.isEmpty()) {
                updateProgress(jobId, "mergingTimeline", "Merging timeline", 6, 75, null);
                stageStart = metricsStart();
                events = timelineMerger.mergeSameNamedLocations(config, events);
                recordTimelineStage(stageStart, trigger, "merge", "success");
                memoryDiagnostics.checkpoint(userId, jobId, "merge_end", Map.of("events", events.size()));
            }

            // The ongoing gap is part of the detected timeline, so the correction fold can carve it.
            events = appendOngoingDataGap(userId, config, events);

            Instant generatedEnd = events.stream().map(TimelineEvent::getEndTime)
                    .max(Instant::compareTo).orElse(regenerationStartTime);
            Instant lastPointEnd = gpsPointRepository.findLatest(userId)
                    .map(point -> point.getTimestamp().plusNanos(1)).orElse(regenerationStartTime.plusNanos(1));
            if (lastPointEnd.isAfter(generatedEnd)) generatedEnd = lastPointEnd;
            if (correctionEnd != null && correctionEnd.isAfter(generatedEnd)) generatedEnd = correctionEnd;
            updateProgress(jobId, "applyingCorrections", "Applying corrections", 6, 78, null);
            stageStart = metricsStart();
            TimelineEditResult editResult = events.isEmpty() && correctionEnd == null
                    ? new TimelineEditResult(List.of(), Map.of(), List.of())
                    : timelineEditService.apply(userId, events, regenerationStartTime, generatedEnd);
            events = editResult.events();
            jobProgressService.recordSummary(jobId, Map.of(
                    "correctionsApplied", editResult.appliedEditIds().size(),
                    "correctionsNotApplied", editResult.unappliedEditIds().size()));
            // Correction-produced stays (including migrated gap stays) may still need a place name.
            finalization.populateStayLocations(events, userId, jobId);
            // Trip pins follow adjacent favorite stays. This used to happen when reading the timeline; it belongs to
            // the persisted output so every read path (owner, viewer, AI, export) sees the same endpoints.
            finalization.snapTripEndpointsToAdjacentFavoriteStays(events);
            recordTimelineStage(stageStart, trigger, "timeline_edits", "success");
            memoryDiagnostics.checkpoint(userId, jobId, "timeline_edits_end", Map.of("events", events.size()));

            if (!events.isEmpty()) {
                // Create RawTimeline from events to preserve rich GPS data
                RawTimeline rawTimeline = RawTimeline.fromEvents(userId, events);
                generatedTimeline = rawTimeline;

                // Step 7: Persisting timeline to database (80%)
                updateProgress(jobId, "persistingTimeline", "Persisting timeline events to database", 7, 80, null);

                // Persist raw timeline with GPS statistics calculation
                long persistenceStartNanos = System.nanoTime();
                memoryDiagnostics.checkpoint(userId, jobId, "before_persist", Map.of(
                        "events", rawTimeline.getTotalEventCount(), "stays", rawTimeline.getStays().size(),
                        "trips", rawTimeline.getTrips().size(), "gaps", rawTimeline.getDataGaps().size()));
                persistenceManager.persistRawTimeline(userId, rawTimeline, jobId);
                jobProgressService.recordSummary(jobId, Map.of("stays", rawTimeline.getStays().size(),
                        "trips", rawTimeline.getTrips().size(), "dataGaps", rawTimeline.getDataGaps().size()));
                recordTimelineStage(persistenceStartNanos, trigger, "persist", "success");
                memoryDiagnostics.checkpoint(userId, jobId, "persist_end");
                log.info("Timeline persistence completed for user {} in {} ms (stays={}, trips={}, gaps={}, events={})",
                        userId,
                        elapsedMillis(persistenceStartNanos),
                        rawTimeline.getStays().size(),
                        rawTimeline.getTrips().size(),
                        rawTimeline.getDataGaps().size(),
                        rawTimeline.getTotalEventCount());

                stageStart = metricsStart();
                timelineEditService.recordEffects(userId, editResult, regenerationStartTime);
                recordTimelineStage(stageStart, trigger, "timeline_correction_effects", "success");
                memoryDiagnostics.checkpoint(userId, jobId, "edit_effects_end");
                // Re-attach durable GeoPulse notes to regenerated stays/trips where possible.
                stageStart = metricsStart();
                timelineNoteService.reattachAnchoredNotes(userId);
                recordTimelineStage(stageStart, trigger, "notes", "success");
                memoryDiagnostics.checkpoint(userId, jobId, "notes_end");
            } else {
                log.info("Timeline persistence skipped for user {} because post-processing returned no events", userId);
            }

            persistenceManager.refreshPendingFavoriteNames(userId);
            timelineEditService.clearMissingEffects(userId);

            // Step 9: Finalizing (95%)
            updateProgress(jobId, "finalizing", "Finalizing timeline generation", 9, 95, null);

            if (autoApplyVisitMatchingOnRegeneration) {
                stageStart = metricsStart();
                try {
                    updateProgress(jobId, "autoMatchingVisits", "Auto-matching planned visits", 9, 97, null);
                    tripVisitAutoMatchService.evaluateAllTrips(userId, true);
                    recordTimelineStage(stageStart, trigger, "visit_matching", "success");
                    memoryDiagnostics.checkpoint(userId, jobId, "visit_matching_end");
                } catch (Exception ex) {
                    recordTimelineStage(stageStart, trigger, "visit_matching", "error");
                    log.error("Failed to auto-match trip plan items for user {} after timeline regeneration: {}",
                            userId, ex.getMessage(), ex);
                }
            }

            log.info("Successfully completed timeline regeneration for user {} " + "from timestamp {} in {} seconds",
                    userId, earliestAffectedTimestamp, (System.currentTimeMillis() - startTime) / 1000.0d);
            stageStart = metricsStart();
            TimelineDataRange timelineDataRange = calculateTimelineDataRange(regenerationStartTime, Instant.now(), generatedTimeline);
            fireTimelineDataChanged(userId, timelineDataRange.affectedFrom(), timelineDataRange.affectedTo(), jobId,
                    hasGeneratedTrips(generatedTimeline));
            recordTimelineStage(stageStart, trigger, "timeline_changed_event", "success");

            pendingRebuildFinished = true;
            finishPendingRebuild(userId, pendingRebuild, regenerationStartTime);
        } catch (Exception e) {
            result = "error";
            memoryDiagnostics.checkpoint(userId, jobId, "error");
            // Once the request row has been touched by this transaction, counting the failure in a separate
            // transaction would wait on our own lock; the request is then simply rolled back to how it was.
            if (pendingRebuild != null && !pendingRebuildFinished) {
                recordPendingRebuildFailure(userId, e);
            }
            failJob(jobId, "Timeline generation failed: " + e.getMessage());
            throw new TimelineGenerationException("Timeline generation failed", e);
        } finally {
            memoryDiagnostics.checkpoint(userId, jobId, "transaction_body_end");
            countTimelineRun(trigger, result);
            recordTimelineDuration(metricsStart, trigger, result);
            releaseLock(userId);
        }
    }

    @Transactional
    public boolean regenerateFullTimeline(UUID userId) {
        return regenerateFullTimeline(userId, null);
    }

    public boolean regenerateFullTimeline(UUID userId, UUID jobId) {
        // Note: generateTimelineFromTimestamp() is @Transactional
        // Completion logic (badge recalc, completeJob) must run AFTER that transaction commits
        this.generateTimelineFromTimestamp(userId, DEFAULT_START_DATE, jobId);

        // Complete the job OUTSIDE the transactional method
        // Badge recalculation and job completion must happen after transaction commits
        if (jobId != null) {
            try {
                updateProgress(jobId, "recalculatingBadges", "Recalculating achievement badges", 9, 99, null);
                badgeRecalculationService.recalculateAllBadgesForUser(userId);
                log.info("Triggered badge recalculation for user {} after timeline regeneration", userId);
            } catch (Exception e) {
                log.error("Failed to recalculate badges for user {} after timeline regeneration: {}",
                        userId, e.getMessage(), e);
                // Don't fail the timeline generation if badge calculation fails
            }

            // Mark job as completed (100%)
            updateProgress(jobId, "completed", "Timeline generation completed", 9, 100, null);
            completeJob(jobId);
        }

        return true;
    }

    /**
     * Where a regeneration for changes from {@code affectedTimestamp} restarts; empty when it has to start from
     * scratch.
     */
    public Optional<Instant> findRestartPoint(UUID userId, Instant affectedTimestamp, RestartPoint restartPoint) {
        return findRestart(userId, affectedTimestamp, restartPoint).map(Restart::from);
    }

    /**
     * Where to restart, and for {@link RestartPoint#BEFORE_PREVIOUS_STAY} where the restart stay ended (otherwise null).
     *
     * @param restartStayStart why the stay generation restarts from began, as recorded when it was generated in full
     * @param replayFrom       where the trip into the restart stay is replayed from, or null to start blank
     * @param replayTripStart  why that trip began
     */
    private record Restart(Instant from, Instant restartStayEnd, TimelineReason restartStayStart, Instant replayFrom,
                           TimelineReason replayTripStart) {
        Restart(Instant from, Instant restartStayEnd) {
            this(from, restartStayEnd, null, null, null);
        }

        Restart(Instant from, Instant restartStayEnd, TimelineReason restartStayStart) {
            this(from, restartStayEnd, restartStayStart, null, null);
        }

        Restart withReplay(Instant replayFrom, TimelineReason replayTripStart) {
            return new Restart(from, restartStayEnd, restartStayStart, replayFrom, replayTripStart);
        }

        /** Where reading points begins. */
        Instant pointsFrom() {
            return replayFrom != null ? replayFrom : from;
        }

        StreamingTimelineProcessor.TripReplay replay() {
            return replayFrom != null ? new StreamingTimelineProcessor.TripReplay(replayTripStart, from) : null;
        }
    }

    private static TimelineReason startReason(TimelineStayEntity stay) {
        TimelineExplanation explanation = TimelineExplanation.fromMap(stay.getExplanation());
        return explanation != null ? explanation.getStart() : null;
    }

    /**
     * Gives the restart stay back the reason it began. Regenerating from its first point sees no trip before it, so it
     * would otherwise read as starting with the first point; a full regeneration knows how it really began.
     */
    private List<TimelineEvent> keepRestartStayStartReason(List<TimelineEvent> events, Restart restart) {
        if (restart.restartStayStart() == null) {
            return events;
        }
        events.stream()
                .filter(event -> event instanceof Stay && event.getStartTime().equals(restart.from()))
                .findFirst()
                .ifPresent(stay -> stay.getExplanation().setStart(restart.restartStayStart()));
        return events;
    }

    private Optional<Restart> findRestart(UUID userId, Instant affectedTimestamp, RestartPoint restartPoint) {
        if (restartPoint == RestartPoint.LATEST_STAY) {
            // A stay inserted by a correction is recreated from its anchor; restarting at it would leave the event
            // it was carved from outside the regenerated part.
            return timelineStayRepository.findLatestDetectionStayBefore(userId, affectedTimestamp)
                    .map(stay -> new Restart(stay.getTimestamp(), null, startReason(stay)));
        }
        Optional<TimelineStayEntity> latestStay =
                timelineStayRepository.findLatestByUserIdBeforeTimestamp(userId, affectedTimestamp);
        if (latestStay.isEmpty()) {
            return Optional.empty();
        }
        // The restart stay is the latest detection stay before the latest stay, so post-processing can decide the
        // trip into it again.
        return timelineStayRepository.findLatestDetectionStayBefore(userId, latestStay.get().getTimestamp())
                .map(previousStay -> withTripReplay(userId, new Restart(previousStay.getTimestamp(),
                        previousStay.getTimestamp().plusSeconds(previousStay.getStayDuration()),
                        startReason(previousStay))));
    }

    /**
     * Replays the trip into the restart stay when it is known exactly where a full regeneration began it: the stay
     * before was left because a point was recorded outside it, and from that point on a full regeneration was in a
     * trip holding just that point. The first trip after that stay begins with that point; when no trip was detected
     * there, post-processing put in one that begins with the stay's last point, just before it.
     */
    private Restart withTripReplay(UUID userId, Restart restart) {
        Optional<TimelineStayEntity> stayBefore =
                timelineStayRepository.findLatestByUserIdBeforeTimestamp(userId, restart.from());
        TimelineExplanation stayBeforeExplanation = stayBefore
                .map(stay -> TimelineExplanation.fromMap(stay.getExplanation()))
                .orElse(null);
        if (stayBeforeExplanation == null || stayBeforeExplanation.getEnd() == null
                || !TimelineReasons.MOVED_AWAY.equals(stayBeforeExplanation.getEnd().code())) {
            return restart;
        }
        Optional<TimelineTripEntity> tripAfter = timelineTripRepository
                .find("user.id = ?1 and timestamp > ?2 and timestamp < ?3 order by timestamp",
                        userId, stayBefore.get().getTimestamp(), restart.from())
                .firstResultOptional();
        TimelineReason tripStart = tripAfter
                .map(trip -> TimelineExplanation.fromMap(trip.getExplanation()))
                .map(TimelineExplanation::getStart)
                .orElse(null);
        if (tripStart == null) {
            return restart;
        }
        TimelineReason leftStay = new TimelineReason(TimelineReasons.LEFT_STAY,
                stayBeforeExplanation.getEnd().params());
        return switch (tripStart.code()) {
            case TimelineReasons.LEFT_STAY -> restart.withReplay(tripAfter.get().getTimestamp(), leftStay);
            // Timestamps are stored to the microsecond: the next one leaves out the stay's last point
            case TimelineReasons.CONTINUITY -> restart.withReplay(
                    tripAfter.get().getTimestamp().plus(1, ChronoUnit.MICROS), leftStay);
            default -> restart;
        };
    }

    /**
     * Gives the restart stay back the start it had (see {@link RestartPoint#BEFORE_PREVIOUS_STAY}). A replayed trip into
     * it gives it that start already. A blank start may
     * leave its first arrival fixes to a short trip in front of it, or start it a few fixes later; both are undone.
     * Changes nothing when something else than trips comes before the first stay.
     */
    private List<TimelineEvent> keepRestartStayStart(UUID userId, List<TimelineEvent> events, Restart restart) {
        if (restart.restartStayEnd() == null) {
            return events;
        }
        int firstStayIndex = -1;
        for (int i = 0; i < events.size(); i++) {
            if (events.get(i) instanceof Stay) {
                firstStayIndex = i;
                break;
            }
            if (!(events.get(i) instanceof Trip)) {
                return events;
            }
        }
        if (firstStayIndex < 0) {
            return events;
        }
        Stay stay = (Stay) events.get(firstStayIndex);
        if (!stay.getStartTime().isBefore(restart.restartStayEnd())) {
            // The restart stay did not come out as a stay at all; the kept part no longer fits. A full regeneration
            // on the next real-time pass repairs it.
            log.warn("Restart stay of user {} at {} was not regenerated as a stay; requesting a full regeneration",
                    userId, restart.from());
            rebuildRequestRepository.request(userId, DEFAULT_START_DATE);
            return events;
        }
        if (!stay.getStartTime().isAfter(restart.from())) {
            return events;
        }
        log.debug("Restart stay of user {} kept at {} (regenerated from {})", userId, restart.from(), stay.getStartTime());
        stay.setDuration(stay.getDuration().plus(Duration.between(restart.from(), stay.getStartTime())));
        stay.setStartTime(restart.from());
        return new ArrayList<>(events.subList(firstStayIndex, events.size()));
    }

    /** Detection for a correction review: the events from {@code from} on, where the pass restarted. */
    public record DetectedWindow(Instant from, List<TimelineEvent> events) {
    }

    /**
     * The same detection stages as a generation pass restarting before {@code from}, without deleting or persisting
     * timeline rows. A review only needs the reviewed stretch, so the user's whole history is not detected again.
     */
    public DetectedWindow detectForCorrections(UUID userId, Instant from) {
        return detectForCorrections(userId, from, null);
    }

    /**
     * As {@link #detectForCorrections(UUID, Instant)}, reading points only up to {@code until} when it is given.
     * Detection, trip post-processing and the same-place merge only look back, so every event that ends before the
     * last stay read is what a pass over the whole recording would produce; the caller keeps that stay and the one
     * before it out of what it relies on.
     */
    public DetectedWindow detectForCorrections(UUID userId, Instant from, Instant until) {
        var config = configurationProvider.getConfigurationForUser(userId);
        Restart restart = findRestart(userId, from, RestartPoint.BEFORE_PREVIOUS_STAY)
                .orElse(new Restart(DEFAULT_START_DATE, null));
        Detection detection = detect(userId, restart, until, config, null);
        if (workloadMetrics != null && detection.points() > 0) {
            // A review runs inside a request: how much of the recording it reads is what makes it fast or slow.
            workloadMetrics.increment(CORRECTION_REVIEW_GPS_POINTS, detection.points());
        }
        List<TimelineEvent> events = detection.events();
        // The ongoing gap follows the last recorded point; a bounded read stops before it.
        return new DetectedWindow(restart.from(), until == null ? appendOngoingDataGap(userId, config, events) : events);
    }

    private record Detection(List<TimelineEvent> events, long points) {
    }

    /** Detection, trip post-processing and the merge pass from {@code restart}, reading points up to {@code until}. */
    private Detection detect(UUID userId, Restart restart, Instant until, TimelineConfig config, UUID jobId) {
        String version = prepareBoatEvidence(userId, config, jobId, restart.pointsFrom(), until);
        var points = new CountingIterable<>(new StreamingGpsIterable(gpsPointRepository, userId,
                restart.pointsFrom(), until, 10_000, version));
        List<TimelineEvent> events = keepRestartStayStartReason(keepRestartStayStart(userId,
                tripPostProcessor.postProcessTrips(userId,
                        processor.processPoints(points, config, userId, null, restart.replay()), config, version),
                restart), restart);
        if (config.getIsMergeEnabled() && !events.isEmpty()) events = timelineMerger.mergeSameNamedLocations(config, events);
        return new Detection(events, points.count());
    }

    /**
     * Brings the timeline up to date with the user's pending rebuild request. Corrections change no GPS point, so a
     * request that only carries a correction window is rebuilt for that window alone when that is provably the same
     * as a full pass; everything else, and every window where it cannot be shown, gets the regular pass from the
     * request on.
     */
    @Transactional
    public void regeneratePending(UUID userId, UUID jobId, String trigger) {
        Optional<TimelineRebuildRequest> pending = rebuildRequestRepository.find(userId);
        if (pending.isEmpty()) {
            return;
        }
        if (pending.get().hasCorrectionWindow() && regenerateCorrectionWindow(userId, jobId, trigger)) {
            return;
        }
        generateTimelineFromTimestamp(userId, pending.get().rebuildFrom(), jobId, trigger, true,
                RestartPoint.BEFORE_PREVIOUS_STAY);
    }

    /** Outcome tag of a correction window rebuild: rebuilt alone, or why the regular pass was needed. */
    public static final String CORRECTION_WINDOW_RUNS = "geopulse.timeline.correction.window.runs";
    /** GPS points read by correction window rebuilds. */
    public static final String CORRECTION_WINDOW_GPS_POINTS = "geopulse.timeline.correction.window.gps_points";

    /**
     * Rebuilds only the period the user's pending corrections affected, splicing it into the stored timeline. Returns
     * true when it did, or when nothing is pending any more. Returns false, having changed nothing, when the regular
     * pass is needed instead:
     * <ul>
     *     <li>no correction window is pending;</li>
     *     <li>no detection stay before the period to restart at, or fewer than two stored detection stays after it
     *     (the end of the recording or of the stored timeline);</li>
     *     <li>an open-ended change (new or deleted points) is pending at or before the end of what would be read;</li>
     *     <li>the stay right after the period does not come out of the rebuild exactly as stored, so the stored rest
     *     would not continue it.</li>
     * </ul>
     * The restart is two stays back with the trip into the restart stay replayed, as the real-time job restarts.
     * Detection, trip post-processing and the merge pass only look back, so reading up to the end of the second stay
     * after the period gives every event up to the first one exactly as a full pass; that first stay is the check.
     * <p>
     * The request and the stays the window is planned from are read under the user's timeline lock: a generation that
     * finished while this one waited for the lock has rewritten those stays, and may have covered the request.
     */
    @Transactional
    public boolean regenerateCorrectionWindow(UUID userId, UUID jobId, String trigger) {
        long metricsStart = metricsStart();
        if (!acquireLock(userId)) {
            throw new TimelineGenerationLockException(userId);
        }
        try {
            Optional<TimelineRebuildRequest> pending = rebuildRequestRepository.find(userId);
            if (pending.isEmpty()) {
                return true;
            }
            if (!pending.get().hasCorrectionWindow()) {
                return false;
            }
            TimelineRebuildRequest request = pending.get();
            Optional<Restart> found = findRestart(userId, request.rebuildFrom(), RestartPoint.BEFORE_PREVIOUS_STAY);
            if (found.isEmpty()) {
                return windowFallback("no_restart_stay");
            }
            Restart restart = found.get();
            // Corrections reaching into the period reach as far as their own affected range.
            Instant periodEnd = request.windowTo();
            for (boolean widened = true; widened; ) {
                widened = false;
                for (var edit : timelineEditService.activeOverlapping(userId, restart.from(), periodEnd)) {
                    if (edit.getAffectedTo().isAfter(periodEnd)) {
                        periodEnd = edit.getAffectedTo();
                        widened = true;
                    }
                }
            }
            List<TimelineStayEntity> after = timelineStayRepository.findDetectionStaysFrom(userId, periodEnd, 2);
            if (after.size() < 2) {
                return windowFallback("end_of_timeline");
            }
            TimelineStayEntity edge = after.getFirst();
            TimelineStayEntity buffer = after.getLast();
            Instant until = buffer.getTimestamp().plusSeconds(buffer.getStayDuration());
            if (request.openFrom() != null) {
                Instant openRestart = findRestart(userId, request.openFrom(), RestartPoint.BEFORE_PREVIOUS_STAY)
                        .map(Restart::from).orElse(DEFAULT_START_DATE);
                if (openRestart.isBefore(until)) {
                    return windowFallback("gps_changed_in_window");
                }
            }
            return rebuildWindow(userId, request, jobId, trigger, metricsStart, restart, edge, buffer, until);
        } catch (RuntimeException e) {
            recordPendingRebuildFailure(userId, e);
            failJob(jobId, "Timeline generation failed: " + e.getMessage());
            throw new TimelineGenerationException("Timeline generation failed", e);
        } finally {
            releaseLock(userId);
        }
    }

    private boolean rebuildWindow(UUID userId, TimelineRebuildRequest request, UUID jobId, String trigger,
                                  long metricsStart, Restart restart, TimelineStayEntity edge,
                                  TimelineStayEntity buffer, Instant until) {
        {
            updateProgress(jobId, "correctionWindow", "Rebuilding the corrected period", 4, 50, null);
            TimelineConfig config = configurationProvider.getConfigurationForUser(userId);
            Detection detection = detect(userId, restart, until, config, jobId);
            TimelineEditResult editResult = timelineEditService.apply(userId, detection.events(), restart.from(), until);
            List<TimelineEvent> events = new ArrayList<>(editResult.events());
            finalization.populateStayLocations(events, userId, jobId);
            finalization.snapTripEndpointsToAdjacentFavoriteStays(events);

            Instant edgeStart = edge.getTimestamp();
            List<TimelineEvent> kept = events.stream().filter(event -> event.getStartTime().isBefore(edgeStart)).toList();
            List<String> rebuiltEdge = events.stream()
                    .filter(event -> !event.getStartTime().isBefore(edgeStart)
                            && event.getStartTime().isBefore(buffer.getTimestamp()))
                    .map(StreamingTimelineGenerationService::describe).sorted().toList();
            List<String> storedEdge = storedEvents(userId, edgeStart, buffer.getTimestamp());
            if (!rebuiltEdge.equals(storedEdge)) {
                log.info("Correction window of user {} from {} did not converge at {}: rebuilt {} stored {}",
                        userId, restart.from(), edgeStart, rebuiltEdge, storedEdge);
                return windowFallback("did_not_converge");
            }

            Map<String, Object> range = Map.of("userId", userId, "from", restart.from(), "to", edgeStart);
            timelineStayRepository.delete("user.id = :userId and timestamp >= :from and timestamp < :to", range);
            timelineTripRepository.delete("user.id = :userId and timestamp >= :from and timestamp < :to", range);
            timelineDataGapRepository.delete("user.id = :userId and startTime >= :from and startTime < :to", range);
            RawTimeline rebuilt = RawTimeline.fromEvents(userId, kept);
            if (!kept.isEmpty()) {
                persistenceManager.persistRawTimeline(userId, rebuilt, jobId);
            }
            timelineEditService.recordEffects(userId, editResult, restart.from());
            timelineNoteService.reattachAnchoredNotes(userId);
            persistenceManager.refreshPendingFavoriteNames(userId);
            timelineEditService.clearMissingEffects(userId);
            if (autoApplyVisitMatchingOnRegeneration) {
                try {
                    tripVisitAutoMatchService.evaluateAllTrips(userId, true);
                } catch (Exception ex) {
                    log.error("Failed to auto-match trip plan items for user {} after a correction window: {}",
                            userId, ex.getMessage(), ex);
                }
            }
            fireTimelineDataChanged(userId, restart.from(), edgeStart, jobId, hasGeneratedTrips(rebuilt));
            if (!rebuildRequestRepository.completeWindow(request)) {
                log.debug("Rebuild request for user {} was already cleared during a correction window", userId);
            }
            countWindow("window");
            if (workloadMetrics != null && detection.points() > 0) {
                workloadMetrics.increment(CORRECTION_WINDOW_GPS_POINTS, detection.points());
            }
            recordTimelineDuration(metricsStart, trigger, "correction_window");
            log.info("Rebuilt correction window of user {} from {} to {} ({} points, {} events)", userId,
                    restart.from(), edgeStart, detection.points(), kept.size());
            return true;
        }
    }

    private boolean windowFallback(String reason) {
        countWindow(reason);
        return false;
    }

    private void countWindow(String result) {
        if (workloadMetrics != null) {
            workloadMetrics.increment(CORRECTION_WINDOW_RUNS, "result", result);
        }
    }

    /** The stored events starting in [from, to), as {@link #describe(TimelineEvent)} writes them. */
    private List<String> storedEvents(UUID userId, Instant from, Instant to) {
        List<TimelineEvent> events = new ArrayList<>();
        timelineStayRepository.find("user.id = ?1 and timestamp >= ?2 and timestamp < ?3", userId, from, to)
                .stream().forEach(stay -> events.add(Stay.builder().startTime(stay.getTimestamp())
                        .duration(Duration.ofSeconds(stay.getStayDuration())).locationName(stay.getLocationName())
                        .favoriteId(stay.getFavoriteLocation() == null ? null : stay.getFavoriteLocation().getId())
                        .geocodingId(stay.getGeocodingLocation() == null ? null : stay.getGeocodingLocation().getId())
                        .latitude(stay.getLocation().getY()).longitude(stay.getLocation().getX()).build()));
        timelineTripRepository.find("user.id = ?1 and timestamp >= ?2 and timestamp < ?3", userId, from, to)
                .stream().forEach(trip -> events.add(Trip.builder().startTime(trip.getTimestamp())
                        .duration(Duration.ofSeconds(trip.getTripDuration()))
                        .tripType(org.github.tess1o.geopulse.streaming.model.shared.TripType.valueOf(trip.getMovementType()))
                        .build()));
        timelineDataGapRepository.find("user.id = ?1 and startTime >= ?2 and startTime < ?3", userId, from, to)
                .stream().forEach(gap -> events.add(DataGap.fromTimeRange(gap.getStartTime(), gap.getEndTime())));
        return events.stream().map(StreamingTimelineGenerationService::describe).sorted().toList();
    }

    /** What makes two events the same row: their time, and their place or movement. */
    private static String describe(TimelineEvent event) {
        String base = event.getType() + " " + event.getStartTime() + " " + event.getDuration().getSeconds() + "s";
        if (event instanceof Stay stay) {
            return base + String.format(java.util.Locale.ROOT, " (%.5f,%.5f) '%s' favorite=%s geocoding=%s",
                    stay.getLatitude(), stay.getLongitude(), stay.getLocationName(), stay.getFavoriteId(),
                    stay.getGeocodingId());
        }
        if (event instanceof Trip trip) {
            return base + " " + trip.getTripType();
        }
        return base;
    }

    /**
     * Adds the trailing detection event for the time after the last recorded point. Being part of detection means the
     * correction fold can carve it: a fill over its recorded past leaves the rest ongoing.
     */
    private List<TimelineEvent> appendOngoingDataGap(UUID userId, TimelineConfig config, List<TimelineEvent> events) {
        var lastPoint = gpsPointRepository.findLatest(userId);
        if (lastPoint.isEmpty()) {
            return events;
        }
        Instant lastPointTime = lastPoint.get().getTimestamp();
        Instant start = events.stream().map(TimelineEvent::getEndTime)
                .max(Instant::compareTo)
                .filter(end -> end.isAfter(lastPointTime))
                .orElse(lastPointTime);
        Instant now = Instant.now();
        if (!dataGapService.shouldCreateDataGap(config, start, now)) {
            return events;
        }
        DataGap gap = DataGap.fromTimeRange(start, now);
        gap.setExplanation(new TimelineExplanation(
                TimelineReason.of(TimelineReasons.NO_POINTS_SINCE_LAST,
                        "thresholdSeconds", config.getDataGapThresholdSeconds()),
                List.of(), null));
        List<TimelineEvent> withGap = new ArrayList<>(events);
        withGap.add(gap);
        return withGap;
    }

    /**
     * Deletes the stays, trips and data gaps from the restart point on and returns where to regenerate from.
     */
    private Restart deleteFromRestartPoint(UUID userId, Instant affectedTimestamp, RestartPoint restartPoint) {
        Optional<Restart> restart = findRestart(userId, affectedTimestamp, restartPoint);
        Instant from = restart.map(Restart::from).orElse(DEFAULT_START_DATE);
        if (restart.isEmpty()) {
            log.debug("No restart point for user {} before {}, falling back to complete regeneration", userId,
                    affectedTimestamp);
        } else {
            log.debug("Cleaning up timeline of user {} from {}", userId, from);
        }
        // The pass rewrites the complete materialized result of its range from detection plus corrections.
        deleteGeneratedTimelineFrom(userId, from);
        return restart.orElse(new Restart(from, null));
    }

    /** Generated events from {@code from} go; the fold recreates every corrected event in the regenerated range. */
    private void deleteGeneratedTimelineFrom(UUID userId, Instant from) {
        long deletedStays = timelineStayRepository.delete("user.id = :userId and timestamp >= :timestamp",
                Map.of("userId", userId, "timestamp", from));
        long deletedTrips = timelineTripRepository.delete("user.id = :userId and timestamp >= :timestamp",
                Map.of("userId", userId, "timestamp", from));
        long deletedGaps = timelineDataGapRepository.delete("user.id = :userId and startTime >= :timestamp",
                Map.of("userId", userId, "timestamp", from));
        log.debug("Cleaned up {} generated stays, {} trips and {} data gaps of user {} from {}",
                deletedStays, deletedTrips, deletedGaps, userId, from);
    }

    /**
     * Clears the pending rebuild this generation covered, then asks for another pass when the latest stay was left
     * without a place name. Must be the last database work of a successful generation: from here on the request row
     * is locked by this transaction.
     */
    private void finishPendingRebuild(UUID userId, TimelineRebuildRequest pendingRebuild, Instant regenerationStartTime) {
        if (pendingRebuild != null && !rebuildRequestRepository.complete(pendingRebuild)) {
            log.debug("Rebuild request for user {} was already cleared during generation", userId);
        }
        requestGeocodingRetryIfNeeded(userId, regenerationStartTime);
    }

    /**
     * When reverse geocoding fails, the stay gets a fallback name and nothing is cached. The real-time job used to
     * retry that for the latest stay simply by rebuilding it every few minutes; now it only rebuilds on request, so
     * the latest stay asks for its own retry.
     */
    private void requestGeocodingRetryIfNeeded(UUID userId, Instant regenerationStartTime) {
        timelineStayRepository.find("user.id = ?1 order by timestamp desc", userId)
                .firstResultOptional()
                .filter(stay -> !stay.getTimestamp().isBefore(regenerationStartTime))
                .filter(stay -> stay.getFavoriteLocation() == null && stay.getGeocodingLocation() == null)
                // A user-supplied place snapshot is resolved even without a live favorite/geocoding reference.
                .filter(stay -> correctionEffects.findForTargets("STAY", List.of(stay.getId())).stream().noneMatch(effect -> {
                    var edit = effect.getCorrection();
                    return switch (edit.getKind()) {
                        case SET_PLACE, FORCE_STAY -> edit.getPlaceName() != null || (edit.getPayload() instanceof org.github.tess1o.geopulse.streaming.edits.payload.PlaceStayPayload p && p.locationName() != null);
                        case SPLIT_STAY -> (edit.getPayload() instanceof org.github.tess1o.geopulse.streaming.edits.payload.SplitStayPayload p && p.rightLocationName() != null);
                        default -> false;
                    };
                }))
                .ifPresent(stay -> {
                    log.info("Latest stay of user {} at {} has no resolved place; requesting another pass",
                            userId, stay.getTimestamp());
                    rebuildRequestRepository.request(userId, stay.getTimestamp());
                });
    }

    private void recordPendingRebuildFailure(UUID userId, Exception failure) {
        try {
            rebuildRequestRepository.recordFailure(userId, failure.toString());
        } catch (Exception recordError) {
            log.warn("Could not record the failed timeline rebuild for user {}: {}", userId, recordError.getMessage());
        }
    }

    private boolean acquireLock(UUID userId) {
        int updatedRows = UserEntity.update("timelineStatus = :status where id = :userId and timelineStatus = :idleStatus",
                Map.of("status", TimelineStatus.PROCESSING, "userId", userId, "idleStatus", TimelineStatus.IDLE));
        return updatedRows > 0;
    }

    private String prepareBoatEvidence(UUID userId,
                                       TimelineConfig config,
                                       UUID jobId,
                                       Instant pointsFrom,
                                       Instant pointsUntil) {
        long boatEvidenceStartNanos = System.nanoTime();
        if (boatSetupService == null || !boatSetupService.shouldUseBoatSetup(config)) {
            log.info("Boat evidence preparation skipped for user {} in {} ms", userId, elapsedMillis(boatEvidenceStartNanos));
            return null;
        }

        updateProgress(jobId, "preparingBoatSetup", "Preparing Boat setup", 3, 25,
                Map.of("boatEvidenceAvailable", false));
        String environmentDatasetVersion = boatSetupService.ensureReadyForUser(
                userId,
                config,
                // `phase` comes from BoatSetupService as free-text (not yet a stable catalog key), so it
                // is passed through as the fallback under a shared generic step key.
                (phase, percentage) -> updateProgress(jobId, "boatEvidencePhase", phase, 3, percentage,
                        Map.of("boatEvidenceAvailable", true)),
                pointsFrom,
                pointsUntil
        );
        updateProgress(jobId, "boatEvidenceReady", "Boat water evidence ready", 3, 35,
                Map.of("boatEvidenceAvailable", true));
        log.info("Boat evidence preparation completed for user {} in {} ms (datasetVersionAvailable={})",
                userId,
                elapsedMillis(boatEvidenceStartNanos),
                environmentDatasetVersion != null);
        return environmentDatasetVersion;
    }

    private void releaseLock(UUID userId) {
        UserEntity.update("timelineStatus = :status where id = :userId",
                Map.of("status", TimelineStatus.IDLE, "userId", userId));
    }

    private void fireTimelineDataChanged(UUID userId, Instant affectedFrom, Instant affectedTo, UUID jobId,
                                         boolean tripsChanged) {
        if (userId == null || affectedFrom == null || affectedTo == null) {
            return;
        }
        timelineDataChangedEvent.fire(new TimelineDataChangedEvent(userId, affectedFrom, affectedTo, jobId, tripsChanged));
    }

    static TimelineDataRange calculateTimelineDataRange(Instant fallbackFrom, Instant fallbackTo, RawTimeline rawTimeline) {
        TimelineDataRange range = TimelineDataRange.of(fallbackFrom, fallbackTo);
        if (rawTimeline == null || rawTimeline.isEmpty()) {
            return range;
        }

        if (rawTimeline.getStays() != null) {
            for (var stay : rawTimeline.getStays()) {
                if (stay != null) {
                    range = range.include(stay.getStartTime(), endAt(stay.getStartTime(), stay.getDuration()));
                }
            }
        }
        if (rawTimeline.getTrips() != null) {
            for (var trip : rawTimeline.getTrips()) {
                if (trip != null) {
                    range = range.include(trip.getStartTime(), endAt(trip.getStartTime(), trip.getDuration()));
                }
            }
        }
        if (rawTimeline.getDataGaps() != null) {
            for (var dataGap : rawTimeline.getDataGaps()) {
                if (dataGap != null) {
                    range = range.include(dataGap.getStartTime(), endAt(dataGap.getStartTime(), dataGap.getDuration()));
                }
            }
        }
        return range;
    }

    static boolean hasGeneratedTrips(RawTimeline rawTimeline) {
        return rawTimeline != null && rawTimeline.getTrips() != null
                && rawTimeline.getTrips().stream().anyMatch(trip -> trip != null && trip.getStartTime() != null);
    }

    private static Instant endAt(Instant start, Duration duration) {
        if (start == null) {
            return null;
        }
        return duration == null ? start : start.plus(duration);
    }

    record TimelineDataRange(Instant affectedFrom, Instant affectedTo) {
        static TimelineDataRange of(Instant affectedFrom, Instant affectedTo) {
            return new TimelineDataRange(affectedFrom, affectedTo);
        }

        TimelineDataRange include(Instant start, Instant end) {
            return new TimelineDataRange(earliest(affectedFrom, start), latest(affectedTo, end));
        }

        private static Instant earliest(Instant first, Instant second) {
            if (first == null) return second;
            if (second == null) return first;
            return first.isBefore(second) ? first : second;
        }

        private static Instant latest(Instant first, Instant second) {
            if (first == null) return second;
            if (second == null) return first;
            return first.isAfter(second) ? first : second;
        }
    }

    /**
     * Helper method to update job progress if job tracking is enabled.
     *
     * @param stepKey short suffix appended to the {@code timelineJobs.progressMessages.} catalog
     *                namespace (see {@link TimelineJobProgressService#step})
     * @param fallback English text shown when the active locale has no translation for {@code stepKey}
     *                 yet; also used as interpolation source together with {@code details}
     */
    private void updateProgress(UUID jobId, String stepKey, String fallback, int stepIndex, int percentage, Map<String, Object> details) {
        if (jobId != null) {
            jobProgressService.updateProgress(jobId, TimelineJobProgressService.step(stepKey, fallback, details), stepIndex, percentage, details);
        }
    }

    /**
     * Helper method to complete a job if job tracking is enabled
     */
    private void completeJob(UUID jobId) {
        if (jobId != null) {
            jobProgressService.completeJob(jobId);
        }
    }

    /**
     * Helper method to fail a job if job tracking is enabled
     */
    private void failJob(UUID jobId, String errorMessage) {
        if (jobId != null) {
            jobProgressService.failJob(jobId, errorMessage);
        }
    }

    private long elapsedMillis(long startNanos) {
        return TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startNanos);
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordTimelineDuration(long startedAtNanos, String trigger, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.timeline.regeneration.duration", startedAtNanos,
                "component", "timeline",
                "trigger", normalizeTrigger(trigger),
                "result", result);
    }

    private void recordTimelineStage(long startedAtNanos, String trigger, String stage, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.timeline.regeneration.stage.duration", startedAtNanos,
                "component", "timeline",
                "trigger", normalizeTrigger(trigger),
                "stage", stage,
                "result", result);
    }

    private void countTimelineRun(String trigger, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.increment("geopulse.timeline.regeneration.runs",
                "component", "timeline",
                "trigger", normalizeTrigger(trigger),
                "result", result);
    }

    private void countTimelineGpsPoints(String trigger, long count) {
        if (workloadMetrics == null || count <= 0) {
            return;
        }
        workloadMetrics.increment("geopulse.timeline.regeneration.gps_points", count,
                "component", "timeline",
                "trigger", normalizeTrigger(trigger),
                "result", "processed");
    }

    private void countTimelineEvents(String trigger, String eventStage, long count) {
        if (workloadMetrics == null || count <= 0) {
            return;
        }
        workloadMetrics.increment("geopulse.timeline.regeneration.events", count,
                "component", "timeline",
                "trigger", normalizeTrigger(trigger),
                "stage", eventStage,
                "result", "processed");
    }

    private String normalizeTrigger(String trigger) {
        return trigger == null || trigger.isBlank() ? "unknown" : trigger;
    }
}
