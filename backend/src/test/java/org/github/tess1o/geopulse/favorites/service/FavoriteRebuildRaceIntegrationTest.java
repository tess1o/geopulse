package org.github.tess1o.geopulse.favorites.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.Test;
import io.agroal.api.AgroalDataSource;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.smallrye.mutiny.Uni;
import org.github.tess1o.geopulse.favorites.model.AddPointToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteReconcileRequest;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.geocoding.exception.GeocodingException;
import org.github.tess1o.geopulse.geocoding.model.ReconciliationJobProgress;
import org.github.tess1o.geopulse.geocoding.service.GeocodingProviderFactory;
import org.github.tess1o.geopulse.geocoding.service.ReconciliationJobProgressService;
import org.github.tess1o.geopulse.importdata.service.GeoPulsePlacesImporter;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.JobPolling;
import org.github.tess1o.geopulse.testsupport.OtherSession;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.BeforeEach;
import org.locationtech.jts.geom.Point;

import java.util.List;
import java.util.UUID;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doReturn;

/** Favorites that change while a rebuild runs, or while their provider fails. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class FavoriteRebuildRaceIntegrationTest {

    private static final String PROVIDER = "nominatim";

    @Inject FavoriteLocationService favorites;
    @Inject FavoritesRepository repository;
    @Inject GeoPulsePlacesImporter importer;
    @Inject ReconciliationJobProgressService jobs;
    @Inject TestUserFactory users;
    @Inject AgroalDataSource dataSource;

    private GeocodingProviderFactory geocoder;
    private UUID user;
    private long cafe;

    @BeforeEach
    void setUp() {
        geocoder = GeocodingTestMocks.install();
        user = users.createUser("favorite-race").userId();
        cafe = favorites.addFavorite(user, new AddPointToFavoritesDto("Cafe", 49.835, 24.075)).favoriteId();
    }

    @Test
    void deletingAFavoriteWaitsForARebuildThatSavesAStayThere() throws Exception {
        whileARebuildSavesAStay(() -> favorites.deleteFavorite(user, cafe));
        assertThat(find()).isNull();
    }

    @Test
    void clearingFavoritesForAnImportWaitsForARebuildThatSavesAStayThere() throws Exception {
        whileARebuildSavesAStay(() -> QuarkusTransaction.requiringNew().run(() -> importer.clearFavoritesForImport(user)));
        assertThat(find()).isNull();
    }

    @Test
    void oneFavoriteThatIsGoneDoesNotUndoTheOthers() {
        answer(true, "Lviv");
        answer(false, "Lviv");

        var job = reconcile(List.of(cafe, 987_654_321L));

        assertThat(job.getSuccessCount()).isEqualTo(1);
        assertThat(job.getFailedCount()).isEqualTo(1);
        assertThat(find().getCity()).isEqualTo("Lviv");
    }

    @Test
    void aFavoriteKeepsItsCityWhenTheProviderFails() {
        GeocodingTestMocks.failWith(geocoder, new GeocodingException("down"));
        GeocodingTestMocks.failReconcileWith(geocoder, new GeocodingException("down"));

        assertThat(reconcile(List.of(cafe)).getFailedCount()).isEqualTo(1);
        assertThat(find().getCity()).isEqualTo("Kyiv");
        assertThat(find().getCountry()).isEqualTo("Ukraine");
    }

    @Test
    void theChosenProviderIsAskedAndNotTheUsualOne() {
        answer(true, "Chosen");
        answer(false, "Usual");

        reconcile(List.of(cafe));

        assertThat(find().getCity()).isEqualTo("Chosen");
    }

    private void whileARebuildSavesAStay(Runnable change) throws Exception {
        try (var executor = Executors.newSingleThreadExecutor(); var rebuild = new OtherSession(dataSource)) {
            rebuild.lock("SELECT id FROM users WHERE id = ? FOR NO KEY UPDATE", user);
            rebuild.execute("""
                    INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, location_source, created_at, last_updated)
                    SELECT user_id, now(), 600, geometry, name, id, 'FAVORITE', now(), now() FROM favorite_locations WHERE id = ?""", cafe);
            var changed = executor.submit(change);
            rebuild.awaitBlocked(1);
            rebuild.commit();
            changed.get(20, TimeUnit.SECONDS);
        }
    }

    private ReconciliationJobProgress reconcile(List<Long> ids) {
        FavoriteReconcileRequest request = new FavoriteReconcileRequest();
        request.setProviderName(PROVIDER);
        request.setFavoriteIds(ids);
        request.setReconcileAll(false);
        return JobPolling.awaitTerminal(jobs, favorites.reconcileWithProviderAsync(user, request));
    }

    private void answer(boolean chosenProvider, String city) {
        var result = GeocodingTestMocks.result(GeoUtils.createPoint(24.0, 49.0));
        result.setCity(city);
        var answer = Uni.createFrom().item(result);
        if (chosenProvider) {
            doReturn(answer).when(geocoder).reconcileWithProvider(eq(PROVIDER), any(Point.class));
        } else {
            doReturn(answer).when(geocoder).reverseGeocode(any(Point.class));
        }
    }

    private FavoritesEntity find() {
        return QuarkusTransaction.requiringNew().call(() -> repository.findById(cafe));
    }
}
