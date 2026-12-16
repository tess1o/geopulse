package org.github.tess1o.geopulse.coverage.repository;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.time.LocalDate;
import java.util.List;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * The triggers on {@code gps_points} mark the months a change before the cursor affects, for tracked users only:
 * the month of the point and the next one, since a segment belongs to the month of its later point.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class CoverageMarkingIntegrationTest {

    private static final Instant CURSOR = Instant.parse("2026-03-15T12:00:00Z");
    private static final LocalDate JANUARY = LocalDate.parse("2026-01-01");
    private static final LocalDate FEBRUARY = LocalDate.parse("2026-02-01");
    private static final LocalDate MARCH = LocalDate.parse("2026-03-01");
    private static final LocalDate APRIL = LocalDate.parse("2026-04-01");

    @Inject
    CoverageRepository coverageRepository;

    @Inject
    TimelineSeeder seed;

    @Inject
    EntityManager entityManager;

    @Test
    void untrackedUsersAndPointsAfterTheCursorMarkNothing() {
        UUID untracked = user(false);
        UUID tracked = user(true);

        insert(untracked, "2026-01-10T00:00:00Z", 5.0);
        insert(tracked, "2026-03-20T00:00:00Z", 5.0);

        assertThat(dirtyMonths(untracked)).isEmpty();
        assertThat(dirtyMonths(tracked)).isEmpty();
    }

    @Test
    void backdatedInsertMarksItsMonthAndTheNext() {
        UUID userId = user(true);

        insert(userId, "2026-01-31T23:58:00Z", 5.0);

        assertThat(dirtyMonths(userId)).containsExactly(JANUARY, FEBRUARY);
    }

    @Test
    void pointsCoverageIgnoresMarkNothing() {
        UUID userId = user(true);

        insert(userId, "2026-01-10T00:00:00Z", 80.0);
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, source_type, created_at) " +
                                "VALUES (:userId, 'd', NULL, '2026-01-10T00:00:00Z', 'OWNTRACKS', NOW())")
                .setParameter("userId", userId)
                .executeUpdate());

        assertThat(dirtyMonths(userId)).isEmpty();
    }

    @Test
    void conflictingImportRowsThatInsertNothingMarkNothing() {
        UUID userId = user(true);
        insert(userId, "2026-01-10T00:00:00Z", 5.0);
        clearMarks(userId);

        int inserted = QuarkusTransaction.requiringNew().call(() -> entityManager.createNativeQuery(
                        "INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, source_type, created_at) " +
                                "SELECT user_id, device_id, coordinates, timestamp, accuracy, source_type, NOW() " +
                                "FROM gps_points WHERE user_id = :userId " +
                                "ON CONFLICT DO NOTHING")
                .setParameter("userId", userId)
                .executeUpdate());

        assertThat(inserted).as("the import's points already exist").isZero();
        assertThat(dirtyMonths(userId)).isEmpty();
    }

    @Test
    void updatesMarkOnlyWhenWhatCoverageReadsChanged() {
        UUID userId = user(true);
        long pointId = insert(userId, "2026-01-10T00:00:00Z", 5.0);
        clearMarks(userId);

        update("UPDATE gps_points SET battery = 50, velocity = 3 WHERE id = :id", pointId);
        assertThat(dirtyMonths(userId)).as("telemetry").isEmpty();

        update("UPDATE gps_points SET coordinates = ST_Translate(coordinates, 0.001, 0) WHERE id = :id", pointId);
        assertThat(dirtyMonths(userId)).as("moved").containsExactly(JANUARY, FEBRUARY);
        clearMarks(userId);

        update("UPDATE gps_points SET accuracy = 80 WHERE id = :id", pointId);
        assertThat(dirtyMonths(userId)).as("no longer usable").containsExactly(JANUARY, FEBRUARY);
        clearMarks(userId);

        update("UPDATE gps_points SET timestamp = '2026-03-01T10:00:00Z' WHERE id = :id", pointId);
        assertThat(dirtyMonths(userId)).as("an unusable point moving marks nothing")
                .isEmpty();

        update("UPDATE gps_points SET timestamp = '2026-01-10T00:00:00Z', accuracy = 5 WHERE id = :id", pointId);
        clearMarks(userId);
        update("UPDATE gps_points SET timestamp = '2026-03-01T10:00:00Z' WHERE id = :id", pointId);
        assertThat(dirtyMonths(userId)).as("moved to another month: both months are rebuilt")
                .containsExactly(JANUARY, FEBRUARY, MARCH, APRIL);
    }

    @Test
    void pointsMovedAcrossTheCursorMarkTheSideBeforeIt() {
        UUID userId = user(true);
        long late = insert(userId, "2026-03-20T00:00:00Z", 5.0);

        update("UPDATE gps_points SET timestamp = '2026-02-10T00:00:00Z' WHERE id = :id", late);
        assertThat(dirtyMonths(userId)).as("moved behind the cursor").containsExactly(FEBRUARY, MARCH);
        clearMarks(userId);

        update("UPDATE gps_points SET timestamp = '2026-03-25T00:00:00Z' WHERE id = :id", late);
        assertThat(dirtyMonths(userId)).as("moved past the cursor").containsExactly(FEBRUARY, MARCH);
    }

    @Test
    void deletesMarkTheirMonths() {
        UUID userId = user(true);
        long before = insert(userId, "2026-01-10T00:00:00Z", 5.0);
        long after = insert(userId, "2026-03-20T00:00:00Z", 5.0);
        clearMarks(userId);

        update("DELETE FROM gps_points WHERE id = :id", after);
        assertThat(dirtyMonths(userId)).isEmpty();
        update("DELETE FROM gps_points WHERE id = :id", before);
        assertThat(dirtyMonths(userId)).containsExactly(JANUARY, FEBRUARY);
    }

    @Test
    void trackingContinuesWhileCoverageIsOff() {
        UUID userId = user(true);
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "UPDATE users SET coverage_enabled = false WHERE id = :userId")
                .setParameter("userId", userId)
                .executeUpdate());

        insert(userId, "2026-01-10T00:00:00Z", 5.0);

        assertThat(dirtyMonths(userId)).containsExactly(JANUARY, FEBRUARY);
    }

    @Test
    void aMonthMarkedAgainWhileItIsRebuiltStaysMarked() {
        UUID userId = user(true);
        insert(userId, "2026-01-10T00:00:00Z", 5.0);
        long readVersion = QuarkusTransaction.requiringNew().call(() ->
                coverageRepository.findDirtyMonthVersion(userId, JANUARY));

        insert(userId, "2026-01-11T00:00:00Z", 5.0);
        QuarkusTransaction.requiringNew().run(() -> coverageRepository.unmarkMonth(userId, JANUARY, readVersion));

        assertThat(dirtyMonths(userId)).contains(JANUARY);
    }

    private UUID user(boolean tracked) {
        return QuarkusTransaction.requiringNew().call(() -> {
            UserEntity user = seed.user("coverage-marking", "UTC");
            user.setCoverageEnabled(true);
            entityManager.flush();
            entityManager.createNativeQuery(
                            "INSERT INTO coverage_state (user_id, tracking, last_processed, last_processed_point_id) " +
                                    "VALUES (:userId, :tracked, :cursor, 9223372036854775807)")
                    .setParameter("userId", user.getId())
                    .setParameter("tracked", tracked)
                    .setParameter("cursor", CURSOR)
                    .executeUpdate();
            return user.getId();
        });
    }

    private long insert(UUID userId, String timestamp, Double accuracy) {
        return QuarkusTransaction.requiringNew().call(() -> seed.gpsPoint(
                entityManager.find(UserEntity.class, userId), Instant.parse(timestamp), 50.45, 30.52, accuracy).getId());
    }

    private void update(String sql, long pointId) {
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(sql)
                .setParameter("id", pointId)
                .executeUpdate());
    }

    private void clearMarks(UUID userId) {
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "DELETE FROM coverage_dirty_months WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate());
    }

    @SuppressWarnings("unchecked")
    private List<LocalDate> dirtyMonths(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object>) entityManager.createNativeQuery(
                        "SELECT month FROM coverage_dirty_months WHERE user_id = :userId ORDER BY month")
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(value -> value instanceof LocalDate date ? date : ((java.sql.Date) value).toLocalDate())
                .toList());
    }
}
