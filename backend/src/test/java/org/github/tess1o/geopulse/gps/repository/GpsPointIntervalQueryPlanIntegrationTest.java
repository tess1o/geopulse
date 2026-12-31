package org.github.tess1o.geopulse.gps.repository;

import io.quarkus.test.TestTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.streaming.model.domain.GPSPoint;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.time.Instant;
import java.util.List;
import java.util.UUID;
import java.util.regex.Pattern;
import java.util.stream.IntStream;

import static org.assertj.core.api.Assertions.assertThat;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
class GpsPointIntervalQueryPlanIntegrationTest {

    @Inject
    EntityManager entityManager;

    @Inject
    GpsPointRepository repository;

    @Inject
    TestUserFactory users;

    /** Where the imported user's id sorts among the known ones changes what the stale statistics suggest. */
    @ParameterizedTest
    @ValueSource(ints = {1, 4, 7})
    @TestTransaction
    void tripLookupBoundsTheScanBeforeTheImportedUsersPointsAreAnalyzed(int imported) {
        // Copy the migrated indexes so statistics from other integration tests cannot mask stale import statistics.
        entityManager.createNativeQuery("CREATE TEMP TABLE gps_points (LIKE public.gps_points INCLUDING ALL) ON COMMIT DROP")
                .executeUpdate();
        entityManager.createNativeQuery("SET LOCAL random_page_cost = 1.1").executeUpdate();
        IntStream.rangeClosed(1, 7).filter(n -> n != imported).forEach(n -> insertHistory(user(n)));
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();

        insertHistory(user(imported));

        String sql = GpsPointRepository.ESSENTIAL_POINTS_IN_INTERVAL_SQL.formatted("NULL::boolean", "");
        @SuppressWarnings("unchecked")
        List<String> plan = entityManager.createNativeQuery("EXPLAIN (ANALYZE) " + sql)
                .setParameter("userId", user(imported))
                .setParameter("start", Instant.parse("2025-01-01T00:10:00Z"))
                .setParameter("end", Instant.parse("2025-01-01T00:12:00Z"))
                .getResultList();

        assertThat(plan).as(String.join("\n", plan)).anySatisfy(line -> assertThat(line)
                .contains("Index Cond", "\"timestamp\" >= ", "\"timestamp\" <= "));
        // At worst the points the other users recorded in the same two minutes, never this user's history
        assertThat(plan.stream().mapToLong(line -> number(line, "Rows Removed by [\\w ]+: (\\d+)")).sum())
                .as(String.join("\n", plan)).isLessThanOrEqualTo(6 * 13);
    }

    /**
     * With current statistics PostgreSQL must expect about the 13 points of the two minutes. Expecting the whole table,
     * it reads a recording of millions of points in parallel instead of using the index, for every edited trip.
     */
    @ParameterizedTest
    @ValueSource(booleans = {false, true})
    @TestTransaction
    void tripLookupIsEstimatedAsTheIntervalAndNotAsTheWholeTable(boolean withWaterEvidence) {
        entityManager.createNativeQuery("CREATE TEMP TABLE gps_points (LIKE public.gps_points INCLUDING ALL) ON COMMIT DROP")
                .executeUpdate();
        insertHistory(user(1));
        insertHistory(user(2));
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();

        String sql = withWaterEvidence
                ? GpsPointRepository.ESSENTIAL_POINTS_IN_INTERVAL_SQL.formatted("env.on_water",
                "LEFT JOIN gps_point_environment env ON env.gps_point_id = gp.id AND env.environment_dataset_version = 'test'")
                : GpsPointRepository.ESSENTIAL_POINTS_IN_INTERVAL_SQL.formatted("NULL::boolean", "");
        @SuppressWarnings("unchecked")
        List<String> plan = entityManager.createNativeQuery("EXPLAIN " + sql)
                .setParameter("userId", user(1))
                .setParameter("start", Instant.parse("2025-01-01T00:10:00Z"))
                .setParameter("end", Instant.parse("2025-01-01T00:12:00Z"))
                .getResultList();

        assertThat(number(plan.getFirst(), "rows=(\\d+)")).as(String.join("\n", plan)).isBetween(1L, 100L);
    }

    @Test
    @TestTransaction
    void intervalIncludesBothEndsInOrderAndOnlyTheUsersPoints() {
        UUID user = users.createUser("interval-points").userId();
        UUID other = users.createUser("interval-points-other").userId();
        insertHistory(user);
        insertHistory(other);
        Instant start = Instant.parse("2025-01-01T00:10:00Z");

        var points = repository.findEssentialPointsInInterval(user, start, start.plusSeconds(120));

        assertThat(points).extracting(GPSPoint::getTimestamp).containsExactlyElementsOf(
                IntStream.rangeClosed(0, 12).mapToObj(n -> start.plusSeconds(n * 10L)).toList());
    }

    private static UUID user(int n) {
        return UUID.fromString(n + "0000000-0000-0000-0000-000000000001");
    }

    /** The number the pattern captures in the plan line, or 0. */
    private static long number(String planLine, String pattern) {
        var matcher = Pattern.compile(pattern).matcher(planLine);
        return matcher.find() ? Long.parseLong(matcher.group(1)) : 0;
    }

    private void insertHistory(UUID userId) {
        entityManager.createNativeQuery("""
                        INSERT INTO gps_points (user_id, timestamp, coordinates)
                        SELECT :userId, TIMESTAMPTZ '2025-01-01 00:00:00+00' + n * INTERVAL '10 seconds',
                               ST_SetSRID(ST_MakePoint(30 + n * 0.0000001, 50), 4326)
                        FROM generate_series(1, 20000) n
                        """)
                .setParameter("userId", userId)
                .executeUpdate();
    }
}
