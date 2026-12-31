package org.github.tess1o.geopulse.streaming.repository;

import org.github.tess1o.geopulse.shared.time.PostgresZone;
import java.time.ZoneId;
import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.ai.model.AITimelineTripDTO;
import org.github.tess1o.geopulse.ai.model.AITripStatsDTO;
import org.github.tess1o.geopulse.ai.model.TripGroupBy;
import org.github.tess1o.geopulse.gps.service.simplification.TimelineSegmentBoundary;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;

import java.time.Instant;
import java.util.List;
import java.util.Optional;
import java.util.UUID;

/**
 * Repository for timeline trip persistence operations.
 */
@ApplicationScoped
public class TimelineTripRepository implements PanacheRepository<TimelineTripEntity> {

    /**
     * Find timeline trips for a user within a date range.
     *
     * @param userId user ID
     * @param from   start date (inclusive)
     * @param to     end date (inclusive)
     * @return list of timeline trips ordered by timestamp
     */
    public List<TimelineTripEntity> findByUserAndDateRange(UUID userId, Instant from, Instant to) {
        return find("user.id = ?1 and timestamp >= ?2 and timestamp <= ?3 order by timestamp",
                userId, from, to).list();
    }

    /** The user's trips starting in {@code [from, toExclusive)}, oldest first. */
    public List<TimelineTripEntity> findStartedBetween(UUID userId, Instant from, Instant toExclusive) {
        return find("user.id = ?1 and timestamp >= ?2 and timestamp < ?3 order by timestamp",
                userId, from, toExclusive).list();
    }

    /** Start and distance of the user's trips starting in {@code [from, toExclusive)}, without their geometry. */
    public List<TripStartAndDistance> findStartsAndDistances(UUID userId, Instant from, Instant toExclusive) {
        return getEntityManager().createQuery("""
                        SELECT t.id, t.timestamp, t.distanceMeters FROM TimelineTripEntity t
                        WHERE t.user.id = :userId AND t.timestamp >= :from AND t.timestamp < :to
                        """, Object[].class)
                .setParameter("userId", userId)
                .setParameter("from", from)
                .setParameter("to", toExclusive)
                .getResultStream()
                .map(row -> new TripStartAndDistance((Long) row[0], (Instant) row[1], ((Number) row[2]).longValue()))
                .toList();
    }

    /** The user's trips with these ids, oldest first. */
    public List<TimelineTripEntity> findByUserAndIds(UUID userId, List<Long> ids) {
        if (ids.isEmpty()) {
            return List.of();
        }
        return find("user.id = ?1 and id in ?2 order by timestamp", userId, ids).list();
    }

    public record TripStartAndDistance(Long id, Instant timestamp, long distanceMeters) {
    }

    public Optional<TimelineTripEntity> findLatestByUserIdAtOrBefore(UUID userId, Instant timestamp) {
        return find("user.id = ?1 and timestamp <= ?2 order by timestamp desc", userId, timestamp)
                .firstResultOptional();
    }

    /** {@code [trip count, distance in meters, duration in seconds]} for trips starting in {@code [from, to)}. */
    public long[] aggregateTripsStartedBetween(UUID userId, Instant from, Instant to) {
        Object[] row = getEntityManager().createQuery("""
                        SELECT COUNT(t), COALESCE(SUM(t.distanceMeters), 0), COALESCE(SUM(t.tripDuration), 0)
                        FROM TimelineTripEntity t
                        WHERE t.user.id = ?1 AND t.timestamp >= ?2 AND t.timestamp < ?3
                        """, Object[].class)
                .setParameter(1, userId)
                .setParameter(2, from)
                .setParameter(3, to)
                .getSingleResult();
        return new long[]{((Number) row[0]).longValue(), ((Number) row[1]).longValue(),
                ((Number) row[2]).longValue()};
    }

    /**
     * Find timeline trips for a user.
     *
     * @param userId user ID
     * @return list of timeline trips ordered by timestamp
     */
    public List<TimelineTripEntity> findByUser(UUID userId) {
        return find("user.id = ?1 order by timestamp", userId).list();
    }

    /**
     * What may tell where the user was at a moment, among the trips of a range: those going on then, the last one before and
     * the first one after.
     */
    public List<TimelineTripEntity> findAround(UUID userId, Instant at, Instant from, Instant to) {
        String inRange = "from TimelineTripEntity t where t.user.id = ?1 and t.timestamp <= ?3 and timestampadd(second, t.tripDuration, t.timestamp) >= ?2";
        List<TimelineTripEntity> found = new java.util.ArrayList<>(find(inRange + " and t.timestamp >= " + TimelineOverlap.earliestTrip("?1", "?4")
                + " and t.timestamp <= ?4 and timestampadd(second, t.tripDuration, t.timestamp) >= ?4 order by t.timestamp", userId, from, to, at).list());
        if (found.isEmpty()) {
            find(inRange + " and t.timestamp < ?4 order by t.timestamp desc", userId, from, to, at).firstResultOptional().ifPresent(found::add);
            find(inRange + " and t.timestamp > ?4 order by t.timestamp", userId, from, to, at).firstResultOptional().ifPresent(found::add);
        }
        return found;
    }

    /** The user's trips sharing some time with {@code from}..{@code to}. */
    public List<TimelineTripEntity> findOverlapping(UUID userId, Instant from, Instant to) {
        if (from.equals(to)) {
            return find("user.id = ?1 and timestamp = ?2 and tripDuration = 0 order by id", userId, from).list();
        }
        return find("from TimelineTripEntity t where t.user.id = ?1 and t.timestamp < ?3"
                        + " and t.timestamp >= " + TimelineOverlap.earliestTrip("?1", "?2")
                        + " and (timestampadd(second, t.tripDuration, t.timestamp) > ?2"
                        + " or (t.tripDuration = 0 and t.timestamp = ?2)) order by t.timestamp",
                userId, from, to).list();
    }

    public List<TimelineTripEntity> findMapMatchingChunk(UUID userId, Instant cursorAt,
                                                         long cursorTripId, Instant endTime, int limit) {
        if (limit <= 0) {
            return List.of();
        }
        return find("user.id = ?1 and (timestamp > ?2 or (timestamp = ?2 and id > ?3)) "
                        + "and timestamp <= ?4 order by timestamp, id",
                userId, cursorAt, cursorTripId, endTime).page(0, limit).list();
    }


    /**
     * Find timeline trips for a user within a time range, including boundary expansion.
     * Includes trips that start before the range but extend into it.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return list of trips that overlap with the time range, ordered by timestamp
     */
    public long[] summarizeOverlapping(UUID userId, Instant start, Instant end) {
        Object[] row = getEntityManager().createQuery("""
                select count(t), coalesce(sum(t.distanceMeters), 0), coalesce(sum(t.tripDuration), 0)
                from TimelineTripEntity t where t.user.id = :userId and %s
                """.formatted(TimelineOverlap.trips(":userId", ":start", ":end")), Object[].class)
                .setParameter("userId", userId).setParameter("start", start).setParameter("end", end)
                .getSingleResult();
        return new long[]{((Number) row[0]).longValue(), ((Number) row[1]).longValue(), ((Number) row[2]).longValue()};
    }

    public List<TimelineTripEntity> findByUserIdAndTimeRangeWithExpansion(UUID userId, Instant startTime, Instant endTime) {
        // Find trips that either:
        // 1. Start within the requested range, OR
        // 2. Start before the range but extend into it (boundary expansion)
        return find("from TimelineTripEntity t where t.user.id = ?1 and " + TimelineOverlap.trips("?1", "?2", "?3")
                        + " order by t.timestamp",
                userId, startTime, endTime).list();
    }

    /**
     * Find AI-optimized timeline trips without GPS path data for a user within a time range.
     * Returns trips with basic information, origin/destination will be populated at service layer.
     * Manual mapping approach for better control.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return list of AI timeline trips without path data, ordered by timestamp
     */
    public List<AITimelineTripDTO> findAITimelineTripsWithoutPath(UUID userId, Instant startTime, Instant endTime) {
        String query = """
                SELECT t.timestamp,
                       t.tripDuration,
                       t.distanceMeters,
                       t.movementType,
                       t.id
                FROM TimelineTripEntity t
                WHERE t.user.id = ?1 AND %s
                ORDER BY t.timestamp
                """.formatted(TimelineOverlap.trips("?1", "?2", "?3"));

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createQuery(query)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getResultList();

        return results.stream()
                .map(row -> {
                    AITimelineTripDTO dto = new AITimelineTripDTO();
                    dto.setTimestamp(TimestampUtils.getInstantSafe(row[0]));
                    dto.setTripDuration((Long) row[1]);
                    dto.setDistanceMeters((Long) row[2]);
                    dto.setMovementType((String) row[3]);
                    dto.setId((Long) row[4]);
                    // Origin/destination will be populated by service layer
                    return dto;
                })
                .toList();
    }

    /**
     * Get aggregated trip statistics grouped by the specified criteria.
     * Note: Origin/destination grouping is handled at the service layer due to complexity.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @param zone      time zone of the days, weeks and months
     * @param groupBy   how to group the statistics
     * @return list of trip statistics ordered by count descending
     */
    public List<AITripStatsDTO> findTripStatistics(UUID userId, Instant startTime, Instant endTime, ZoneId zone,
                                                   TripGroupBy groupBy) {
        return switch (groupBy) {
            case MOVEMENT_TYPE -> findTripStatsByMovementType(userId, startTime, endTime);
            case DAY -> findTripStatsByPeriod(userId, startTime, endTime, zone, "day", "YYYY-MM-DD");
            case WEEK -> findTripStatsByPeriod(userId, startTime, endTime, zone, "week", "IYYY\"-W\"IW");
            case MONTH -> findTripStatsByPeriod(userId, startTime, endTime, zone, "month", "YYYY-MM");
            case ORIGIN_LOCATION_NAME, DESTINATION_LOCATION_NAME -> {
                // These require service-layer processing due to origin/destination computation complexity
                yield List.of();
            }
        };
    }

    private List<AITripStatsDTO> findTripStatsByMovementType(UUID userId, Instant startTime, Instant endTime) {
        String query = """
                SELECT t.movementType,
                       COUNT(*) as tripCount,
                       SUM(t.distanceMeters) as totalDistanceMeters,
                       AVG(t.distanceMeters) as avgDistanceMeters,
                       MIN(t.distanceMeters) as minDistanceMeters,
                       MAX(t.distanceMeters) as maxDistanceMeters,
                       SUM(t.tripDuration) as totalDurationSeconds,
                       AVG(t.tripDuration) as avgDurationSeconds,
                       MIN(t.tripDuration) as minDurationSeconds,
                       MAX(t.tripDuration) as maxDurationSeconds
                FROM TimelineTripEntity t
                WHERE t.user.id = ?1 AND t.timestamp >= ?2 AND t.timestamp <= ?3
                  AND t.movementType IS NOT NULL
                GROUP BY t.movementType
                ORDER BY tripCount DESC, totalDistanceMeters DESC
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createQuery(query)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getResultList();

        return results.stream()
                .map(row -> {
                    long totalDistanceMeters = ((Number) row[2]).longValue();
                    long totalDurationSeconds = ((Number) row[6]).longValue();
                    double avgSpeedKmh = totalDurationSeconds > 0
                            ? (totalDistanceMeters * 3.6) / totalDurationSeconds
                            : 0.0;

                    return AITripStatsDTO.builder()
                            .groupKey((String) row[0])
                            .groupType("movementType")
                            .tripCount(((Number) row[1]).longValue())
                            .totalDistanceMeters(totalDistanceMeters)
                            .avgDistanceMeters(((Number) row[3]).doubleValue())
                            .minDistanceMeters(((Number) row[4]).longValue())
                            .maxDistanceMeters(((Number) row[5]).longValue())
                            .totalDurationSeconds(totalDurationSeconds)
                            .avgDurationSeconds(((Number) row[7]).doubleValue())
                            .minDurationSeconds(((Number) row[8]).longValue())
                            .maxDurationSeconds(((Number) row[9]).longValue())
                            .avgSpeedKmh(avgSpeedKmh)
                            .build();
                })
                .toList();
    }

    /** Days, weeks and months are those of {@code zone}. */
    private List<AITripStatsDTO> findTripStatsByPeriod(UUID userId, Instant startTime, Instant endTime, ZoneId zone,
                                                       String groupType, String format) {
        String sql = """
                SELECT period, COUNT(*), SUM(distance_meters), AVG(distance_meters), MIN(distance_meters), MAX(distance_meters),
                       SUM(trip_duration), AVG(trip_duration), MIN(trip_duration), MAX(trip_duration)
                FROM (SELECT to_char(timestamp AT TIME ZONE :zone, '%s') as period, distance_meters, trip_duration
                      FROM timeline_trips
                      WHERE user_id = :userId AND timestamp >= :start AND timestamp <= :end) trips
                GROUP BY period
                ORDER BY period DESC
                """.formatted(format);

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("start", startTime)
                .setParameter("end", endTime)
                .setParameter("zone", PostgresZone.of(zone))
                .getResultList();

        return results.stream()
                .map(row -> {
                    long totalDistanceMeters = ((Number) row[2]).longValue();
                    long totalDurationSeconds = ((Number) row[6]).longValue();
                    return AITripStatsDTO.builder()
                            .groupKey((String) row[0])
                            .groupType(groupType)
                            .tripCount(((Number) row[1]).longValue())
                            .totalDistanceMeters(totalDistanceMeters)
                            .avgDistanceMeters(((Number) row[3]).doubleValue())
                            .minDistanceMeters(((Number) row[4]).longValue())
                            .maxDistanceMeters(((Number) row[5]).longValue())
                            .totalDurationSeconds(totalDurationSeconds)
                            .avgDurationSeconds(((Number) row[7]).doubleValue())
                            .minDurationSeconds(((Number) row[8]).longValue())
                            .maxDurationSeconds(((Number) row[9]).longValue())
                            .avgSpeedKmh(totalDurationSeconds > 0 ? totalDistanceMeters * 3.6 / totalDurationSeconds : 0.0)
                            .build();
                })
                .toList();
    }

    /**
     * Count timeline trips for a user within a time range (including boundary expansion).
     * Used for checking dataset size before loading full data.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return count of trips that overlap with the time range
     */
    public long countByUserIdAndTimeRange(UUID userId, Instant startTime, Instant endTime) {
        return count("from TimelineTripEntity t where t.user.id = ?1 and " + TimelineOverlap.trips("?1", "?2", "?3"),
                userId, startTime, endTime);
    }

    public long countByUser(UUID userId) {
        return count("user.id = ?1", userId);
    }

    public void deleteByUserId(UUID userId) {
        delete("user.id = ?1", userId);
    }

    /**
     * Find lightweight trip segment boundaries for GPS path simplification.
     * Returns only timestamp and duration data, not full trip entities.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return list of trip segment boundaries ordered by timestamp
     */
    public List<TimelineSegmentBoundary> findTripSegmentBoundaries(UUID userId, Instant startTime, Instant endTime) {
        String query = """
                SELECT t.timestamp, t.tripDuration
                FROM TimelineTripEntity t
                WHERE t.user.id = ?1 AND %s
                ORDER BY t.timestamp
                """.formatted(TimelineOverlap.trips("?1", "?2", "?3"));

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createQuery(query)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getResultList();

        return results.stream()
                .map(row -> new TimelineSegmentBoundary(
                        TimestampUtils.getInstantSafe(row[0]),
                        (Long) row[1],
                        TimelineSegmentBoundary.SegmentType.TRIP
                ))
                .toList();
    }
}
