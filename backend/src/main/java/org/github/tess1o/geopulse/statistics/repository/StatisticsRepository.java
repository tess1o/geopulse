package org.github.tess1o.geopulse.statistics.repository;

import org.github.tess1o.geopulse.streaming.model.shared.TripType;
import java.util.stream.Collectors;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.Map;
import java.util.Arrays;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.persistence.EntityManager;
import jakarta.persistence.NoResultException;
import jakarta.transaction.Transactional;
import org.hibernate.Session;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.OffsetDateTime;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.statistics.model.*;

import java.time.Instant;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.List;
import java.util.UUID;

/**
 * Repository for statistics calculations using native SQL queries.
 * This replaces in-memory stream operations with database aggregations for
 * better performance and memory efficiency.
 */
@ApplicationScoped
@Slf4j
public class StatisticsRepository {

    private final EntityManager entityManager;

    public StatisticsRepository(EntityManager entityManager) {
        this.entityManager = entityManager;
    }

    /**
     * Zone name for PostgreSQL {@code AT TIME ZONE}. Region ids pass through. Fixed offsets are written as POSIX
     * specs, where the sign is inverted relative to ISO-8601 ({@code +05:30} east becomes {@code UTC-05:30}).
     */
    static String postgresZone(ZoneId zone) {
        if (!(zone instanceof ZoneOffset offset)) {
            return zone.getId();
        }
        if (offset.getTotalSeconds() == 0) {
            return "UTC";
        }
        return "UTC" + ZoneOffset.ofTotalSeconds(-offset.getTotalSeconds()).getId();
    }

    /**
     * Get trip aggregations: total distance, total duration, and daily average
     * distance. Days are the user's local calendar days in {@code zone}.
     */
    public TripAggregationResult getTripAggregations(UUID userId, Instant startTime, Instant endTime, ZoneId zone) {
        String sql = """
                WITH daily_distances AS (
                    SELECT DATE(timestamp AT TIME ZONE :tz) as day,
                           SUM(distance_meters) as day_distance
                    FROM timeline_trips
                    WHERE user_id = :userId
                      AND timestamp >= :start
                      AND timestamp <= :end
                    GROUP BY 1
                ),
                trip_totals AS (
                    SELECT
                        COALESCE(SUM(distance_meters), 0.0) as total_distance,
                        COALESCE(SUM(trip_duration), 0) as total_duration
                    FROM timeline_trips
                    WHERE user_id = :userId
                      AND timestamp >= :start
                      AND timestamp <= :end
                )
                SELECT
                    tt.total_distance,
                    tt.total_duration,
                    COALESCE(AVG(dd.day_distance), 0.0) as daily_avg_distance,
                    COUNT(DISTINCT dd.day) as days_with_trips
                FROM trip_totals tt
                LEFT JOIN daily_distances dd ON 1=1
                GROUP BY tt.total_distance, tt.total_duration
                """;

        try {
            Object[] result = (Object[]) entityManager.createNativeQuery(sql)
                    .setParameter("userId", userId)
                    .setParameter("start", startTime)
                    .setParameter("end", endTime)
                    .setParameter("tz", postgresZone(zone))
                    .getSingleResult();

            return new TripAggregationResult(
                    ((Number) result[0]).doubleValue(),
                    ((Number) result[1]).longValue(),
                    ((Number) result[2]).doubleValue(),
                    ((Number) result[3]).longValue());
        } catch (NoResultException e) {
            log.debug("No trip data found for user {}", userId);
            return new TripAggregationResult(0.0, 0L, 0.0, 0L);
        }
    }

    /**
     * Get count of unique locations visited.
     */
    public long getUniqueLocationsCount(UUID userId, Instant startTime, Instant endTime) {
        String sql = """
                SELECT COUNT(DISTINCT location_name)
                FROM timeline_stays
                WHERE user_id = ?
                  AND timestamp >= ?
                  AND timestamp <= ?
                  AND location_name IS NOT NULL
                """;

        try {
            Number result = (Number) entityManager.createNativeQuery(sql)
                    .setParameter(1, userId)
                    .setParameter(2, startTime)
                    .setParameter(3, endTime)
                    .getSingleResult();
            return result != null ? result.longValue() : 0L;
        } catch (NoResultException e) {
            return 0L;
        }
    }

    /**
     * Get all visited locations with coordinates and duration for heatmap
     * rendering.
     * Unlike {@link #getTopPlaces} this has no row limit so the caller gets the
     * full
     * picture of where the user spent time during the period.
     *
     * @param userId    User ID
     * @param startTime Period start (inclusive)
     * @param endTime   Period end (inclusive)
     * @return All named locations with coordinates, visit count and total duration
     */
    public List<HeatmapPlace> getHeatmapPlaces(UUID userId, Instant startTime, Instant endTime) {
        String sql = """
                SELECT
                    COALESCE(AVG(ST_Y(s.location::geometry)), 0) as latitude,
                    COALESCE(AVG(ST_X(s.location::geometry)), 0) as longitude,
                    COALESCE(SUM(s.stay_duration), 0)::bigint    as total_duration,
                    COUNT(*)                                     as visits,
                    s.location_name
                FROM timeline_stays s
                WHERE s.user_id = ?
                  AND s.timestamp >= ?
                  AND s.timestamp <= ?
                  AND s.location_name IS NOT NULL
                  AND s.location IS NOT NULL
                GROUP BY s.location_name
                ORDER BY total_duration DESC
                """;

        Session session = entityManager.unwrap(Session.class);
        if (session.isJoinedToTransaction()) {
            session.flush();
        }
        return session.doReturningWork(connection -> {
            try (PreparedStatement statement = connection.prepareStatement(sql)) {
                statement.setObject(1, userId);
                statement.setObject(2, startTime.atOffset(ZoneOffset.UTC));
                statement.setObject(3, endTime.atOffset(ZoneOffset.UTC));
                return readHeatmapPlaces(statement);
            }
        });
    }

    /**
     * Get movement heatmap points based on GPS points that fall within trip
     * segments. Points are aggregated into a fixed-size grid in meters to keep
     * the dataset compact. Intensity is derived from the time delta between
     * consecutive GPS points, clamped to maxGapSeconds.
     *
     * @param userId        User ID
     * @param startTime     Period start (inclusive)
     * @param endTime       Period end (inclusive)
     * @param gridSizeMeters Grid size in meters for aggregation
     * @param maxGapSeconds Max seconds between points to count toward intensity
     * @return Movement heatmap points (no location names)
     */
    @Transactional
    public List<HeatmapPlace> getTripHeatmapPlaces(UUID userId,
                                                   Instant startTime,
                                                   Instant endTime,
                                                   int gridSizeMeters,
                                                   int maxGapSeconds) {
        String sql = """
                WITH trip_points AS (
                    SELECT
                        gp.coordinates AS coordinates,
                        gp.timestamp   AS ts,
                        t.id           AS trip_id,
                        LEAD(gp.timestamp) OVER (PARTITION BY t.id ORDER BY gp.timestamp) AS next_ts
                    FROM timeline_trips t
                    -- Each trip reads only its own points. Joining points to trips by time alone let the planner
                    -- compare every point with every earlier trip when it underestimated the period's points.
                    -- OFFSET 0 stops the planner flattening this back into that join.
                    JOIN LATERAL (
                        SELECT g.coordinates, g.timestamp
                        FROM gps_points g
                        WHERE g.user_id = t.user_id
                          AND g.timestamp >= GREATEST(t.timestamp, ?)
                          AND g.timestamp <= LEAST(t.timestamp + (t.trip_duration || ' seconds')::interval, ?)
                          AND g.coordinates IS NOT NULL
                        OFFSET 0
                    ) gp ON true
                    WHERE t.user_id = ?
                      AND t.timestamp <= ?
                      AND t.timestamp + (t.trip_duration || ' seconds')::interval >= ?
                ),
                weighted AS (
                    SELECT
                        ST_SnapToGrid(ST_Transform(coordinates, 3857), ?) AS cell,
                        GREATEST(0, LEAST(EXTRACT(EPOCH FROM (next_ts - ts)), ?)) AS dt
                    FROM trip_points
                    WHERE next_ts IS NOT NULL
                ),
                aggregated AS (
                    SELECT
                        ST_Transform(ST_Centroid(cell), 4326) AS center,
                        SUM(dt) AS total_duration,
                        COUNT(*) AS visits
                    FROM weighted
                    GROUP BY cell
                )
                SELECT
                    ST_Y(center) AS latitude,
                    ST_X(center) AS longitude,
                    TRUNC(COALESCE(total_duration, 0))::bigint AS total_duration,
                    COALESCE(visits, 0) AS visits,
                    NULL::text AS name
                FROM aggregated
                ORDER BY aggregated.total_duration DESC
                """;

        Session session = entityManager.unwrap(Session.class);
        session.flush();
        return session.doReturningWork(connection -> {
            try (PreparedStatement statement = connection.prepareStatement(sql)) {
                OffsetDateTime start = startTime.atOffset(ZoneOffset.UTC);
                OffsetDateTime end = endTime.atOffset(ZoneOffset.UTC);
                statement.setObject(1, start);
                statement.setObject(2, end);
                statement.setObject(3, userId);
                statement.setObject(4, end);
                statement.setObject(5, start);
                statement.setInt(6, gridSizeMeters);
                statement.setInt(7, maxGapSeconds);
                return readHeatmapPlaces(statement);
            }
        });
    }

    private static List<HeatmapPlace> readHeatmapPlaces(PreparedStatement statement) throws SQLException {
        try (ResultSet rows = statement.executeQuery()) {
            List<HeatmapPlace> places = new ArrayList<>();
            while (rows.next()) {
                places.add(new HeatmapPlace(rows.getDouble(1), rows.getDouble(2), rows.getLong(3),
                        rows.getLong(4), rows.getString(5)));
            }
            return places;
        }
    }

    /**
     * Get top places by visit count and duration.
     */
    public List<TopPlace> getTopPlaces(UUID userId, Instant startTime, Instant endTime, int limit) {
        String sql = """
                SELECT
                    s.location_name,
                    COUNT(*) as visits,
                    SUM(s.stay_duration) as total_duration,
                    AVG(ST_Y(s.location::geometry)) as latitude,
                    AVG(ST_X(s.location::geometry)) as longitude
                FROM timeline_stays s
                WHERE s.user_id = ?
                  AND s.timestamp >= ?
                  AND s.timestamp <= ?
                  AND s.location_name IS NOT NULL
                GROUP BY s.location_name
                ORDER BY visits DESC, total_duration DESC
                LIMIT ?
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(sql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .setParameter(4, limit)
                .getResultList();

        return results.stream()
                .map(row -> TopPlace.builder()
                        .name((String) row[0])
                        .visits(((Number) row[1]).intValue())
                        .duration(((Number) row[2]).longValue())
                        .coordinates(new double[] {
                                ((Number) row[3]).doubleValue(),
                                ((Number) row[4]).doubleValue()
                        })
                        .build())
                .toList();
    }

    /**
     * Get most active day information.
     * Returns the user's local day (in {@code zone}) with the highest total distance traveled.
     */
    public MostActiveDayDto getMostActiveDay(UUID userId, Instant startTime, Instant endTime, ZoneId zone) {
        String sql = """
                WITH daily_stats AS (
                    SELECT
                        DATE(t.timestamp AT TIME ZONE :tz) as day,
                        SUM(t.distance_meters) / 1000.0 as distance_km,
                        SUM(t.trip_duration) as total_trip_duration,
                        COUNT(DISTINCT s.location_name) as locations_visited
                    FROM timeline_trips t
                    LEFT JOIN timeline_stays s ON s.user_id = t.user_id
                         AND DATE(s.timestamp AT TIME ZONE :tz) = DATE(t.timestamp AT TIME ZONE :tz)
                    WHERE t.user_id = :userId
                      AND t.timestamp >= :start
                      AND t.timestamp <= :end
                    GROUP BY 1
                    ORDER BY distance_km DESC
                    LIMIT 1
                )
                SELECT
                    TO_CHAR(day, 'MM/DD') as date_formatted,
                    TO_CHAR(day, 'Day') as day_name,
                    distance_km,
                    total_trip_duration,
                    locations_visited
                FROM daily_stats
                """;

        try {
            Object[] result = (Object[]) entityManager.createNativeQuery(sql)
                    .setParameter("userId", userId)
                    .setParameter("start", startTime)
                    .setParameter("end", endTime)
                    .setParameter("tz", postgresZone(zone))
                    .getSingleResult();

            return MostActiveDayDto.builder()
                    .date(((String) result[0]).trim())
                    .day(((String) result[1]).trim())
                    .distanceTraveled(((Number) result[2]).doubleValue())
                    .travelTime(((Number) result[3]).doubleValue())
                    .locationsVisited(((Number) result[4]).longValue())
                    .build();
        } catch (NoResultException e) {
            log.debug("No active days found for user {}", userId);
            return null;
        }
    }

    /**
     * Get chart data per movement type, grouped by the user's local days or weeks in {@code zone}.
     */
    public Map<String, List<ChartDataPoint>> getChartDataByMovementType(
            UUID userId, Instant start, Instant end, boolean weeks, ZoneId zone) {
        var types = Arrays.stream(TripType.values())
                .filter(type -> type != TripType.UNKNOWN).toList();
        String values = types.stream().map(type -> "('" + type.name() + "')")
                .collect(Collectors.joining(","));
        String bucket = weeks
                ? "date(date_trunc('week', (timestamp at time zone :tz)::date))"
                : "date(timestamp at time zone :tz)";
        String label = weeks ? "to_char(b.bucket, 'MM/DD')" : "upper(to_char(b.bucket, 'Dy'))";
        // Aggregate once before expanding null/blank movement types into each chart, matching the legacy charts.
        String sql = """
                with buckets as (
                    select %s as bucket, movement_type, sum(distance_meters) as distance
                    from timeline_trips where user_id = :userId and timestamp >= :start and timestamp <= :end
                    group by 1, movement_type
                )
                select types.movement_type, b.bucket, %s, sum(b.distance) / 1000.0
                from buckets b join (values %s) types(movement_type)
                  on b.movement_type = types.movement_type or b.movement_type is null or b.movement_type = ''
                group by types.movement_type, b.bucket order by b.bucket, types.movement_type
                """.formatted(bucket, label, values);
        @SuppressWarnings("unchecked")
        List<Object[]> rows = entityManager.createNativeQuery(sql).setParameter("userId", userId)
                .setParameter("start", start).setParameter("end", end).setParameter("tz", postgresZone(zone))
                .getResultList();
        Map<String, List<ChartDataPoint>> charts = new HashMap<>();
        types.forEach(type -> charts.put(type.name(), new ArrayList<>()));
        for (Object[] row : rows) {
            charts.get((String) row[0]).add(new ChartDataPoint((String) row[2], ((Number) row[3]).doubleValue(), row[1].toString()));
        }
        return charts;
    }

    public List<ChartDataPoint> getChartDataByDays(UUID userId, Instant startTime, Instant endTime,
            String movementType, ZoneId zone) {
        String sql = """
                SELECT
                    DATE(timestamp AT TIME ZONE :tz) as day_date,
                    UPPER(TO_CHAR(DATE(timestamp AT TIME ZONE :tz), 'Dy')) as day_label,
                    SUM(distance_meters) / 1000.0 as distance_km
                FROM timeline_trips
                WHERE user_id = :userId
                  AND timestamp >= :start
                  AND timestamp <= :end
                  AND (CAST(:movementType AS VARCHAR) IS NULL OR movement_type = :movementType
                       OR movement_type IS NULL OR movement_type = '')
                GROUP BY 1, 2
                ORDER BY 1
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("start", startTime)
                .setParameter("end", endTime)
                .setParameter("movementType", movementType)
                .setParameter("tz", postgresZone(zone))
                .getResultList();

        return results.stream()
                .map(row -> new ChartDataPoint(
                        (String) row[1],
                        ((Number) row[2]).doubleValue(),
                        row[0] != null ? row[0].toString() : null))
                .toList();
    }

    /**
     * Get chart data grouped by the user's local weeks in {@code zone} (start of week = Monday).
     */
    public List<ChartDataPoint> getChartDataByWeeks(UUID userId, Instant startTime, Instant endTime,
            String movementType, ZoneId zone) {
        String sql = """
                SELECT
                    DATE(DATE_TRUNC('week', (timestamp AT TIME ZONE :tz)::date)) as week_start_date,
                    TO_CHAR(DATE_TRUNC('week', (timestamp AT TIME ZONE :tz)::date), 'MM/DD') as week_label,
                    SUM(distance_meters) / 1000.0 as distance_km
                FROM timeline_trips
                WHERE user_id = :userId
                  AND timestamp >= :start
                  AND timestamp <= :end
                  AND (CAST(:movementType AS VARCHAR) IS NULL OR movement_type = :movementType
                       OR movement_type IS NULL OR movement_type = '')
                GROUP BY 1, 2
                ORDER BY 1
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("start", startTime)
                .setParameter("end", endTime)
                .setParameter("movementType", movementType)
                .setParameter("tz", postgresZone(zone))
                .getResultList();

        return results.stream()
                .map(row -> new ChartDataPoint(
                        (String) row[1],
                        ((Number) row[2]).doubleValue(),
                        row[0] != null ? row[0].toString() : null))
                .toList();
    }

    /**
     * Get route frequencies for the most common routes between stays.
     */
    public List<RouteFrequencyResult> getRouteFrequencies(UUID userId, Instant startTime, Instant endTime) {
        String sql = """
                WITH ordered_stays AS (
                    SELECT
                        location_name,
                        timestamp,
                        ROW_NUMBER() OVER (ORDER BY timestamp) as rn
                    FROM timeline_stays
                    WHERE user_id = ?
                      AND timestamp >= ?
                      AND timestamp <= ?
                      AND location_name IS NOT NULL
                )
                SELECT
                    s1.location_name as from_location,
                    s2.location_name as to_location,
                    COUNT(*) as frequency
                FROM ordered_stays s1
                JOIN ordered_stays s2 ON s2.rn = s1.rn + 1
                GROUP BY s1.location_name, s2.location_name
                ORDER BY frequency DESC
                LIMIT 1
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = entityManager.createNativeQuery(sql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getResultList();

        return results.stream()
                .map(row -> new RouteFrequencyResult(
                        (String) row[0],
                        (String) row[1],
                        ((Number) row[2]).longValue()))
                .toList();
    }

    /**
     * Get route statistics: average trip duration, unique routes, longest trip.
     */
    public RoutesStatistics getRoutesStatistics(UUID userId, Instant startTime, Instant endTime) {
        // Get basic trip statistics
        String tripStatsSql = """
                SELECT
                    AVG(trip_duration) as avg_duration,
                    MAX(trip_duration) as max_duration,
                    MAX(distance_meters) as max_distance
                FROM timeline_trips
                WHERE user_id = ?
                  AND timestamp >= ?
                  AND timestamp <= ?
                """;

        Object[] tripStats = (Object[]) entityManager.createNativeQuery(tripStatsSql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getSingleResult();

        // Get unique routes count
        String uniqueRoutesSql = """
                WITH ordered_stays AS (
                    SELECT
                        location_name,
                        ROW_NUMBER() OVER (ORDER BY timestamp) as rn
                    FROM timeline_stays
                    WHERE user_id = ?
                      AND timestamp >= ?
                      AND timestamp <= ?
                      AND location_name IS NOT NULL
                )
                SELECT COUNT(DISTINCT (s1.location_name || ' -> ' || s2.location_name))
                FROM ordered_stays s1
                JOIN ordered_stays s2 ON s2.rn = s1.rn + 1
                """;

        Number uniqueRoutesCount = (Number) entityManager.createNativeQuery(uniqueRoutesSql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getSingleResult();

        // Get most common route
        List<RouteFrequencyResult> mostCommonRoutes = getRouteFrequencies(userId, startTime, endTime);
        MostCommonRoute mostCommonRoute = mostCommonRoutes.isEmpty()
                ? new MostCommonRoute("", 0)
                : new MostCommonRoute(
                        mostCommonRoutes.get(0).getFromLocation() + " -> " + mostCommonRoutes.get(0).getToLocation(),
                        mostCommonRoutes.get(0).getFrequency().intValue());

        return RoutesStatistics.builder()
                .avgTripDurationSeconds(tripStats[0] != null ? ((Number) tripStats[0]).doubleValue() : 0.0)
                .longestTripDurationSeconds(tripStats[1] != null ? ((Number) tripStats[1]).doubleValue() : 0.0)
                .longestTripDistanceMeters(tripStats[2] != null ? ((Number) tripStats[2]).doubleValue() : 0.0)
                .uniqueRoutesCount(uniqueRoutesCount != null ? uniqueRoutesCount.intValue() : 0)
                .mostCommonRoute(mostCommonRoute)
                .build();
    }
}
