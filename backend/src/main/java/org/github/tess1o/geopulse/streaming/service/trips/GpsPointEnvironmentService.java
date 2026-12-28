package org.github.tess1o.geopulse.streaming.service.trips;

import io.quarkus.narayana.jta.QuarkusTransaction;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.persistence.NoResultException;
import jakarta.persistence.Query;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.streaming.config.GlobalTimelineConfig;
import org.hibernate.query.NativeQuery;

import java.sql.SQLException;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.UUID;

/**
 * Maintains cached water-surface evidence for GPS points.
 * <p>
 * GPS writes append the ranges they touch to {@code boat_water_evidence_changes} and never update a shared row.
 * Whoever reads evidence classifies what it needs: live ingestion its new points ({@link #enrichPoints}), timeline
 * generation the range it reads ({@link #classifyForRead}). Both only mark the log rows they wrote with the dataset
 * version they used. The background repair ({@link #repairNextPage}) is the only writer of the user's
 * {@code boat_water_evidence_state} row, the only place that records that a user's whole history is classified; log
 * rows are removed only while that row is locked.
 * <p>
 * Evidence is only ever saved for the dataset that is installed when it is saved: every classifying statement checks
 * the dataset version it was given against the installed one, in the snapshot it reads the water polygons in, so a
 * caller that looked the version up before a re-import cannot label the new polygons' answers with the old version.
 */
@ApplicationScoped
@Slf4j
public class GpsPointEnvironmentService {

    public static final String WATER_DATASET_PREFIX = "water_surface_polygons:%";
    public static final Instant DEFAULT_START_DATE = Instant.parse("1970-01-01T00:00:00Z");
    /** Upper bound of an open range; later than any GPS point. */
    private static final Instant END_OF_TIME = Instant.parse("9999-12-31T23:59:59Z");
    /** How long the repair waits for a lock held by another transaction before it leaves the user for later. */
    private static final String REPAIR_LOCK_TIMEOUT = "5s";
    /**
     * How long a read's page of committed history waits for a lock. Such a lock may be the reading transaction's own,
     * which never goes away while the read waits, so the read soon takes over the page in its own transaction.
     */
    private static final String READ_PAGE_LOCK_TIMEOUT = "2s";
    /** Above this many separate pending ranges, a read classifies their whole span in one pass. */
    private static final int MAX_SEPARATE_RANGES = 64;

    /** The installed water dataset's version; NULL when none is installed. Needs {@code :waterDatasetPrefix}. */
    private static final String CURRENT_DATASET_VERSION = """
            SELECT string_agg(
                       dataset_name || ':' ||
                       COALESCE(source_version, 'unknown') || ':' ||
                       feature_count || ':' ||
                       EXTRACT(EPOCH FROM imported_at)::bigint,
                       '|'
                       ORDER BY dataset_name
                   ) AS version
            FROM geo_dataset_metadata
            WHERE dataset_name LIKE :waterDatasetPrefix
              AND feature_count > 0
            """;

    @Inject
    EntityManager entityManager;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    @Inject
    GlobalTimelineConfig globalTimelineConfig;

    @Transactional
    public String getCurrentEnvironmentDatasetVersion() {
        long startedAtNanos = metricsStart();
        try {
            Object result = entityManager.createNativeQuery(CURRENT_DATASET_VERSION)
                    .setParameter("waterDatasetPrefix", WATER_DATASET_PREFIX)
                    .getSingleResult();
            recordBoatDuration(startedAtNanos, "dataset_version_lookup", result != null ? "success" : "empty");
            return result != null ? result.toString() : null;
        } catch (NoResultException e) {
            recordBoatDuration(startedAtNanos, "dataset_version_lookup", "empty");
            return null;
        } catch (Exception e) {
            recordBoatDuration(startedAtNanos, "dataset_version_lookup", "error");
            throw e;
        }
    }

    /** True when every committed GPS point of the user has evidence for {@code datasetVersion}. */
    @Transactional
    public boolean isEvidenceReady(UUID userId, String datasetVersion) {
        return Boolean.TRUE.equals(entityManager.createNativeQuery("""
                        SELECT EXISTS (
                            SELECT 1 FROM boat_water_evidence_state
                            WHERE user_id = :userId AND dataset_version = :version AND next_timestamp IS NULL
                        ) AND NOT EXISTS (
                            SELECT 1 FROM boat_water_evidence_changes
                            WHERE user_id = :userId AND classified_version IS DISTINCT FROM :version
                        )
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .getSingleResult());
    }

    /**
     * Boat users, explicit or by the server default, whose evidence is not known to be complete. Repairs that stopped
     * part way come first, so users with fresh changes cannot keep them waiting.
     */
    @Transactional
    @SuppressWarnings("unchecked")
    public List<UUID> usersNeedingEvidence(String datasetVersion, int limit) {
        return entityManager.createNativeQuery("""
                        SELECT u.id
                        FROM users u LEFT JOIN boat_water_evidence_state state ON state.user_id = u.id
                        WHERE COALESCE((u.timeline_preferences ->> 'boatEnabled')::boolean, :boatByDefault)
                          AND (state.dataset_version IS DISTINCT FROM :version
                               OR state.next_timestamp IS NOT NULL
                               OR EXISTS (SELECT 1 FROM boat_water_evidence_changes c
                                          WHERE c.user_id = u.id AND c.classified_version IS DISTINCT FROM :version))
                        ORDER BY (state.dataset_version = :version AND state.next_timestamp IS NOT NULL) IS TRUE DESC,
                                 state.next_timestamp NULLS FIRST, u.id
                        LIMIT :limit
                        """, UUID.class)
                .setParameter("boatByDefault", boatByDefault())
                .setParameter("version", datasetVersion)
                .setParameter("limit", limit)
                .getResultList();
    }

    /**
     * Drops the change log of users without Boat, so it does not grow forever. Their progress is reset with it:
     * should they turn Boat on, the repair starts over from their first point instead of trusting a stale cursor.
     * Each user is handled under their progress row, the lock the repair holds, and skipped while a repair runs.
     *
     * @return the number of users whose log was dropped
     */
    public int forgetUsersWithoutBoat(int limit) {
        @SuppressWarnings("unchecked")
        List<UUID> users = QuarkusTransaction.requiringNew().call(() -> entityManager.createNativeQuery("""
                        SELECT DISTINCT c.user_id
                        FROM boat_water_evidence_changes c JOIN users u ON u.id = c.user_id
                        WHERE NOT COALESCE((u.timeline_preferences ->> 'boatEnabled')::boolean, :boatByDefault)
                        LIMIT :limit
                        """, UUID.class)
                .setParameter("boatByDefault", boatByDefault())
                .setParameter("limit", limit)
                .getResultList());
        int forgotten = 0;
        for (UUID userId : users) {
            try {
                if (QuarkusTransaction.requiringNew().call(() -> forgetUserIfBoatOff(userId))) {
                    forgotten++;
                }
            } catch (RuntimeException e) {
                if (!isLockConflict(e)) {
                    throw e;
                }
                log.debug("Boat water evidence log of user {} is busy; dropping it later", userId);
            }
        }
        return forgotten;
    }

    /**
     * Drops the user's log and progress, in the caller's transaction, unless they have Boat by now: the user was
     * picked before their progress row was locked, and may have turned Boat on and finished a repair since.
     *
     * @return true when the log was dropped
     */
    boolean forgetUserIfBoatOff(UUID userId) {
        if (lockProgress(userId) == null || boatEnabledFor(userId)) {
            return false;
        }
        entityManager.createNativeQuery("DELETE FROM boat_water_evidence_changes WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate();
        saveProgress(userId, null, null, null, null);
        return true;
    }

    private boolean boatEnabledFor(UUID userId) {
        List<?> enabled = entityManager.createNativeQuery("""
                        SELECT COALESCE((timeline_preferences ->> 'boatEnabled')::boolean, :boatByDefault)
                        FROM users WHERE id = :userId
                        """)
                .setParameter("boatByDefault", boatByDefault())
                .setParameter("userId", userId)
                .getResultList();
        return !enabled.isEmpty() && Boolean.TRUE.equals(enabled.getFirst());
    }

    /**
     * Removes log rows that their writers already classified for {@code datasetVersion}, for users whose repair has
     * finished with that version. Holds each user's progress row, so it cannot remove a row a running repair of a
     * newer dataset still needs.
     */
    @Transactional
    public int dropClassifiedChanges(String datasetVersion) {
        entityManager.createNativeQuery("SET LOCAL lock_timeout = '" + REPAIR_LOCK_TIMEOUT + "'").executeUpdate();
        return entityManager.createNativeQuery("""
                        WITH settled AS (
                            SELECT state.user_id FROM boat_water_evidence_state state
                            WHERE state.dataset_version = :version AND state.next_timestamp IS NULL
                              AND EXISTS (SELECT 1 FROM boat_water_evidence_changes c
                                          WHERE c.user_id = state.user_id AND c.classified_version = :version)
                            FOR UPDATE SKIP LOCKED
                        )
                        DELETE FROM boat_water_evidence_changes c USING settled
                        WHERE c.user_id = settled.user_id AND c.classified_version = :version
                        """)
                .setParameter("version", datasetVersion)
                .executeUpdate();
    }

    /** Points the repair has yet to look at, for progress reporting only. */
    @Transactional
    public long countPendingCandidates(UUID userId, String datasetVersion) {
        Number count = (Number) entityManager.createNativeQuery("""
                        SELECT CASE WHEN bounds.ready THEN 0 ELSE (
                            SELECT count(*) FROM gps_points gp
                            WHERE gp.user_id = :userId AND gp.coordinates IS NOT NULL
                              AND gp.timestamp >= bounds.from_timestamp AND gp.timestamp <= bounds.through_timestamp
                        ) END
                        FROM (SELECT 1) anchor
                        LEFT JOIN boat_water_evidence_state state ON state.user_id = :userId
                        CROSS JOIN LATERAL (
                            SELECT state.dataset_version = :version AND state.next_timestamp IS NULL
                                       AND NOT EXISTS (SELECT 1 FROM boat_water_evidence_changes c
                                                       WHERE c.user_id = :userId
                                                         AND c.classified_version IS DISTINCT FROM :version) AS ready,
                                   COALESCE(CASE WHEN state.dataset_version = :version THEN state.next_timestamp END,
                                       TIMESTAMPTZ '1970-01-01 00:00:00+00') AS from_timestamp,
                                   COALESCE(CASE WHEN state.dataset_version = :version THEN state.through_timestamp END,
                                       'infinity'::timestamptz) AS through_timestamp
                        ) bounds
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .getSingleResult();
        return count.longValue();
    }

    /**
     * Classifies the rows of the {@code %s} relation ({@code id}, {@code coordinates}) and saves the evidence. Saves
     * nothing unless {@code :environmentDatasetVersion} is the installed dataset, which the statement must provide as
     * the {@code current_dataset} CTE.
     */
    private static final String CLASSIFY_AND_SAVE = """
            SELECT c.id, :environmentDatasetVersion, water_match.source IS NOT NULL, water_match.source, NOW()
            FROM %s c
            LEFT JOIN LATERAL (
                SELECT water.source
                FROM water_surface_polygons water
                WHERE water.geom && c.coordinates AND ST_Covers(water.geom, c.coordinates)
                ORDER BY CASE water.water_type WHEN 'ocean' THEN 2 ELSE 1 END
                LIMIT 1
            ) water_match ON true
            WHERE :environmentDatasetVersion = (SELECT version FROM current_dataset)
            ON CONFLICT (gps_point_id) DO UPDATE SET
                environment_dataset_version = EXCLUDED.environment_dataset_version,
                on_water = EXCLUDED.on_water,
                water_source = EXCLUDED.water_source,
                classified_at = EXCLUDED.classified_at
            RETURNING gps_point_id
            """;
    private static final String CURRENT_DATASET_CTE = "current_dataset AS (" + CURRENT_DATASET_VERSION + ")";
    private static final String INSERT_EVIDENCE = """
            INSERT INTO gps_point_environment (
                gps_point_id, environment_dataset_version, on_water, water_source, classified_at
            )
            """;
    private static final String MISSING_IN_RANGE = """
            SELECT 1 FROM gps_points gp
            WHERE gp.user_id = c.user_id AND gp.coordinates IS NOT NULL
              AND gp.timestamp >= c.from_timestamp AND gp.timestamp <= c.through_timestamp
              AND NOT EXISTS (
                  SELECT 1 FROM gps_point_environment env
                  WHERE env.gps_point_id = gp.id AND env.environment_dataset_version = :version
              )
            """;

    /**
     * Classifies freshly saved points in the saving transaction. The ranges that transaction logged are marked as
     * classified for the version once nothing in them is left unclassified, so a live point does not make the user
     * wait for the repair. A version that is no longer installed saves nothing and marks nothing.
     */
    @Transactional
    public int enrichPoints(UUID userId, Collection<Long> gpsPointIds, String environmentDatasetVersion) {
        if (userId == null || gpsPointIds == null || gpsPointIds.isEmpty() || environmentDatasetVersion == null) {
            return 0;
        }

        long startedAtNanos = metricsStart();
        Query query = entityManager.createNativeQuery("WITH " + CURRENT_DATASET_CTE + """
                        , candidate AS (
                            SELECT gp.id, gp.coordinates
                            FROM gps_points gp
                            WHERE gp.user_id = :userId AND gp.id IN (:gpsPointIds) AND gp.coordinates IS NOT NULL
                        )
                        """ + INSERT_EVIDENCE + CLASSIFY_AND_SAVE.formatted("candidate"))
                .setParameter("userId", userId)
                .setParameter("environmentDatasetVersion", environmentDatasetVersion)
                .setParameter("waterDatasetPrefix", WATER_DATASET_PREFIX);
        query.unwrap(NativeQuery.class).setParameterList("gpsPointIds", gpsPointIds);
        int updatedCount = query.getResultList().size();
        entityManager.createNativeQuery("""
                        UPDATE boat_water_evidence_changes c SET classified_version = :version
                        WHERE c.user_id = :userId AND c.written_by = pg_current_xact_id_if_assigned()
                          AND c.classified_version IS DISTINCT FROM :version
                          AND :version = (""" + CURRENT_DATASET_VERSION + """
                          )
                          AND NOT EXISTS (""" + MISSING_IN_RANGE + ")")
                .setParameter("userId", userId)
                .setParameter("version", environmentDatasetVersion)
                .setParameter("waterDatasetPrefix", WATER_DATASET_PREFIX)
                .executeUpdate();
        recordBoatDuration(startedAtNanos, "single_point_enrich", "success");
        countBoatPoints("classified", updatedCount);
        return updatedCount;
    }

    /**
     * What {@link #classifyForRead} did.
     *
     * @param datasetChanged the version is no longer the installed dataset; nothing was saved for it from then on,
     *                       and the read should look the version up again
     */
    public record ReadClassification(long classified, boolean datasetChanged) {
    }

    /**
     * Classifies every point in [{@code from}, {@code until}) that may lack evidence: the range the repair has not
     * finished, ranges written since (including the caller's own uncommitted writes) or, before the first repair of
     * this dataset, everything. {@code until} null means no end.
     * <p>
     * Committed history is classified in short transactions of their own, so a long import or timeline generation does
     * not hold locks on the user's points until it commits. Only the points the caller's transaction wrote itself, which
     * nobody else can see, are classified in that transaction; so is a page of committed history the caller's own
     * locks keep the short transactions from. Takes no lock on the repair's progress. The caller's own log rows that the
     * read covers are marked as classified, not removed: only the repair may decide a range needs no more work.
     */
    @Transactional
    public ReadClassification classifyForRead(UUID userId, String datasetVersion, Instant from, Instant until,
                                              int batchSize) {
        if (batchSize <= 0) {
            throw new IllegalArgumentException("Boat evidence batch size must be positive");
        }
        long startedAtNanos = metricsStart();
        Instant end = until != null ? until : END_OF_TIME;
        PendingRanges pending = pendingRanges(userId, datasetVersion, from, end);
        if (pending.all().isEmpty()) {
            // Nothing pending, so nothing this transaction wrote in the range either.
            recordBoatDuration(startedAtNanos, "read_classify", "ready");
            return new ReadClassification(0, false);
        }

        // Before the first repair of this dataset the whole read is pending, although after an upgrade it is usually
        // all classified: one parallel check is far cheaper than looking up every point's evidence.
        if (!hasProgressFor(userId, datasetVersion) && !anyMissing(userId, datasetVersion, from, end)) {
            markOwnChangesClassified(userId, datasetVersion, from, end);
            recordBoatDuration(startedAtNanos, "read_classify", "ready");
            return new ReadClassification(0, false);
        }

        long classified = 0;
        boolean inOwnTransaction = false;
        for (Range range : pending.all()) {
            Instant next = range.from();
            Long afterId = null;
            while (true) {
                Page page = inOwnTransaction ? null : classifyCommittedPage(userId, datasetVersion, range, next, afterId,
                        batchSize);
                if (page == null) {
                    // Locked by this transaction itself, or held up by another one: carry on in this transaction.
                    inOwnTransaction = true;
                    page = classifyPage(userId, datasetVersion, next, afterId, range, batchSize);
                }
                if (page.datasetChanged()) {
                    recordBoatDuration(startedAtNanos, "read_classify", "dataset_changed");
                    return new ReadClassification(classified, true);
                }
                classified += page.saved();
                if (page.examined() < batchSize) {
                    break;
                }
                next = page.lastTimestamp();
                afterId = page.lastId();
            }
        }

        // The pages above ran in other transactions, which cannot see what this one wrote.
        for (Range range : pending.own()) {
            Instant next = range.from();
            Long afterId = null;
            Page page;
            do {
                page = classifyPage(userId, datasetVersion, next, afterId, range, batchSize);
                if (page.datasetChanged()) {
                    recordBoatDuration(startedAtNanos, "read_classify", "dataset_changed");
                    return new ReadClassification(classified, true);
                }
                classified += page.saved();
                next = page.lastTimestamp();
                afterId = page.lastId();
            } while (page.examined() >= batchSize);
        }

        markOwnChangesClassified(userId, datasetVersion, from, end);
        recordBoatDuration(startedAtNanos, "read_classify", "success");
        countBoatPoints("classified", classified);
        return new ReadClassification(classified, false);
    }

    /** A page of committed history in a short transaction of its own; null when it ran into a lock. */
    private Page classifyCommittedPage(UUID userId, String datasetVersion, Range range, Instant next, Long afterId,
                                       int batchSize) {
        try {
            return QuarkusTransaction.requiringNew().call(() -> {
                entityManager.createNativeQuery("SET LOCAL lock_timeout = '" + READ_PAGE_LOCK_TIMEOUT + "'")
                        .executeUpdate();
                return classifyPage(userId, datasetVersion, next, afterId, range, batchSize);
            });
        } catch (RuntimeException e) {
            if (!isLockConflict(e)) {
                throw e;
            }
            log.debug("Boat water evidence page of user {} ran into a lock; classifying it in the reading transaction",
                    userId);
            return null;
        }
    }

    /** What this transaction wrote in the read range is classified now; other writes of its own are left to the repair. */
    private void markOwnChangesClassified(UUID userId, String datasetVersion, Instant from, Instant end) {
        entityManager.createNativeQuery("""
                        UPDATE boat_water_evidence_changes SET classified_version = :version
                        WHERE user_id = :userId AND written_by = pg_current_xact_id_if_assigned()
                          AND from_timestamp >= :from AND through_timestamp < :end
                          AND classified_version IS DISTINCT FROM :version
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .setParameter("from", from)
                .setParameter("end", end)
                .executeUpdate();
    }

    /** A range of timestamps from {@code from} on, up to {@code through}, which it includes when told to. */
    private record Range(Instant from, Instant through, boolean throughIncluded) {
    }

    /**
     * @param all every range that may lack evidence
     * @param own the part of {@code all} this transaction logged
     */
    private record PendingRanges(List<Range> all, List<Range> own) {
    }

    private PendingRanges pendingRanges(UUID userId, String datasetVersion, Instant from, Instant end) {
        @SuppressWarnings("unchecked")
        List<Object[]> rows = entityManager.createNativeQuery("""
                        WITH pending AS (
                            SELECT false AS own, tstzrange(CAST(:from AS timestamptz), NULL, '[)') AS r
                            FROM (SELECT 1) anchor
                            LEFT JOIN boat_water_evidence_state state ON state.user_id = :userId
                            WHERE state.dataset_version IS DISTINCT FROM :version
                            UNION ALL
                            SELECT false, tstzrange(state.next_timestamp, state.through_timestamp, '[]')
                            FROM boat_water_evidence_state state
                            WHERE state.user_id = :userId AND state.dataset_version = :version
                              AND state.next_timestamp IS NOT NULL AND state.through_timestamp >= :from
                            UNION ALL
                            SELECT COALESCE(c.written_by = pg_current_xact_id_if_assigned(), false),
                                   tstzrange(c.from_timestamp, c.through_timestamp, '[]')
                            FROM boat_water_evidence_changes c
                            WHERE c.user_id = :userId AND c.through_timestamp >= :from
                              AND c.classified_version IS DISTINCT FROM :version
                        ), merged AS (
                            SELECT false AS own_only, range_agg(r) AS ranges FROM pending
                            UNION ALL
                            SELECT true, range_agg(r) FILTER (WHERE own) FROM pending
                        )
                        SELECT merged.own_only, lower(part.r), upper(part.r), upper_inc(part.r)
                        FROM merged
                        CROSS JOIN LATERAL unnest(merged.ranges * tstzmultirange(
                            tstzrange(CAST(:from AS timestamptz), CAST(:end AS timestamptz), '[)'))) AS part(r)
                        ORDER BY 1, 2
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .setParameter("from", from)
                .setParameter("end", end)
                .getResultList();
        List<Range> all = new ArrayList<>();
        List<Range> own = new ArrayList<>();
        for (Object[] row : rows) {
            Range range = new Range(TimestampUtils.getInstantSafe(row[1]), TimestampUtils.getInstantSafe(row[2]),
                    Boolean.TRUE.equals(row[3]));
            (Boolean.TRUE.equals(row[0]) ? own : all).add(range);
        }
        return new PendingRanges(fewRanges(all), fewRanges(own));
    }

    /** Many small ranges, as an import that wrote in batches leaves: one pass over their span is cheaper. */
    private static List<Range> fewRanges(List<Range> ranges) {
        if (ranges.size() <= MAX_SEPARATE_RANGES) {
            return ranges;
        }
        Range last = ranges.getFirst();
        for (Range range : ranges) {
            int order = range.through().compareTo(last.through());
            if (order > 0 || order == 0 && range.throughIncluded()) {
                last = range;
            }
        }
        return List.of(new Range(ranges.getFirst().from(), last.through(), last.throughIncluded()));
    }

    /**
     * What a page of the background repair did.
     *
     * @param datasetChanged the version is no longer the installed dataset; the page saved nothing
     */
    public record EvidenceBatch(int examined, boolean ready, boolean busy, boolean datasetChanged) {
        public static final EvidenceBatch BUSY = new EvidenceBatch(0, false, true);
        public static final EvidenceBatch DATASET_CHANGED = new EvidenceBatch(0, false, false, true);

        public EvidenceBatch(int examined, boolean ready, boolean busy) {
            this(examined, ready, busy, false);
        }
    }

    /**
     * One page of the background repair, in its own short transaction. Folds the change log into the user's progress
     * row, then classifies the next page of that range. Another repair working on the user makes this return
     * {@link EvidenceBatch#busy()}; a lock held by a long transaction fails it after {@value #REPAIR_LOCK_TIMEOUT}
     * instead of making it wait.
     */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public EvidenceBatch repairNextPage(UUID userId, String datasetVersion, int batchSize) {
        if (batchSize <= 0) {
            throw new IllegalArgumentException("Boat evidence batch size must be positive");
        }
        return repairPage(userId, datasetVersion, batchSize);
    }

    /**
     * Records that the user's evidence is complete if it already is, without classifying anything: what a first
     * repair would find for a history classified before the repair existed. Otherwise folds the change log into the
     * user's progress, for the repair to continue from.
     *
     * @return true when the user's evidence is complete
     */
    @Transactional(Transactional.TxType.REQUIRES_NEW)
    public boolean settleWithoutClassifying(UUID userId, String datasetVersion) {
        return repairPage(userId, datasetVersion, 0).ready();
    }

    /** A {@code batchSize} of 0 saves the folded progress without classifying a page. */
    private EvidenceBatch repairPage(UUID userId, String datasetVersion, int batchSize) {
        long startedAtNanos = metricsStart();
        if (!datasetVersion.equals(getCurrentEnvironmentDatasetVersion())) {
            recordBoatDuration(startedAtNanos, "batch_enrich", "dataset_changed");
            return EvidenceBatch.DATASET_CHANGED;
        }
        Object[] state = lockProgress(userId);
        if (state == null) {
            recordBoatDuration(startedAtNanos, "batch_enrich", "busy");
            return EvidenceBatch.BUSY;
        }

        // Only committed log rows are visible here, and their points committed with them, so the pages below see them.
        // Rows their writer classified for this version need no more work.
        Object[] logged = (Object[]) entityManager.createNativeQuery("""
                        WITH absorbed AS (
                            DELETE FROM boat_water_evidence_changes WHERE user_id = :userId
                            RETURNING from_timestamp, through_timestamp, classified_version
                        )
                        SELECT min(from_timestamp) FILTER (WHERE classified_version IS DISTINCT FROM :version),
                               max(through_timestamp) FILTER (WHERE classified_version IS DISTINCT FROM :version)
                        FROM absorbed
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .getSingleResult();
        Instant loggedFrom = TimestampUtils.getInstantSafe(logged[0]);
        Instant loggedThrough = TimestampUtils.getInstantSafe(logged[1]);

        Instant from = TimestampUtils.getInstantSafe(state[1]);
        Long afterId = (Long) state[2];
        Instant through = TimestampUtils.getInstantSafe(state[3]);
        if (!datasetVersion.equals(state[0])) {
            if (!anyMissing(userId, datasetVersion, DEFAULT_START_DATE, END_OF_TIME)) {
                // Usual after an upgrade: everything already has evidence, so there is nothing to page through.
                saveProgress(userId, datasetVersion, null, null, null);
                recordBoatDuration(startedAtNanos, "batch_enrich", "success");
                return new EvidenceBatch(0, true, false);
            }
            from = DEFAULT_START_DATE;
            afterId = null;
            through = TimestampUtils.getInstantSafe(entityManager.createNativeQuery("""
                            SELECT max(timestamp) FROM gps_points WHERE user_id = :userId AND timestamp >= :start
                            """)
                    .setParameter("userId", userId)
                    .setParameter("start", from)
                    .getSingleResult());
        } else if (loggedFrom != null) {
            if (from == null || !loggedFrom.isAfter(from)) {
                from = loggedFrom;
                afterId = null;
            }
            through = through == null || loggedThrough.isAfter(through) ? loggedThrough : through;
        }

        if (from == null || through == null) {
            saveProgress(userId, datasetVersion, null, null, null);
            recordBoatDuration(startedAtNanos, "batch_enrich", "success");
            return new EvidenceBatch(0, true, false);
        }
        if (batchSize == 0) {
            saveProgress(userId, datasetVersion, from, afterId, through);
            recordBoatDuration(startedAtNanos, "batch_enrich", "settled");
            return new EvidenceBatch(0, false, false);
        }

        Page page = classifyPage(userId, datasetVersion, from, afterId, new Range(from, through, true), batchSize);
        if (page.datasetChanged()) {
            // Keep the log rows this transaction absorbed: the repair of the new dataset folds them in.
            QuarkusTransaction.setRollbackOnly();
            recordBoatDuration(startedAtNanos, "batch_enrich", "dataset_changed");
            return EvidenceBatch.DATASET_CHANGED;
        }
        boolean ready = page.examined() < batchSize;
        saveProgress(userId, datasetVersion, ready ? null : page.lastTimestamp(), ready ? null : page.lastId(),
                ready ? null : through);
        recordBoatDuration(startedAtNanos, "batch_enrich", "success");
        countBoatPoints("classified", page.saved());
        return new EvidenceBatch(page.examined(), ready, false);
    }

    private boolean hasProgressFor(UUID userId, String datasetVersion) {
        return Boolean.TRUE.equals(entityManager.createNativeQuery("""
                        SELECT EXISTS (
                            SELECT 1 FROM boat_water_evidence_state WHERE user_id = :userId AND dataset_version = :version
                        )
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .getSingleResult());
    }

    /**
     * Whether any of the user's points in [{@code from}, {@code end}) lacks evidence for the version. A single
     * set-based query that PostgreSQL can run in parallel, unlike the page walk, whose insert keeps it on one process.
     */
    private boolean anyMissing(UUID userId, String datasetVersion, Instant from, Instant end) {
        return Boolean.TRUE.equals(entityManager.createNativeQuery("""
                        SELECT EXISTS (
                            SELECT 1 FROM gps_points gp
                            WHERE gp.user_id = :userId AND gp.timestamp >= :from AND gp.timestamp < :end
                              AND gp.coordinates IS NOT NULL
                              AND NOT EXISTS (
                                  SELECT 1 FROM gps_point_environment env
                                  WHERE env.gps_point_id = gp.id AND env.environment_dataset_version = :version
                              )
                        )
                        """)
                .setParameter("userId", userId)
                .setParameter("from", from)
                .setParameter("end", end)
                .setParameter("version", datasetVersion)
                .getSingleResult());
    }

    /** Creates and locks the user's progress row; null while another transaction holds it. */
    private Object[] lockProgress(UUID userId) {
        entityManager.createNativeQuery("SET LOCAL lock_timeout = '" + REPAIR_LOCK_TIMEOUT + "'").executeUpdate();
        entityManager.createNativeQuery("""
                        INSERT INTO boat_water_evidence_state (user_id) VALUES (:userId)
                        ON CONFLICT (user_id) DO NOTHING
                        """)
                .setParameter("userId", userId)
                .executeUpdate();
        @SuppressWarnings("unchecked")
        List<Object[]> locked = entityManager.createNativeQuery("""
                        SELECT dataset_version, next_timestamp, next_point_id, through_timestamp
                        FROM boat_water_evidence_state WHERE user_id = :userId FOR UPDATE SKIP LOCKED
                        """)
                .setParameter("userId", userId)
                .getResultList();
        return locked.isEmpty() ? null : locked.getFirst();
    }

    /** A lock wait that ran out of time ({@code lock_timeout}) or ended in a deadlock PostgreSQL broke up. */
    public static boolean isLockConflict(Throwable error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if (cause instanceof SQLException sql
                    && ("55P03".equals(sql.getSQLState()) || "40P01".equals(sql.getSQLState()))) {
                return true;
            }
        }
        return false;
    }

    private record Page(Instant lastTimestamp, Long lastId, int examined, long saved, boolean datasetChanged) {
    }

    /**
     * Classifies the points without current evidence among the next {@code batchSize} points of {@code range}, from
     * {@code from} (after the point {@code afterId} at that timestamp, when given) on.
     */
    private Page classifyPage(UUID userId, String datasetVersion, Instant from, Long afterId, Range range,
                              int batchSize) {
        // Limit the GPS page before checking the cache. Each evidence lookup then uses the point's primary key.
        String lowerBound = afterId == null
                ? "gp.timestamp >= :from"
                : "(gp.timestamp, gp.id) > (:from, :afterId)";
        String upperBound = range.throughIncluded() ? "gp.timestamp <= :through" : "gp.timestamp < :through";
        String sql = "WITH " + CURRENT_DATASET_CTE + """
                , candidate AS MATERIALIZED (
                    SELECT gp.id, gp.timestamp
                    FROM gps_points gp
                    WHERE gp.user_id = :userId AND %s AND %s
                      AND gp.coordinates IS NOT NULL
                    ORDER BY gp.timestamp, gp.id
                    LIMIT :batchSize
                ), missing AS MATERIALIZED (
                    -- FOR KEY SHARE waits for a concurrent edit of the point and then reads its new coordinates, so
                    -- the evidence saved below never describes where the point used to be. It waits only because
                    -- coordinates are part of the unique index idx_gps_points_no_duplicates: an UPDATE of a column in
                    -- such an index takes FOR UPDATE, which conflicts with FOR KEY SHARE; an UPDATE of other columns
                    -- would not.
                    SELECT point.id, point.coordinates
                    FROM candidate c
                    LEFT JOIN LATERAL (
                        SELECT gps_point_id FROM gps_point_environment
                        WHERE gps_point_id = c.id AND environment_dataset_version = :environmentDatasetVersion
                        LIMIT 1
                    ) env ON true
                    JOIN LATERAL (
                        SELECT gp.id, gp.coordinates FROM gps_points gp
                        WHERE env.gps_point_id IS NULL AND gp.id = c.id AND gp.coordinates IS NOT NULL
                        LIMIT 1 FOR KEY SHARE
                    ) point ON true
                    WHERE env.gps_point_id IS NULL
                      AND :environmentDatasetVersion = (SELECT version FROM current_dataset)
                ), saved AS (
                """.formatted(lowerBound, upperBound) + INSERT_EVIDENCE + CLASSIFY_AND_SAVE.formatted("missing") + """
                )
                SELECT last.timestamp, last.id, (SELECT count(*) FROM candidate), (SELECT count(*) FROM saved),
                       (SELECT version FROM current_dataset) IS DISTINCT FROM :environmentDatasetVersion
                FROM (SELECT 1) anchor
                LEFT JOIN LATERAL (
                    SELECT timestamp, id FROM candidate ORDER BY timestamp DESC, id DESC LIMIT 1
                ) last ON true
                """;
        Query query = entityManager.createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("from", from)
                .setParameter("through", range.through())
                .setParameter("batchSize", batchSize)
                .setParameter("environmentDatasetVersion", datasetVersion)
                .setParameter("waterDatasetPrefix", WATER_DATASET_PREFIX);
        if (afterId != null) {
            query.setParameter("afterId", afterId);
        }
        Object[] result = (Object[]) query.getSingleResult();
        return new Page(TimestampUtils.getInstantSafe(result[0]), (Long) result[1],
                ((Number) result[2]).intValue(), ((Number) result[3]).longValue(), Boolean.TRUE.equals(result[4]));
    }

    private void saveProgress(UUID userId, String datasetVersion, Instant next, Long nextId, Instant through) {
        entityManager.createNativeQuery("""
                        UPDATE boat_water_evidence_state
                        SET dataset_version = :version, next_timestamp = :next,
                            next_point_id = :nextId, through_timestamp = :through
                        WHERE user_id = :userId
                        """)
                .setParameter("userId", userId)
                .setParameter("version", datasetVersion)
                .setParameter("next", next)
                .setParameter("nextId", nextId)
                .setParameter("through", through)
                .executeUpdate();
    }

    private boolean boatByDefault() {
        return globalTimelineConfig != null
                && Boolean.TRUE.equals(globalTimelineConfig.getDefaultTimelineConfig().getBoatEnabled());
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordBoatDuration(long startedAtNanos, String operation, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.boat.evidence.duration", startedAtNanos,
                "component", "boat",
                "operation", operation,
                "result", result);
    }

    private void countBoatPoints(String result, long count) {
        if (workloadMetrics == null || count <= 0) {
            return;
        }
        workloadMetrics.increment("geopulse.boat.evidence.points", count,
                "component", "boat",
                "operation", "environment",
                "result", result);
    }
}
