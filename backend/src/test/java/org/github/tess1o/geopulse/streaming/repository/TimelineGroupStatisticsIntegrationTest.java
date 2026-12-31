package org.github.tess1o.geopulse.streaming.repository;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusMock;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.ai.model.AIStayStatsDTO;
import org.github.tess1o.geopulse.ai.model.AITripStatsDTO;
import org.github.tess1o.geopulse.ai.model.StayGroupBy;
import org.github.tess1o.geopulse.ai.model.TripGroupBy;
import org.github.tess1o.geopulse.ai.service.AITimelineTools;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/** How the assistant groups stays and trips by days, weeks and months. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class TimelineGroupStatisticsIntegrationTest {

    @Inject AITimelineTools tools;
    @Inject TimelineSeeder seed;

    /** 30 December 2025 is in the first week of 2026, but not in 2026-12. */
    @Test
    void theLastDaysOfDecemberStayInTheirYear() {
        seed("UTC", "2025-12-30T10:00:00Z", "2026-01-01T10:00:00Z");

        assertThat(stays(StayGroupBy.MONTH)).containsExactly("2026-01", "2025-12");
        assertThat(trips(TripGroupBy.MONTH)).containsExactly("2026-01", "2025-12");
        assertThat(stays(StayGroupBy.WEEK)).containsExactly("2026-W01");
        assertThat(trips(TripGroupBy.WEEK)).containsExactly("2026-W01");
    }

    /** On Kiritimati, 14 hours ahead of UTC, both begin a day later, and one of them in the next month and week. */
    @Test
    void periodsAreThoseOfTheUser() {
        seed("Pacific/Kiritimati", "2025-12-30T12:00:00Z", "2026-01-31T12:00:00Z");

        assertThat(stays(StayGroupBy.DAY)).containsExactly("2026-02-01", "2025-12-31");
        assertThat(trips(TripGroupBy.DAY)).containsExactly("2026-02-01", "2025-12-31");
        assertThat(stays(StayGroupBy.MONTH)).containsExactly("2026-02", "2025-12");
        assertThat(trips(TripGroupBy.MONTH)).containsExactly("2026-02", "2025-12");
    }

    private List<String> stays(StayGroupBy groupBy) {
        return tools.getStayStats("2025-12-01", "2026-02-28", groupBy).stream().map(AIStayStatsDTO::getGroupKey).toList();
    }

    private List<String> trips(TripGroupBy groupBy) {
        return tools.getTripStats("2025-12-01", "2026-02-28", groupBy).stream().map(AITripStatsDTO::getGroupKey).toList();
    }

    private void seed(String timezone, String... starts) {
        UserEntity user = seed.user("group-statistics", timezone);
        FavoritesEntity home = seed.favorite(user, "Home", null, null, 50.45, 30.52);
        for (String start : starts) {
            seed.stay(user, home, Instant.parse(start), 600);
            seed.trip(user, Instant.parse(start).plusSeconds(660), 1000, 600, "WALK");
        }
        CurrentUserService current = mock(CurrentUserService.class);
        when(current.getCurrentUserId()).thenReturn(user.getId());
        when(current.getCurrentUser()).thenReturn(user);
        QuarkusMock.installMockForType(current, CurrentUserService.class);
    }
}
