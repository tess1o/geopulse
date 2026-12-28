package org.github.tess1o.geopulse.coverage.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;
import org.github.tess1o.geopulse.coverage.model.CoverageCells;
import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.model.CoverageSummary;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.model.CoverageStatusSnapshot;
import org.github.tess1o.geopulse.coverage.model.CoverageTile;
import org.github.tess1o.geopulse.coverage.model.CoverageTileRange;
import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;

import java.util.UUID;

@ApplicationScoped
@Slf4j
public class CoverageService {

    private final CoverageRepository coverageRepository;
    private final UserRepository userRepository;
    private final CoverageBatchProcessor coverageBatchProcessor;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    @ConfigProperty(name = "geopulse.coverage.processing.batch-size",
            defaultValue = "" + CoverageDefaults.DEFAULT_BATCH_SIZE)
    int batchSize;

    @ConfigProperty(name = "geopulse.coverage.processing.month-chunk-points",
            defaultValue = "" + CoverageDefaults.DEFAULT_MONTH_CHUNK_POINTS)
    int monthChunkPoints;

    @Inject
    public CoverageService(CoverageRepository coverageRepository,
                           UserRepository userRepository,
                           CoverageBatchProcessor coverageBatchProcessor) {
        this.coverageRepository = coverageRepository;
        this.userRepository = userRepository;
        this.coverageBatchProcessor = coverageBatchProcessor;
    }

    /**
     * One coverage run: plans a full build if one is needed, rebuilds the marked months oldest first (including months
     * marked while it runs), appends the points after the cursor up to the newest one when the pass starts, and
     * finally rebuilds the lifetime tiles as a whole if that was left for the end. The coverage setting is re-read
     * before every transaction, so turning coverage off stops the run once the transaction in progress commits; what
     * is left stays marked, and the next run continues from there.
     *
     * @param token the token from {@link CoverageRepository#tryStartProcessing}; every write is fenced by it, and the
     *              run stops with {@link CoverageLeaseLostException} when it was cleared
     * @return false when the run stopped because coverage was turned off
     */
    public boolean processUserCoverage(UUID userId, UUID token) {
        int validatedBatchSize = validatePositive(batchSize, "geopulse.coverage.processing.batch-size");
        int validatedMonthChunkPoints = validatePositive(monthChunkPoints,
                "geopulse.coverage.processing.month-chunk-points");
        long jobStart = metricsStart();
        String result = "success";
        try {
            if (!coverageBatchProcessor.isCoverageEnabled(userId)) {
                result = "stopped";
                return false;
            }
            if (coverageBatchProcessor.isFullBuildNeeded(userId)) {
                log.info("Planning a full coverage build for user {}", userId);
                coverageBatchProcessor.startPhase(userId, token, CoverageProgressPhase.PLANNING);
                coverageBatchProcessor.planFullBuild(userId, token);
            }

            int months = 0;
            while (true) {
                if (!coverageBatchProcessor.isCoverageEnabled(userId)) {
                    result = "stopped";
                    log.info("Coverage was turned off for user {}; stopped after rebuilding {} months.", userId, months);
                    return false;
                }
                CoverageDirtyMonth month = coverageBatchProcessor.findNextDirtyMonth(userId);
                if (month == null) {
                    break;
                }
                long monthStart = metricsStart();
                coverageBatchProcessor.startMonth(userId, token, month.month());
                coverageBatchProcessor.rebuildMonth(userId, token, month, validatedMonthChunkPoints);
                recordCoverageBatch(monthStart, "month", "success");
                months++;
                log.debug("Rebuilt coverage of {} for user {}", month.month(), userId);
            }

            if (!appendNewPoints(userId, token, validatedBatchSize)) {
                result = "stopped";
                return false;
            }

            if (coverageBatchProcessor.isRollupRebuildNeeded(userId)) {
                if (!coverageBatchProcessor.isCoverageEnabled(userId)) {
                    result = "stopped";
                    log.info("Coverage was turned off for user {}; the map is updated when it is turned on.", userId);
                    return false;
                }
                long stageStart = metricsStart();
                coverageBatchProcessor.startPhase(userId, token, CoverageProgressPhase.UPDATING_MAP);
                coverageBatchProcessor.rebuildLifetimeTiles(userId, token);
                recordCoverageStage(stageStart, "rebuild_lifetime_tiles", "full", "success");
            }
            return true;
        } catch (Exception e) {
            result = e instanceof CoverageLeaseLostException ? "lease_lost" : "error";
            throw e;
        } finally {
            recordCoverageJob(jobStart, "service", "run", result);
        }
    }

    /**
     * Appends the points after the cursor in chunks, up to the newest usable point when the pass starts; points that
     * arrive meanwhile wait for the next run, so the pass ends even when points arrive faster than chunks commit.
     *
     * @return false when coverage was turned off
     */
    private boolean appendNewPoints(UUID userId, UUID token, int validatedBatchSize) {
        CoverageProcessingCursor cursor = coverageBatchProcessor.findProcessingCursor(userId);
        CoverageProcessingCursor upperBound = coverageBatchProcessor.findAppendUpperBound(userId, cursor);
        if (upperBound != null) {
            coverageBatchProcessor.startPhase(userId, token, CoverageProgressPhase.APPENDING);
        }
        int chunks = 0;
        while (upperBound != null) {
            if (!coverageBatchProcessor.isCoverageEnabled(userId)) {
                log.info("Coverage was turned off for user {}; stopped after appending {} chunks.", userId, chunks);
                return false;
            }
            long chunkStart = metricsStart();
            CoverageProcessingCursor next = coverageBatchProcessor.appendChunk(
                    userId, token, cursor, upperBound, validatedBatchSize);
            if (next == null) {
                recordCoverageBatch(chunkStart, "append", "empty");
                break;
            }
            chunks++;
            recordCoverageBatch(chunkStart, "append", "success");
            countCoverage("geopulse.coverage.batches", 1, "append", "success");
            cursor = next;
        }
        return true;
    }

    public boolean isCoverageEnabled(UUID userId) {
        return coverageBatchProcessor.isCoverageEnabled(userId);
    }

    /** Whether marked months, a full build or a lifetime-tile rebuild are waiting for a run. */
    public boolean hasPendingRebuild(UUID userId) {
        return coverageBatchProcessor.hasPendingRebuild(userId);
    }

    public CoverageCells getCoverageCells(UUID userId,
                                         double minLon,
                                         double minLat,
                                         double maxLon,
                                         double maxLat,
                                         int gridMeters,
                                         int limit) {
        ensureGridSupported(gridMeters);
        int boundedLimit = Math.max(1, Math.min(limit, CoverageDefaults.MAX_CELLS_PER_VIEW));
        return coverageRepository.findCoverageCells(userId, minLon, minLat, maxLon, maxLat, gridMeters, boundedLimit);
    }

    /** The cells of a map tile; {@link CoverageTileRange#of} validates the tile and the grid. */
    public CoverageTile getCoverageTile(UUID userId, CoverageTileRange range) {
        ensureGridSupported(range.gridMeters());
        return new CoverageTile(range.gridMeters(), coverageRepository.findTileCells(userId, range));
    }

    /**
     * The explored cells and area of one grid.
     *
     * @throws CoverageRebuildingException while the lifetime tiles are being rebuilt as a whole and are incomplete
     */
    public CoverageSummary getCoverageSummary(UUID userId, int gridMeters) {
        ensureGridSupported(gridMeters);
        if (coverageRepository.isRebuilding(userId)) {
            throw new CoverageRebuildingException(userId);
        }
        long totalCells = coverageRepository.countCoverageCells(userId, gridMeters);
        double areaSquareKm = (totalCells * (double) gridMeters * (double) gridMeters) / 1_000_000.0;

        return new CoverageSummary(gridMeters, totalCells, areaSquareKm);
    }

    public boolean isGridSupported(int gridMeters) {
        return CoverageDefaults.GRID_SIZES_METERS.contains(gridMeters);
    }

    /**
     * Turns coverage on or off. Turning it on requests a full build unless the user's GPS changes are already tracked,
     * in which case only what changed while it was off is rebuilt.
     */
    @Transactional
    public void setUserCoverageEnabled(UUID userId, boolean enabled) {
        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            throw new IllegalArgumentException("User not found");
        }
        user.setCoverageEnabled(enabled);
        if (enabled) {
            coverageRepository.requestFullBuildIfUntracked(userId);
        }
    }

    /** Requests a rebuild of all of the user's coverage from their GPS points, which the next run carries out. */
    public void requestFullBuild(UUID userId) {
        coverageRepository.requestFullBuild(userId);
    }

    public CoverageStatus getCoverageStatus(UUID userId) {
        CoverageStatusSnapshot snapshot = coverageRepository.findCoverageStatusSnapshot(userId);
        return new CoverageStatus(
                snapshot.userEnabled(),
                snapshot.processing(),
                snapshot.hasCells(),
                snapshot.lastProcessed(),
                snapshot.processingStartedAt(),
                snapshot.progress(),
                snapshot.revision(),
                snapshot.rebuilding(),
                snapshot.lastFailure()
        );
    }

    private void ensureGridSupported(int gridMeters) {
        if (!isGridSupported(gridMeters)) {
            throw new IllegalArgumentException("Unsupported grid size: " + gridMeters);
        }
    }

    private static int validatePositive(int value, String property) {
        if (value < 1) {
            throw new IllegalArgumentException(property + " must be at least 1");
        }
        return value;
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordCoverageJob(long startedAtNanos, String trigger, String mode, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.coverage.job.duration", startedAtNanos,
                "component", "coverage",
                "trigger", trigger,
                "mode", mode,
                "result", result);
    }

    private void recordCoverageBatch(long startedAtNanos, String mode, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.coverage.batch.duration", startedAtNanos,
                "component", "coverage",
                "mode", mode,
                "result", result);
    }

    private void recordCoverageStage(long startedAtNanos, String stage, String mode, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.coverage.batch.stage.duration", startedAtNanos,
                "component", "coverage",
                "stage", stage,
                "mode", mode,
                "grid_m", "none",
                "result", result);
    }

    private void countCoverage(String name, long count, String mode, String result) {
        if (workloadMetrics == null || count <= 0) {
            return;
        }
        workloadMetrics.increment(name, count,
                "component", "coverage",
                "mode", mode,
                "result", result);
    }
}
