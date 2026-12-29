package org.github.tess1o.geopulse.memories.repository;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.persistence.EntityManager;
import jakarta.persistence.Query;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;

import java.sql.Timestamp;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/**
 * The statements Memories reads its sources with, each one SQL statement however many years and events it covers.
 * Rows are projections, never entities, and nothing reads trip paths or GPS points.
 */
@ApplicationScoped
public class MemorySourceRepository {

    private final EntityManager em;

    public MemorySourceRepository(EntityManager em) {
        this.em = em;
    }

    /** A half-open time range. */
    public record Range(Instant from, Instant to) {
    }

    /**
     * @param name         the user's own visit name, else the favorite's or the geocoded location's name
     * @param personalName whether the user chose that name: a visit name, a favorite, or a geocoded location they
     *                     edited
     */
    public record Stay(long id, Instant start, long durationSeconds, double latitude, double longitude, String name,
                       Long favoriteId, UUID historyId, Long geocodingId, String city, String country,
                       boolean personalName) {
        public Instant end() {
            return start.plusSeconds(durationSeconds);
        }

        public StayPlace place() {
            return new StayPlace(start, durationSeconds, latitude, longitude, name, favoriteId, geocodingId, city);
        }
    }

    public record Trip(long id, Instant start, long durationSeconds, long distanceMeters, String movementType,
                       double startLatitude, double startLongitude, double endLatitude, double endLongitude) {
        public Instant end() {
            return start.plusSeconds(durationSeconds);
        }
    }

    public record Note(long id, String title, String snippet, Instant time, Double latitude, Double longitude) {
    }

    /** A timeline label or a named trip of the Trips feature. */
    public record Named(long id, String name, Instant start, Instant end, Long labelId) {
    }

    /** The first stay in a country, or in a city of a country when {@code city} is set. */
    public record First(String country, String city, long stayId, Instant start, double latitude, double longitude) {
    }

    /** Visit totals of one place: a favorite version or a geocoded location. */
    public record Visited(boolean favorite, long placeId, String name, String city, String country, UUID historyId,
                          int visitDays, long totalSeconds, Instant firstStart, Instant lastStart, Instant lastEnd) {
    }

    /** The first moment anything was recorded: a stay, a trip, a note, a taken named trip or a label; null if none. */
    public Instant historyStart(UUID userId) {
        Object result = em.createNativeQuery("""
                        SELECT LEAST(
                            (SELECT MIN(timestamp) FROM timeline_stays WHERE user_id = :userId),
                            (SELECT MIN(timestamp) FROM timeline_trips WHERE user_id = :userId),
                            (SELECT MIN(event_time) FROM timeline_notes WHERE user_id = :userId AND deleted_at IS NULL),
                            (SELECT MIN(start_time) FROM trips WHERE user_id = :userId
                                AND status NOT IN ('UPCOMING', 'CANCELLED')),
                            (SELECT MIN(start_time) FROM timeline_labels WHERE user_id = :userId))""")
                .setParameter("userId", userId)
                .getSingleResult();
        return instant(result);
    }

    /**
     * Places the user made their own (a favorite, or a geocoded location they edited) visited on at least 5 local
     * dates, or for at least 12 hours over at least 2 dates, in at least 3 different weeks, whose last visit ended
     * before {@code endedBefore}. Dates and weeks are those of the stay starts
     * in {@code zone}.
     */
    public List<Visited> rediscoverable(UUID userId, ZoneId zone, Instant endedBefore) {
        // Per place and local day first, so the per-place counts need no DISTINCT over every stay.
        List<?> rows = em.createNativeQuery("""
                        WITH days AS (
                            SELECT s.favorite_id,
                                   CASE WHEN s.favorite_id IS NULL THEN s.geocoding_id END AS geocoding_id,
                                   CAST(s.timestamp AT TIME ZONE :zone AS date) AS day,
                                   SUM(s.stay_duration) AS seconds,
                                   MIN(s.timestamp) AS first_start,
                                   MAX(s.timestamp) AS last_start,
                                   MAX(s.timestamp + s.stay_duration * INTERVAL '1 second') AS last_end
                            FROM timeline_stays s
                            WHERE s.user_id = :userId AND (s.favorite_id IS NOT NULL OR s.geocoding_id IS NOT NULL)
                            GROUP BY 1, 2, 3
                        ), places AS (
                            SELECT favorite_id, geocoding_id, COUNT(*) AS visit_days, SUM(seconds) AS seconds,
                                   MIN(first_start) AS first_start, MAX(last_start) AS last_start,
                                   MAX(last_end) AS last_end
                            FROM days
                            GROUP BY 1, 2
                            HAVING MAX(last_end) < :endedBefore
                               AND COUNT(DISTINCT date_trunc('week', day)) >= 3
                               AND (COUNT(*) >= 5 OR (SUM(seconds) >= 43200 AND COUNT(*) >= 2))
                        )
                        SELECT p.favorite_id IS NOT NULL, COALESCE(p.favorite_id, p.geocoding_id),
                               COALESCE(f.name, g.display_name), COALESCE(f.city, g.city),
                               COALESCE(f.country, g.country), CAST(f.history_id AS text),
                               p.visit_days, p.seconds, p.first_start, p.last_start, p.last_end
                        FROM places p
                        LEFT JOIN favorite_locations f ON f.id = p.favorite_id
                        LEFT JOIN reverse_geocoding_location g ON g.id = p.geocoding_id
                        WHERE p.favorite_id IS NOT NULL OR g.user_id IS NOT NULL
                        ORDER BY 1, 2""")
                .setParameter("userId", userId)
                .setParameter("zone", zone.getId())
                .setParameter("endedBefore", endedBefore)
                .getResultList();
        return rows.stream().map(Object[].class::cast).map(row -> new Visited((Boolean) row[0], number(row[1]),
                (String) row[2], (String) row[3], (String) row[4], row[5] == null ? null : UUID.fromString((String) row[5]),
                (int) number(row[6]), number(row[7]), instant(row[8]), instant(row[9]), instant(row[10]))).toList();
    }

    /**
     * Stays with a location starting in any of {@code ranges}, and the stay before each range (it may still be
     * under way), oldest first.
     */
    public List<Stay> stays(UUID userId, List<Range> ranges) {
        if (ranges.isEmpty()) {
            return List.of();
        }
        StringBuilder before = new StringBuilder();
        StringBuilder within = new StringBuilder();
        for (int i = 0; i < ranges.size(); i++) {
            before.append(i == 0 ? "" : " UNION ALL ").append("""
                    (SELECT id FROM timeline_stays WHERE user_id = :userId AND location IS NOT NULL
                        AND timestamp < :from%1$d ORDER BY timestamp DESC LIMIT 1)""".formatted(i));
            within.append(" OR (s.timestamp >= :from%1$d AND s.timestamp < :to%1$d)".formatted(i));
        }
        Query query = em.createNativeQuery("""
                SELECT s.id, s.timestamp, s.stay_duration, ST_Y(s.location), ST_X(s.location),
                       COALESCE(NULLIF(TRIM(s.visit_name), ''), s.location_name),
                       f.id, f.history_id, g.id, COALESCE(f.city, g.city), COALESCE(f.country, g.country),
                       NULLIF(TRIM(s.visit_name), '') IS NOT NULL OR f.id IS NOT NULL OR g.user_id IS NOT NULL
                FROM timeline_stays s
                LEFT JOIN favorite_locations f ON f.id = s.favorite_id
                LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
                WHERE s.user_id = :userId AND s.location IS NOT NULL
                  AND (s.id IN (%s)%s)
                ORDER BY s.timestamp, s.id""".formatted(before, within));
        bindRanges(query.setParameter("userId", userId), ranges);
        return rows(query).stream().map(row -> new Stay(number(row[0]), instant(row[1]), number(row[2]),
                decimal(row[3]), decimal(row[4]), (String) row[5], nullableNumber(row[6]), uuid(row[7]),
                nullableNumber(row[8]), (String) row[9], (String) row[10], (Boolean) row[11])).toList();
    }

    /** Timeline trips overlapping any of {@code ranges}, oldest first, without their paths. */
    public List<Trip> trips(UUID userId, List<Range> ranges) {
        if (ranges.isEmpty()) {
            return List.of();
        }
        // Trips are short: one that overlaps a range starts at most two days before it, so the index still applies.
        Query query = em.createNativeQuery("""
                SELECT id, timestamp, trip_duration, distance_meters, movement_type,
                       ST_Y(start_point), ST_X(start_point), ST_Y(end_point), ST_X(end_point)
                FROM timeline_trips
                WHERE user_id = :userId AND (%s)
                ORDER BY timestamp, id""".formatted(overlaps("timestamp - INTERVAL '2 days'", "timestamp",
                "timestamp + trip_duration * INTERVAL '1 second'", ranges.size())));
        bindRanges(query.setParameter("userId", userId), ranges);
        return rows(query).stream().map(row -> new Trip(number(row[0]), instant(row[1]), number(row[2]),
                number(row[3]), (String) row[4], decimal(row[5]), decimal(row[6]), decimal(row[7]), decimal(row[8])))
                .filter(trip -> ranges.stream().anyMatch(range -> trip.start().isBefore(range.to())
                        && trip.end().isAfter(range.from())))
                .toList();
    }

    /** GeoPulse notes (not deleted) whose time is in any of {@code ranges}, oldest first. */
    public List<Note> notes(UUID userId, List<Range> ranges) {
        if (ranges.isEmpty()) {
            return List.of();
        }
        StringBuilder within = new StringBuilder();
        for (int i = 0; i < ranges.size(); i++) {
            within.append(i == 0 ? "" : " OR ").append("(event_time >= :from%1$d AND event_time < :to%1$d)".formatted(i));
        }
        Query query = em.createNativeQuery("""
                SELECT id, title, snippet, event_time,
                       CASE WHEN location IS NULL THEN NULL ELSE ST_Y(location) END,
                       CASE WHEN location IS NULL THEN NULL ELSE ST_X(location) END
                FROM timeline_notes
                WHERE user_id = :userId AND deleted_at IS NULL AND (%s)
                ORDER BY event_time, id""".formatted(within));
        bindRanges(query.setParameter("userId", userId), ranges);
        return rows(query).stream().map(row -> new Note(number(row[0]), (String) row[1], (String) row[2],
                instant(row[3]), nullableDecimal(row[4]), nullableDecimal(row[5]))).toList();
    }

    /** Timeline labels overlapping any of {@code ranges}; an open label lasts for ever. */
    public List<Named> labels(UUID userId, List<Range> ranges) {
        if (ranges.isEmpty()) {
            return List.of();
        }
        Query query = em.createNativeQuery("""
                SELECT id, name, start_time, end_time, CAST(NULL AS BIGINT)
                FROM timeline_labels
                WHERE user_id = :userId AND (%s)
                ORDER BY start_time, id""".formatted(overlaps(null, "start_time",
                "COALESCE(end_time, 'infinity')", ranges.size())));
        bindRanges(query.setParameter("userId", userId), ranges);
        return rows(query).stream().map(MemorySourceRepository::named).toList();
    }

    /** Named trips under way or done (not upcoming or cancelled) overlapping any of {@code ranges}. */
    public List<Named> namedTrips(UUID userId, List<Range> ranges) {
        if (ranges.isEmpty()) {
            return List.of();
        }
        Query query = em.createNativeQuery("""
                SELECT id, name, start_time, end_time, timeline_label_id
                FROM trips
                WHERE user_id = :userId AND start_time IS NOT NULL AND status NOT IN ('UPCOMING', 'CANCELLED')
                  AND (%s)
                ORDER BY start_time, id""".formatted(overlaps(null, "start_time",
                "COALESCE(end_time, 'infinity')", ranges.size())));
        bindRanges(query.setParameter("userId", userId), ranges);
        return rows(query).stream().map(MemorySourceRepository::named).toList();
    }

    /**
     * The first stay in each country, and in each city of each country (with {@code city} set), ties broken by stay
     * id: minimum times by hashing, then those stays by time.
     */
    public List<First> firstVisits(UUID userId) {
        List<?> rows = em.createNativeQuery("""
                        WITH located AS (
                            SELECT s.timestamp, COALESCE(f.country, g.country) AS country,
                                   COALESCE(f.city, g.city) AS city
                            FROM timeline_stays s
                            LEFT JOIN favorite_locations f ON f.id = s.favorite_id
                            LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
                            WHERE s.user_id = :userId AND s.location IS NOT NULL
                              AND COALESCE(f.country, g.country) IS NOT NULL
                        ), firsts AS (
                            SELECT country, NULL AS city, MIN(timestamp) AS first_start FROM located GROUP BY country
                            UNION ALL
                            SELECT country, city, MIN(timestamp) FROM located WHERE city IS NOT NULL
                            GROUP BY country, city
                        )
                        SELECT DISTINCT ON (firsts.country, firsts.city)
                               firsts.country, firsts.city, s.id, s.timestamp, ST_Y(s.location), ST_X(s.location)
                        FROM firsts
                        JOIN timeline_stays s ON s.user_id = :userId AND s.timestamp = firsts.first_start
                        LEFT JOIN favorite_locations f ON f.id = s.favorite_id
                        LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
                        WHERE s.location IS NOT NULL AND COALESCE(f.country, g.country) = firsts.country
                          AND (firsts.city IS NULL OR COALESCE(f.city, g.city) = firsts.city)
                        ORDER BY firsts.country, firsts.city, s.id""")
                .setParameter("userId", userId)
                .getResultList();
        return rows.stream().map(Object[].class::cast).map(row -> new First((String) row[0], (String) row[1],
                number(row[2]), instant(row[3]), decimal(row[4]), decimal(row[5]))).toList();
    }

    /** {@code start < :to_i AND end > :from_i} for each range, optionally with an indexable lower bound on start. */
    private static String overlaps(String indexedStartBound, String start, String end, int count) {
        StringBuilder clause = new StringBuilder();
        for (int i = 0; i < count; i++) {
            clause.append(i == 0 ? "" : " OR ").append("(%s < :to%d AND %s > :from%d".formatted(start, i, end, i));
            if (indexedStartBound != null) {
                clause.append(" AND %s < :to%d AND %s >= CAST(:from%d AS timestamptz) - INTERVAL '2 days'"
                        .formatted(start, i, start, i));
            }
            clause.append(")");
        }
        return clause.toString();
    }

    private static void bindRanges(Query query, List<Range> ranges) {
        for (int i = 0; i < ranges.size(); i++) {
            query.setParameter("from" + i, ranges.get(i).from());
            query.setParameter("to" + i, ranges.get(i).to());
        }
    }

    private static Named named(Object[] row) {
        return new Named(number(row[0]), (String) row[1], instant(row[2]), instant(row[3]), nullableNumber(row[4]));
    }

    @SuppressWarnings("unchecked")
    private static List<Object[]> rows(Query query) {
        List<Object[]> rows = new ArrayList<>();
        for (Object row : query.getResultList()) {
            rows.add((Object[]) row);
        }
        return rows;
    }

    static Instant instant(Object value) {
        return switch (value) {
            case null -> null;
            case Instant instant -> instant;
            case OffsetDateTime offset -> offset.toInstant();
            case Timestamp timestamp -> timestamp.toInstant();
            default -> throw new IllegalStateException("Not a timestamp: " + value.getClass());
        };
    }

    private static UUID uuid(Object value) {
        return value == null ? null : value instanceof UUID uuid ? uuid : UUID.fromString(value.toString());
    }

    private static long number(Object value) {
        return ((Number) value).longValue();
    }

    private static Long nullableNumber(Object value) {
        return value == null ? null : ((Number) value).longValue();
    }

    private static double decimal(Object value) {
        return ((Number) value).doubleValue();
    }

    private static Double nullableDecimal(Object value) {
        return value == null ? null : ((Number) value).doubleValue();
    }
}
