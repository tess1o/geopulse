package org.github.tess1o.geopulse.shared.service;

import io.quarkus.arc.ClientProxy;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusMock;
import io.quarkus.test.junit.QuarkusTest;
import io.smallrye.mutiny.Uni;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationType;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.geocoding.model.ReverseGeocodingLocationEntity;
import org.github.tess1o.geopulse.geocoding.model.common.SimpleFormattableResult;
import org.github.tess1o.geopulse.geocoding.repository.ReverseGeocodingLocationRepository;
import org.github.tess1o.geopulse.geocoding.service.CacheGeocodingBatchService;
import org.github.tess1o.geopulse.geocoding.service.CacheGeocodingService;
import org.github.tess1o.geopulse.geocoding.service.GeocodingProviderFactory;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestCoordinates;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.locationtech.jts.geom.Point;

import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Predicate;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.AdditionalAnswers.delegatesTo;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyDouble;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.Mockito.clearInvocations;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;

/**
 * Warm places use the bulk lookup alone. Batch misses get a live lookup before geocoding, so places cached earlier
 * in the same chunk can resolve later points too.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class LocationPointResolverCacheLookupIntegrationTest {

    @Inject
    LocationPointResolver resolver;

    @Inject
    CacheGeocodingService cacheService;

    @Inject
    CacheGeocodingBatchService batchService;

    @Inject
    ReverseGeocodingLocationRepository repository;

    @Inject
    TestUserFactory users;

    @Inject
    EntityManager entityManager;

    private UUID userId;
    private TestCoordinates.Scope scope;
    private GeocodingProviderFactory provider;

    @BeforeEach
    void setUp() {
        provider = GeocodingTestMocks.install();
        userId = users.createUser("cache-lookup").userId();
        scope = TestCoordinates.newScope();
    }

    @Test
    void batchAndIndividualLookupsMatchTheSamePlaces() {
        Point request = scope.point(24.0310, 49.8420);
        Point result = scope.point(24.0324, 49.8420);
        cacheService.cacheGeocodingResult(SimpleFormattableResult.builder()
                .requestCoordinates(request).resultCoordinates(result)
                .formattedDisplayName("Cached place").providerName("test-provider").city("Lviv").country("Ukraine")
                .build());
        List<Point> probes = List.of(request, result,
                // 20 m from the request and from the result coordinates, within the 25 m tolerance
                scope.point(24.0310, 49.84218), scope.point(24.0324, 49.84218),
                // 40 m away: outside it
                scope.point(24.0310, 49.84236), scope.point(24.0317, 49.84236));

        var batch = batchService.getCachedPlacesBatch(userId, probes);
        for (Point probe : probes) {
            var single = cacheService.getCachedPlace(userId, probe);
            var batched = batch.places().get(LocationPointResolver.coordinateKey(probe));
            assertThat(batched).as("probe %s", probe).isEqualTo(single.orElse(null));
        }
        assertThat(batch.failed()).isEmpty();
        assertThat(probes.subList(0, 4)).allSatisfy(probe -> assertThat(
                batch.places().get(LocationPointResolver.coordinateKey(probe)).displayName()).isEqualTo("Cached place"));
    }

    @Test
    void nearbyCoordinatesInTheSameColdChunkShareOnePlace() {
        Point first = scope.point(22.0310, 49.8420);
        Point second = scope.point(22.0310, 49.84204); // About 4.45 m away
        CacheGeocodingService counting = countingCacheService();

        var resolved = resolver.resolveLocationsWithReferencesBatch(userId, List.of(first, second));

        var firstResult = resolved.get(LocationPointResolver.coordinateKey(first));
        var secondResult = resolved.get(LocationPointResolver.coordinateKey(second));
        assertThat(firstResult.getGeocodingId()).isNotNull().isEqualTo(secondResult.getGeocodingId());
        assertThat(secondResult.getLocationName()).isEqualTo(firstResult.getLocationName());
        verify(provider).reverseGeocode(any(Point.class));
        verify(counting, times(2)).getCachedPlace(userId, first);
        verify(counting).getCachedPlace(userId, second);
    }

    @Test
    void aDistinctNearbyPlaceStillGetsItsOwnIdThroughItsRequestPoint() {
        Point first = scope.point(21.0310, 49.8420);
        Point second = scope.point(21.0310, 49.8424); // About 44.5 m away
        Point secondResult = scope.point(21.0310, 49.8430);
        doAnswer(call -> Uni.createFrom().item(SimpleFormattableResult.builder()
                .requestCoordinates(second).resultCoordinates(secondResult)
                .formattedDisplayName("Second place").providerName("test-provider").build()))
                .when(provider).reverseGeocode(second);

        var resolved = resolver.resolveLocationsWithReferencesBatch(userId, List.of(first, second));

        var firstPlace = resolved.get(LocationPointResolver.coordinateKey(first));
        var secondPlace = resolved.get(LocationPointResolver.coordinateKey(second));
        assertThat(firstPlace.getGeocodingId()).isNotNull().isNotEqualTo(secondPlace.getGeocodingId());
        assertThat(secondPlace.getGeocodingId()).isNotNull();
        assertThat(secondPlace.getLocationName()).isEqualTo("Second place");
        assertThat(resolver.resolveLocationWithReferences(userId, second).getGeocodingId())
                .isEqualTo(secondPlace.getGeocodingId());
        verify(provider, times(2)).reverseGeocode(any(Point.class));
    }

    @Test
    void userCopyWinsOverNewerSharedOriginalAndIsPrivateToTheUser() {
        Point request = scope.point(20.0310, 49.8420);
        long copyId = QuarkusTransaction.requiringNew().call(() -> {
            var copy = new ReverseGeocodingLocationEntity();
            copy.setUser(entityManager.getReference(UserEntity.class, userId));
            copy.setRequestCoordinates(request);
            copy.setResultCoordinates(request);
            copy.setDisplayName("My place name");
            copy.setProviderName("test-provider");
            repository.persist(copy);
            return copy.getId();
        });
        cacheGeocodingResult(request, "Shared name");

        var batchResult = resolver.resolveLocationsWithReferencesBatch(userId, List.of(request))
                .get(LocationPointResolver.coordinateKey(request));
        assertThat(batchResult.getGeocodingId()).isEqualTo(copyId);
        assertThat(batchResult.getLocationName()).isEqualTo("My place name");
        assertThat(resolver.resolveLocationWithReferences(userId, request)).isEqualTo(batchResult);
        UUID otherUserId = users.createUser("cache-lookup-other").userId();
        var otherResult = resolver.resolveLocationWithReferences(otherUserId, request);
        assertThat(otherResult.getGeocodingId()).isNotNull().isNotEqualTo(copyId);
        assertThat(otherResult.getLocationName()).isEqualTo("Shared name");
        verify(provider, never()).reverseGeocode(any(Point.class));
    }

    @Test
    void favoriteStillWinsOverAnExistingGeocode() {
        Point point = scope.point(19.0310, 49.8420);
        cacheGeocodingResult(point, "Cached name");
        long favoriteId = QuarkusTransaction.requiringNew().call(() -> {
            var favorite = FavoritesEntity.builder().user(entityManager.getReference(UserEntity.class, userId))
                    .name("Favorite name").type(FavoriteLocationType.POINT).geometry(point).build();
            entityManager.persist(favorite);
            return favorite.getId();
        });

        var batchResult = resolver.resolveLocationsWithReferencesBatch(userId, List.of(point))
                .get(LocationPointResolver.coordinateKey(point));
        assertThat(batchResult.getFavoriteId()).isEqualTo(favoriteId);
        assertThat(batchResult.getLocationName()).isEqualTo("Favorite name");
        assertThat(batchResult.getGeocodingId()).isNull();
        assertThat(resolver.resolveLocationWithReferences(userId, point)).isEqualTo(batchResult);
        verify(provider, never()).reverseGeocode(any(Point.class));
    }

    @Test
    void aBoundingBoxFromAnEarlierMissCanResolveALaterPointInTheSameChunk() {
        Point first = scope.point(18.0310, 49.8420);
        Point bboxOnly = scope.point(18.0310, 49.8425); // About 55.6 m away
        var bbox = GeoUtils.buildBoundingBoxPolygon(first.getY() - 0.0002, first.getY() + 0.0007,
                first.getX() - 0.0002, first.getX() + 0.0002);
        doAnswer(call -> Uni.createFrom().item(SimpleFormattableResult.builder()
                .requestCoordinates(first).resultCoordinates(first).boundingBox(bbox)
                .formattedDisplayName("Park").providerName("test-provider").build()))
                .when(provider).reverseGeocode(first);

        var resolved = resolver.resolveLocationsWithReferencesBatch(userId, List.of(first, bboxOnly));

        var firstResult = resolved.get(LocationPointResolver.coordinateKey(first));
        var bboxResult = resolved.get(LocationPointResolver.coordinateKey(bboxOnly));
        assertThat(firstResult.getGeocodingId()).isNotNull().isEqualTo(bboxResult.getGeocodingId());
        assertThat(bboxResult.getLocationName()).isEqualTo("Park");
        assertThat(resolver.resolveLocationWithReferences(userId, bboxOnly)).isEqualTo(bboxResult);
        verify(provider).reverseGeocode(any(Point.class));
    }

    @Test
    void onlyBatchMissesGetASeparateLookupBeforeAndAfterFetching() {
        Point cached = scope.point(24.0310, 49.8420);
        Point uncached = scope.point(24.0750, 49.8350);
        resolver.resolveLocationsWithReferencesBatch(userId, List.of(cached));
        clearInvocations(provider);
        CacheGeocodingService counting = countingCacheService();

        var results = resolver.resolveLocationsWithReferencesBatch(userId, List.of(cached, uncached));

        assertThat(results.get(LocationPointResolver.coordinateKey(cached)).getGeocodingId()).isNotNull();
        assertThat(results.get(LocationPointResolver.coordinateKey(uncached)).getGeocodingId()).isNotNull();
        verify(counting, never()).getCachedGeocodingResult(any(), any());
        verify(counting, never()).getCachedGeocodingResultId(any(), any());
        verify(counting, never()).getCachedPlace(userId, cached);
        verify(counting, times(2)).getCachedPlace(userId, uncached);
        verify(provider, times(1)).reverseGeocode(any(Point.class));
    }

    @Test
    void aTimedOutBatchIsSplitInsteadOfLookingUpEveryCoordinateAlone() {
        List<Point> points = cachedPoints(16);
        AtomicInteger statements = new AtomicInteger();
        // Statements for more than four coordinates time out in PostgreSQL; smaller ones run the real lookup
        slowRepository(statements, coordinates -> coordinates.size() > 4);
        CacheGeocodingService counting = countingCacheService();

        var results = resolver.resolveLocationsWithReferencesBatch(userId, points);

        assertThat(results).hasSize(points.size())
                .allSatisfy((key, result) -> assertThat(result.getLocationName()).startsWith("Cached "));
        verify(counting, never()).getCachedGeocodingResult(any(), any());
        verify(counting, never()).getCachedPlace(any(), any());
        verify(provider, never()).reverseGeocode(any(Point.class));
        // 16 -> 2 x 8 -> 4 x 4
        assertThat(statements.get()).isEqualTo(7);
    }

    @Test
    void onlyTheCoordinatesWhoseLookupKeepsTimingOutAreLookedUpAlone() {
        List<Point> points = cachedPoints(16);
        Point slow = points.get(5);
        AtomicInteger statements = new AtomicInteger();
        slowRepository(statements, coordinates -> coordinates.contains(slow));
        CacheGeocodingService counting = countingCacheService();

        var results = resolver.resolveLocationsWithReferencesBatch(userId, points);

        assertThat(results).hasSize(points.size())
                .allSatisfy((key, result) -> assertThat(result.getLocationName()).startsWith("Cached "));
        // Three splits leave the two coordinates sharing the slow one's last statement
        verify(counting).getCachedPlace(userId, points.get(4));
        verify(counting).getCachedPlace(userId, slow);
        verify(counting, times(2)).getCachedPlace(any(), any());
        verify(provider, never()).reverseGeocode(any(Point.class));
        assertThat(statements.get()).isEqualTo(7);
    }

    /** Points in the geocoding cache, named "Cached 0", "Cached 1", ... */
    private List<Point> cachedPoints(int count) {
        List<Point> points = new ArrayList<>();
        for (int i = 0; i < count; i++) {
            Point point = scope.point(24.0 + i * 0.01, 49.8);
            cacheGeocodingResult(point, "Cached " + i);
            points.add(point);
        }
        return points;
    }

    private void cacheGeocodingResult(Point point, String name) {
        cacheService.cacheGeocodingResult(SimpleFormattableResult.builder()
                .requestCoordinates(point).resultCoordinates(point)
                .formattedDisplayName(name).providerName("test-provider").build());
    }

    /**
     * The real repository, except that place lookups the predicate picks time out in PostgreSQL, as a slow statement
     * does: through the same JPA query timeout, in the transaction of the lookup, which the timeout aborts.
     */
    private void slowRepository(AtomicInteger statements, Predicate<List<Point>> timesOut) {
        ReverseGeocodingLocationRepository real = ClientProxy.unwrap(repository);
        ReverseGeocodingLocationRepository slow = mock(ReverseGeocodingLocationRepository.class, delegatesTo(real));
        doAnswer(invocation -> {
            statements.incrementAndGet();
            List<Point> coordinates = invocation.getArgument(1);
            if (timesOut.test(coordinates)) {
                // JDBC query timeouts are whole seconds
                entityManager.createNativeQuery("SELECT pg_sleep(3)")
                        .setHint("jakarta.persistence.query.timeout", 1000)
                        .getSingleResult();
                throw new AssertionError("the statement should have timed out");
            }
            return real.findPlacesByCoordinatesBatch(invocation.getArgument(0), coordinates,
                    invocation.getArgument(2), invocation.getArgument(3));
        }).when(slow).findPlacesByCoordinatesBatch(any(), anyList(), anyDouble(), anyDouble());
        QuarkusMock.installMockForType(slow, ReverseGeocodingLocationRepository.class);
    }

    /** The real cache service, with every call it gets recorded. */
    private CacheGeocodingService countingCacheService() {
        CacheGeocodingService counting = mock(CacheGeocodingService.class, delegatesTo(ClientProxy.unwrap(cacheService)));
        QuarkusMock.installMockForType(counting, CacheGeocodingService.class);
        return counting;
    }
}
