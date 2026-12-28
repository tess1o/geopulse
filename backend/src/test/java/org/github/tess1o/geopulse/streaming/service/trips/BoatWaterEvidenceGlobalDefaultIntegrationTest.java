package org.github.tess1o.geopulse.streaming.service.trips;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.QuarkusTestProfile;
import io.quarkus.test.junit.TestProfile;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.Map;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;

/** Users who have Boat because the server enables it by default need their water evidence repaired too. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@TestProfile(BoatWaterEvidenceGlobalDefaultIntegrationTest.BoatOnByDefault.class)
class BoatWaterEvidenceGlobalDefaultIntegrationTest {
    private static final String VERSION = "boat-global-default-test-v1";

    @Inject
    GpsPointEnvironmentService evidence;

    @Inject
    TimelineSeeder seed;

    @Inject
    EntityManager entityManager;

    @Test
    void theRepairJobFindsUsersWhoInheritBoat() {
        UUID inherits = QuarkusTransaction.requiringNew().call(() -> userWithPoint("{}"));
        UUID optedOut = QuarkusTransaction.requiringNew().call(() -> userWithPoint("{\"boatEnabled\":false}"));

        assertThat(evidence.usersNeedingEvidence(VERSION, Integer.MAX_VALUE))
                .contains(inherits)
                .doesNotContain(optedOut);
    }

    private UUID userWithPoint(String preferences) {
        UUID user = seed.user("boat-default", "UTC").getId();
        entityManager.flush();
        entityManager.createNativeQuery("UPDATE users SET timeline_preferences = CAST(:prefs AS jsonb) WHERE id = :user")
                .setParameter("prefs", preferences)
                .setParameter("user", user).executeUpdate();
        entityManager.createNativeQuery("""
                        INSERT INTO gps_points (user_id, timestamp, coordinates)
                        VALUES (:user, :when, ST_SetSRID(ST_MakePoint(3, 49), 4326))
                        """)
                .setParameter("user", user).setParameter("when", Instant.parse("2025-04-01T00:00:00Z"))
                .executeUpdate();
        return user;
    }

    public static class BoatOnByDefault implements QuarkusTestProfile {
        @Override
        public Map<String, String> getConfigOverrides() {
            return Map.of("geopulse.timeline.travel.classification.boat.enabled", "true");
        }
    }
}
