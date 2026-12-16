package org.github.tess1o.geopulse.streaming.rebuild;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.AddAreaToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.AddPointToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationsDto;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.favorites.model.SplitFavoriteDto;
import org.github.tess1o.geopulse.favorites.service.FavoriteHistoryService;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.shared.api.ApiErrorCode;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.favorites.service.FavoriteLocationService;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.locationtech.jts.geom.Point;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * Issue #663: a favorite replaced from a date, such as a café that became a hair salon at the same address, keeps
 * naming the visits before that date, and the new favorite names the visits from then on. Each stay takes the
 * favorite valid when it starts, and only the timeline from the replacement date is rebuilt.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class FavoriteReplacementIntegrationTest {

    private static final Instant NOON = at("12:00");

    @Inject
    TimelineReplayHarness harness;

    @Inject
    FavoriteLocationService favorites;

    @Inject
    TimelineStayRepository stays;

    @Inject
    FavoriteHistoryService history;

    @Inject
    FavoritesRepository favoritesRepository;

    @BeforeEach
    void setUp() {
        GeocodingTestMocks.install();
    }

    @Test
    void visitsBeforeTheReplacementKeepTheOldNameAndLaterOnesTakeTheNew() {
        UUID userId = harness.createUser("favorite-replace");
        Track track = new Track();
        double[] cafe = track.place(49.8350, 24.0750);
        double[] home = track.place(49.8420, 24.0310);
        track.stay(cafe, at("08:00"), at("09:00"), 5)
                .drive(cafe, home, at("09:01"), at("09:20"))
                .stay(home, at("09:21"), at("13:00"), 5)
                .drive(home, cafe, at("13:01"), at("13:20"))
                .stay(cafe, at("13:21"), at("14:30"), 5)
                .drive(cafe, home, at("14:31"), at("14:50"))
                .stay(home, at("14:51"), at("16:00"), 5);
        harness.ingest(userId, track.messages());
        favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", cafe[0], cafe[1]));
        harness.fullRebuild(userId);
        long darkHorse = favorites.getFavorites(userId).getPoints().getFirst().getId();
        assertThat(stayNames(userId)).containsEntry(at("08:00"), "Dark Horse Coffee")
                .containsEntry(at("13:21"), "Dark Horse Coffee");

        FavoritesEntity vanilla = split(userId, darkHorse, NOON, "Vanilla Hair & Beauty");

        // Only the timeline from the replacement date waits for a rebuild, which the real-time job runs
        assertThat(harness.pendingRebuild(userId)).hasValueSatisfying(request ->
                assertThat(request.rebuildFrom()).isEqualTo(NOON));
        harness.process(userId);

        assertThat(stayNames(userId)).containsEntry(at("08:00"), "Dark Horse Coffee")
                .containsEntry(at("13:21"), "Vanilla Hair & Beauty");
        assertThat(stayFavorite(userId, at("08:00"))).isEqualTo(darkHorse);
        assertThat(stayFavorite(userId, at("13:21"))).isEqualTo(vanilla.getId());
        // A rebuild of the whole timeline names every visit the same way
        harness.assertMatchesFullRebuild(userId, "favorite replaced at noon");
        assertThat(stayNames(userId)).containsEntry(at("08:00"), "Dark Horse Coffee")
                .containsEntry(at("13:21"), "Vanilla Hair & Beauty");
    }

    @Test
    void aVisitGoingOnAtTheReplacementKeepsTheFavoriteValidWhenItStarted() {
        UUID userId = harness.createUser("favorite-replace-ongoing");
        Track track = new Track();
        double[] cafe = track.place(49.8350, 24.0750);
        double[] home = track.place(49.8420, 24.0310);
        track.stay(cafe, at("11:00"), at("13:00"), 5)
                .drive(cafe, home, at("13:01"), at("13:20"))
                .stay(home, at("13:21"), at("14:00"), 5);
        harness.ingest(userId, track.messages());
        favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", cafe[0], cafe[1]));
        long darkHorse = favorites.getFavorites(userId).getPoints().getFirst().getId();

        split(userId, darkHorse, NOON, "Vanilla Hair & Beauty");
        harness.fullRebuild(userId);

        assertThat(stayNames(userId)).containsEntry(at("11:00"), "Dark Horse Coffee")
                .doesNotContainValue("Vanilla Hair & Beauty");
    }

    @Test
    void walkingInsideAReplacedAreaAcrossTheDateStaysOneVisitOfTheOldArea() {
        UUID userId = harness.createUser("favorite-replace-area");
        Track track = new Track();
        double[] office = track.place(49.8350, 24.0750);
        // Inside the campus, 200 m from the office: one visit only because both are in the campus
        double[] lab = track.place(49.8350, 24.0778);
        double[] home = track.place(49.8420, 24.0310);
        track.stay(office, at("11:00"), at("11:55"), 5)
                .stay(lab, at("12:00"), at("13:00"), 5)
                .drive(lab, home, at("13:01"), at("13:20"))
                .stay(home, at("13:21"), at("14:00"), 5);
        harness.ingest(userId, track.messages());
        favorites.addFavorite(userId, area("Campus", office, 400));
        long campus = favorites.getFavorites(userId).getAreas().getFirst().getId();
        harness.fullRebuild(userId);
        assertThat(stayNames(userId)).containsEntry(at("11:00"), "Campus").doesNotContainKey(at("12:00"));

        // Replaced between the office and the lab: the visit started in the old campus and stays one visit of it
        split(userId, campus, at("11:58"), "New Campus");
        harness.process(userId);

        assertThat(stayNames(userId)).containsEntry(at("11:00"), "Campus")
                .doesNotContainKey(at("12:00"))
                .doesNotContainValue("New Campus");
        harness.assertMatchesFullRebuild(userId, "area replaced during a visit");
    }

    @Test
    void oneBatchMatchesTheSamePlaceToTheFavoriteValidAtEachVisit() {
        UUID userId = harness.createUser("favorite-replace-batch");
        double[] cafe = new Track().place(49.8350, 24.0750);
        favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", cafe[0], cafe[1]));
        long darkHorse = favorites.getFavorites(userId).getPoints().getFirst().getId();
        split(userId, darkHorse, NOON, "Vanilla Hair & Beauty");

        Point point = GeoUtils.createPoint(cafe[1], cafe[0]);
        List<FavoriteLocationsDto> found = favorites.findByPointsBatch(userId, List.of(point, point, point),
                List.of(NOON.minusSeconds(1), NOON, NOON.plusSeconds(3600)));

        assertThat(found).extracting(match -> match.getPoints().getFirst().getName())
                .containsExactly("Dark Horse Coffee", "Vanilla Hair & Beauty", "Vanilla Hair & Beauty");
        assertThat(favorites.findByPoint(userId, point, NOON.minusSeconds(1)).getPoints().getFirst().getName())
                .isEqualTo("Dark Horse Coffee");
        assertThat(favorites.findByPoint(userId, point).getPoints().getFirst().getName())
                .isEqualTo("Vanilla Hair & Beauty");
    }

    @Test
    void aChangeMustFallInsideTheVersionAndStartFromItsCurrentHistory() {
        UUID userId = harness.createUser("favorite-replace-rules");
        double[] cafe = new Track().place(49.8350, 24.0750);
        favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", cafe[0], cafe[1]));
        long darkHorse = favorites.getFavorites(userId).getPoints().getFirst().getId();
        long staleRevision = revision(userId, darkHorse);
        FavoritesEntity vanilla = split(userId, darkHorse, NOON, "Vanilla Hair & Beauty");

        // The old version now ends at noon: a later change of it falls outside its period
        assertThatThrownBy(() -> split(userId, darkHorse, NOON.plusSeconds(60), "Again"))
                .isInstanceOfSatisfying(GeoPulseException.class,
                        e -> assertThat(e.code()).isEqualTo(ApiErrorCode.FAVORITE_PERIOD_INVALID));
        assertThatThrownBy(() -> split(userId, vanilla.getId(), NOON, "Same moment"))
                .isInstanceOfSatisfying(GeoPulseException.class,
                        e -> assertThat(e.code()).isEqualTo(ApiErrorCode.FAVORITE_PERIOD_INVALID));
        // A copy of the history from before the first change is refused
        assertThatThrownBy(() -> history.split(userId, vanilla.getId(), new SplitFavoriteDto(NOON.plusSeconds(3600),
                "Stale", null, null, null, null, null, staleRevision)))
                .isInstanceOfSatisfying(GeoPulseException.class,
                        e -> assertThat(e.code()).isEqualTo(ApiErrorCode.FAVORITE_HISTORY_CHANGED));
        UUID other = harness.createUser("favorite-replace-other");
        assertThatThrownBy(() -> history.split(other, vanilla.getId(), new SplitFavoriteDto(NOON.plusSeconds(60),
                "Stolen", null, null, null, null, null, revision(userId, vanilla.getId()))))
                .isInstanceOfSatisfying(GeoPulseException.class,
                        e -> assertThat(e.code()).isEqualTo(ApiErrorCode.FAVORITE_ACCESS_DENIED));
        assertThat(favorites.getFavorites(userId).getPoints()).hasSize(2);
    }

    /** Changes the favorite from {@code at} on with a new name, at the history's current revision. */
    private FavoritesEntity split(UUID userId, long favoriteId, Instant at, String name) {
        var change = history.split(userId, favoriteId,
                new SplitFavoriteDto(at, name, null, null, null, null, null, revision(userId, favoriteId)));
        return QuarkusTransaction.requiringNew().call(() -> favoritesRepository.findById(change.favoriteId()));
    }

    private long revision(UUID userId, long favoriteId) {
        var points = favorites.getFavorites(userId).getPoints().stream();
        var areas = favorites.getFavorites(userId).getAreas().stream();
        return java.util.stream.Stream.concat(
                        points.filter(p -> p.getId() == favoriteId).map(p -> p.getHistoryRevision()),
                        areas.filter(a -> a.getId() == favoriteId).map(a -> a.getHistoryRevision()))
                .findFirst().orElseThrow();
    }

    /** Stay start times and place names. */
    private java.util.Map<Instant, String> stayNames(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> {
            java.util.Map<Instant, String> names = new java.util.TreeMap<>();
            stays.find("user.id = ?1 order by timestamp", userId).stream()
                    .forEach(stay -> names.put(stay.getTimestamp(), stay.getLocationName()));
            return names;
        });
    }

    private Long stayFavorite(UUID userId, Instant start) {
        return QuarkusTransaction.requiringNew().call(() ->
                stays.find("user.id = ?1 and timestamp = ?2", userId, start).firstResult()
                        .getFavoriteLocation().getId());
    }

    private static AddAreaToFavoritesDto area(String name, double[] place, double halfSideMeters) {
        double dLat = halfSideMeters / 111_320.0;
        double dLon = halfSideMeters / (111_320.0 * Math.cos(Math.toRadians(place[0])));
        return new AddAreaToFavoritesDto(name, place[0] + dLat, place[1] + dLon, place[0] - dLat, place[1] - dLon);
    }

    private static Instant at(String time) {
        return Instant.parse("2026-09-08T" + time + ":00Z");
    }
}
