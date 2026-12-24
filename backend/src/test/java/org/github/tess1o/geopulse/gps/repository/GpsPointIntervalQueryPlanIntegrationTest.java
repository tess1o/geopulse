package org.github.tess1o.geopulse.gps.repository;

import io.quarkus.test.TestTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
class GpsPointIntervalQueryPlanIntegrationTest {

    @Inject
    EntityManager entityManager;

    @ParameterizedTest
    @ValueSource(booleans = {false, true})
    @TestTransaction
    void tripLookupBoundsTheScanBeforeTheImportedUsersPointsAreAnalyzed(boolean importedUserSortsFirst) {
        // Copy the migrated indexes so statistics from other integration tests cannot mask stale import statistics.
        entityManager.createNativeQuery("CREATE TEMP TABLE gps_points (LIKE public.gps_points INCLUDING ALL) ON COMMIT DROP")
                .executeUpdate();
        entityManager.createNativeQuery("SET LOCAL random_page_cost = 1.1").executeUpdate();
        UUID lower = UUID.fromString("10000000-0000-0000-0000-000000000001");
        UUID higher = UUID.fromString("20000000-0000-0000-0000-000000000002");
        insertHistory(importedUserSortsFirst ? higher : lower);
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();

        UUID importedUser = importedUserSortsFirst ? lower : higher;
        insertHistory(importedUser);

        String sql = GpsPointRepository.ESSENTIAL_POINTS_IN_INTERVAL_SQL.formatted("NULL::boolean", "");
        @SuppressWarnings("unchecked")
        List<String> plan = entityManager.createNativeQuery("EXPLAIN (ANALYZE) " + sql)
                .setParameter("userId", importedUser)
                .setParameter("start", Instant.parse("2025-01-01T00:10:00Z"))
                .setParameter("end", Instant.parse("2025-01-01T00:12:00Z"))
                .getResultList();

        assertThat(plan).as(String.join("\n", plan)).anySatisfy(line -> assertThat(line)
                .contains("Index Cond", "ROW(user_id, \"timestamp\") >=", "ROW(user_id, \"timestamp\") <="));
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
