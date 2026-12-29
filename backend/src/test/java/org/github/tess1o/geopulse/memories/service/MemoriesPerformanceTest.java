package org.github.tess1o.geopulse.memories.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.TestProfile;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.memories.model.dto.MemoryEditionDto;
import org.github.tess1o.geopulse.testsupport.HibernateStatisticsTestProfile;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.hibernate.SessionFactory;
import org.hibernate.stat.Statistics;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.List;
import java.util.stream.Collectors;
import java.util.stream.IntStream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Builds editions over a ten-year history (about 36,000 stays, 33,000 trips and 500 notes): every edition is the same
 * small, fixed set of statements whatever the number of years. Timings are logged, not asserted; section 11 of
 * docs/design/memory-inbox.md records them.
 */
@QuarkusTest
@TestProfile(HibernateStatisticsTestProfile.class)
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class MemoriesPerformanceTest {

    private static final ZoneId KYIV = ZoneId.of("Europe/Kyiv");
    private static final int MAX_STATEMENTS = 12;

    @Inject MemoriesService memoriesService;
    @Inject TimelineSeeder seed;
    @Inject EntityManager entityManager;

    @Test
    void anEditionOfTenYearsIsAFixedSmallSetOfStatements() {
        UserEntity user = seed.user("memories-perf", KYIV.getId());
        seedTenYears(user);
        Statistics statistics = entityManager.getEntityManagerFactory().unwrap(SessionFactory.class).getStatistics();

        List<Long> timings = new ArrayList<>();
        List<Long> statements = new ArrayList<>();
        for (LocalDate sunday = LocalDate.of(2025, 1, 5); timings.size() < 21; sunday = sunday.plusWeeks(2)) {
            statistics.clear();
            long started = System.nanoTime();
            MemoryEditionDto edition = memoriesService.build(user.getId(), KYIV, new MemoryEdition(sunday), false,
                    Instant.parse("2026-12-17T10:00:00Z"));
            timings.add((System.nanoTime() - started) / 1_000_000);
            statements.add(statistics.getPrepareStatementCount());
            assertThat(edition.historyStart()).isEqualTo(LocalDate.of(2016, 1, 1));
        }

        List<Long> warm = timings.subList(1, timings.size()).stream().sorted().toList();
        System.out.printf("Memories over ten years: first %d ms, warm median %d ms, warm p95 %d ms, statements %s%n",
                timings.getFirst(), warm.get(warm.size() / 2), warm.get((int) Math.ceil(warm.size() * 0.95) - 1),
                statements);
        assertThat(statements).allSatisfy(count -> assertThat(count).isLessThanOrEqualTo(MAX_STATEMENTS));
    }

    /** Nights at home, nine short stays a day around the city, a trip before each, five days abroad every 60 days. */
    private void seedTenYears(UserEntity user) {
        FavoritesEntity home = seed.favorite(user, "Home", "Kyiv", "Ukraine", 50.4501, 30.5234);
        List<Long> local = IntStream.range(0, 40).mapToObj(i -> seed.geocoding(user, "Place " + i, "Kyiv", "Ukraine",
                50.40 + i * 0.002, 30.45 + i * 0.003).getId()).toList();
        List<Long> abroad = IntStream.range(0, 20).mapToObj(i -> seed.geocoding(user, "Hotel " + i, "City " + i,
                "Country " + (i % 7), 40.0 + i * 0.5, 2.0 + i * 0.7).getId()).toList();
        String localIds = local.stream().map(String::valueOf).collect(Collectors.joining(","));
        String abroadIds = abroad.stream().map(String::valueOf).collect(Collectors.joining(","));
        QuarkusTransaction.requiringNew().run(() -> {
            entityManager.createNativeQuery("""
                            INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name,
                                favorite_id, geocoding_id, created_at, last_updated, location_source)
                            SELECT :user, DATE '2016-01-01' + d + TIME '17:00', 46800,
                                   ST_SetSRID(ST_MakePoint(30.5234, 50.4501), 4326), 'Home', :home, NULL, NOW(), NOW(),
                                   'FAVORITE'
                            FROM generate_series(0, 3649) d WHERE d % 60 >= 5""")
                    .setParameter("user", user.getId()).setParameter("home", home.getId()).executeUpdate();
            entityManager.createNativeQuery("""
                            INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name,
                                favorite_id, geocoding_id, created_at, last_updated, location_source)
                            SELECT :user, DATE '2016-01-01' + d + TIME '17:00', 46800, g.request_coordinates,
                                   g.display_name, NULL, g.id, NOW(), NOW(), 'GEOCODING'
                            FROM generate_series(0, 3649) d
                            JOIN reverse_geocoding_location g ON g.id = (ARRAY[%s])[1 + (d / 60) %% 20]
                            WHERE d %% 60 < 5""".formatted(abroadIds))
                    .setParameter("user", user.getId()).executeUpdate();
            entityManager.createNativeQuery("""
                            INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name,
                                favorite_id, geocoding_id, created_at, last_updated, location_source)
                            SELECT :user, DATE '2016-01-01' + d + TIME '06:30' + k * INTERVAL '75 minutes', 3000,
                                   g.request_coordinates, g.display_name, NULL, g.id, NOW(), NOW(), 'GEOCODING'
                            FROM generate_series(0, 3649) d CROSS JOIN generate_series(0, 8) k
                            JOIN reverse_geocoding_location g ON g.id = (ARRAY[%s])[1 + (d * 9 + k * 7) %% 40]
                            WHERE d %% 60 >= 5""".formatted(localIds))
                    .setParameter("user", user.getId()).executeUpdate();
            entityManager.createNativeQuery("""
                            INSERT INTO timeline_trips (user_id, timestamp, trip_duration, start_point, end_point,
                                distance_meters, movement_type, movement_type_source, created_at, last_updated)
                            SELECT user_id, timestamp - INTERVAL '20 minutes', 1200, location, location,
                                   1000 + (id % 9000), CASE WHEN id % 3 = 0 THEN 'WALK' ELSE 'CAR' END, 'AUTO',
                                   NOW(), NOW()
                            FROM timeline_stays WHERE user_id = :user""")
                    .setParameter("user", user.getId()).executeUpdate();
            entityManager.createNativeQuery("""
                            INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time,
                                location_source, anchor_type, created_at, updated_at)
                            SELECT :user, 'Note ' || n, 'Content ' || n, 'Note ' || n,
                                   DATE '2016-01-03' + n * 7 + TIME '10:00', 'NONE', 'TIMESTAMP', NOW(), NOW()
                            FROM generate_series(0, 499) n""")
                    .setParameter("user", user.getId()).executeUpdate();
            entityManager.createNativeQuery("ANALYZE timeline_stays, timeline_trips, timeline_notes").executeUpdate();
        });
    }
}
