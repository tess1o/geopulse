package org.github.tess1o.geopulse.gps.repository;

import org.github.tess1o.geopulse.sharing.model.LocationHistoryResponse;
import org.github.tess1o.geopulse.mapmatching.dto.MapMatchingPointDTO;
import jakarta.persistence.Tuple;
import org.github.tess1o.geopulse.gps.model.GpsPathRow;
import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.persistence.Query;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.gps.model.GpsPointFilterDTO;
import org.github.tess1o.geopulse.gps.model.GpsPointPathPointDTO;
import org.github.tess1o.geopulse.gps.model.GpsRoutePoint;
import org.github.tess1o.geopulse.gps.model.RawGpsPointMapPointDTO;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.streaming.model.domain.GPSPoint;
import org.github.tess1o.geopulse.streaming.service.explanation.TimelineExplanationPointClassifier;
import org.locationtech.jts.geom.Point;

import org.hibernate.Session;
import org.hibernate.query.NativeQuery;

import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.UUID;
import java.util.function.Consumer;
import java.util.stream.Collectors;

@ApplicationScoped
public class GpsPointRepository implements PanacheRepository<GpsPointEntity> {

    /** Up to about this many points an exact count takes milliseconds. */
    private static final long EXACT_COUNT_BELOW = 200_000;
    private static final String IMMICH_SOURCE = GpsSourceType.IMMICH.name();
    /**
     * The user id is compared through a subselect on purpose. {@code user_id = :userId} lets PostgreSQL expect no rows
     * for a user its statistics do not know yet, as during an import; then every index looks equally cheap and it may
     * read the user's whole history through {@code (user_id, created_at)}. A row comparison
     * {@code (user_id, timestamp) >= (:userId, :start)} is estimated by its first column alone, as the user's whole
     * history. The subselect hides the id from the estimate, so the interval always decides.
     */
    static final String ESSENTIAL_POINTS_IN_INTERVAL_SQL = """
            SELECT gp.timestamp as timestamp_utc, ST_Y(gp.coordinates) as latitude, ST_X(gp.coordinates) as longitude,
                   COALESCE(gp.velocity, 0.0) / 3.6 as speed, COALESCE(gp.accuracy, 0.0) as accuracy,
                   %s as on_water, gp.altitude as altitude
            FROM gps_points gp
            %s
            WHERE gp.user_id = (SELECT CAST(:userId AS uuid)) AND gp.timestamp BETWEEN :start AND :end
            ORDER BY gp.timestamp, gp.id
            """;

    /**
     * Find GPS points for a specific user within a time period.
     * Results are ordered by timestamp to ensure the path is in chronological order.
     *
     * @param userId    The ID of the user
     * @param startTime The start of the time period
     * @param endTime   The end of the time period
     * @return A list of GPS point entities ordered by timestamp
     */
    public List<GpsPointEntity> findByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime) {
        return list("user.id = ?1 AND timestamp >= ?2 AND timestamp <= ?3 ORDER BY timestamp ASC",
                userId, startTime, endTime);
    }

    public List<GpsPointEntity> findEligibleByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime,
                                                                  Double maxAccuracy) {
        return find(buildEligibleTimePeriodQuery(maxAccuracy) + " ORDER BY timestamp ASC",
                buildEligibleTimePeriodParams(userId, startTime, endTime, maxAccuracy))
                .list();
    }

    public List<GpsPathRow> findPathRows(
            UUID userId, Instant startTime, Instant endTime, Double maxAccuracy) {
        var query = getEntityManager().createQuery("""
                select new org.github.tess1o.geopulse.gps.model.GpsPathRow(
                    id, cast(st_x(coordinates) as double), cast(st_y(coordinates) as double), timestamp, accuracy, altitude, velocity,
                    sourceType, telemetry)
                from GpsPointEntity where
                """ + buildEligibleTimePeriodQuery(maxAccuracy) + " ORDER BY timestamp ASC",
                GpsPathRow.class);
        buildEligibleTimePeriodParams(userId, startTime, endTime, maxAccuracy).forEach(query::setParameter);
        return query.getResultList();
    }

    /**
     * The user's eligible points within each interval, oldest first, with only what a drawn route needs: one list per
     * interval, in the order given. The database samples an interval with more than {@code maxPointsPerInterval}
     * points evenly, always keeping its first and last point, so a long high-frequency leg never reaches the JVM whole.
     */
    @SuppressWarnings("unchecked")
    public List<List<GpsRoutePoint>> findSampledLegRoutes(UUID userId, List<TimeInterval> intervals, Double maxAccuracy,
                                                          int maxPointsPerInterval) {
        List<List<GpsRoutePoint>> legs = new java.util.ArrayList<>(intervals.size());
        intervals.forEach(interval -> legs.add(new java.util.ArrayList<>()));
        if (intervals.isEmpty()) {
            return legs;
        }
        StringBuilder values = new StringBuilder();
        for (int index = 0; index < intervals.size(); index++) {
            values.append(index == 0 ? "" : ", ")
                    .append("(").append(index).append(", cast(:start").append(index).append(" as timestamptz), cast(:end")
                    .append(index).append(" as timestamptz))");
        }
        var query = getEntityManager().createNativeQuery("""
                WITH legs(leg, start_time, end_time) AS (VALUES %s)
                SELECT leg, longitude, latitude, timestamp, altitude FROM (
                    SELECT l.leg, st_x(g.coordinates) AS longitude, st_y(g.coordinates) AS latitude, g.timestamp, g.altitude,
                           row_number() OVER (PARTITION BY l.leg ORDER BY g.timestamp) AS position,
                           count(*) OVER (PARTITION BY l.leg) AS total
                    FROM legs l
                    JOIN gps_points g ON g.user_id = :userId AND g.timestamp >= l.start_time AND g.timestamp <= l.end_time
                    WHERE g.coordinates IS NOT NULL %s
                ) points
                WHERE total <= :maxPoints OR position = 1 OR position = total
                   OR mod(position - 1, cast(ceil(cast(total AS numeric) / :maxPoints) AS bigint)) = 0
                ORDER BY leg, timestamp
                """.formatted(values, maxAccuracy == null ? "" : "AND (g.accuracy IS NULL OR g.accuracy <= :maxAccuracy)"))
                .setParameter("userId", userId)
                .setParameter("maxPoints", Math.max(2, maxPointsPerInterval));
        for (int index = 0; index < intervals.size(); index++) {
            query.setParameter("start" + index, intervals.get(index).start());
            query.setParameter("end" + index, intervals.get(index).end());
        }
        if (maxAccuracy != null) {
            query.setParameter("maxAccuracy", maxAccuracy);
        }
        for (Object[] row : (List<Object[]>) query.getResultList()) {
            legs.get(((Number) row[0]).intValue()).add(new GpsRoutePoint(((Number) row[1]).doubleValue(),
                    ((Number) row[2]).doubleValue(), toInstant(row[3]), row[4] == null ? null : ((Number) row[4]).doubleValue()));
        }
        return legs;
    }

    private static Instant toInstant(Object value) {
        if (value instanceof Instant instant) {
            return instant;
        }
        if (value instanceof java.time.OffsetDateTime offset) {
            return offset.toInstant();
        }
        return ((java.sql.Timestamp) value).toInstant();
    }

    /** A closed time interval {@code [start, end]}. */
    public record TimeInterval(Instant start, Instant end) {
    }

    public List<GpsPointPathPointDTO> findPathPoints(
            UUID userId, Instant start, Instant end) {
        return getEntityManager().createQuery("""
                select id as id, st_x(coordinates) as longitude, st_y(coordinates) as latitude,
                    timestamp as timestamp, accuracy as accuracy, altitude as altitude,
                    velocity as velocity, sourceType as sourceType
                from GpsPointEntity where user.id = :userId and timestamp >= :start and timestamp <= :end
                order by timestamp
                """, Tuple.class)
                .setParameter("userId", userId).setParameter("start", start).setParameter("end", end)
                .getResultList().stream().map(row -> {
                    var source = row.get("sourceType", GpsSourceType.class);
                    return new GpsPointPathPointDTO(
                            row.get("id", Long.class), row.get("longitude", Double.class), row.get("latitude", Double.class),
                            row.get("timestamp", Instant.class), row.get("accuracy", Double.class),
                            row.get("altitude", Double.class), row.get("velocity", Double.class), userId,
                            source == null ? null : source.name());
                }).toList();
    }

    public List<RawGpsPointMapPointDTO> findRawMapPoints(
            UUID userId, Instant start, Instant end, int limit, Double maxAccuracy) {
        var query = getEntityManager().createQuery("""
                select id as id, st_x(coordinates) as longitude, st_y(coordinates) as latitude,
                    timestamp as timestamp, accuracy as accuracy, battery as battery,
                    altitude as altitude, velocity as velocity, sourceType as sourceType
                from GpsPointEntity where
                """ + buildEligibleTimePeriodQuery(maxAccuracy) + " ORDER BY timestamp ASC", Tuple.class);
        buildEligibleTimePeriodParams(userId, start, end, maxAccuracy).forEach(query::setParameter);
        return query.setMaxResults(limit).getResultList().stream().map(row -> {
            var source = row.get("sourceType", GpsSourceType.class);
            return RawGpsPointMapPointDTO.builder()
                    .id(row.get("id", Long.class)).timestamp(row.get("timestamp", Instant.class))
                    .longitude(row.get("longitude", Double.class)).latitude(row.get("latitude", Double.class))
                    .accuracy(row.get("accuracy", Double.class)).battery(row.get("battery", Double.class))
                    .altitude(row.get("altitude", Double.class)).velocity(row.get("velocity", Double.class))
                    .sourceType(source == null ? null : source.name()).build();
        }).toList();
    }

    public boolean existsPointWithSource(UUID userId, Instant timestamp, GpsSourceType sourceType) {
        return !getEntityManager().createQuery("""
                select 1 from GpsPointEntity where user.id = :userId and timestamp = :timestamp
                and (sourceType = :source or (sourceType is null and :source is null))
                """, Integer.class).setParameter("userId", userId).setParameter("timestamp", timestamp)
                .setParameter("source", sourceType).setMaxResults(1).getResultList().isEmpty();
    }

    public boolean existsLocationDuplicate(UUID userId, Instant start, Instant end, GpsSourceType sourceType,
                                           double latitude, double longitude, double tolerance) {
        return !getEntityManager().createQuery("""
                select 1 from GpsPointEntity where user.id = :userId and timestamp >= :start and timestamp <= :end
                and (sourceType = :source or (sourceType is null and :source is null))
                and abs(coalesce(cast(st_y(coordinates) as double), 0.0) - :latitude) < :tolerance
                and abs(coalesce(cast(st_x(coordinates) as double), 0.0) - :longitude) < :tolerance
                """, Integer.class).setParameter("userId", userId).setParameter("start", start).setParameter("end", end)
                .setParameter("source", sourceType).setParameter("latitude", latitude).setParameter("longitude", longitude)
                .setParameter("tolerance", tolerance).setMaxResults(1).getResultList().isEmpty();
    }

    /**
     * Returns the start of each given interval that holds at least one point of the user from a source other than
     * {@code excludedSource}. Intervals are passed as parallel start/end lists, ends exclusive; one round trip.
     */
    public Set<Instant> findIntervalsWithPointsFromOtherSources(UUID userId, List<Instant> starts, List<Instant> ends,
                                                                GpsSourceType excludedSource) {
        if (starts.isEmpty()) {
            return Set.of();
        }
        @SuppressWarnings("unchecked")
        List<Object> rows = getEntityManager().createNativeQuery("""
                        SELECT interval_bounds.interval_start
                        FROM unnest(CAST(:starts AS timestamptz[]), CAST(:ends AS timestamptz[]))
                             AS interval_bounds(interval_start, interval_end)
                        WHERE EXISTS (
                            SELECT 1 FROM gps_points gp
                            WHERE gp.user_id = :userId
                              AND gp.timestamp >= interval_bounds.interval_start
                              AND gp.timestamp < interval_bounds.interval_end
                              AND gp.source_type IS DISTINCT FROM :excludedSource
                        )
                        """)
                .setParameter("starts", toPostgresArray(starts))
                .setParameter("ends", toPostgresArray(ends))
                .setParameter("userId", userId)
                .setParameter("excludedSource", excludedSource.name())
                .getResultList();
        Set<Instant> result = new HashSet<>();
        for (Object row : rows) {
            result.add(TimestampUtils.getInstantSafe(row));
        }
        return result;
    }

    private static String toPostgresArray(List<Instant> instants) {
        return instants.stream().map(Instant::toString).collect(Collectors.joining(",", "{", "}"));
    }

    public List<MapMatchingPointDTO> findMapMatchingPoints(
            UUID userId, Instant start, Instant end, Double maxAccuracy) {
        var query = getEntityManager().createQuery("""
                select new org.github.tess1o.geopulse.mapmatching.dto.MapMatchingPointDTO(
                    timestamp, cast(st_y(coordinates) as double), cast(st_x(coordinates) as double), accuracy)
                from GpsPointEntity where
                """ + buildEligibleTimePeriodQuery(maxAccuracy) + " ORDER BY timestamp ASC",
                MapMatchingPointDTO.class);
        buildEligibleTimePeriodParams(userId, start, end, maxAccuracy).forEach(query::setParameter);
        return query.getResultList();
    }

    public LocationHistoryResponse.CurrentLocationData findLatestLocation(UUID userId) {
        return getEntityManager().createQuery("""
                select st_y(coordinates) as latitude, st_x(coordinates) as longitude, timestamp as timestamp, accuracy as accuracy
                from GpsPointEntity where user.id = :userId order by timestamp desc
                """, Tuple.class).setParameter("userId", userId).setMaxResults(1)
                .getResultList().stream().map(row -> new LocationHistoryResponse.CurrentLocationData(
                        row.get("latitude", Double.class), row.get("longitude", Double.class),
                        row.get("timestamp", Instant.class), row.get("accuracy", Double.class))).findFirst().orElse(null);
    }

    public List<LocationHistoryResponse.HistoricalLocationData> findLocationHistory(
            UUID userId, Instant start, Instant end) {
        return getEntityManager().createQuery("""
                select st_y(coordinates) as latitude, st_x(coordinates) as longitude, timestamp as timestamp
                from GpsPointEntity where user.id = :userId and timestamp >= :start and timestamp <= :end
                order by timestamp
                """, Tuple.class).setParameter("userId", userId)
                .setParameter("start", start).setParameter("end", end).getResultList().stream()
                .map(row -> new LocationHistoryResponse.HistoricalLocationData(
                        row.get("latitude", Double.class), row.get("longitude", Double.class), row.get("timestamp", Instant.class)))
                .toList();
    }

    public List<GpsPointEntity> findEligibleMapPointsByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime,
                                                                           int limit, Double maxAccuracy) {
        return find(buildEligibleTimePeriodQuery(maxAccuracy) + " ORDER BY timestamp ASC",
                buildEligibleTimePeriodParams(userId, startTime, endTime, maxAccuracy))
                .page(0, limit)
                .list();
    }

    public long countByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime) {
        return count("user.id = ?1 AND timestamp >= ?2 AND timestamp <= ?3",
                userId, startTime, endTime);
    }

    /** Points recorded by a device (not added by hand) from {@code startTime} to {@code endTime}, both inclusive. */
    public long countRecordedByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime) {
        return count("user.id = ?1 and timestamp >= ?2 and timestamp <= ?3 and (sourceType is null or sourceType <> ?4)",
                userId, startTime, endTime, GpsSourceType.MANUAL);
    }

    public long countEligibleByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime,
                                                   Double maxAccuracy) {
        return count(buildEligibleTimePeriodQuery(maxAccuracy),
                buildEligibleTimePeriodParams(userId, startTime, endTime, maxAccuracy));
    }

    private String buildEligibleTimePeriodQuery(Double maxAccuracy) {
        String query = "user.id = :userId AND timestamp >= :startTime AND timestamp <= :endTime AND coordinates IS NOT NULL";
        if (maxAccuracy != null) {
            query += " AND (accuracy IS NULL OR accuracy <= :maxAccuracy)";
        }
        return query;
    }

    private Map<String, Object> buildEligibleTimePeriodParams(UUID userId, Instant startTime, Instant endTime,
                                                              Double maxAccuracy) {
        Map<String, Object> params = new HashMap<>();
        params.put("userId", userId);
        params.put("startTime", startTime);
        params.put("endTime", endTime);
        if (maxAccuracy != null) {
            params.put("maxAccuracy", maxAccuracy);
        }
        return params;
    }

    /**
     * Get friend trail points for the current user in one SQL query.
     * For every friend who shared live location, the window is:
     * [max(friend timestamp up to endTime) - minutes, max(friend timestamp up to endTime)].
     *
     * @param userId  Current user ID
     * @param minutes Window size in minutes
     * @param endTime Upper timestamp bound for latest point selection
     * @return Trail points ordered by user and timestamp
     */
    @SuppressWarnings("unchecked")
    public List<GpsPointEntity> findFriendTrailPointsForUser(UUID userId, int minutes, Instant endTime) {
        if (userId == null || minutes <= 0 || endTime == null) {
            return List.of();
        }

        String sql = """
                WITH eligible_friends AS (
                    SELECT uf.friend_id
                    FROM user_friends uf
                    JOIN user_friend_permissions ufp
                      ON ufp.user_id = uf.friend_id
                     AND ufp.friend_id = uf.user_id
                    WHERE uf.user_id = :userId
                      AND ufp.share_live_location = true
                ),
                latest_by_friend AS (
                    SELECT gp.user_id, MAX(gp.timestamp) AS max_timestamp
                    FROM gps_points gp
                    JOIN eligible_friends ef ON ef.friend_id = gp.user_id
                    WHERE gp.timestamp <= :endTime
                    GROUP BY gp.user_id
                )
                SELECT gp.*
                FROM gps_points gp
                JOIN latest_by_friend lf ON lf.user_id = gp.user_id
                WHERE gp.timestamp >= lf.max_timestamp - make_interval(mins => :minutes)
                  AND gp.timestamp <= lf.max_timestamp
                ORDER BY gp.user_id ASC, gp.timestamp ASC
                """;

        return getEntityManager()
                .createNativeQuery(sql, GpsPointEntity.class)
                .setParameter("userId", userId)
                .setParameter("endTime", endTime)
                .setParameter("minutes", minutes)
                .getResultList();
    }

    public GpsPointEntity findByUserIdLatestGpsPoint(UUID userId) {
        return find("user.id = ?1 ORDER BY timestamp DESC", userId).firstResult();
    }

    public Optional<GpsPointEntity> findLatest() {
        return find("ORDER BY timestamp DESC")
                .firstResultOptional();
    }

    /**
     * When GeoPulse last received a point from anyone; null without points. The newest arrival of each user through
     * (user_id, created_at): no index covers created_at alone, so ordering the table by it reads every point.
     */
    public Instant findLatestReceivedAt() {
        return (Instant) getEntityManager().createNativeQuery("""
                        SELECT max(latest.created_at) AS received_at
                        FROM users u
                        CROSS JOIN LATERAL (
                            SELECT g.created_at FROM gps_points g
                            WHERE g.user_id = u.id AND g.created_at IS NOT NULL
                            ORDER BY g.created_at DESC
                            LIMIT 1
                        ) latest
                        """)
                .unwrap(NativeQuery.class).addScalar("received_at", Instant.class)
                .getSingleResult();
    }

    /**
     * How many points there are, for display: exact for a small table; for a large one PostgreSQL's estimate, the way
     * its planner makes it (rows per page when last analyzed, times the pages now). An exact count reads the whole
     * index, and the table too while it isn't vacuumed: seconds for millions of points.
     */
    public long approximateCount() {
        return approximateCount(EXACT_COUNT_BELOW);
    }

    long approximateCount(long exactBelow) {
        // reltuples is -1 until the table is first vacuumed or analyzed.
        long estimate = ((Number) getEntityManager().createNativeQuery("""
                        SELECT CASE WHEN reltuples < 0 OR relpages = 0 THEN 0
                                    ELSE CAST(CAST(reltuples AS float8) / relpages * pg_relation_size(oid)
                                              / CAST(current_setting('block_size') AS integer) AS bigint) END
                        FROM pg_class
                        WHERE oid = CAST('gps_points' AS regclass)
                        """).getSingleResult()).longValue();
        return estimate < exactBelow ? count() : estimate;
    }

    public Instant findLatestTimestamp(UUID userId) {
        return getEntityManager().createQuery(
                "select max(timestamp) from GpsPointEntity where user.id = :userId", Instant.class)
                .setParameter("userId", userId).getSingleResult();
    }

    /** How many points the user recorded in [from, to) and the newest point id among them: changes with any write there. */
    public List<Long> fingerprint(UUID userId, Instant from, Instant to) {
        Object[] row = (Object[]) getEntityManager().createNativeQuery("""
                        SELECT count(*), COALESCE(max(id), 0) FROM gps_points
                        WHERE user_id = :userId AND timestamp >= :from AND timestamp < :to
                        """)
                .setParameter("userId", userId).setParameter("from", from).setParameter("to", to)
                .getSingleResult();
        return List.of(((Number) row[0]).longValue(), ((Number) row[1]).longValue());
    }

    public Optional<GpsPointEntity> findLatest(UUID userId) {
        return find("user.id = ?1 ORDER BY timestamp DESC", userId)
                .firstResultOptional();
    }

    /** Latest arrival at GeoPulse for a user. createdAt is ingestion health, not device clock time. */
    public Instant findLatestReceivedByUserId(UUID userId) {
        return getEntityManager().createQuery(
                        "SELECT MAX(gp.createdAt) FROM GpsPointEntity gp WHERE gp.user.id = :userId",
                        Instant.class)
                .setParameter("userId", userId)
                .getSingleResult();
    }

    public boolean existsByUserIdAndTimePeriod(UUID userId, Instant startTime, Instant endTime) {
        return count("user.id = ?1 AND timestamp >= ?2 AND timestamp < ?3", userId, startTime, endTime) > 0;
    }

    public Optional<GpsPointEntity> findLatestByUserIdAtOrBeforeTimestamp(UUID userId, Instant timestamp) {
        return find("user.id = ?1 and timestamp <= ?2 order by timestamp desc", userId, timestamp)
                .firstResultOptional();
    }

    public Optional<GpsPointEntity> findEarliestByUserIdAtOrAfterTimestamp(UUID userId, Instant timestamp) {
        return find("user.id = ?1 and timestamp >= ?2 order by timestamp asc", userId, timestamp)
                .firstResultOptional();
    }

    /**
     * Find GPS points for a user within a date range with pagination and sorting.
     *
     * @param userId    The ID of the user
     * @param startTime The start of the time period
     * @param endTime   The end of the time period
     * @param page      Page number (0-based)
     * @param pageSize  Number of items per page
     * @param sortBy    Field to sort by (timestamp, altitude, battery)
     * @param sortOrder Sort order (asc or desc)
     * @return A list of GPS point entities for the page
     */
    public List<GpsPointEntity> findByUserAndDateRange(UUID userId, Instant startTime, Instant endTime,
                                                       int page, int pageSize, String sortBy, String sortOrder) {
        // Validate sort field to prevent SQL injection
        String validatedSortBy = validateSortField(sortBy);
        String validatedSortOrder = sortOrder.equalsIgnoreCase("asc") ? "ASC" : "DESC";

        String query = String.format("user.id = ?1 AND timestamp >= ?2 AND timestamp <= ?3 ORDER BY %s %s",
                validatedSortBy, validatedSortOrder);

        return find(query, userId, startTime, endTime)
                .page(page, pageSize)
                .list();
    }

    /**
     * Stream GPS points for export with keyset pagination.
     * Results are ordered by timestamp and id so duplicate timestamps are handled deterministically.
     */
    public void streamByUserAndDateRangeForExport(UUID userId, Instant startTime, Instant endTime,
                                                  int batchSize, Consumer<List<GpsPointEntity>> consumer) {
        Instant cursorTimestamp = null;
        Long cursorId = null;
        int normalizedBatchSize = Math.max(1, batchSize);

        while (true) {
            List<GpsPointEntity> batch = findExportDateRangeChunk(
                    userId, startTime, endTime, cursorTimestamp, cursorId, normalizedBatchSize);
            if (batch.isEmpty()) {
                break;
            }

            consumer.accept(batch);

            GpsPointEntity lastPoint = batch.get(batch.size() - 1);
            cursorTimestamp = lastPoint.getTimestamp();
            cursorId = lastPoint.getId();

            // Clear the persistence context to keep long exports memory-bounded.
            getEntityManager().clear();
        }
    }

    @SuppressWarnings("unchecked")
    private List<GpsPointEntity> findExportDateRangeChunk(UUID userId, Instant startTime, Instant endTime,
                                                          Instant cursorTimestamp, Long cursorId, int batchSize) {
        String cursorPredicate = cursorTimestamp != null && cursorId != null
                ? " AND (gp.timestamp > :cursorTimestamp OR (gp.timestamp = :cursorTimestamp AND gp.id > :cursorId))"
                : "";

        Query query = getEntityManager().createQuery(
                        "SELECT gp FROM GpsPointEntity gp " +
                                "WHERE gp.user.id = :userId " +
                                "AND gp.timestamp IS NOT NULL " +
                                "AND gp.timestamp >= :startTime " +
                                "AND gp.timestamp <= :endTime" +
                                cursorPredicate +
                                " ORDER BY gp.timestamp ASC, gp.id ASC",
                        GpsPointEntity.class)
                .setParameter("userId", userId)
                .setParameter("startTime", startTime)
                .setParameter("endTime", endTime)
                .setMaxResults(batchSize);

        if (cursorTimestamp != null && cursorId != null) {
            query.setParameter("cursorTimestamp", cursorTimestamp);
            query.setParameter("cursorId", cursorId);
        }

        return query.getResultList();
    }

    /**
     * Validate and map sort field to database column name.
     * Prevents SQL injection by only allowing whitelisted fields.
     *
     * @param sortBy The requested sort field
     * @return The validated database column name
     */
    private String validateSortField(String sortBy) {
        return switch (sortBy.toLowerCase(Locale.ROOT)) {
            case "timestamp" -> "timestamp";
            case "altitude" -> "altitude";
            case "battery" -> "battery";
            case "velocity" -> "velocity";
            case "accuracy" -> "accuracy";
            default -> "timestamp"; // Default to timestamp if invalid field
        };
    }

    /**
     * Get GPS point summary data in a single optimized query.
     * Returns: [totalCount, todayCount, firstTimestamp, lastTimestamp]
     */
    public Object[] getGpsPointSummaryData(UUID userId, Instant todayStart, Instant todayEnd) {
        return (Object[]) getEntityManager().createNativeQuery(
                        "SELECT " +
                                "  COUNT(*) as total_count, " +
                                "  COUNT(*) FILTER (WHERE timestamp >= :todayStart AND timestamp < :todayEnd) as today_count, " +
                                "  MIN(timestamp) as first_timestamp, " +
                                "  MAX(timestamp) as last_timestamp " +
                                "FROM gps_points " +
                                "WHERE user_id = :userId")
                .setParameter("userId", userId)
                .setParameter("todayStart", todayStart)
                .setParameter("todayEnd", todayEnd)
                .getSingleResult();
    }

    public void deleteByUserId(UUID userId) {
        delete("user.id = ?1", userId);
    }

    public List<GpsPointEntity> findByUserId(UUID userId) {
        return list("user.id = ?1", userId);
    }

    public Optional<GpsPointEntity> findByUniqueKey(UUID userId, Instant timestamp, Point coordinates) {
        return find("user.id = ?1 AND timestamp = ?2 AND coordinates = ?3", userId, timestamp, coordinates)
                .firstResultOptional();
    }

    /**
     * Load essential GPS data in chunks for large datasets.
     * Prevents query timeouts and provides better resource management.
     *
     * @param userId        The user ID
     * @param fromTimestamp Start timestamp for data range
     * @param cursorTimestamp Timestamp cursor from the previous chunk
     * @param cursorId      ID cursor from the previous chunk
     * @param limit         Number of points to fetch
     * @return List of lightweight GPS points for this chunk
     */

    public List<GPSPoint> findEssentialDataChunk(UUID userId, Instant fromTimestamp,
                                                 Instant cursorTimestamp, Long cursorId, int limit,
                                                 String environmentDatasetVersion) {
        return findEssentialDataChunk(userId, fromTimestamp, null, cursorTimestamp, cursorId, limit,
                environmentDatasetVersion);
    }

    /** As above, reading only points before {@code toTimestamp} when it is given. */
    public List<GPSPoint> findEssentialDataChunk(UUID userId, Instant fromTimestamp, Instant toTimestamp,
                                                 Instant cursorTimestamp, Long cursorId, int limit,
                                                 String environmentDatasetVersion) {
        boolean withEnvironment = environmentDatasetVersion != null;
        boolean withCursor = cursorTimestamp != null && cursorId != null;
        String sql = "SELECT gp.timestamp, ST_Y(gp.coordinates), ST_X(gp.coordinates), " +
                "COALESCE(gp.velocity, 0.0) / 3.6, COALESCE(gp.accuracy, 0.0), " +
                (withEnvironment ? "env.on_water" : "NULL::boolean") + ", gp.altitude, gp.id, gp.source_type " +
                "FROM gps_points gp " +
                (withEnvironment
                        ? "LEFT JOIN gps_point_environment env ON env.gps_point_id = gp.id AND env.environment_dataset_version = ? "
                        : "") +
                "WHERE gp.user_id = ? AND gp.timestamp >= ? " +
                (toTimestamp == null ? "" : "AND gp.timestamp < ? ") +
                (withCursor ? "AND (gp.timestamp, gp.id) > (?, ?) " : "") +
                "ORDER BY gp.timestamp ASC, gp.id ASC LIMIT ?";

        // Plain JDBC: this runs once per 10,000 points of every rebuild. Reading the timestamp as an
        // OffsetDateTime and the numbers as primitives skips Hibernate's Object[] rows, boxed values
        // and the java.sql.Timestamp/Calendar conversion, which were most of a rebuild's garbage.
        // Hibernate flushes before a native query; keep that when a transaction is active.
        Session session = getEntityManager().unwrap(Session.class);
        if (session.isJoinedToTransaction()) {
            session.flush();
        }
        return session.doReturningWork(connection -> {
            try (PreparedStatement statement = connection.prepareStatement(sql)) {
                int index = 1;
                if (withEnvironment) {
                    statement.setString(index++, environmentDatasetVersion);
                }
                statement.setObject(index++, userId);
                statement.setObject(index++, fromTimestamp.atOffset(ZoneOffset.UTC));
                if (toTimestamp != null) {
                    statement.setObject(index++, toTimestamp.atOffset(ZoneOffset.UTC));
                }
                if (withCursor) {
                    statement.setObject(index++, cursorTimestamp.atOffset(ZoneOffset.UTC));
                    statement.setLong(index++, cursorId);
                }
                statement.setInt(index, limit);
                try (ResultSet rows = statement.executeQuery()) {
                    List<GPSPoint> points = new ArrayList<>(limit);
                    while (rows.next()) {
                        GPSPoint point = new GPSPoint(rows.getDouble(2), rows.getDouble(3),
                                rows.getDouble(4), rows.getDouble(5),
                                rows.getObject(1, OffsetDateTime.class).toInstant());
                        boolean onWater = rows.getBoolean(6);
                        point.setOnWater(rows.wasNull() ? null : onWater);
                        double altitude = rows.getDouble(7);
                        if (!rows.wasNull()) {
                            point.setAltitude(altitude);
                        }
                        point.setId(rows.getLong(8));
                        point.setPhotoObservation(IMMICH_SOURCE.equals(rows.getString(9)));
                        points.add(point);
                    }
                    return points;
                }
            }
        });
    }

    /**
     * Load essential GPS points for a specific interval.
     */
    public List<GPSPoint> findEssentialPointsInInterval(UUID userId, Instant start, Instant end) {
        return findEssentialPointsInInterval(userId, start, end, null);
    }

    public List<GPSPoint> findEssentialPointsInInterval(UUID userId, Instant start, Instant end, String environmentDatasetVersion) {
        String environmentSelect = environmentDatasetVersion == null
                ? "NULL::boolean"
                : "env.on_water";
        String environmentJoin = environmentDatasetVersion == null
                ? ""
                : "LEFT JOIN gps_point_environment env ON env.gps_point_id = gp.id AND env.environment_dataset_version = :environmentDatasetVersion";

        Query query = getEntityManager().createNativeQuery(
                        ESSENTIAL_POINTS_IN_INTERVAL_SQL.formatted(environmentSelect, environmentJoin))
                .setParameter("userId", userId)
                .setParameter("start", start)
                .setParameter("end", end);

        if (environmentDatasetVersion != null) {
            query.setParameter("environmentDatasetVersion", environmentDatasetVersion);
        }

        @SuppressWarnings("unchecked")
        List<Object[]> results = query.getResultList();

        return results.stream()
                .map(this::mapToGPSPoint)
                .toList();
    }

    /**
     * Stored points between two instants for explaining a timeline event, oldest first or newest first. Accuracy and
     * speed stay null when the source sent none.
     *
     * @param inclusive whether points at {@code from} and {@code to} count
     * @param limit     the most points to return, or null for all
     */
    public List<TimelineExplanationPointClassifier.RawPoint> findExplanationPoints(
            UUID userId, Instant from, Instant to, boolean inclusive, boolean newestFirst, Integer limit) {
        String bounds = inclusive
                ? "gp.timestamp >= :from AND gp.timestamp <= :to "
                : "gp.timestamp > :from AND gp.timestamp < :to ";
        String order = newestFirst ? "DESC" : "ASC";
        Query query = getEntityManager().createNativeQuery(
                        "SELECT gp.timestamp, ST_Y(gp.coordinates), ST_X(gp.coordinates), gp.accuracy, gp.velocity " +
                                "FROM gps_points gp WHERE gp.user_id = :userId AND " + bounds +
                                "ORDER BY gp.timestamp " + order + ", gp.id " + order)
                .setParameter("userId", userId)
                .setParameter("from", from)
                .setParameter("to", to);
        if (limit != null) {
            query.setMaxResults(limit);
        }

        @SuppressWarnings("unchecked")
        List<Object[]> rows = query.getResultList();
        return rows.stream()
                .map(row -> new TimelineExplanationPointClassifier.RawPoint(
                        TimestampUtils.getInstantSafe(row[0]),
                        ((Number) row[1]).doubleValue(),
                        ((Number) row[2]).doubleValue(),
                        row[3] != null ? ((Number) row[3]).doubleValue() : null,
                        row[4] != null ? ((Number) row[4]).doubleValue() : null))
                .toList();
    }

    /**
     * Estimate total count of GPS points for a user from a specific timestamp.
     * Used for memory allocation optimization in chunked loading.
     *
     * @param userId        The user ID
     * @param fromTimestamp Start timestamp
     * @return Estimated count of GPS points
     */
    public Long estimatePointCount(UUID userId, Instant fromTimestamp) {
        Query query = getEntityManager().createQuery(
                "SELECT COUNT(gp) FROM GpsPointEntity gp " +
                        "WHERE gp.user.id = :userId AND gp.timestamp >= :fromTimestamp");

        query.setParameter("userId", userId);
        query.setParameter("fromTimestamp", fromTimestamp);

        return (Long) query.getSingleResult();
    }

    /**
     * Map native SQL result array to GPSPoint object.
     * Expected array: [timestamp, latitude, longitude, speed, accuracy, onWater, altitude, id?]
     */
    private GPSPoint mapToGPSPoint(Object[] row) {
        Instant timestampInstant = TimestampUtils.getInstantSafe(row[0]);
        Double latitude = ((Number) row[1]).doubleValue();
        Double longitude = ((Number) row[2]).doubleValue();
        Double speed = ((Number) row[3]).doubleValue();
        Double accuracy = ((Number) row[4]).doubleValue();
        Boolean onWater = row.length > 5 && row[5] != null
                ? (Boolean) row[5]
                : null;

        GPSPoint gpsPoint = new GPSPoint(latitude, longitude, speed, accuracy, timestampInstant);
        gpsPoint.setOnWater(onWater);
        if (row.length > 6 && row[6] != null) {
            gpsPoint.setAltitude(((Number) row[6]).doubleValue());
        }
        if (row.length > 7 && row[7] != null) {
            gpsPoint.setId(((Number) row[7]).longValue());
        }
        return gpsPoint;
    }

    // =================== FILTERING METHODS ===================

    /**
     * Find GPS points with filters, pagination and sorting.
     *
     * @param userId    The ID of the user
     * @param filters   Filter criteria
     * @param page      Page number (0-based)
     * @param pageSize  Number of items per page
     * @param sortBy    Field to sort by
     * @param sortOrder Sort order (asc or desc)
     * @return A list of GPS point entities for the page
     */
    @SuppressWarnings("unchecked")
    public List<GpsPointEntity> findByUserAndFilters(UUID userId, GpsPointFilterDTO filters,
                                                     int page, int pageSize, String sortBy, String sortOrder) {
        QueryBuilder queryBuilder = buildFilterQuery(userId, filters);

        // Add sorting
        String validatedSortBy = validateSortField(sortBy);
        String validatedSortOrder = sortOrder.equalsIgnoreCase("asc") ? "ASC" : "DESC";
        queryBuilder.query.append(String.format(" ORDER BY %s %s", validatedSortBy, validatedSortOrder));

        Query query = getEntityManager().createQuery(queryBuilder.query.toString(), GpsPointEntity.class);
        queryBuilder.params.forEach(query::setParameter);

        query.setFirstResult(page * pageSize);
        query.setMaxResults(pageSize);

        return query.getResultList();
    }

    public long countByUser(UUID userId) {
        Query query = getEntityManager().createQuery(
                "SELECT COUNT(gp) FROM GpsPointEntity gp WHERE gp.user.id = :userId");
        query.setParameter("userId", userId);
        return (Long) query.getSingleResult();
    }

    /**
     * Count GPS points matching filters.
     *
     * @param userId  The ID of the user
     * @param filters Filter criteria
     * @return Count of GPS points matching the filters
     */
    public long countByUserAndFilters(UUID userId, GpsPointFilterDTO filters) {
        QueryBuilder queryBuilder = buildFilterQuery(userId, filters);

        // Replace SELECT with COUNT
        String countQuery = "SELECT COUNT(gp) FROM GpsPointEntity gp WHERE " + queryBuilder.whereClause;

        Query query = getEntityManager().createQuery(countQuery, Long.class);
        queryBuilder.params.forEach(query::setParameter);

        return (Long) query.getSingleResult();
    }

    /**
     * Stream GPS points for export in batches to avoid OOM.
     * Processes results in chunks and calls consumer for each batch.
     *
     * @param userId    The ID of the user
     * @param filters   Filter criteria
     * @param batchSize Number of records to process at a time
     * @param consumer  Consumer to process each batch
     */
    public void streamByUserAndFilters(UUID userId, GpsPointFilterDTO filters,
                                       int batchSize, Consumer<List<GpsPointEntity>> consumer) {
        Instant cursorTimestamp = null;
        Long cursorId = null;
        int normalizedBatchSize = Math.max(1, batchSize);

        while (true) {
            List<GpsPointEntity> batch = findFilteredExportChunk(
                    userId, filters, cursorTimestamp, cursorId, normalizedBatchSize);
            if (batch.isEmpty()) {
                break;
            }

            consumer.accept(batch);

            GpsPointEntity lastPoint = batch.get(batch.size() - 1);
            cursorTimestamp = lastPoint.getTimestamp();
            cursorId = lastPoint.getId();

            // Clear the persistence context to free memory.
            getEntityManager().clear();
        }
    }

    @SuppressWarnings("unchecked")
    private List<GpsPointEntity> findFilteredExportChunk(UUID userId, GpsPointFilterDTO filters,
                                                         Instant cursorTimestamp, Long cursorId, int batchSize) {
        QueryBuilder queryBuilder = buildFilterQuery(userId, filters);
        queryBuilder.query.append(" AND gp.timestamp IS NOT NULL");
        if (cursorTimestamp != null && cursorId != null) {
            queryBuilder.query.append(" AND (gp.timestamp > :cursorTimestamp OR (gp.timestamp = :cursorTimestamp AND gp.id > :cursorId))");
            queryBuilder.params.put("cursorTimestamp", cursorTimestamp);
            queryBuilder.params.put("cursorId", cursorId);
        }
        queryBuilder.query.append(" ORDER BY gp.timestamp ASC, gp.id ASC");

        Query query = getEntityManager().createQuery(queryBuilder.query.toString(), GpsPointEntity.class);
        queryBuilder.params.forEach(query::setParameter);
        query.setMaxResults(batchSize);

        return query.getResultList();
    }

    /**
     * Build filter query with WHERE clause and parameters.
     * Helper method to construct dynamic queries based on active filters.
     *
     * @param userId  The ID of the user
     * @param filters Filter criteria
     * @return QueryBuilder containing query string and parameters
     */
    private QueryBuilder buildFilterQuery(UUID userId, GpsPointFilterDTO filters) {
        StringBuilder query = new StringBuilder("SELECT gp FROM GpsPointEntity gp WHERE ");
        StringBuilder whereClause = new StringBuilder();
        Map<String, Object> params = new HashMap<>();

        // Always filter by user
        whereClause.append("gp.user.id = :userId");
        params.put("userId", userId);

        // If ID filtering is active, ignore all other filters and only filter by IDs
        if (filters.hasIdFilter()) {
            whereClause.append(" AND gp.id IN :gpsPointIds");
            params.put("gpsPointIds", filters.getGpsPointIds());
            query.append(whereClause);
            return new QueryBuilder(query, whereClause.toString(), params);
        }

        // Time range filters
        if (filters.getStartTime() != null) {
            whereClause.append(" AND gp.timestamp >= :startTime");
            params.put("startTime", filters.getStartTime());
        }
        if (filters.getEndTime() != null) {
            whereClause.append(" AND gp.timestamp <= :endTime");
            params.put("endTime", filters.getEndTime());
        }

        // Accuracy filters
        if (filters.getAccuracyMin() != null) {
            whereClause.append(" AND gp.accuracy >= :accuracyMin");
            params.put("accuracyMin", filters.getAccuracyMin());
        }
        if (filters.getAccuracyMax() != null) {
            whereClause.append(" AND gp.accuracy <= :accuracyMax");
            params.put("accuracyMax", filters.getAccuracyMax());
        }

        // Speed filters (velocity is stored in km/h)
        if (filters.getSpeedMin() != null) {
            whereClause.append(" AND gp.velocity >= :speedMin");
            params.put("speedMin", filters.getSpeedMin());
        }
        if (filters.getSpeedMax() != null) {
            whereClause.append(" AND gp.velocity <= :speedMax");
            params.put("speedMax", filters.getSpeedMax());
        }

        // Source type filter
        if (filters.getSourceTypes() != null && !filters.getSourceTypes().isEmpty()) {
            whereClause.append(" AND gp.sourceType IN :sourceTypes");
            params.put("sourceTypes", filters.getSourceTypes());
        }

        query.append(whereClause);

        return new QueryBuilder(query, whereClause.toString(), params);
    }

    /**
     * Helper class to encapsulate query building results.
     */
    private static class QueryBuilder {
        final StringBuilder query;
        final String whereClause;
        final Map<String, Object> params;

        QueryBuilder(StringBuilder query, String whereClause, Map<String, Object> params) {
            this.query = query;
            this.whereClause = whereClause;
            this.params = params;
        }
    }
}
