package org.github.tess1o.geopulse.coverage.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;
import org.github.tess1o.geopulse.coverage.model.CoverageBatchBound;
import org.github.tess1o.geopulse.coverage.model.CoverageDirtyMonth;
import org.github.tess1o.geopulse.coverage.model.CoverageProcessingCursor;
import org.github.tess1o.geopulse.coverage.model.CoverageProgressPhase;
import org.github.tess1o.geopulse.coverage.model.CoverageTileKey;
import org.github.tess1o.geopulse.coverage.repository.CoverageRepository;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;

import java.time.LocalDate;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;
import java.util.UUID;
import java.util.stream.Collectors;

/**
 * The transactions of a coverage run. Each ends with a statement fenced by the run's token, and rolls back with
 * {@link CoverageLeaseLostException} when the token no longer holds the user's processing flag.
 */
@ApplicationScoped
public class CoverageBatchProcessor {

    private final CoverageRepository coverageRepository;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    @ConfigProperty(name = "geopulse.coverage.processing.work-mem", defaultValue = CoverageDefaults.DEFAULT_WORK_MEM)
    String workMem;

    @Inject
    public CoverageBatchProcessor(CoverageRepository coverageRepository) {
        this.coverageRepository = coverageRepository;
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public CoverageProcessingCursor findProcessingCursor(UUID userId) {
        return coverageRepository.findProcessingCursor(userId);
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public boolean isCoverageEnabled(UUID userId) {
        return coverageRepository.isCoverageEnabled(userId);
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public boolean isFullBuildNeeded(UUID userId) {
        return coverageRepository.isFullBuildNeeded(userId);
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public boolean isRollupRebuildNeeded(UUID userId) {
        return coverageRepository.isRollupRebuildNeeded(userId);
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public boolean hasPendingRebuild(UUID userId) {
        return coverageRepository.hasPendingRebuild(userId);
    }

    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public CoverageDirtyMonth findNextDirtyMonth(UUID userId) {
        return coverageRepository.findNextDirtyMonth(userId);
    }

    /** Where an append pass stops: the newest usable point after the cursor, fixed when the pass starts. */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public CoverageProcessingCursor findAppendUpperBound(UUID userId, CoverageProcessingCursor cursor) {
        return coverageRepository.findProcessingUpperBound(userId, cursor, CoverageDefaults.MAX_ACCURACY_METERS);
    }

    /** Marks every month of the user's history for rebuilding and moves the cursor to the newest point. */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public void planFullBuild(UUID userId, UUID token) {
        long startedAtNanos = metricsStart();
        requireLease(userId, coverageRepository.planFullBuild(userId, token));
        recordStage(startedAtNanos, "plan", "none", "success");
    }

    /** Shows what the run does next, in a short transaction before that work's own. */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public void startPhase(UUID userId, UUID token, CoverageProgressPhase phase) {
        requireLease(userId, coverageRepository.startPhase(userId, token, phase));
    }

    /** Shows {@code month} as the month being rebuilt, in a short transaction before the month's own. */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public void startMonth(UUID userId, UUID token, LocalDate month) {
        requireLease(userId, coverageRepository.startMonth(userId, token, month));
    }

    /**
     * Rebuilds one month in one transaction: its tiles are deleted and recomputed from its usable points up to the
     * cursor, in chunks of {@code chunkPoints}, the first one anchored on the last usable point before the month.
     * Unless the lifetime tiles are left for a whole rebuild, the ones the month had or has now are recomputed. The
     * month is unmarked only if it was not marked again meanwhile.
     */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public void rebuildMonth(UUID userId, UUID token, CoverageDirtyMonth dirtyMonth, int chunkPoints) {
        LocalDate month = dirtyMonth.month();
        Long version = coverageRepository.findDirtyMonthVersion(userId, month);
        if (version == null) {
            return;
        }
        coverageRepository.configureRebuildSession(workMem);
        CoverageProcessingCursor cursor = coverageRepository.findProcessingCursor(userId);
        boolean updateLifetimeTiles = !coverageRepository.isRollupRebuildNeeded(userId);

        long startedAtNanos = metricsStart();
        Set<CoverageTileKey> touched = new LinkedHashSet<>(coverageRepository.deleteMonthTiles(userId, month));
        recordStage(startedAtNanos, "delete_month", "none", "success");

        CoverageProcessingCursor target = coverageRepository.findMonthUpperBound(userId, month, cursor);
        CoverageProcessingCursor lowerBound = CoverageRepository.monthStartCursor(month);
        while (target != null) {
            CoverageBatchBound chunk = coverageRepository.findBatchUpperBound(
                    userId, lowerBound, target, CoverageDefaults.MAX_ACCURACY_METERS, chunkPoints);
            if (chunk == null) {
                break;
            }
            mergeChunk(userId, lowerBound, chunk.upperBound(), "month");
            lowerBound = chunk.upperBound();
            if (!target.isAfter(lowerBound)) {
                break;
            }
        }

        boolean changed = false;
        if (updateLifetimeTiles) {
            touched.addAll(coverageRepository.findMonthTileKeys(userId, month));
            changed = recomputeLifetimeTiles(userId, touched);
        }
        coverageRepository.unmarkMonth(userId, month, version);
        requireLease(userId, coverageRepository.commitRunState(userId, token, null, changed, false));
    }

    /**
     * Adds the next chunk of points after {@code lowerBound}, up to {@code upperBound}, and moves the cursor past it.
     *
     * @return the new cursor, or null when no points are left up to {@code upperBound}
     */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public CoverageProcessingCursor appendChunk(UUID userId,
                                                UUID token,
                                                CoverageProcessingCursor lowerBound,
                                                CoverageProcessingCursor upperBound,
                                                int batchSize) {
        long startedAtNanos = metricsStart();
        CoverageBatchBound chunk;
        try {
            chunk = coverageRepository.findBatchUpperBound(
                    userId, lowerBound, upperBound, CoverageDefaults.MAX_ACCURACY_METERS, batchSize);
            recordStage(startedAtNanos, "find_upper_bound", "none", chunk == null ? "empty" : "success");
        } catch (Exception e) {
            recordStage(startedAtNanos, "find_upper_bound", "none", "error");
            throw e;
        }
        if (chunk == null) {
            return null;
        }

        coverageRepository.configureBatchSession();
        Set<CoverageTileKey> touched = mergeChunk(userId, lowerBound, chunk.upperBound(), "append");
        boolean changed = !coverageRepository.isRollupRebuildNeeded(userId)
                && recomputeLifetimeTiles(userId, touched);

        startedAtNanos = metricsStart();
        requireLease(userId, coverageRepository.commitRunState(userId, token, chunk.upperBound(), changed, false));
        recordStage(startedAtNanos, "update_cursor", "none", "success");
        return chunk.upperBound();
    }

    /** Replaces the user's lifetime tiles with the sums of their month tiles and clears the rebuild flag. */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public void rebuildLifetimeTiles(UUID userId, UUID token) {
        coverageRepository.configureRebuildSession(workMem);
        long startedAtNanos = metricsStart();
        coverageRepository.rebuildLifetimeTiles(userId);
        recordStage(startedAtNanos, "rebuild_lifetime_tiles", "none", "success");
        requireLease(userId, coverageRepository.commitRunState(userId, token, null, true, true));
    }

    private Set<CoverageTileKey> mergeChunk(UUID userId,
                                            CoverageProcessingCursor lowerBound,
                                            CoverageProcessingCursor upperBound,
                                            String mode) {
        Set<CoverageTileKey> touched = new LinkedHashSet<>();
        for (List<Integer> gridSizes : CoverageDefaults.GRID_SIZE_PASSES) {
            String gridLabel = gridSizes.stream().map(String::valueOf).collect(Collectors.joining(","));
            long startedAtNanos = metricsStart();
            try {
                List<CoverageTileKey> tiles = coverageRepository.mergeMonthTiles(
                        userId, lowerBound, upperBound, gridSizes);
                touched.addAll(tiles);
                recordStage(startedAtNanos, "merge_tiles_" + mode, gridLabel, "success");
                countTiles(tiles.size(), gridLabel);
            } catch (Exception e) {
                recordStage(startedAtNanos, "merge_tiles_" + mode, gridLabel, "error");
                throw e;
            }
        }
        return touched;
    }

    private boolean recomputeLifetimeTiles(UUID userId, Set<CoverageTileKey> keys) {
        long startedAtNanos = metricsStart();
        int written = coverageRepository.recomputeLifetimeTiles(userId, keys);
        recordStage(startedAtNanos, "recompute_lifetime_tiles", "none", "success");
        return written > 0;
    }

    private static void requireLease(UUID userId, boolean held) {
        if (!held) {
            throw new CoverageLeaseLostException(userId);
        }
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordStage(long startedAtNanos, String stage, String gridMeters, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.coverage.batch.stage.duration", startedAtNanos,
                "component", "coverage",
                "stage", stage,
                "mode", "batch",
                "grid_m", gridMeters,
                "result", result);
    }

    private void countTiles(int count, String gridMeters) {
        if (workloadMetrics == null || count <= 0) {
            return;
        }
        workloadMetrics.increment("geopulse.coverage.tiles_merged", count,
                "component", "coverage",
                "grid_m", gridMeters,
                "result", "success");
    }
}
