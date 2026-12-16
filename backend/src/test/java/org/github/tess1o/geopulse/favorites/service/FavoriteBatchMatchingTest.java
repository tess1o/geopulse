package org.github.tess1o.geopulse.favorites.service;

import jakarta.enterprise.event.Event;
import org.eclipse.microprofile.context.ManagedExecutor;
import org.github.tess1o.geopulse.favorites.mapper.FavoriteLocationMapper;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationType;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationsDto;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.geocoding.service.GeocodingService;
import org.github.tess1o.geopulse.geocoding.service.ReconciliationJobProgressService;
import org.github.tess1o.geopulse.geocoding.service.UserLocationNormalizationService;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.streaming.config.TimelineConfig;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.streaming.events.FavoriteRenamedEvent;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.streaming.service.AsyncTimelineGenerationService;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.locationtech.jts.geom.Point;

import java.time.Duration;
import java.time.Instant;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * Issue #663: stays at one coordinate share their favorite while the same favorites apply, so a timeline with many
 * visits to one place matches that place once per period between the user's favorite dates, not once per visit.
 */
@Tag("unit")
class FavoriteBatchMatchingTest {

    private static final UUID USER = UUID.randomUUID();
    private static final Instant NOON = Instant.parse("2026-09-08T12:00:00Z");
    private static final Point HOME = GeoUtils.createPoint(24.031, 49.842);

    private final FavoritesRepository repository = mock(FavoritesRepository.class);
    private final List<List<Instant>> lookedUp = new ArrayList<>();
    private FavoriteLocationService service;

    @BeforeEach
    @SuppressWarnings("unchecked")
    void setUp() {
        TimelineConfigurationProvider configuration = mock(TimelineConfigurationProvider.class);
        when(configuration.getConfigurationForUser(USER))
                .thenReturn(TimelineConfig.builder().staypointRadiusMeters(50).build());
        when(repository.findByPointsBatch(eq(USER), anyList(), anyList(), anyInt(), anyInt())).thenAnswer(call -> {
            List<Instant> instants = call.getArgument(2);
            lookedUp.add(List.copyOf(instants));
            List<FavoritesEntity> found = new ArrayList<>();
            for (Instant at : instants) {
                found.add(at.isBefore(NOON) ? favorite(1, "Dark Horse Coffee") : favorite(2, "Vanilla Hair & Beauty"));
            }
            return found;
        });
        service = new FavoriteLocationService(repository, new FavoriteLocationMapper(), mock(GeocodingService.class),
                mock(Event.class), mock(AsyncTimelineGenerationService.class),
                mock(ReconciliationJobProgressService.class), configuration, mock(ManagedExecutor.class),
                mock(UserLocationNormalizationService.class), mock(TimelineRebuildRequestRepository.class),
                mock(FavoriteHistoryService.class));
    }

    @Test
    void visitsToOnePlaceAreMatchedOncePerPeriodOfItsFavorites() {
        when(repository.periodBoundsMicros(USER)).thenReturn(new long[]{ChronoUnit.MICROS.between(Instant.EPOCH, NOON)});
        List<Instant> visits = new ArrayList<>();
        for (int hour = 0; hour < 24; hour++) {
            visits.add(NOON.minus(Duration.ofHours(12)).plus(Duration.ofHours(hour)));
        }

        List<FavoriteLocationsDto> names = service.findByPointsBatch(USER, Collections.nCopies(visits.size(), HOME),
                visits);

        assertThat(lookedUp).hasSize(1);
        assertThat(lookedUp.getFirst()).as("one lookup before noon, one from noon on").hasSize(2);
        for (int i = 0; i < visits.size(); i++) {
            assertThat(names.get(i).getPoints().getFirst().getName()).isEqualTo(
                    visits.get(i).isBefore(NOON) ? "Dark Horse Coffee" : "Vanilla Hair & Beauty");
        }
    }

    @Test
    void withoutDatedFavoritesEachCoordinateIsMatchedOnce() {
        when(repository.periodBoundsMicros(USER)).thenReturn(new long[0]);
        List<Instant> visits = List.of(NOON.minusSeconds(3600), NOON.minusSeconds(60), NOON.minusSeconds(1));

        service.findByPointsBatch(USER, Collections.nCopies(visits.size(), HOME), visits);

        assertThat(lookedUp.getFirst()).hasSize(1);
    }

    private static FavoritesEntity favorite(long id, String name) {
        UserEntity user = new UserEntity();
        user.setId(USER);
        return FavoritesEntity.builder().id(id).name(name).user(user).type(FavoriteLocationType.POINT)
                .geometry(HOME).build();
    }
}
