package org.github.tess1o.geopulse.streaming.repository;

import java.time.ZoneId;
import org.github.tess1o.geopulse.shared.time.PostgresZone;
import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.gps.service.simplification.TimelineSegmentBoundary;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;
import org.locationtech.jts.geom.Geometry;

import java.time.Instant;
import java.util.List;
import java.util.Optional;
import java.util.UUID;

/**
 * Repository for timeline stay persistence operations.
 */
@ApplicationScoped
public class TimelineStayRepository implements PanacheRepository<TimelineStayEntity> {

    /**
     * What may tell where the user was at a moment, among the stays of a range: those going on then, the last one before and
     * the first one after.
     */
    public List<TimelineStayEntity> findAround(UUID userId, Instant at, Instant from, Instant to) {
        String inRange = "from TimelineStayEntity s where s.user.id = ?1 and s.timestamp <= ?3 and timestampadd(second, s.stayDuration, s.timestamp) >= ?2";
        List<TimelineStayEntity> found = new java.util.ArrayList<>(find(inRange + " and s.timestamp >= " + TimelineOverlap.earliestStay("?1", "?4")
                + " and s.timestamp <= ?4 and timestampadd(second, s.stayDuration, s.timestamp) >= ?4 order by s.timestamp", userId, from, to, at).list());
        if (found.isEmpty()) {
            find(inRange + " and s.timestamp < ?4 order by s.timestamp desc", userId, from, to, at).firstResultOptional().ifPresent(found::add);
            find(inRange + " and s.timestamp > ?4 order by s.timestamp", userId, from, to, at).firstResultOptional().ifPresent(found::add);
        }
        return found;
    }

    /** The user's stays sharing some time with {@code from}..{@code to}. */
    public List<TimelineStayEntity> findOverlapping(UUID userId, Instant from, Instant to) {
        return find("from TimelineStayEntity s where s.user.id = ?1 and s.timestamp < ?3"
                        + " and s.timestamp >= " + TimelineOverlap.earliestStay("?1", "?2")
                        + " and timestampadd(second, s.stayDuration, s.timestamp) > ?2 order by s.timestamp",
                userId, from, to).list();
    }

    /**
     * Find timeline stays for a user within a date range.
     *
     * @param userId user ID
     * @param from   start date (inclusive)
     * @param to     end date (inclusive)
     * @return list of timeline stays ordered by timestamp
     */
    /**
     * The user's stays with a location overlapping {@code [from, toExclusive)}, oldest first, without entities: the
     * stays starting in it and the one already under way at {@code from}, however long ago it began.
     */
    public List<StayPlace> findStayPlacesOverlapping(UUID userId, Instant from, Instant toExclusive) {
        List<StayPlace> stays = new java.util.ArrayList<>(stayPlaces("""
                        s.user.id = :userId AND s.timestamp < :from AND s.location IS NOT NULL
                        ORDER BY s.timestamp DESC""", userId, from, null, 1));
        stays.removeIf(stay -> !stay.end().isAfter(from));
        stays.addAll(stayPlaces("""
                        s.user.id = :userId AND s.timestamp >= :from AND s.timestamp < :to AND s.location IS NOT NULL
                        ORDER BY s.timestamp""", userId, from, toExclusive, Integer.MAX_VALUE));
        return stays;
    }

    private List<StayPlace> stayPlaces(String where, UUID userId, Instant from, Instant to, int limit) {
        var query = getEntityManager().createQuery("""
                        SELECT s.timestamp, s.stayDuration, cast(st_y(s.location) as double), cast(st_x(s.location) as double),
                            s.locationName, f.id, g.id, coalesce(f.city, g.city)
                        FROM TimelineStayEntity s LEFT JOIN s.favoriteLocation f LEFT JOIN s.geocodingLocation g
                        WHERE\s""" + where, Object[].class)
                .setParameter("userId", userId)
                .setParameter("from", from)
                .setMaxResults(limit);
        if (to != null) {
            query.setParameter("to", to);
        }
        return query.getResultStream()
                .map(row -> new StayPlace((Instant) row[0], ((Number) row[1]).longValue(), ((Number) row[2]).doubleValue(),
                        ((Number) row[3]).doubleValue(), (String) row[4], (Long) row[5], (Long) row[6], (String) row[7]))
                .toList();
    }

    /** A stay as far as where and when: its place is a favorite, a geocoded location, or just its coordinates. */
    public record StayPlace(Instant start, long durationSeconds, double latitude, double longitude, String name,
                            Long favoriteId, Long geocodingId, String city) {
        public Instant end() {
            return start.plusSeconds(durationSeconds);
        }
    }

    public List<TimelineStayEntity> findByUserAndDateRange(UUID userId, Instant from, Instant to) {
        return find("user.id = ?1 and timestamp >= ?2 and timestamp <= ?3 order by timestamp",
                userId, from, to).list();
    }

    /**
     * Find the latest timeline stay for a user that started before the given timestamp.
     * Returns an Optional for better null handling.
     *
     * @param userId          user ID
     * @param beforeTimestamp find stays starting before this timestamp
     * @return Optional containing the most recent stay starting before the given timestamp
     */
    public Optional<TimelineStayEntity> findLatestByUserIdBeforeTimestamp(UUID userId, Instant beforeTimestamp) {
        return find("user.id = ?1 and timestamp < ?2 order by timestamp desc", userId, beforeTimestamp)
                .firstResultOptional();
    }

    /**
     * The latest stay before the timestamp that no active correction touches. Restarting at a corrected stay would
     * keep the source interval the correction was made on out of the regenerated part, so the fold could not apply
     * it again. Correction anchors, not projection rows, decide this.
     */
    public Optional<TimelineStayEntity> findLatestDetectionStayBefore(UUID userId, Instant beforeTimestamp) {
        return getEntityManager().createQuery("""
                        SELECT s FROM TimelineStayEntity s
                        WHERE s.user.id = :userId AND s.timestamp < :before
                          AND NOT EXISTS (SELECT 1 FROM TimelineEditEntity e
                                          WHERE e.user.id = :userId AND e.status = :status
                                            AND e.anchorStart < FUNCTION('TIMESTAMPADD', SECOND,
                                                                          s.stayDuration, s.timestamp)
                                            AND e.anchorEnd >= s.timestamp)
                        ORDER BY s.timestamp DESC
                        """, TimelineStayEntity.class)
                .setParameter("userId", userId)
                .setParameter("before", beforeTimestamp)
                .setParameter("status", org.github.tess1o.geopulse.streaming.edits.TimelineEditStatus.ACTIVE)
                .setMaxResults(1)
                .getResultStream()
                .findFirst();
    }

    /**
     * The first {@code limit} stays starting at or after the timestamp that no active correction touches: the stays
     * a partial detection can stop after, because they are what detection alone produced.
     */
    public List<TimelineStayEntity> findDetectionStaysFrom(UUID userId, Instant from, int limit) {
        return getEntityManager().createQuery("""
                        SELECT s FROM TimelineStayEntity s
                        WHERE s.user.id = :userId AND s.timestamp >= :from
                          AND NOT EXISTS (SELECT 1 FROM TimelineEditEntity e
                                          WHERE e.user.id = :userId AND e.status = :status
                                            AND e.anchorStart < FUNCTION('TIMESTAMPADD', SECOND,
                                                                          s.stayDuration, s.timestamp)
                                            AND e.anchorEnd >= s.timestamp)
                        ORDER BY s.timestamp
                        """, TimelineStayEntity.class)
                .setParameter("userId", userId)
                .setParameter("from", from)
                .setParameter("status", org.github.tess1o.geopulse.streaming.edits.TimelineEditStatus.ACTIVE)
                .setMaxResults(limit)
                .getResultList();
    }

    public Optional<TimelineStayEntity> findLatestByUserIdAtOrBeforeTimestamp(UUID userId, Instant timestamp) {
        return find("user.id = ?1 and timestamp <= ?2 order by timestamp desc", userId, timestamp)
                .firstResultOptional();
    }

    /** Latest stay starting at or before the timestamp, with its favorite and geocoding place loaded. */
    public Optional<TimelineStayEntity> findLatestWithPlaceAtOrBefore(UUID userId, Instant timestamp) {
        return getEntityManager().createQuery("""
                        SELECT s FROM TimelineStayEntity s
                        LEFT JOIN FETCH s.favoriteLocation
                        LEFT JOIN FETCH s.geocodingLocation
                        WHERE s.user.id = ?1 AND s.timestamp <= ?2
                        ORDER BY s.timestamp DESC
                        """, TimelineStayEntity.class)
                .setParameter(1, userId)
                .setParameter(2, timestamp)
                .setMaxResults(1)
                .getResultStream()
                .findFirst();
    }

    /** {@code [stay count, distinct place names]} for stays starting in {@code [from, to)}. */
    public long[] countStaysAndPlacesStartedBetween(UUID userId, Instant from, Instant to) {
        Object[] row = getEntityManager().createQuery("""
                        SELECT COUNT(s), COUNT(DISTINCT s.locationName) FROM TimelineStayEntity s
                        WHERE s.user.id = ?1 AND s.timestamp >= ?2 AND s.timestamp < ?3
                        """, Object[].class)
                .setParameter(1, userId)
                .setParameter(2, from)
                .setParameter(3, to)
                .getSingleResult();
        return new long[]{((Number) row[0]).longValue(), ((Number) row[1]).longValue()};
    }

    public Optional<TimelineStayEntity> findEarliestByUserIdAtOrAfterTimestamp(UUID userId, Instant timestamp) {
        return find("user.id = ?1 and timestamp >= ?2 order by timestamp asc", userId, timestamp)
                .firstResultOptional();
    }

    /**
     * Find timeline stays for a user within a time range, including boundary expansion.
     * Includes stays that start before the range but extend into it.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return list of stays that overlap with the time range, ordered by timestamp
     */
    public List<TimelineStayEntity> findByUserIdAndTimeRangeWithExpansion(UUID userId, Instant startTime, Instant endTime) {
        // Find stays that either:
        // 1. Start within the requested range, OR
        // 2. Start before the range but extend into it (boundary expansion)
        // Use LEFT JOIN FETCH to eagerly load favoriteLocation and geocodingLocation for city/country data
        String query = """
                SELECT DISTINCT s FROM TimelineStayEntity s
                LEFT JOIN FETCH s.favoriteLocation
                LEFT JOIN FETCH s.geocodingLocation
                WHERE s.user.id = ?1 AND %s
                ORDER BY s.timestamp
                """.formatted(TimelineOverlap.stays("?1", "?2", "?3"));
        return getEntityManager().createQuery(query, TimelineStayEntity.class)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getResultList();
    }

    // Place Details Feature - Paginated queries for specific locations

    /**
     * Find all stays for a specific favorite location with pagination and sorting.
     *
     * @param favoriteId ID of the favorite location
     * @param userId     user ID
     * @param page       zero-based page number
     * @param pageSize   number of items per page
     * @param sortBy     field to sort by (default: "timestamp")
     * @param ascending  sort direction (true for ascending, false for descending)
     * @return list of timeline stays for the page
     */
    public List<TimelineStayEntity> findByFavoriteLocationIdPaginated(
            Long favoriteId, UUID userId, int page, int pageSize, String sortBy, boolean ascending) {
        String orderClause = sortBy + (ascending ? " asc" : " desc");
        return find("favoriteLocation.id = ?1 and user.id = ?2 order by " + orderClause,
                favoriteId, userId)
                .page(page, pageSize)
                .list();
    }

    /**
     * Find all stays for a specific geocoding location with pagination and sorting.
     *
     * @param geocodingId ID of the geocoding location
     * @param userId      user ID
     * @param page        zero-based page number
     * @param pageSize    number of items per page
     * @param sortBy      field to sort by (default: "timestamp")
     * @param ascending   sort direction (true for ascending, false for descending)
     * @return list of timeline stays for the page
     */
    public List<TimelineStayEntity> findByGeocodingLocationIdPaginated(
            Long geocodingId, UUID userId, int page, int pageSize, String sortBy, boolean ascending) {
        String orderClause = sortBy + (ascending ? " asc" : " desc");
        return find("geocodingLocation.id = ?1 and user.id = ?2 order by " + orderClause,
                geocodingId, userId)
                .page(page, pageSize)
                .list();
    }

    /**
     * Find all stays for a specific favorite location with sorting (no pagination).
     *
     * @param favoriteId ID of the favorite location
     * @param userId     user ID
     * @param sortBy     field to sort by (default: "timestamp")
     * @param ascending  sort direction (true for ascending, false for descending)
     * @return list of all timeline stays
     */
    public List<TimelineStayEntity> findByFavoriteLocationId(
            Long favoriteId, UUID userId, String sortBy, boolean ascending) {
        String orderClause = sortBy + (ascending ? " asc" : " desc");
        return find("favoriteLocation.id = ?1 and user.id = ?2 order by " + orderClause,
                favoriteId, userId).list();
    }

    /**
     * Find all stays for a specific geocoding location with sorting (no pagination).
     *
     * @param geocodingId ID of the geocoding location
     * @param userId      user ID
     * @param sortBy      field to sort by (default: "timestamp")
     * @param ascending   sort direction (true for ascending, false for descending)
     * @return list of all timeline stays
     */
    public List<TimelineStayEntity> findByGeocodingLocationId(
            Long geocodingId, UUID userId, String sortBy, boolean ascending) {
        String orderClause = sortBy + (ascending ? " asc" : " desc");
        return find("geocodingLocation.id = ?1 and user.id = ?2 order by " + orderClause,
                geocodingId, userId).list();
    }

    /**
     * Count total stays for a specific favorite location.
     *
     * @param favoriteId ID of the favorite location
     * @param userId     user ID
     * @return total count of stays
     */
    public long countByFavoriteLocationId(Long favoriteId, UUID userId) {
        return count("favoriteLocation.id = ?1 and user.id = ?2", favoriteId, userId);
    }

    /**
     * Count total stays for a specific geocoding location.
     *
     * @param geocodingId ID of the geocoding location
     * @param userId      user ID
     * @return total count of stays
     */
    public long countByGeocodingLocationId(Long geocodingId, UUID userId) {
        return count("geocodingLocation.id = ?1 and user.id = ?2", geocodingId, userId);
    }

    /**
     * Get min/max stay window for all stays within a radius from target geometry.
     * Uses geography distance so radius is interpreted in meters.
     *
     * @param userId user ID
     * @param targetGeometry point or polygon geometry to measure proximity against
     * @param radiusMeters search radius in meters
     * @return [minVisitStart, maxVisitEnd, stayCount]
     */
    public Object[] getVisitWindowNearGeometry(UUID userId, Geometry targetGeometry, double radiusMeters) {
        String sql = """
                SELECT MIN(s.timestamp) AS min_visit_start,
                       MAX(s.timestamp + (s.stay_duration * INTERVAL '1 second')) AS max_visit_end,
                       COUNT(s.id) AS stay_count
                FROM timeline_stays s
                WHERE s.user_id = :userId
                  AND s.location IS NOT NULL
                  AND ST_DWithin(
                    s.location::geography,
                    (:targetGeometry)::geography,
                    :radiusMeters
                  )
                """;

        return (Object[]) getEntityManager().createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("targetGeometry", targetGeometry)
                .setParameter("radiusMeters", radiusMeters)
                .getSingleResult();
    }

    /**
     * Find stays near a point, also including stays inside favorite areas that
     * contain the point. The final column contains the matching area id, when
     * applicable. A stay may occur more than once when favorite areas overlap.
     *
     * Row shape:
     * [id, timestamp, duration, locationName, latitude, longitude,
     *  favoriteId, geocodingId, distanceMeters, matchedAreaId]
     */
    public List<Object[]> findLocationLookupStays(UUID userId,
                                                    Geometry targetPoint,
                                                    double radiusMeters,
                                                    double areaBoundaryToleranceMeters) {
        String sql = """
                SELECT s.id,
                       s.timestamp,
                       s.stay_duration,
                       s.location_name,
                       ST_Y(s.location) AS latitude,
                       ST_X(s.location) AS longitude,
                       s.favorite_id,
                       s.geocoding_id,
                       ST_Distance(s.location::geography, (:targetPoint)::geography) AS distance_meters,
                       area.id AS matched_area_id
                FROM timeline_stays s
                LEFT JOIN favorite_locations area
                  ON area.user_id = :userId
                 AND area.type = 'AREA'
                 AND (area.valid_from IS NULL OR area.valid_from <= s.timestamp)
                 AND (area.valid_until IS NULL OR s.timestamp < area.valid_until)
                 AND (
                       ST_Covers(area.geometry, s.location)
                       OR ST_DWithin(
                           ST_Boundary(area.geometry)::geography,
                           s.location::geography,
                           :areaBoundaryToleranceMeters
                       )
                     )
                WHERE s.user_id = :userId
                  AND (
                       ST_DWithin(
                           s.location::geography,
                           (:targetPoint)::geography,
                           :radiusMeters
                       )
                       OR (
                           area.id IS NOT NULL
                           AND (
                               ST_Covers(area.geometry, (:targetPoint)::geometry)
                               OR ST_DWithin(
                                   ST_Boundary(area.geometry)::geography,
                                   (:targetPoint)::geography,
                                   :areaBoundaryToleranceMeters
                               )
                           )
                       )
                  )
                ORDER BY distance_meters ASC, s.timestamp DESC
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("targetPoint", targetPoint)
                .setParameter("radiusMeters", radiusMeters)
                .setParameter("areaBoundaryToleranceMeters", areaBoundaryToleranceMeters)
                .getResultList();
        return results;
    }

    /**
     * Find the nearest recorded stays for the fallback state of a location
     * lookup. Geography KNN bounds an indexed radius search; the final order uses
     * the same spheroid distance in meters as the displayed distance.
     *
     * Row shape:
     * [id, timestamp, duration, locationName, latitude, longitude,
     *  favoriteId, geocodingId, distanceMeters]
     */
    public List<Object[]> findNearestLocationLookupStays(UUID userId, Geometry targetPoint, int limit) {
        // Any limit stays give an upper bound for the true nearest limit stays. Recheck that entire radius
        // because geography KNN uses a sphere, while ST_Distance uses the WGS84 ellipsoid.
        // Pad its rounded distance by a micrometer to keep boundary stays in ST_DWithin.
        String sql = """
                WITH nearest_distances AS MATERIALIZED (
                    SELECT ST_Distance(s.location::geography, (:targetPoint)::geography) AS distance_meters
                    FROM timeline_stays s
                    WHERE s.user_id = :userId
                    ORDER BY s.location::geography <-> (:targetPoint)::geography
                    LIMIT :limit
                )
                SELECT s.id,
                       s.timestamp,
                       s.stay_duration,
                       s.location_name,
                       ST_Y(s.location) AS latitude,
                       ST_X(s.location) AS longitude,
                       s.favorite_id,
                       s.geocoding_id,
                       ST_Distance(s.location::geography, (:targetPoint)::geography) AS distance_meters
                FROM timeline_stays s
                WHERE s.user_id = :userId
                  AND ST_DWithin(
                    s.location::geography,
                    (:targetPoint)::geography,
                    (SELECT MAX(distance_meters) + 0.000001 FROM nearest_distances)
                  )
                ORDER BY distance_meters
                LIMIT :limit
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("targetPoint", targetPoint)
                .setParameter("limit", limit)
                .getResultList();
        return results;
    }

    /**
     * Get aggregate statistics for stays at a specific favorite location.
     *
     * @param favoriteId ID of the favorite location
     * @param userId     user ID
     * @return array containing [totalDuration, avgDuration, minDuration, maxDuration, firstVisit, lastVisit]
     */
    public Object[] getStatisticsByFavoriteLocationId(Long favoriteId, UUID userId) {
        String query = """
                SELECT SUM(s.stayDuration), AVG(s.stayDuration), MIN(s.stayDuration),
                       MAX(s.stayDuration), MIN(s.timestamp), MAX(s.timestamp)
                FROM TimelineStayEntity s
                WHERE s.favoriteLocation.id = ?1 AND s.user.id = ?2
                """;
        return (Object[]) getEntityManager().createQuery(query)
                .setParameter(1, favoriteId)
                .setParameter(2, userId)
                .getSingleResult();
    }

    /**
     * Get aggregate statistics for stays at a specific geocoding location.
     *
     * @param geocodingId ID of the geocoding location
     * @param userId      user ID
     * @return array containing [totalDuration, avgDuration, minDuration, maxDuration, firstVisit, lastVisit]
     */
    public Object[] getStatisticsByGeocodingLocationId(Long geocodingId, UUID userId) {
        String query = """
                SELECT SUM(s.stayDuration), AVG(s.stayDuration), MIN(s.stayDuration),
                       MAX(s.stayDuration), MIN(s.timestamp), MAX(s.timestamp)
                FROM TimelineStayEntity s
                WHERE s.geocodingLocation.id = ?1 AND s.user.id = ?2
                """;
        return (Object[]) getEntityManager().createQuery(query)
                .setParameter(1, geocodingId)
                .setParameter(2, userId)
                .getSingleResult();
    }

    /**
     * Get time-based visit counts for a specific favorite location.
     *
     * @param favoriteId ID of the favorite location
     * @param userId     user ID
     * @return array containing [visitsThisWeek, visitsThisMonth, visitsThisYear]
     */
    public Object[] getVisitCountsByFavoriteLocationId(Long favoriteId, UUID userId) {
        Instant now = Instant.now();
        Instant weekAgo = now.minus(7, java.time.temporal.ChronoUnit.DAYS);
        Instant monthAgo = now.minus(30, java.time.temporal.ChronoUnit.DAYS);
        Instant yearAgo = now.minus(365, java.time.temporal.ChronoUnit.DAYS);

        long visitsThisWeek = count("favoriteLocation.id = ?1 and user.id = ?2 and timestamp >= ?3",
                favoriteId, userId, weekAgo);
        long visitsThisMonth = count("favoriteLocation.id = ?1 and user.id = ?2 and timestamp >= ?3",
                favoriteId, userId, monthAgo);
        long visitsThisYear = count("favoriteLocation.id = ?1 and user.id = ?2 and timestamp >= ?3",
                favoriteId, userId, yearAgo);

        return new Object[]{visitsThisWeek, visitsThisMonth, visitsThisYear};
    }

    /**
     * Get time-based visit counts for a specific geocoding location.
     *
     * @param geocodingId ID of the geocoding location
     * @param userId      user ID
     * @return array containing [visitsThisWeek, visitsThisMonth, visitsThisYear]
     */
    public Object[] getVisitCountsByGeocodingLocationId(Long geocodingId, UUID userId) {
        Instant now = Instant.now();
        Instant weekAgo = now.minus(7, java.time.temporal.ChronoUnit.DAYS);
        Instant monthAgo = now.minus(30, java.time.temporal.ChronoUnit.DAYS);
        Instant yearAgo = now.minus(365, java.time.temporal.ChronoUnit.DAYS);

        long visitsThisWeek = count("geocodingLocation.id = ?1 and user.id = ?2 and timestamp >= ?3",
                geocodingId, userId, weekAgo);
        long visitsThisMonth = count("geocodingLocation.id = ?1 and user.id = ?2 and timestamp >= ?3",
                geocodingId, userId, monthAgo);
        long visitsThisYear = count("geocodingLocation.id = ?1 and user.id = ?2 and timestamp >= ?3",
                geocodingId, userId, yearAgo);

        return new Object[]{visitsThisWeek, visitsThisMonth, visitsThisYear};
    }

    /**
     * Get visit pattern facts for stays at a specific favorite location.
     *
     * @param favoriteId ID of the favorite location
     * @param userId     user ID
     * @param timezone   user timezone for local day/time calculations
     * @return [dayOfWeek, dayVisitCount, arrivalPeriod, periodVisitCount, averageDaysBetweenVisits]
     */
    public Object[] getVisitPatternsByFavoriteLocationId(Long favoriteId, UUID userId, String timezone) {
        return getVisitPatternsByPlaceColumn("favorite_id", favoriteId, userId, timezone);
    }

    /**
     * Get visit pattern facts for stays at a specific geocoding location.
     *
     * @param geocodingId ID of the geocoding location
     * @param userId      user ID
     * @param timezone    user timezone for local day/time calculations
     * @return [dayOfWeek, dayVisitCount, arrivalPeriod, periodVisitCount, averageDaysBetweenVisits]
     */
    public Object[] getVisitPatternsByGeocodingLocationId(Long geocodingId, UUID userId, String timezone) {
        return getVisitPatternsByPlaceColumn("geocoding_id", geocodingId, userId, timezone);
    }

    private Object[] getVisitPatternsByPlaceColumn(String placeColumn, Long placeId, UUID userId, String timezone) {
        String sql = """
                WITH base AS (
                    SELECT s.timestamp
                    FROM timeline_stays s
                    WHERE s.user_id = :userId
                      AND s.%s = :placeId
                ),
                day_counts AS (
                    SELECT EXTRACT(ISODOW FROM timestamp AT TIME ZONE :timezone)::int AS day_of_week,
                           COUNT(*) AS visit_count
                    FROM base
                    GROUP BY day_of_week
                    ORDER BY visit_count DESC, day_of_week ASC
                    LIMIT 1
                ),
                arrival_counts AS (
                    SELECT arrival_period,
                           COUNT(*) AS visit_count
                    FROM (
                        SELECT CASE
                            WHEN local_hour >= 5 AND local_hour < 12 THEN 'Morning'
                            WHEN local_hour >= 12 AND local_hour < 17 THEN 'Afternoon'
                            WHEN local_hour >= 17 AND local_hour < 22 THEN 'Evening'
                            ELSE 'Night'
                        END AS arrival_period
                        FROM (
                            SELECT EXTRACT(HOUR FROM timestamp AT TIME ZONE :timezone)::int AS local_hour
                            FROM base
                        ) local_hours
                    ) periods
                    GROUP BY arrival_period
                    ORDER BY visit_count DESC,
                             CASE arrival_period
                                 WHEN 'Morning' THEN 1
                                 WHEN 'Afternoon' THEN 2
                                 WHEN 'Evening' THEN 3
                                 ELSE 4
                             END ASC
                    LIMIT 1
                ),
                visit_gaps AS (
                    SELECT EXTRACT(EPOCH FROM (
                               timestamp - LAG(timestamp) OVER (ORDER BY timestamp)
                           )) / 86400.0 AS gap_days
                    FROM base
                ),
                cadence AS (
                    SELECT AVG(gap_days) AS average_days_between_visits
                    FROM visit_gaps
                    WHERE gap_days IS NOT NULL
                )
                SELECT day_counts.day_of_week,
                       day_counts.visit_count,
                       arrival_counts.arrival_period,
                       arrival_counts.visit_count,
                       cadence.average_days_between_visits
                FROM day_counts
                CROSS JOIN arrival_counts
                CROSS JOIN cadence
                """.formatted(placeColumn);

        return (Object[]) getEntityManager().createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("placeId", placeId)
                .setParameter("timezone", PostgresZone.of(ZoneId.of(timezone)))
                .getSingleResult();
    }

    /**
     * Count timeline stays for a user within a time range (including boundary expansion).
     * Used for checking dataset size before loading full data.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return count of stays that overlap with the time range
     */
    public long countByUserIdAndTimeRange(UUID userId, Instant startTime, Instant endTime) {
        return count("from TimelineStayEntity s where s.user.id = ?1 and " + TimelineOverlap.stays("?1", "?2", "?3"),
                userId, startTime, endTime);
    }

    public long countByUser(UUID userId) {
        return count("user.id = ?1", userId);
    }

    public void deleteByUserId(UUID userId) {
        delete("user.id = ?1", userId);
    }

    /**
     * Find lightweight stay segment boundaries for GPS path simplification.
     * Returns only timestamp and duration data, not full stay entities.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return list of stay segment boundaries ordered by timestamp
     */
    public List<TimelineSegmentBoundary> findStaySegmentBoundaries(UUID userId, Instant startTime, Instant endTime) {
        String query = """
                SELECT s.timestamp, s.stayDuration
                FROM TimelineStayEntity s
                WHERE s.user.id = ?1 AND %s
                ORDER BY s.timestamp
                """.formatted(TimelineOverlap.stays("?1", "?2", "?3"));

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
                        TimelineSegmentBoundary.SegmentType.STAY
                ))
                .toList();
    }
}
