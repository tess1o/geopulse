package org.github.tess1o.geopulse.user.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.Test;
import io.agroal.api.AgroalDataSource;
import io.quarkus.narayana.jta.QuarkusTransaction;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.testsupport.OtherSession;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.github.tess1o.geopulse.user.model.TimelineDisplayPreferences;
import org.github.tess1o.geopulse.user.model.UpdateTimelinePreferencesRequest;

import java.util.concurrent.Executors;

import static org.assertj.core.api.Assertions.assertThat;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class UserConcurrentChangeIntegrationTest {

    @Inject UserService users;
    @Inject TestUserFactory factory;
    @Inject EntityManager em;
    @Inject AgroalDataSource dataSource;

    /** Saving preferences must not bring back what an administrator or the user has changed meanwhile. */
    @Test
    void savingPreferencesKeepsWhatElseWasChangedMeanwhile() throws Exception {
        var user = factory.createUser("concurrent-change").userId();
        try (var executor = Executors.newSingleThreadExecutor(); var other = new OtherSession(dataSource)) {
            other.execute("UPDATE users SET is_active = false, role = 'ADMIN', full_name = 'New name' WHERE id = ?", user);
            var saved = executor.submit(() -> {
                TimelineDisplayPreferences patch = new TimelineDisplayPreferences();
                patch.setPathMaxPoints(77);
                users.updateTimelineDisplayPreferences(user, patch);
            });
            other.awaitBlocked(1);
            other.commit();
            saved.get();
        }

        Object[] row = (Object[]) QuarkusTransaction.requiringNew().call(() -> em.createNativeQuery("""
                SELECT is_active, role, full_name, timeline_display_preferences ->> 'pathMaxPoints' FROM users WHERE id = ?1
                """).setParameter(1, user).getSingleResult());
        assertThat(row).containsExactly(false, "ADMIN", "New name", "77");
    }

    /** It decides where trips end, so the timeline has to be made again. */
    @Test
    void theNumberOfPointsOfAnArrivalIsStructural() {
        var user = factory.createUser("arrival-points").userId();
        UpdateTimelinePreferencesRequest request = new UpdateTimelinePreferencesRequest();
        request.setTripArrivalMinPoints(5);

        assertThat(users.updateTimelinePreferences(user, request)).isEqualTo("structural");
    }
}
