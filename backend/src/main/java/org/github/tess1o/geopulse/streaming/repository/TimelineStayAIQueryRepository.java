package org.github.tess1o.geopulse.streaming.repository;

import org.github.tess1o.geopulse.shared.time.PostgresZone;
import java.time.ZoneId;
import io.quarkus.hibernate.orm.panache.PanacheRepository;
import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.ai.model.AIStayStatsDTO;
import org.github.tess1o.geopulse.ai.model.AITimelineStayDTO;
import org.github.tess1o.geopulse.ai.model.StayGroupBy;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

/**
 * Timeline stay queries for the AI assistant: stays enriched with city/country, and stay statistics grouped by
 * place, city, country or period.
 */
@ApplicationScoped
public class TimelineStayAIQueryRepository implements PanacheRepository<TimelineStayEntity> {

    /**
     * Find AI-optimized timeline stays with city/country information for a user within a time range.
     * Uses SQL joins to fetch city and country from favorites or geocoding tables.
     * Manual mapping approach for better control.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @return list of AI timeline stays with enriched location data, ordered by timestamp
     */
    public List<AITimelineStayDTO> findAITimelineStaysWithLocationData(UUID userId, Instant startTime, Instant endTime) {
        String query = """
                SELECT s.timestamp, s.locationName, s.stayDuration, 
                       COALESCE(f.city, g.city) as city,
                       COALESCE(f.country, g.country) as country,
                       s.id
                FROM TimelineStayEntity s
                LEFT JOIN s.favoriteLocation f
                LEFT JOIN s.geocodingLocation g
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
                .map(row -> {
                    AITimelineStayDTO dto = new AITimelineStayDTO();
                    dto.setTimestamp(TimestampUtils.getInstantSafe(row[0]));
                    dto.setLocationName((String) row[1]);
                    dto.setStayDurationSeconds((Long) row[2]);
                    dto.setCity((String) row[3]);
                    dto.setCountry((String) row[4]);
                    dto.setId((Long) row[5]);
                    return dto;
                })
                .toList();
    }

    /**
     * Get aggregated stay statistics grouped by the specified criteria.
     *
     * @param userId    user ID
     * @param startTime start of time range
     * @param endTime   end of time range
     * @param zone      time zone of the days, weeks and months
     * @param groupBy   how to group the statistics
     * @return list of stay statistics ordered by count descending
     */
    public List<AIStayStatsDTO> findStayStatistics(UUID userId, Instant startTime, Instant endTime, ZoneId zone,
                                                   StayGroupBy groupBy) {
        return switch (groupBy) {
            case LOCATION_NAME -> findStayStatsByLocationName(userId, startTime, endTime);
            case CITY -> findStayStatsByCity(userId, startTime, endTime);
            case COUNTRY -> findStayStatsByCountry(userId, startTime, endTime);
            case DAY -> findStayStatsByPeriod(userId, startTime, endTime, zone, "day", "YYYY-MM-DD");
            case WEEK -> findStayStatsByPeriod(userId, startTime, endTime, zone, "week", "IYYY\"-W\"IW");
            case MONTH -> findStayStatsByPeriod(userId, startTime, endTime, zone, "month", "YYYY-MM");
        };
    }

    private List<AIStayStatsDTO> findStayStatsByLocationName(UUID userId, Instant startTime, Instant endTime) {
        String sql = """
                SELECT s.location_name as groupKey,
                       'locationName' as groupType,
                       COUNT(*) as stayCount,
                       SUM(s.stay_duration) as totalDurationSeconds,
                       AVG(s.stay_duration) as avgDurationSeconds,
                       MIN(s.stay_duration) as minDurationSeconds,
                       MAX(s.stay_duration) as maxDurationSeconds,
                       COUNT(DISTINCT COALESCE(f.city, g.city)) as uniqueCityCount,
                       1 as uniqueLocationCount,
                       COUNT(DISTINCT COALESCE(f.country, g.country)) as uniqueCountryCount,
                       MIN(s.timestamp) as firstStayStart,
                       s.location_name as dominantLocation
                FROM timeline_stays s
                LEFT JOIN favorite_locations f ON s.favorite_id = f.id
                LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                WHERE s.user_id = ? AND s.timestamp >= ? AND s.timestamp <= ?
                  AND s.location_name IS NOT NULL
                GROUP BY s.location_name
                ORDER BY stayCount DESC, totalDurationSeconds DESC
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .getResultList();

        return results.stream()
                .map(row -> AIStayStatsDTO.builder()
                        .groupKey((String) row[0])
                        .groupType((String) row[1])
                        .stayCount(((Number) row[2]).longValue())
                        .totalDurationSeconds(((Number) row[3]).longValue())
                        .avgDurationSeconds(((Number) row[4]).doubleValue())
                        .minDurationSeconds(((Number) row[5]).longValue())
                        .maxDurationSeconds(((Number) row[6]).longValue())
                        .uniqueCityCount(((Number) row[7]).longValue())
                        .uniqueLocationCount(((Number) row[8]).longValue())
                        .uniqueCountryCount(((Number) row[9]).longValue())
                        .firstStayStart(TimestampUtils.getInstantSafe(row[10]))
                        .dominantLocation((String) row[11])
                        .build())
                .toList();
    }

    private List<AIStayStatsDTO> findStayStatsByCity(UUID userId, Instant startTime, Instant endTime) {
        String sql = """
                WITH city_groups AS (
                    SELECT COALESCE(f.city, g.city) as city_key,
                           s.user_id,
                           COUNT(*) as stayCount,
                           SUM(s.stay_duration) as totalDurationSeconds,
                           AVG(s.stay_duration) as avgDurationSeconds,
                           MIN(s.stay_duration) as minDurationSeconds,
                           MAX(s.stay_duration) as maxDurationSeconds,
                           1 as uniqueCityCount,
                           COUNT(DISTINCT s.location_name) as uniqueLocationCount,
                           COUNT(DISTINCT COALESCE(f.country, g.country)) as uniqueCountryCount,
                           MIN(s.timestamp) as firstStayStart
                    FROM timeline_stays s
                    LEFT JOIN favorite_locations f ON s.favorite_id = f.id
                    LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                    WHERE s.user_id = ? AND s.timestamp >= ? AND s.timestamp <= ?
                      AND COALESCE(f.city, g.city) IS NOT NULL
                    GROUP BY COALESCE(f.city, g.city), s.user_id
                ),
                dominant_locations AS (
                    SELECT COALESCE(f.city, g.city) as city_key,
                           s.location_name,
                           SUM(s.stay_duration) as total_duration,
                           ROW_NUMBER() OVER (PARTITION BY COALESCE(f.city, g.city) ORDER BY SUM(s.stay_duration) DESC) as rn
                    FROM timeline_stays s
                    LEFT JOIN favorite_locations f ON s.favorite_id = f.id
                    LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                    WHERE s.user_id = ? AND s.timestamp >= ? AND s.timestamp <= ?
                      AND COALESCE(f.city, g.city) IS NOT NULL
                    GROUP BY COALESCE(f.city, g.city), s.location_name
                )
                SELECT cg.city_key as groupKey,
                       'city' as groupType,
                       cg.stayCount,
                       cg.totalDurationSeconds,
                       cg.avgDurationSeconds,
                       cg.minDurationSeconds,
                       cg.maxDurationSeconds,
                       cg.uniqueCityCount,
                       cg.uniqueLocationCount,
                       cg.uniqueCountryCount,
                       cg.firstStayStart,
                       dl.location_name as dominantLocation
                FROM city_groups cg
                LEFT JOIN dominant_locations dl ON cg.city_key = dl.city_key AND dl.rn = 1
                ORDER BY cg.stayCount DESC, cg.totalDurationSeconds DESC
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .setParameter(4, userId)
                .setParameter(5, startTime)
                .setParameter(6, endTime)
                .getResultList();

        return results.stream()
                .map(row -> AIStayStatsDTO.builder()
                        .groupKey((String) row[0])
                        .groupType((String) row[1])
                        .stayCount(((Number) row[2]).longValue())
                        .totalDurationSeconds(((Number) row[3]).longValue())
                        .avgDurationSeconds(((Number) row[4]).doubleValue())
                        .minDurationSeconds(((Number) row[5]).longValue())
                        .maxDurationSeconds(((Number) row[6]).longValue())
                        .uniqueCityCount(((Number) row[7]).longValue())
                        .uniqueLocationCount(((Number) row[8]).longValue())
                        .uniqueCountryCount(((Number) row[9]).longValue())
                        .firstStayStart(TimestampUtils.getInstantSafe(row[10]))
                        .dominantLocation((String) row[11])
                        .build())
                .toList();
    }

    private List<AIStayStatsDTO> findStayStatsByCountry(UUID userId, Instant startTime, Instant endTime) {
        String sql = """
                WITH country_groups AS (
                    SELECT COALESCE(f.country, g.country) as country_key,
                           s.user_id,
                           COUNT(*) as stayCount,
                           SUM(s.stay_duration) as totalDurationSeconds,
                           AVG(s.stay_duration) as avgDurationSeconds,
                           MIN(s.stay_duration) as minDurationSeconds,
                           MAX(s.stay_duration) as maxDurationSeconds,
                           COUNT(DISTINCT COALESCE(f.city, g.city)) as uniqueCityCount,
                           COUNT(DISTINCT s.location_name) as uniqueLocationCount,
                           1 as uniqueCountryCount,
                           MIN(s.timestamp) as firstStayStart
                    FROM timeline_stays s
                    LEFT JOIN favorite_locations f ON s.favorite_id = f.id
                    LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                    WHERE s.user_id = ? AND s.timestamp >= ? AND s.timestamp <= ?
                      AND COALESCE(f.country, g.country) IS NOT NULL
                    GROUP BY COALESCE(f.country, g.country), s.user_id
                ),
                dominant_locations AS (
                    SELECT COALESCE(f.country, g.country) as country_key,
                           s.location_name,
                           SUM(s.stay_duration) as total_duration,
                           ROW_NUMBER() OVER (PARTITION BY COALESCE(f.country, g.country) ORDER BY SUM(s.stay_duration) DESC) as rn
                    FROM timeline_stays s
                    LEFT JOIN favorite_locations f ON s.favorite_id = f.id
                    LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                    WHERE s.user_id = ? AND s.timestamp >= ? AND s.timestamp <= ?
                      AND COALESCE(f.country, g.country) IS NOT NULL
                    GROUP BY COALESCE(f.country, g.country), s.location_name
                )
                SELECT cg.country_key as groupKey,
                       'country' as groupType,
                       cg.stayCount,
                       cg.totalDurationSeconds,
                       cg.avgDurationSeconds,
                       cg.minDurationSeconds,
                       cg.maxDurationSeconds,
                       cg.uniqueCityCount,
                       cg.uniqueLocationCount,
                       cg.uniqueCountryCount,
                       cg.firstStayStart,
                       dl.location_name as dominantLocation
                FROM country_groups cg
                LEFT JOIN dominant_locations dl ON cg.country_key = dl.country_key AND dl.rn = 1
                ORDER BY cg.stayCount DESC, cg.totalDurationSeconds DESC
                """;

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter(1, userId)
                .setParameter(2, startTime)
                .setParameter(3, endTime)
                .setParameter(4, userId)
                .setParameter(5, startTime)
                .setParameter(6, endTime)
                .getResultList();

        return results.stream()
                .map(row -> AIStayStatsDTO.builder()
                        .groupKey((String) row[0])
                        .groupType((String) row[1])
                        .stayCount(((Number) row[2]).longValue())
                        .totalDurationSeconds(((Number) row[3]).longValue())
                        .avgDurationSeconds(((Number) row[4]).doubleValue())
                        .minDurationSeconds(((Number) row[5]).longValue())
                        .maxDurationSeconds(((Number) row[6]).longValue())
                        .uniqueCityCount(((Number) row[7]).longValue())
                        .uniqueLocationCount(((Number) row[8]).longValue())
                        .uniqueCountryCount(((Number) row[9]).longValue())
                        .firstStayStart(TimestampUtils.getInstantSafe(row[10]))
                        .dominantLocation((String) row[11])
                        .build())
                .toList();
    }

    /** Days, weeks and months are those of {@code zone}. */
    private List<AIStayStatsDTO> findStayStatsByPeriod(UUID userId, Instant startTime, Instant endTime, ZoneId zone,
                                                       String groupType, String format) {
        String sql = """
                WITH stays AS (
                    SELECT to_char(s.timestamp AT TIME ZONE :zone, '%s') as period, s.timestamp, s.stay_duration, s.location_name,
                           COALESCE(f.city, g.city) as city, COALESCE(f.country, g.country) as country
                    FROM timeline_stays s
                    LEFT JOIN favorite_locations f ON s.favorite_id = f.id
                    LEFT JOIN reverse_geocoding_location g ON s.geocoding_id = g.id
                    WHERE s.user_id = :userId AND s.timestamp >= :start AND s.timestamp <= :end
                ),
                dominant_locations AS (
                    SELECT DISTINCT ON (period) period, location_name
                    FROM stays
                    GROUP BY period, location_name
                    ORDER BY period, SUM(stay_duration) DESC, location_name
                )
                SELECT s.period,
                       COUNT(*),
                       SUM(s.stay_duration),
                       AVG(s.stay_duration),
                       MIN(s.stay_duration),
                       MAX(s.stay_duration),
                       COUNT(DISTINCT s.city),
                       COUNT(DISTINCT s.location_name),
                       COUNT(DISTINCT s.country),
                       MIN(s.timestamp),
                       MIN(d.location_name)
                FROM stays s
                JOIN dominant_locations d ON d.period = s.period
                GROUP BY s.period
                ORDER BY s.period DESC
                """.formatted(format);

        @SuppressWarnings("unchecked")
        List<Object[]> results = getEntityManager().createNativeQuery(sql)
                .setParameter("userId", userId)
                .setParameter("start", startTime)
                .setParameter("end", endTime)
                .setParameter("zone", PostgresZone.of(zone))
                .getResultList();

        return results.stream()
                .map(row -> AIStayStatsDTO.builder()
                        .groupKey((String) row[0])
                        .groupType(groupType)
                        .stayCount(((Number) row[1]).longValue())
                        .totalDurationSeconds(((Number) row[2]).longValue())
                        .avgDurationSeconds(((Number) row[3]).doubleValue())
                        .minDurationSeconds(((Number) row[4]).longValue())
                        .maxDurationSeconds(((Number) row[5]).longValue())
                        .uniqueCityCount(((Number) row[6]).longValue())
                        .uniqueLocationCount(((Number) row[7]).longValue())
                        .uniqueCountryCount(((Number) row[8]).longValue())
                        .firstStayStart(TimestampUtils.getInstantSafe(row[9]))
                        .dominantLocation((String) row[10])
                        .build())
                .toList();
    }
}
