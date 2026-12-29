package org.github.tess1o.geopulse.gps.repository;

import io.quarkus.test.TestTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * The admin overview asks these on every visit: they must not read the whole of gps_points (9 million points took
 * 6 to 7 seconds). Temporary tables with the migrated indexes stand in for the real ones.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
class GpsPointOverviewQueriesIntegrationTest {

    private static final int POINTS = 20_000;
    private static final UUID FIRST = UUID.fromString("10000000-0000-0000-0000-000000000001");
    private static final UUID SECOND = UUID.fromString("20000000-0000-0000-0000-000000000002");
    private static final UUID WITHOUT_POINTS = UUID.fromString("30000000-0000-0000-0000-000000000003");

    @Inject
    EntityManager entityManager;

    @Inject
    GpsPointRepository repository;

    @Test
    @TestTransaction
    void latestReceivedReadsOnlyTheNewestPointOfEachUser() {
        createTables();
        insertHistory(FIRST, "2025-01-01T00:00:00Z");
        insertHistory(SECOND, "2025-02-01T00:00:00Z");
        // Received before GeoPulse stored the arrival time.
        insertPoint(SECOND, "2025-06-01T00:00:00Z", null);
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();

        long before = rowsRead();
        Instant latest = repository.findLatestReceivedAt();

        assertThat(latest).isEqualTo(Instant.parse("2025-02-01T00:00:00Z").plusSeconds(10L * POINTS));
        assertThat(rowsRead() - before).as("rows read").isLessThan(20);
    }

    @Test
    @TestTransaction
    void latestReceivedIsNullWithoutPoints() {
        createTables();

        assertThat(repository.findLatestReceivedAt()).isNull();
    }

    @Test
    @TestTransaction
    void aLargeTableIsEstimatedWithoutReadingIt() {
        createTables();
        insertHistory(FIRST, "2025-01-01T00:00:00Z");
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();

        long before = rowsRead();
        long count = repository.approximateCount(1_000);

        assertThat(count).isBetween(POINTS * 95L / 100, POINTS * 105L / 100);
        assertThat(rowsRead() - before).as("rows read").isZero();
    }

    @Test
    @TestTransaction
    void anEstimateFollowsPointsAddedSinceTheTableWasAnalyzed() {
        createTables();
        insertHistory(FIRST, "2025-01-01T00:00:00Z");
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();
        insertHistory(SECOND, "2025-01-01T00:00:00Z");

        assertThat(repository.approximateCount(1_000)).isBetween(2 * POINTS * 95L / 100, 2 * POINTS * 105L / 100);
    }

    @Test
    @TestTransaction
    void aSmallOrNeverAnalyzedTableIsCountedExactly() {
        createTables();
        assertThat(repository.approximateCount(1_000)).isZero();
        insertPoint(FIRST, "2025-01-01T00:00:00Z", "2025-01-01T00:00:01Z");
        insertPoint(FIRST, "2025-01-01T00:01:00Z", "2025-01-01T00:01:01Z");
        assertThat(repository.approximateCount(1_000)).isEqualTo(2);
        entityManager.createNativeQuery("ANALYZE gps_points").executeUpdate();
        assertThat(repository.approximateCount(1_000)).isEqualTo(2);
    }

    private void createTables() {
        entityManager.createNativeQuery("CREATE TEMP TABLE gps_points (LIKE public.gps_points INCLUDING ALL) ON COMMIT DROP")
                .executeUpdate();
        entityManager.createNativeQuery("CREATE TEMP TABLE users (id UUID PRIMARY KEY) ON COMMIT DROP").executeUpdate();
        for (UUID id : new UUID[]{FIRST, SECOND, WITHOUT_POINTS}) {
            entityManager.createNativeQuery("INSERT INTO users (id) VALUES (:id)").setParameter("id", id).executeUpdate();
        }
    }

    private void insertHistory(UUID userId, String start) {
        entityManager.createNativeQuery("""
                        INSERT INTO gps_points (user_id, timestamp, created_at, coordinates)
                        SELECT :userId, at, at, ST_SetSRID(ST_MakePoint(30 + n * 0.0000001, 50), 4326)
                        FROM (SELECT n, CAST(:start AS timestamptz) + n * INTERVAL '10 seconds' AS at
                              FROM generate_series(1, :points) n) p
                        """)
                .setParameter("userId", userId).setParameter("start", start).setParameter("points", POINTS)
                .executeUpdate();
    }

    private void insertPoint(UUID userId, String timestamp, String createdAt) {
        entityManager.createNativeQuery("""
                        INSERT INTO gps_points (user_id, timestamp, created_at, coordinates)
                        VALUES (:userId, CAST(:timestamp AS timestamptz), CAST(:createdAt AS timestamptz),
                                ST_SetSRID(ST_MakePoint(30, 50), 4326))
                        """)
                .setParameter("userId", userId).setParameter("timestamp", timestamp).setParameter("createdAt", createdAt)
                .executeUpdate();
    }

    /** Rows of the temporary gps_points this transaction has read so far, by any kind of scan. */
    private long rowsRead() {
        return ((Number) entityManager.createNativeQuery("""
                SELECT COALESCE(seq_tup_read, 0) + COALESCE(idx_tup_fetch, 0)
                FROM pg_stat_xact_user_tables WHERE relid = CAST('gps_points' AS regclass)
                """).getSingleResult()).longValue();
    }
}
