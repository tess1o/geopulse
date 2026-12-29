package org.github.tess1o.geopulse.search.repository;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Place;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.PlaceType;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Stay;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Trip;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.Weather;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery.WeatherCondition;
import org.github.tess1o.geopulse.streaming.model.shared.TripType;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.hibernate.query.NativeQuery;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.condition.EnabledIfSystemProperty;

import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@EnabledIfSystemProperty(named = "geopulse.search.explain", matches = "true")
class TimelineSearchPerformanceIntegrationTest {

    @Inject EntityManager entityManager;
    @Inject TimelineSeeder seed;
    @Inject TimelineSearchRepository repository;

    @Test
    @Transactional
    void explainFiveYearTimeline() {
        var owner = seed.user("search-benchmark", "Europe/Berlin");
        UUID user = owner.getId();
        long favorite = seed.favorite(owner, "Berlin favorite", "Berlin", "Germany", 52.5, 13.4).getId();
        seed(user, """
                INSERT INTO timeline_stays
                    (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated, favorite_id, location_source)
                SELECT :user, TIMESTAMPTZ '2020-01-01 00:00+00' + d * interval '24 hours' + n * interval '3 hours',
                    1200, ST_SetSRID(ST_MakePoint(13.4, 52.5), 4326),
                    CASE WHEN MOD(n, 3) = 0 THEN 'Lakeside' ELSE 'Station' END, NOW(), NOW(), %d, 'FAVORITE'
                FROM generate_series(0, 1826) d CROSS JOIN generate_series(0, 7) n
                """.formatted(favorite), 14616);
        seed(user, """
                INSERT INTO timeline_trips
                    (user_id, timestamp, trip_duration, start_point, end_point, distance_meters, movement_type, last_updated)
                SELECT :user, TIMESTAMPTZ '2020-01-01 00:30+00' + d * interval '24 hours' + n * interval '3 hours',
                    1500, ST_SetSRID(ST_MakePoint(13.4, 52.5), 4326), ST_SetSRID(ST_MakePoint(13.5, 52.6), 4326),
                    500 + n * 1000, CASE WHEN n % 2 = 0 THEN 'WALK' ELSE 'CAR' END, NOW()
                FROM generate_series(0, 1826) d CROSS JOIN generate_series(0, 5) n
                """, 10962);
        seed(user, """
                INSERT INTO timeline_notes (user_id, title, content_markdown, event_time)
                SELECT :user, 'Diary', 'Lakeside entry ' || d || CASE WHEN MOD(d, 75) = 0 THEN ' sparse marker' ELSE '' END,
                    TIMESTAMPTZ '2020-01-01 12:00+00' + d * interval '24 hours'
                FROM generate_series(0, 1826, 3) d
                """, 609);
        seed(user, """
                INSERT INTO timeline_labels (user_id, name, start_time, end_time)
                SELECT :user, 'Lakeside week', TIMESTAMPTZ '2020-01-01 00:00+00' + d * interval '24 hours',
                    TIMESTAMPTZ '2020-01-01 00:00+00' + (d + 7) * interval '24 hours'
                FROM generate_series(0, 1826, 7) d
                """, 261);
        seed(user, """
                INSERT INTO weather_samples
                    (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket,
                     longitude_bucket, observed_at, weather_code, temperature, rain)
                SELECT :user, 'open-meteo', 'ONGOING', 52.5, 13.4 + bucket * 0.01, 52.5, 13.4 + bucket * 0.01,
                    TIMESTAMPTZ '2020-01-01 00:00+00' + d * interval '24 hours' + hour * interval '1 hour',
                    CASE WHEN d % 3 = 0 THEN 61 ELSE 0 END, 10 + hour / 2.0, CASE WHEN d % 3 = 0 THEN 1 ELSE 0 END
                FROM generate_series(0, 1826) d
                    CROSS JOIN generate_series(0, 23) hour CROSS JOIN generate_series(0, 2) bucket
                """, 131544);
        for (String table : List.of("timeline_stays", "timeline_trips", "timeline_notes", "timeline_labels", "weather_samples")) {
            entityManager.createNativeQuery("ANALYZE " + table).executeUpdate();
        }
        Long label = (Long) entityManager.createNativeQuery("SELECT MAX(id) FROM timeline_labels WHERE user_id = :user", Long.class)
                .setParameter("user", user).getSingleResult();

        explainSparseEvidence(user);

        var trip = new Trip(List.of(TripType.WALK), 4000L, 1000L);
        var weather = new Weather(List.of(WeatherCondition.RAIN), 12.0, 25.0);
        var sunny = new Weather(List.of(WeatherCondition.SUNNY), null, null);
        for (boolean durationBound : List.of(false, true)) {
            explain(user, "empty", query(null, null, null), durationBound, "2020-01-01");
            explain(user, "text", query("Lakeside", null, null), durationBound, "2020-01-01");
            explain(user, "text absent", query("No matching substring", null, null), durationBound, "2020-01-01");
            explain(user, "trip + weather", query(null, trip, weather), durationBound, "2020-01-01");
            explain(user, "sunny", query(null, null, sunny), durationBound, "2020-01-01");
            explain(user, "full", new TimelineSearchQuery(1, null, null, "Lakeside",
                    List.of(new Place(PlaceType.CITY, null, "Berlin", "Germany")), new Stay(1000L),
                    trip, List.of(label), true, weather, null), durationBound, "2020-01-01");
            explain(user, "empty recent", query(null, null, null), durationBound, "2024-12-01");
        }
    }

    private static TimelineSearchQuery query(String text, Trip trip, Weather weather) {
        return new TimelineSearchQuery(1, null, null, text, null, null, trip, null, null, weather, null);
    }

    private void explainSparseEvidence(UUID user) {
        var zone = ZoneId.of("Europe/Berlin");
        var query = query("sparse marker", null, null);
        var days = repository.findDays(user, query, zone, LocalDate.parse("2020-01-01"), LocalDate.parse("2025-01-01"), 26, null);
        assertThat(days).hasSize(25);
        assertThat(days.getFirst()).isEqualTo(LocalDate.parse("2024-12-05"));
        assertThat(days.getLast()).isEqualTo(LocalDate.parse("2020-01-01"));
        var evidence = TimelineSearchRepository.evidenceSql(user, query, zone, days, true);
        for (int run = 1; run <= 3; run++) {
            explain("sparse evidence | run " + run, evidence.sql(), evidence.parameters());
        }
    }

    private void explain(UUID user, String scenario, TimelineSearchQuery query, boolean durationBound, String start) {
        var candidate = TimelineSearchRepository.candidateSql(user, query, ZoneId.of("Europe/Berlin"),
                LocalDate.parse(start), LocalDate.parse("2025-01-01"), 26, null);
        String sql = candidate.sql();
        if (durationBound) {
            sql = sql.replace("s.timestamp < :toUtc AND GREATEST(s.timestamp + make_interval(secs => s.stay_duration)",
                    "s.timestamp < :toUtc AND " + durationBound("timeline_stays", "stay_duration")
                            + " AND GREATEST(s.timestamp + make_interval(secs => s.stay_duration)")
                    .replace("s.timestamp < :toUtc AND GREATEST(s.timestamp + make_interval(secs => s.trip_duration)",
                            "s.timestamp < :toUtc AND " + durationBound("timeline_trips", "trip_duration")
                                    + " AND GREATEST(s.timestamp + make_interval(secs => s.trip_duration)");
        }
        explain(scenario + " | max duration bound = " + durationBound, sql, candidate.parameters());
    }

    private void explain(String scenario, String sql, Map<String, Object> parameters) {
        var explain = entityManager.createNativeQuery("EXPLAIN (ANALYZE, BUFFERS) " + sql, String.class)
                .unwrap(NativeQuery.class);
        parameters.forEach((parameter, value) -> {
            if (value instanceof List<?> values) {
                explain.setParameterList(parameter, values);
            } else {
                explain.setParameter(parameter, value);
            }
        });
        System.out.println("=== " + scenario + " ===");
        explain.getResultList().forEach(System.out::println);
    }

    private static String durationBound(String table, String duration) {
        return "s.timestamp >= CAST(:fromUtc AS timestamptz) - make_interval(secs => (SELECT MAX(" + duration + ") FROM "
                + table + " WHERE user_id = :userId)) - interval '1 microsecond'";
    }

    private void seed(UUID user, String sql, int expectedRows) {
        assertThat(entityManager.createNativeQuery(sql).setParameter("user", user).executeUpdate())
                .isEqualTo(expectedRows);
    }
}
