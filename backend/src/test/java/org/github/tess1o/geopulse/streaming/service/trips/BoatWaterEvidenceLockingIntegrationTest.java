package org.github.tess1o.geopulse.streaming.service.trips;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.streaming.service.StreamingTimelineGenerationService;
import org.github.tess1o.geopulse.streaming.service.boat.BoatSetupService;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.time.Duration;
import java.time.Instant;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.Callable;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.fail;

/**
 * Boat water evidence must never make GPS writes, timeline generation or the repair job wait on another
 * transaction's evidence bookkeeping. Each test holds a transaction open in a second thread and checks that the
 * other side finishes on its own.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
class BoatWaterEvidenceLockingIntegrationTest {
    private static final Instant START = Instant.parse("2025-03-03T08:00:00Z");
    private static final String DATASET = "water_surface_polygons:boat_locking_test";
    private static final String LAKE_SOURCE = "boat-locking-test-lake";
    private static final Duration PATIENCE = Duration.ofSeconds(20);

    @Inject
    GpsPointEnvironmentService evidence;

    @Inject
    BoatSetupService boatSetupService;

    @Inject
    StreamingTimelineGenerationService generation;

    @Inject
    TimelineSeeder seed;

    @Inject
    EntityManager entityManager;

    private final ExecutorService executor = Executors.newCachedThreadPool();
    private String version;

    @BeforeEach
    void installWaterDataset() {
        QuarkusTransaction.requiringNew().run(() -> {
            entityManager.createNativeQuery("""
                    INSERT INTO geo_dataset_metadata (dataset_name, source_url, feature_count, imported_at)
                    VALUES (:name, 'test', 1, NOW())
                    ON CONFLICT (dataset_name) DO UPDATE SET feature_count = 1
                    """).setParameter("name", DATASET).executeUpdate();
            // A lake covering longitudes 10..11 and latitudes 49..50.
            entityManager.createNativeQuery("""
                    INSERT INTO water_surface_polygons (source, water_type, geom)
                    VALUES (:source, 'lake', ST_Multi(ST_MakeEnvelope(10, 49, 11, 50, 4326)))
                    """).setParameter("source", LAKE_SOURCE).executeUpdate();
        });
        version = QuarkusTransaction.requiringNew().call(() -> evidence.getCurrentEnvironmentDatasetVersion());
    }

    @AfterEach
    void removeWaterDataset() {
        cancelLockWaiters();
        executor.shutdownNow();
        QuarkusTransaction.requiringNew().run(() -> {
            entityManager.createNativeQuery("DELETE FROM geo_dataset_metadata WHERE dataset_name = :name")
                    .setParameter("name", DATASET).executeUpdate();
            entityManager.createNativeQuery("DELETE FROM water_surface_polygons WHERE source = :source")
                    .setParameter("source", LAKE_SOURCE).executeUpdate();
        });
    }

    @Test
    void aGpsWriteDoesNotWaitForAnotherOpenGpsWriteOfTheSameUser() throws Exception {
        // Boat is off: the bookkeeping must not serialize ordinary users either.
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(false));

        try (OpenTransaction importing = open(() -> insertPoint(user, START, 3.0))) {
            within(() -> QuarkusTransaction.requiringNew().call(() -> {
                lockTimeout();
                return insertPoint(user, START.plusSeconds(3600), 3.1);
            }));
        }
    }

    @Test
    void aCoordinateEditDoesNotWaitForTheRepairsProgressLock() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        long point = QuarkusTransaction.requiringNew().call(() -> insertPoint(user, START, 3.0));
        boatSetupService.ensureReadyForEnabledUserInBackground(user);

        // A repair holds the user's progress row for each of its pages. The points of a page it classifies stay
        // locked only for that page's short transaction.
        try (OpenTransaction repairing = open(() -> lockEvidenceProgress(user))) {
            within(() -> {
                QuarkusTransaction.requiringNew().run(() -> {
                    lockTimeout();
                    entityManager.createNativeQuery("""
                                    UPDATE gps_points SET coordinates = ST_SetSRID(ST_MakePoint(10.5, 49.5), 4326)
                                    WHERE id = :id
                                    """)
                            .setParameter("id", point).executeUpdate();
                });
                return null;
            });
        }
    }

    @Test
    void timelineGenerationDoesNotWaitForAnOpenImportOfTheSameUser() throws Exception {
        // Committed history the repair has not classified yet.
        UUID user = QuarkusTransaction.requiringNew().call(() -> {
            UUID id = user(true);
            insertTrack(id, START);
            return id;
        });

        // The import wrote a point and its timeline generation classified what it reads, in its open transaction.
        try (OpenTransaction importing = open(() -> {
            insertPoint(user, START.plusSeconds(86_400), 3.0);
            evidence.classifyForRead(user, version, START, null, 25_000);
        })) {
            within(() -> {
                generation.generateTimelineFromTimestamp(user, START, null, "manual");
                return null;
            });
        }
        assertThat(waterFlag(firstPoint(user))).isFalse();
    }

    @Test
    void aCoordinateEditDoesNotWaitForAnOpenTimelineGeneration() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> {
            UUID id = user(true);
            insertTrack(id, START);
            return id;
        });
        long point = firstPoint(user);

        // An import's or a long generation's read of history the repair has not classified yet.
        try (OpenTransaction generating = open(() -> evidence.classifyForRead(user, version, START, null, 25_000))) {
            within(() -> {
                QuarkusTransaction.requiringNew().run(() -> {
                    lockTimeout();
                    entityManager.createNativeQuery("""
                                    UPDATE gps_points SET coordinates = ST_SetSRID(ST_MakePoint(10.5, 49.5), 4326)
                                    WHERE id = :id
                                    """)
                            .setParameter("id", point).executeUpdate();
                });
                return null;
            });
        }
        assertThat(waterFlag(point)).as("the evidence of the old position was dropped").isNull();
    }

    @Test
    void aReadClassifiesThePointsItsOwnTransactionLockedItself() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        long point = QuarkusTransaction.requiringNew().call(() -> insertPoint(user, START, 3.0));

        // The transaction moved a committed point onto the lake before reading: only it can classify that point.
        within(() -> {
            QuarkusTransaction.requiringNew().run(() -> {
                entityManager.createNativeQuery("""
                                UPDATE gps_points SET coordinates = ST_SetSRID(ST_MakePoint(10.5, 49.5), 4326)
                                WHERE id = :id
                                """)
                        .setParameter("id", point).executeUpdate();
                evidence.classifyForRead(user, version, START, null, 25_000);
            });
            return null;
        });

        assertThat(waterFlag(point)).as("the moved point is on the lake").isTrue();
    }

    @ParameterizedTest
    @ValueSource(strings = {"import", "manual"})
    void timelineGenerationClassifiesThePointsItsOwnTransactionWrote(String trigger) throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));

        within(() -> {
            QuarkusTransaction.requiringNew().run(() -> {
                insertTrack(user, START);
                insertPoint(user, START.plusSeconds(7_200), 10.5);
                generation.generateTimelineFromTimestamp(user, START, null, trigger);
            });
            return null;
        });

        List<Object[]> flags = QuarkusTransaction.requiringNew().call(() -> entityManager.createNativeQuery("""
                        SELECT ST_X(gp.coordinates), env.on_water
                        FROM gps_points gp
                        LEFT JOIN gps_point_environment env
                               ON env.gps_point_id = gp.id AND env.environment_dataset_version = :version
                        WHERE gp.user_id = :user
                        ORDER BY gp.timestamp
                        """, Object[].class)
                .setParameter("user", user).setParameter("version", version).getResultList());
        assertThat(flags).isNotEmpty().allSatisfy(row ->
                assertThat(row[1]).as("water flag at longitude %s", row[0])
                        .isEqualTo(((Number) row[0]).doubleValue() > 10));
        // It classified what it wrote, so nothing it wrote is left for the repair.
        assertThat(QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery("""
                        SELECT count(*) FROM boat_water_evidence_changes
                        WHERE user_id = :user AND classified_version IS DISTINCT FROM :version
                        """)
                .setParameter("user", user).setParameter("version", version)
                .getSingleResult()).longValue())).isZero();
    }

    @Test
    void theRepairJobDoesNotWaitForAUserWhoseProgressIsBusy() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        QuarkusTransaction.requiringNew().run(() -> insertPoint(user, START, 3.0));
        boatSetupService.ensureReadyForEnabledUserInBackground(user);
        QuarkusTransaction.requiringNew().run(() -> insertPoint(user, START.minusSeconds(3600), 3.0));

        try (OpenTransaction repairing = open(() -> lockEvidenceProgress(user))) {
            assertThat(within(() -> boatSetupService.ensureReadyForEnabledUserInBackground(user)))
                    .as("left for a later run").isFalse();
        }
    }

    @Test
    void theRepairJobDoesNotWaitForAnotherTransactionClassifyingTheSamePoints() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        long point = QuarkusTransaction.requiringNew().call(() -> insertPoint(user, START, 3.0));

        // An import's timeline generation classifies the user's pending points inside its own long transaction.
        try (OpenTransaction importing = open(() -> evidence.enrichPoints(user, List.of(point), version))) {
            assertThat(within(() -> boatSetupService.ensureReadyForEnabledUserInBackground(user)))
                    .as("left for a later run").isFalse();
        }
    }

    @Test
    void forgettingAUserWithoutBoatDoesNotWaitForTheirRepairAndKeepsTheirLog() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> {
            UUID id = user(false);
            insertPoint(id, START, 3.0);
            // A repair that started while the user still had Boat.
            entityManager.createNativeQuery("INSERT INTO boat_water_evidence_state (user_id) VALUES (:user)")
                    .setParameter("user", id).executeUpdate();
            return id;
        });

        try (OpenTransaction repairing = open(() -> lockEvidenceProgress(user))) {
            within(() -> evidence.forgetUsersWithoutBoat(Integer.MAX_VALUE));
            assertThat(changes(user)).as("kept while the repair runs").isEqualTo(1);
        }

        within(() -> evidence.forgetUsersWithoutBoat(Integer.MAX_VALUE));
        assertThat(changes(user)).isZero();
        assertThat(QuarkusTransaction.requiringNew().call(() -> evidence.isEvidenceReady(user, version))).isFalse();
    }

    @Test
    void aPointClassifiedAgainstTheOldDatasetIsRepairedForTheNewOne() throws Exception {
        String oldVersion = version;
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        QuarkusTransaction.requiringNew().run(() -> insertPoint(user, START, 3.0));
        assertThat(evidence.repairNextPage(user, oldVersion, 100).ready()).isTrue();

        long[] point = new long[1];
        String newVersion;
        // A live save classified against the dataset it saw, committing after the new dataset's repair finished.
        try (OpenTransaction saving = openCommitting(() -> {
            point[0] = insertPoint(user, START.plusSeconds(60), 3.0);
            evidence.enrichPoints(user, List.of(point[0]), oldVersion);
        })) {
            newVersion = replaceDataset();
            assertThat(evidence.repairNextPage(user, newVersion, 100).ready()).isTrue();
        }

        assertThat(QuarkusTransaction.requiringNew().call(() -> evidence.isEvidenceReady(user, newVersion))).isFalse();
        assertThat(evidence.repairNextPage(user, newVersion, 100).ready()).isTrue();
        assertThat(flagVersion(point[0])).isEqualTo(newVersion);
    }

    @Test
    void aRepairWaitingForACoordinateEditClassifiesTheNewCoordinates() throws Exception {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        long point = QuarkusTransaction.requiringNew().call(() -> insertPoint(user, START, 3.0));

        Future<Boolean> repair;
        try (OpenTransaction editing = openCommitting(() -> entityManager.createNativeQuery("""
                        UPDATE gps_points SET coordinates = ST_SetSRID(ST_MakePoint(10.5, 49.5), 4326) WHERE id = :id
                        """)
                .setParameter("id", point).executeUpdate())) {
            repair = executor.submit(() -> boatSetupService.ensureReadyForEnabledUserInBackground(user));
            awaitLockWaiter();
        }
        assertThat(repair.get(PATIENCE.toSeconds(), TimeUnit.SECONDS)).isTrue();
        boatSetupService.ensureReadyForEnabledUserInBackground(user);

        assertThat(waterFlag(point)).as("the moved point is on the lake").isTrue();
    }

    @Test
    void liveClassificationKeepsAReadyUserReady() {
        UUID user = QuarkusTransaction.requiringNew().call(() -> user(true));
        QuarkusTransaction.requiringNew().run(() -> insertPoint(user, START, 3.0));
        boatSetupService.ensureReadyForEnabledUserInBackground(user);
        assertThat(QuarkusTransaction.requiringNew().call(() -> evidence.isEvidenceReady(user, version))).isTrue();

        // What GpsPointService does for a live point: save it and classify it in the same transaction.
        QuarkusTransaction.requiringNew().run(() -> {
            long live = insertPoint(user, START.plusSeconds(60), 10.5);
            evidence.enrichPoints(user, List.of(live), version);
        });

        assertThat(QuarkusTransaction.requiringNew().call(() -> evidence.isEvidenceReady(user, version))).isTrue();
    }

    // --- helpers ---

    /** As a re-import does: the dataset gets a new version. */
    private String replaceDataset() {
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery("""
                        UPDATE geo_dataset_metadata SET imported_at = imported_at + INTERVAL '1 day' WHERE dataset_name = :name
                        """)
                .setParameter("name", DATASET).executeUpdate());
        String replaced = QuarkusTransaction.requiringNew().call(() -> evidence.getCurrentEnvironmentDatasetVersion());
        assertThat(replaced).isNotEqualTo(version);
        return replaced;
    }

    private UUID user(boolean boatEnabled) {
        UUID user = seed.user("boat-locking", "UTC").getId();
        entityManager.flush();
        entityManager.createNativeQuery("UPDATE users SET timeline_preferences = CAST(:prefs AS jsonb) WHERE id = :userId")
                .setParameter("prefs", "{\"boatEnabled\":" + boatEnabled + "}")
                .setParameter("userId", user).executeUpdate();
        return user;
    }

    /** One hour standing still on land at longitude 3, a point a minute. */
    private void insertTrack(UUID user, Instant from) {
        for (int minute = 0; minute <= 60; minute++) {
            insertPoint(user, from.plusSeconds(minute * 60L), 3.0);
        }
    }

    private long insertPoint(UUID user, Instant when, double longitude) {
        return ((Number) entityManager.createNativeQuery("""
                        INSERT INTO gps_points (user_id, timestamp, coordinates, accuracy, velocity)
                        VALUES (:user, :when, ST_SetSRID(ST_MakePoint(:longitude, 49.5), 4326), 5, 0)
                        RETURNING id
                        """)
                .setParameter("user", user).setParameter("when", when).setParameter("longitude", longitude)
                .getSingleResult()).longValue();
    }

    private void lockEvidenceProgress(UUID user) {
        List<?> locked = entityManager.createNativeQuery(
                        "SELECT user_id FROM boat_water_evidence_state WHERE user_id = :user FOR UPDATE")
                .setParameter("user", user).getResultList();
        assertThat(locked).as("the user's evidence progress row").hasSize(1);
    }

    private long firstPoint(UUID user) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT id FROM gps_points WHERE user_id = :user ORDER BY timestamp, id LIMIT 1")
                .setParameter("user", user).getSingleResult()).longValue());
    }

    private Boolean waterFlag(long point) {
        List<?> flags = QuarkusTransaction.requiringNew().call(() -> entityManager.createNativeQuery("""
                        SELECT on_water FROM gps_point_environment
                        WHERE gps_point_id = :id AND environment_dataset_version = :version
                        """)
                .setParameter("id", point).setParameter("version", version).getResultList());
        return flags.isEmpty() ? null : (Boolean) flags.getFirst();
    }

    /** Fails the calling statement instead of letting it queue behind another transaction's lock. */
    private void lockTimeout() {
        entityManager.createNativeQuery("SET LOCAL lock_timeout = '3s'").executeUpdate();
    }

    private <T> T within(Callable<T> work) throws Exception {
        Future<T> result = executor.submit(work);
        try {
            return result.get(PATIENCE.toSeconds(), TimeUnit.SECONDS);
        } catch (TimeoutException e) {
            String waits = lockWaits();
            cancelLockWaiters();
            fail("Still waiting after %s: %s", PATIENCE, waits);
            return null;
        } catch (ExecutionException e) {
            throw new AssertionError("Failed instead of finishing on its own", e.getCause());
        }
    }

    private String lockWaits() {
        return String.valueOf(QuarkusTransaction.requiringNew().call(() -> entityManager.createNativeQuery("""
                SELECT string_agg(left(query, 120), ' | ') FROM pg_stat_activity
                WHERE datname = current_database() AND wait_event_type = 'Lock'
                """).getSingleResult()));
    }

    /** Unblocks a statement stuck behind a lock so a failed test does not hang the ones after it. */
    private void cancelLockWaiters() {
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery("""
                SELECT pg_cancel_backend(pid) FROM pg_stat_activity
                WHERE datname = current_database() AND pid <> pg_backend_pid() AND wait_event_type = 'Lock'
                """).getResultList());
    }

    private OpenTransaction open(Runnable work) throws Exception {
        return new OpenTransaction(work, false);
    }

    /** Like {@link #open} but commits on close. */
    private OpenTransaction openCommitting(Runnable work) throws Exception {
        return new OpenTransaction(work, true);
    }

    private void awaitLockWaiter() throws InterruptedException {
        for (int attempt = 0; attempt < 50; attempt++) {
            if (lockWaits() != null && !"null".equals(lockWaits())) {
                return;
            }
            Thread.sleep(100);
        }
        fail("Nothing started waiting for the open transaction");
    }

    private long changes(UUID user) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT count(*) FROM boat_water_evidence_changes WHERE user_id = :user")
                .setParameter("user", user).getSingleResult()).longValue());
    }

    private String flagVersion(long point) {
        return QuarkusTransaction.requiringNew().call(() -> (String) entityManager.createNativeQuery(
                        "SELECT (SELECT environment_dataset_version FROM gps_point_environment WHERE gps_point_id = :point)")
                .setParameter("point", point).getSingleResult());
    }

    /** A transaction that did {@code work} and stays open until closed, then rolls back or commits. */
    private final class OpenTransaction implements AutoCloseable {
        private final CountDownLatch done = new CountDownLatch(1);
        private final CountDownLatch release = new CountDownLatch(1);
        private final Future<?> transaction;

        private OpenTransaction(Runnable work, boolean commit) throws Exception {
            transaction = executor.submit(() -> QuarkusTransaction.requiringNew().run(() -> {
                work.run();
                entityManager.flush();
                done.countDown();
                try {
                    release.await();
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                }
                if (!commit) {
                    throw new RolledBack();
                }
            }));
            if (!done.await(PATIENCE.toSeconds(), TimeUnit.SECONDS)) {
                if (transaction.isDone()) {
                    transaction.get();
                }
                fail("The open transaction did not start");
            }
        }

        @Override
        public void close() throws Exception {
            release.countDown();
            try {
                transaction.get(PATIENCE.toSeconds(), TimeUnit.SECONDS);
            } catch (ExecutionException e) {
                if (!(e.getCause() instanceof RolledBack)) {
                    throw e;
                }
            }
        }
    }

    private static final class RolledBack extends RuntimeException {
    }
}
