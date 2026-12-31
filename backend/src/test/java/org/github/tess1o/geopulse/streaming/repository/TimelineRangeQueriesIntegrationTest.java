package org.github.tess1o.geopulse.streaming.repository;

import io.quarkus.test.TestTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.ai.model.AITimelineStayDTO;
import org.github.tess1o.geopulse.ai.model.AITimelineTripDTO;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.gps.service.simplification.TimelineSegmentBoundary;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineDataGapDTO;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineStayLocationDTO;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineTripDTO;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineDataGapEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.function.Predicate;
import java.util.function.Supplier;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Every query for the events of a time range must return the event already under way when the range starts, whatever
 * else lies around it, and must not read the user's whole history to find it.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
@TestTransaction
class TimelineRangeQueriesIntegrationTest {

    private static final Instant NOON = Instant.parse("2026-03-10T12:00:00Z");
    private static final int HISTORY = 6_000;

    @Inject TimelineStayRepository stays;
    @Inject TimelineTripRepository trips;
    @Inject TimelineDataGapRepository gaps;
    @Inject TimelineStayAIQueryRepository aiStays;
    @Inject TimelineReadRepository reads;
    @Inject TestUserFactory users;
    @Inject EntityManager em;

    /** An event as start and length; fractional seconds matter at the edges of a range. */
    private record Event(Instant start, long seconds) {
        Instant end() {
            return start.plusSeconds(seconds);
        }
    }

    /**
     * Events that overlap each other, as a restored snapshot next to an existing timeline can leave them: the event
     * reaching into the range is then not the latest one before it.
     */
    private static final List<Event> EVENTS = List.of(
            new Event(NOON.minus(Duration.ofDays(400)), 600),
            new Event(NOON.minus(Duration.ofDays(30)), Duration.ofDays(31).toSeconds()),
            new Event(NOON.minus(Duration.ofDays(20)), Duration.ofDays(20).toSeconds()),
            new Event(NOON.minus(Duration.ofDays(20)).plusMillis(1), Duration.ofDays(20).toSeconds()),
            new Event(NOON.minusSeconds(7200), 7201),
            new Event(NOON.minusSeconds(7200), 3600),
            new Event(NOON.minusSeconds(3600), 3600),
            new Event(NOON.minusSeconds(1800), 0),
            new Event(NOON.minusSeconds(60), 30),
            new Event(NOON.minusMillis(1), 0),
            new Event(NOON, 0),
            new Event(NOON, 900),
            new Event(NOON.plusSeconds(900), 86_400),
            new Event(NOON.plusSeconds(3600), 0),
            new Event(NOON.plusSeconds(3600), 60),
            new Event(NOON.plusSeconds(3601), 60),
            new Event(NOON.plus(Duration.ofDays(300)), 600));

    /** Start and end of the ranges asked for. */
    private static final List<Instant[]> RANGES = List.of(
            range(NOON, NOON.plusSeconds(3600)), range(NOON, NOON), range(NOON.minusSeconds(1800), NOON.minusSeconds(1800)),
            range(NOON.minusSeconds(1), NOON), range(NOON.minus(Duration.ofDays(20)), NOON.minusSeconds(7200)),
            range(NOON.plusSeconds(3600), NOON.plusSeconds(3601)), range(NOON.plus(Duration.ofDays(100)), NOON.plus(Duration.ofDays(101))),
            range(NOON.minus(Duration.ofDays(500)), NOON.plus(Duration.ofDays(500))), range(NOON.minus(Duration.ofDays(500)), NOON.minus(Duration.ofDays(450))));

    @Test
    void rangesIncludeEveryOverlappingEvent() {
        UUID user = users.createUser("range-overlap").userId();
        UUID other = users.createUser("range-overlap-other").userId();
        List<Event> gapEvents = EVENTS.stream().filter(event -> event.seconds() > 0).toList();
        for (Event event : EVENTS) {
            insertStay(user, event);
            insertTrip(user, event);
        }
        // An imported gap may carry a duration that disagrees with its end
        gapEvents.forEach(event -> insertGap(user, event, 1));
        insertStay(other, new Event(NOON.minus(Duration.ofDays(900)), Duration.ofDays(2000).toSeconds()));
        insertTrip(other, new Event(NOON.minus(Duration.ofDays(900)), Duration.ofDays(2000).toSeconds()));

        for (Instant[] range : RANGES) {
            Instant start = range[0];
            Instant end = range[1];
            List<Event> touching = expected(EVENTS, e -> !e.start().isBefore(start) && !e.start().isAfter(end)
                    || e.start().isBefore(start) && e.end().isAfter(start));
            List<Event> sharingTime = expected(EVENTS, e -> e.start().isBefore(end) && e.end().isAfter(start));
            List<Event> tripsSharingTime = expected(EVENTS, e -> start.equals(end)
                    ? e.start().equals(start) && e.seconds() == 0
                    : e.start().isBefore(end) && (e.end().isAfter(start) || e.seconds() == 0 && e.start().equals(start)));
            List<Event> gapsTouching = expected(gapEvents, e -> !e.start().isAfter(end) && !e.end().isBefore(start));

            queries(user, start, end).forEach((name, query) -> {
                List<Event> wanted = switch (name) {
                    case "stays.findOverlapping" -> sharingTime;
                    case "trips.findOverlapping" -> tripsSharingTime;
                    default -> name.startsWith("gaps") ? gapsTouching : touching;
                };
                Object found = query.get();
                String description = name + " " + start + " .. " + end;
                if (found instanceof Long count) {
                    assertThat(count).as(description).isEqualTo(wanted.size());
                } else {
                    assertThat(events((List<?>) found)).as(description).containsExactlyElementsOf(wanted);
                }
            });
            assertThat(trips.summarizeOverlapping(user, start, end)).as("summary " + start + " .. " + end)
                    .containsExactly(touching.size(), touching.size() * 100L, touching.stream().mapToLong(Event::seconds).sum());
        }
    }

    /** The longest gap decides how far back to look; rounding its length down would miss it at the edge of a range. */
    @Test
    void theLongestGapIsFoundByItsLastFractionOfASecond() {
        UUID user = users.createUser("range-fraction").userId();
        em.createNativeQuery("""
                INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at) VALUES (?1, ?2, ?3, 10, now())
                """).setParameter(1, user).setParameter(2, NOON.minusMillis(10_999)).setParameter(3, NOON).executeUpdate();

        assertThat(gaps.findByUserIdAndTimeRange(user, NOON, NOON.plusSeconds(60))).hasSize(1);
        assertThat(gaps.findByUserIdAndTimeRange(user, NOON.minusMillis(1), NOON)).hasSize(1);
        assertThat(gaps.findByUserIdAndTimeRange(user, NOON.plusMillis(1), NOON.plusSeconds(60))).isEmpty();
    }

    @Test
    void aRangeReadsItsOwnEventsAndNotTheWholeHistory() {
        UUID user = users.createUser("range-history").userId();
        em.createNativeQuery("""
                INSERT INTO timeline_stays (user_id, timestamp, location, stay_duration, location_name, location_source, created_at, last_updated)
                SELECT ?1, CAST(?2 AS timestamptz) + n * INTERVAL '1 hour', ST_SetSRID(ST_MakePoint(24, 49), 4326), 1500 + n % 300, 'Home', 'HISTORICAL', now(), now()
                FROM generate_series(-?3, ?3) n""").setParameter(1, user).setParameter(2, NOON).setParameter(3, HISTORY / 2).executeUpdate();
        em.createNativeQuery("""
                INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, movement_type_source, created_at, last_updated)
                SELECT user_id, timestamp, stay_duration, location, location, 100, 'WALK', 'AUTO', now(), now() FROM timeline_stays WHERE user_id = ?1
                """).setParameter(1, user).executeUpdate();
        em.createNativeQuery("""
                INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at)
                SELECT user_id, timestamp, timestamp + stay_duration * INTERVAL '1 second', stay_duration, now() FROM timeline_stays WHERE user_id = ?1
                """).setParameter(1, user).executeUpdate();
        for (String table : List.of("timeline_stays", "timeline_trips", "timeline_data_gaps")) {
            em.createNativeQuery("ANALYZE " + table).executeUpdate();
        }

        Map<String, Long> read = new LinkedHashMap<>();
        var queries = queries(user, NOON.plusSeconds(600), NOON.plusSeconds(6 * 3600));
        queries.put("trips.summarizeOverlapping",
                () -> trips.summarizeOverlapping(user, NOON.plusSeconds(600), NOON.plusSeconds(6 * 3600)));
        queries.forEach((name, query) -> {
            long before = tuplesRead();
            query.get();
            read.put(name, tuplesRead() - before);
        });

        // Seven events in the range, each counted in the index and in the table, and a few to find where to start.
        assertThat(read).hasSize(17).allSatisfy((name, tuples) -> assertThat(tuples).as(name).isBetween(1L, 100L));
    }

    private Map<String, Supplier<Object>> queries(UUID user, Instant start, Instant end) {
        Map<String, Supplier<Object>> queries = new LinkedHashMap<>();
        queries.put("stays.findByUserIdAndTimeRangeWithExpansion", () -> stays.findByUserIdAndTimeRangeWithExpansion(user, start, end));
        queries.put("stays.countByUserIdAndTimeRange", () -> stays.countByUserIdAndTimeRange(user, start, end));
        queries.put("stays.findStaySegmentBoundaries", () -> stays.findStaySegmentBoundaries(user, start, end));
        queries.put("stays.findOverlapping", () -> stays.findOverlapping(user, start, end));
        queries.put("stays.findAITimelineStaysWithLocationData", () -> aiStays.findAITimelineStaysWithLocationData(user, start, end));
        queries.put("stays.read", () -> reads.findStays(user, start, end));
        queries.put("trips.findByUserIdAndTimeRangeWithExpansion", () -> trips.findByUserIdAndTimeRangeWithExpansion(user, start, end));
        queries.put("trips.countByUserIdAndTimeRange", () -> trips.countByUserIdAndTimeRange(user, start, end));
        queries.put("trips.findTripSegmentBoundaries", () -> trips.findTripSegmentBoundaries(user, start, end));
        queries.put("trips.findOverlapping", () -> trips.findOverlapping(user, start, end));
        queries.put("trips.findAITimelineTripsWithoutPath", () -> trips.findAITimelineTripsWithoutPath(user, start, end));
        queries.put("trips.read", () -> reads.findTrips(user, start, end));
        queries.put("gaps.findByUserIdAndTimeRange", () -> gaps.findByUserIdAndTimeRange(user, start, end));
        queries.put("gaps.findByUserIdAndTimeRangeWithExpansion", () -> gaps.findByUserIdAndTimeRangeWithExpansion(user, start, end));
        queries.put("gaps.countByUserIdAndTimeRange", () -> gaps.countByUserIdAndTimeRange(user, start, end));
        queries.put("gaps.read", () -> reads.findGaps(user, start, end, null));
        return queries;
    }

    /** Rows and index entries of the timeline tables read so far by this transaction. */
    private long tuplesRead() {
        return ((Number) em.createNativeQuery("""
                SELECT sum(pg_stat_get_xact_tuples_returned(c.oid) + CASE WHEN c.relkind = 'r' THEN pg_stat_get_xact_tuples_fetched(c.oid) ELSE 0 END)
                FROM pg_class c LEFT JOIN pg_index i ON i.indexrelid = c.oid
                WHERE COALESCE(i.indrelid, c.oid) IN (CAST('timeline_stays' AS regclass), CAST('timeline_trips' AS regclass), CAST('timeline_data_gaps' AS regclass))
                """).getSingleResult()).longValue();
    }

    private static List<Event> expected(List<Event> events, Predicate<Event> matches) {
        return sorted(events.stream().filter(matches).toList());
    }

    private static List<Event> events(List<?> rows) {
        List<Event> events = new ArrayList<>();
        for (Object row : rows) {
            events.add(switch (row) {
                case TimelineStayEntity s -> new Event(s.getTimestamp(), s.getStayDuration());
                case TimelineTripEntity t -> new Event(t.getTimestamp(), t.getTripDuration());
                case TimelineDataGapEntity g -> new Event(g.getStartTime(), Duration.between(g.getStartTime(), g.getEndTime()).toSeconds());
                case TimelineSegmentBoundary b -> new Event(b.startTime(), b.durationSeconds());
                case AITimelineStayDTO s -> new Event(s.getTimestamp(), s.getStayDurationSeconds());
                case AITimelineTripDTO t -> new Event(t.getTimestamp(), t.getTripDuration());
                case TimelineStayLocationDTO s -> new Event(s.getTimestamp(), s.getStayDuration());
                case TimelineTripDTO t -> new Event(t.getTimestamp(), t.getTripDuration());
                case TimelineDataGapDTO g -> new Event(g.getStartTime(), Duration.between(g.getStartTime(), g.getEndTime()).toSeconds());
                default -> throw new AssertionError("Unexpected row " + row.getClass());
            });
        }
        return sorted(events);
    }

    private static List<Event> sorted(List<Event> events) {
        return events.stream().sorted(Comparator.comparing(Event::start).thenComparing(Event::seconds)).toList();
    }

    private void insertStay(UUID user, Event event) {
        em.createNativeQuery("""
                INSERT INTO timeline_stays (user_id, timestamp, location, stay_duration, location_name, location_source, created_at, last_updated)
                VALUES (?1, ?2, ST_SetSRID(ST_MakePoint(24, 49), 4326), ?3, 'Home', 'HISTORICAL', now(), now())
                """).setParameter(1, user).setParameter(2, event.start()).setParameter(3, event.seconds()).executeUpdate();
    }

    private void insertTrip(UUID user, Event event) {
        em.createNativeQuery("""
                INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, movement_type_source, created_at, last_updated)
                VALUES (?1, ?2, ?3, ST_SetSRID(ST_MakePoint(24, 49), 4326), ST_SetSRID(ST_MakePoint(24, 49), 4326), 100, 'WALK', 'AUTO', now(), now())
                """).setParameter(1, user).setParameter(2, event.start()).setParameter(3, event.seconds()).executeUpdate();
    }

    private void insertGap(UUID user, Event event, int storedDuration) {
        em.createNativeQuery("""
                INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at) VALUES (?1, ?2, ?3, ?4, now())
                """).setParameter(1, user).setParameter(2, event.start()).setParameter(3, event.end()).setParameter(4, storedDuration).executeUpdate();
    }

    private static Instant[] range(Instant start, Instant end) {
        return new Instant[]{start, end};
    }
}
