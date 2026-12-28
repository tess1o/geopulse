package org.github.tess1o.geopulse.streaming.service.trips;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.streaming.model.dto.BoatSetupStatusDTO;
import org.github.tess1o.geopulse.streaming.service.boat.BoatSetupService;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
class BoatWaterEvidenceIntegrationTest {
    private static final Instant START = Instant.parse("2025-02-03T00:00:00Z");
    private static final String DATASET = "water_surface_polygons:boat_evidence_test";

    @Inject
    GpsPointEnvironmentService evidence;

    @Inject
    BoatSetupService boatSetupService;

    @Inject
    TimelineSeeder seed;

    @Inject
    EntityManager entityManager;

    /** The current dataset version; evidence is only saved for the dataset that is installed. */
    private String version;

    @BeforeEach
    void installWaterDataset() {
        tx(() -> entityManager.createNativeQuery("""
                        INSERT INTO geo_dataset_metadata (dataset_name, source_url, feature_count, imported_at)
                        VALUES (:name, 'test', 1, NOW())
                        ON CONFLICT (dataset_name) DO UPDATE SET feature_count = 1, imported_at = NOW()
                        """)
                .setParameter("name", DATASET).executeUpdate());
        version = currentVersion();
    }

    @AfterEach
    void removeWaterDataset() {
        tx(() -> entityManager.createNativeQuery("DELETE FROM geo_dataset_metadata WHERE dataset_name = :name")
                .setParameter("name", DATASET).executeUpdate());
    }

    @Test
    void theRepairAdvancesPastCachedPointsAndEqualTimestamps() {
        UUID user = tx(() -> boatUser(true));
        long first = tx(() -> insertPoint(user, START, 1));
        long second = tx(() -> insertPoint(user, START, 2));
        long third = tx(() -> insertPoint(user, START, 3));
        tx(() -> evidence.enrichPoints(user, List.of(first, second), version));

        assertThat(evidence.isEvidenceReady(user, version)).isFalse();
        assertThat(evidence.countPendingCandidates(user, version)).isEqualTo(3);
        assertThat(evidence.usersNeedingEvidence(version, Integer.MAX_VALUE)).contains(user);
        assertThat(evidence.repairNextPage(user, version, 2))
                .isEqualTo(new GpsPointEnvironmentService.EvidenceBatch(2, false, false));
        assertThat(flagVersion(third)).isNull();
        assertThat(evidence.repairNextPage(user, version, 2))
                .isEqualTo(new GpsPointEnvironmentService.EvidenceBatch(1, true, false));
        assertThat(flagVersion(third)).isEqualTo(version);
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
        assertThat(evidence.countPendingCandidates(user, version)).isZero();
        assertThat(evidence.usersNeedingEvidence(version, Integer.MAX_VALUE)).doesNotContain(user);

        String refreshedVersion = replaceDataset();
        assertThat(evidence.usersNeedingEvidence(refreshedVersion, Integer.MAX_VALUE)).contains(user);
        assertThat(evidence.repairNextPage(user, refreshedVersion, 4).ready()).isTrue();
        assertThat(flagVersion(first)).isEqualTo(refreshedVersion);

        tx(() -> entityManager.createNativeQuery(
                        "UPDATE gps_points SET coordinates = ST_SetSRID(ST_MakePoint(4, 49), 4326) WHERE id = :id")
                .setParameter("id", first).executeUpdate());
        assertThat(flagVersion(first)).isNull();
        assertThat(evidence.isEvidenceReady(user, refreshedVersion)).isFalse();
        assertThat(evidence.repairNextPage(user, refreshedVersion, 4).ready()).isTrue();
        assertThat(flagVersion(first)).isEqualTo(refreshedVersion);
        assertThat(evidence.isEvidenceReady(user, refreshedVersion)).isTrue();
    }

    @Test
    void theRepairRewindsForABackdatedPointAndIgnoresRolledBackWrites() {
        UUID user = tx(() -> {
            UUID id = boatUser(true);
            insertPoint(id, START, 1);
            insertPoint(id, START.plusSeconds(10), 2);
            return id;
        });
        assertThat(evidence.repairNextPage(user, version, 1).ready()).isFalse();
        long older = tx(() -> insertPoint(user, START.minusSeconds(10), 3));
        assertThat(evidence.repairNextPage(user, version, 1).ready()).isFalse();
        assertThat(flagVersion(older)).isEqualTo(version);
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();

        assertThatThrownBy(() -> QuarkusTransaction.requiringNew().run(() -> {
            insertPoint(user, START.minusSeconds(20), 4);
            assertThat(evidence.isEvidenceReady(user, version)).isFalse();
            throw new IllegalStateException("roll back the GPS insert");
        })).isInstanceOf(IllegalStateException.class).hasMessage("roll back the GPS insert");
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
    }

    @Test
    void aReadClassifiesItsRangeInItsOwnTransactionAndKeepsOlderChangesForTheRepair() {
        UUID user = tx(() -> boatUser(true));
        tx(() -> insertPoint(user, START, 1));
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        long older = tx(() -> insertPoint(user, START.minusSeconds(3600), 2));

        long[] written = tx(() -> {
            long imported = insertPoint(user, START.plusSeconds(60), 3);
            // An import's timeline read: its own point is not committed yet.
            assertThat(evidence.classifyForRead(user, version, START, null, 10).classified()).isEqualTo(1);
            assertThat(flagVersion(imported)).isEqualTo(version);
            return new long[]{imported};
        });

        assertThat(flagVersion(written[0])).isEqualTo(version);
        // The backdated point lies before the read; the repair still owes it.
        assertThat(flagVersion(older)).isNull();
        assertThat(evidence.isEvidenceReady(user, version)).isFalse();
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        assertThat(flagVersion(older)).isEqualTo(version);
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
    }

    @Test
    void aReadBeforeTheFirstRepairClassifiesEverythingItReads() {
        UUID user = tx(() -> boatUser(true));
        long before = tx(() -> insertPoint(user, START.minusSeconds(60), 1));
        long read = tx(() -> insertPoint(user, START, 2));

        assertThat(tx(() -> evidence.classifyForRead(user, version, START, null, 1).classified())).isEqualTo(1);

        assertThat(flagVersion(read)).isEqualTo(version);
        assertThat(flagVersion(before)).isNull();
        assertThat(evidence.isEvidenceReady(user, version)).isFalse();
    }

    @Test
    void aBoundedReadLeavesWhatLiesAfterItsEndToTheRepair() {
        UUID user = tx(() -> boatUser(true));
        long inside = tx(() -> insertPoint(user, START.plusSeconds(60), 1));
        long atTheEnd = tx(() -> insertPoint(user, START.plusSeconds(3600), 2));
        Instant until = START.plusSeconds(3600);

        assertThat(tx(() -> evidence.classifyForRead(user, version, START, until, 10).classified())).isEqualTo(1);
        assertThat(flagVersion(inside)).isEqualTo(version);
        assertThat(flagVersion(atTheEnd)).as("the end is exclusive").isNull();

        // A point the reading transaction wrote after the end stays logged for the repair.
        long late = tx(() -> {
            long id = insertPoint(user, START.plusSeconds(7200), 3);
            evidence.classifyForRead(user, version, START, until, 10);
            return id;
        });
        assertThat(flagVersion(late)).isNull();
        assertThat(unclassifiedChanges(user)).isPositive();
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        assertThat(flagVersion(late)).isEqualTo(version);
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
    }

    @Test
    void theFirstRepairOfAFullyClassifiedHistoryFinishesWithoutPaging() {
        UUID user = tx(() -> boatUser(true));
        List<Long> points = tx(() -> List.of(insertPoint(user, START, 1), insertPoint(user, START.plusSeconds(60), 2),
                insertPoint(user, START.plusSeconds(120), 3)));
        tx(() -> evidence.enrichPoints(user, points, version));
        // As after the upgrade: the evidence exists but the repair has never run.
        deleteProgress(user);

        assertThat(evidence.repairNextPage(user, version, 1))
                .isEqualTo(new GpsPointEnvironmentService.EvidenceBatch(0, true, false));
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
        assertThat(tx(() -> evidence.classifyForRead(user, version, START, null, 1).classified())).isZero();
    }

    @Test
    void theFirstRepairStillClassifiesWhatIsMissing() {
        UUID user = tx(() -> boatUser(true));
        long classified = tx(() -> insertPoint(user, START, 1));
        long missing = tx(() -> insertPoint(user, START.plusSeconds(60), 2));
        tx(() -> evidence.enrichPoints(user, List.of(classified), version));

        assertThat(evidence.repairNextPage(user, version, 1).ready()).isFalse();
        assertThat(evidence.repairNextPage(user, version, 1).ready()).isFalse();
        assertThat(evidence.repairNextPage(user, version, 1).ready()).isTrue();
        assertThat(flagVersion(missing)).isEqualTo(version);
    }

    @Test
    void aReadOverManySeparateChangesClassifiesThemAll() {
        UUID user = tx(() -> boatUser(true));
        tx(() -> insertPoint(user, START, 1));
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        // One statement each, an hour apart: as many separate ranges as points.
        List<Long> points = new java.util.ArrayList<>();
        for (int hour = 1; hour <= 80; hour++) {
            Instant when = START.plusSeconds(hour * 3600L);
            points.add(tx(() -> insertPoint(user, when, 1)));
        }

        assertThat(tx(() -> evidence.classifyForRead(user, version, START, null, 1000).classified())).isEqualTo(80);

        assertThat(points).allSatisfy(point -> assertThat(flagVersion(point)).isEqualTo(version));
    }

    @Test
    void aWriterThatLookedUpTheReplacedDatasetCannotOverwriteTheNewEvidence() {
        UUID user = tx(() -> boatUser(true));
        long point = tx(() -> insertPoint(user, START, 1));
        String replaced = version;
        String current = replaceDataset();
        assertThat(evidence.repairNextPage(user, current, 10).ready()).isTrue();
        assertThat(flagVersion(point)).isEqualTo(current);

        // A live save, a timeline read and a repair that looked the version up before the dataset was replaced.
        tx(() -> evidence.enrichPoints(user, List.of(point), replaced));
        assertThat(flagVersion(point)).isEqualTo(current);
        assertThat(tx(() -> evidence.classifyForRead(user, replaced, START, null, 10)).datasetChanged()).isTrue();
        assertThat(evidence.repairNextPage(user, replaced, 10).datasetChanged()).isTrue();

        assertThat(flagVersion(point)).isEqualTo(current);
        assertThat(evidence.isEvidenceReady(user, current)).isTrue();
    }

    @Test
    void usersWithoutBoatLoseTheirLogAndStartOverWhenTheyTurnBoatOn() {
        UUID user = tx(() -> boatUser(true));
        long first = tx(() -> insertPoint(user, START, 1));
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        tx(() -> setBoat(user, false));
        long whileOff = tx(() -> insertPoint(user, START.plusSeconds(60), 2));
        assertThat(changes(user)).isEqualTo(1);

        assertThat(tx(() -> evidence.forgetUsersWithoutBoat(Integer.MAX_VALUE))).isGreaterThanOrEqualTo(1);
        assertThat(changes(user)).isZero();
        assertThat(flagVersion(first)).isEqualTo(version);

        tx(() -> setBoat(user, true));
        assertThat(evidence.isEvidenceReady(user, version)).isFalse();
        assertThat(evidence.usersNeedingEvidence(version, Integer.MAX_VALUE)).contains(user);
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();
        assertThat(flagVersion(whileOff)).isEqualTo(version);
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
    }

    @Test
    void forgettingAUserLooksAtTheirBoatSettingAgainBeforeDroppingTheirProgress() {
        // The cleanup picked the user while Boat was off; they turned it on and finished a repair since.
        UUID user = tx(() -> boatUser(true));
        tx(() -> insertPoint(user, START, 1));
        assertThat(evidence.repairNextPage(user, version, 10).ready()).isTrue();

        assertThat(tx(() -> evidence.forgetUserIfBoatOff(user))).isFalse();
        assertThat(evidence.isEvidenceReady(user, version)).isTrue();
    }

    @Test
    void gpsWritesAreNotLoggedWhileNoWaterDatasetIsInstalled() {
        UUID user = tx(() -> boatUser(false));

        assertThatThrownBy(() -> QuarkusTransaction.requiringNew().run(() -> {
            entityManager.createNativeQuery(
                    "DELETE FROM geo_dataset_metadata WHERE dataset_name LIKE 'water_surface_polygons:%'").executeUpdate();
            insertPoint(user, START, 1);
            assertThat(((Number) entityManager.createNativeQuery(
                            "SELECT count(*) FROM boat_water_evidence_changes WHERE user_id = :user")
                    .setParameter("user", user).getSingleResult()).longValue()).isZero();
            throw new IllegalStateException("put the datasets back");
        })).hasMessage("put the datasets back");

        tx(() -> insertPoint(user, START.plusSeconds(60), 1));
        assertThat(changes(user)).as("logged once a dataset is installed").isEqualTo(1);
    }

    @Test
    void theRepairJobResumesAnInterruptedRepairBeforeStartingNewOnes() {
        UUID interrupted = tx(() -> {
            UUID id = boatUser(true);
            insertPoint(id, START, 1);
            insertPoint(id, START.plusSeconds(60), 1);
            return id;
        });
        assertThat(evidence.repairNextPage(interrupted, version, 1).ready()).isFalse();
        UUID fresh = tx(() -> {
            UUID id = boatUser(true);
            insertPoint(id, START, 1);
            return id;
        });

        List<UUID> order = evidence.usersNeedingEvidence(version, Integer.MAX_VALUE);
        assertThat(order).contains(interrupted, fresh);
        assertThat(order.indexOf(interrupted)).isLessThan(order.indexOf(fresh));
    }

    @Test
    void enablingBoatWithCompleteEvidenceNeedsNoSetupJob() {
        UUID user = tx(() -> boatUser(true));
        List<Long> points = tx(() -> List.of(insertPoint(user, START, 1), insertPoint(user, START.plusSeconds(60), 2)));
        tx(() -> evidence.enrichPoints(user, points, version));
        // As after the upgrade: the evidence exists but the repair has never run.
        deleteProgress(user);

        var response = boatSetupService.startSetup(user);

        assertThat(response.status().status()).isEqualTo(BoatSetupStatusDTO.Status.READY);
        assertThat(tx(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT count(*) FROM boat_environment_jobs WHERE user_id = :user")
                .setParameter("user", user).getSingleResult()).longValue())).isZero();
    }

    private <T> T tx(java.util.concurrent.Callable<T> work) {
        return QuarkusTransaction.requiringNew().call(work);
    }

    private String currentVersion() {
        return tx(() -> evidence.getCurrentEnvironmentDatasetVersion());
    }

    /** As a re-import does: the dataset gets a new version. */
    private String replaceDataset() {
        tx(() -> entityManager.createNativeQuery("""
                        UPDATE geo_dataset_metadata SET imported_at = imported_at + INTERVAL '1 day' WHERE dataset_name = :name
                        """)
                .setParameter("name", DATASET).executeUpdate());
        String replaced = currentVersion();
        assertThat(replaced).isNotEqualTo(version);
        return replaced;
    }

    private UUID boatUser(boolean boatEnabled) {
        UUID user = seed.user("boat-evidence", "UTC").getId();
        entityManager.flush();
        setBoat(user, boatEnabled);
        return user;
    }

    private int setBoat(UUID user, boolean boatEnabled) {
        return entityManager.createNativeQuery(
                        "UPDATE users SET timeline_preferences = CAST(:prefs AS jsonb) WHERE id = :userId")
                .setParameter("prefs", "{\"boatEnabled\":" + boatEnabled + "}")
                .setParameter("userId", user).executeUpdate();
    }

    private long insertPoint(UUID user, Instant when, int longitude) {
        return ((Number) entityManager.createNativeQuery("""
                        INSERT INTO gps_points (user_id, timestamp, coordinates)
                        VALUES (:user, :when, ST_SetSRID(ST_MakePoint(:longitude, 49), 4326)) RETURNING id
                        """)
                .setParameter("user", user).setParameter("when", when).setParameter("longitude", longitude)
                .getSingleResult()).longValue();
    }

    private void deleteProgress(UUID user) {
        tx(() -> entityManager.createNativeQuery("DELETE FROM boat_water_evidence_state WHERE user_id = :user")
                .setParameter("user", user).executeUpdate());
    }

    private long changes(UUID user) {
        return tx(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT count(*) FROM boat_water_evidence_changes WHERE user_id = :user")
                .setParameter("user", user).getSingleResult()).longValue());
    }

    private long unclassifiedChanges(UUID user) {
        return tx(() -> ((Number) entityManager.createNativeQuery("""
                        SELECT count(*) FROM boat_water_evidence_changes
                        WHERE user_id = :user AND classified_version IS DISTINCT FROM :version
                        """)
                .setParameter("user", user).setParameter("version", version).getSingleResult()).longValue());
    }

    private String flagVersion(long point) {
        return QuarkusTransaction.joiningExisting().call(() -> (String) entityManager.createNativeQuery("""
                        SELECT (SELECT environment_dataset_version FROM gps_point_environment WHERE gps_point_id = :point)
                        """)
                .setParameter("point", point).getSingleResult());
    }
}
