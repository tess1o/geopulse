package org.github.tess1o.geopulse.trips;

import io.quarkus.test.TestTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.trips.model.entity.TripEntity;
import org.github.tess1o.geopulse.trips.model.entity.TripStatus;
import org.github.tess1o.geopulse.trips.repository.TripRepository;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.time.Instant;

import static org.assertj.core.api.Assertions.assertThat;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class PastPlannedTripsIntegrationTest {

    @Inject TripRepository trips;
    @Inject TimelineSeeder seed;

    /** The stored status of a trip that was planned in advance stays UPCOMING until somebody edits it. */
    @Test
    @TestTransaction
    void aTripPlannedInAdvanceHasBeenTakenOnceItHasBegun() {
        UserEntity user = seed.user("planned-trips", "UTC");
        Instant now = Instant.now();
        trip(user, "Lisbon", now.minus(Duration.ofDays(30)), TripStatus.UPCOMING);
        trip(user, "Under way", now.minus(Duration.ofDays(1)), TripStatus.UPCOMING);
        trip(user, "Cancelled", now.minus(Duration.ofDays(20)), TripStatus.CANCELLED);
        trip(user, "Next year", now.plus(Duration.ofDays(5)), TripStatus.UPCOMING);

        assertThat(trips.findTakenStartingBetween(user.getId(), now.minus(Duration.ofDays(60)), now.plus(Duration.ofDays(60))))
                .extracting(TripEntity::getName).containsExactly("Lisbon", "Under way");
    }

    private void trip(UserEntity user, String name, Instant start, TripStatus status) {
        trips.persist(TripEntity.builder().user(user).name(name).startTime(start).endTime(start.plus(Duration.ofDays(3))).status(status).build());
    }
}
