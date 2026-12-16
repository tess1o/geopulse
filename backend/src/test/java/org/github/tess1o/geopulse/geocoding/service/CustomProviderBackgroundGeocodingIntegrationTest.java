package org.github.tess1o.geopulse.geocoding.service;

import com.sun.net.httpserver.HttpServer;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusMock;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.PersistenceException;
import org.github.tess1o.geopulse.admin.service.SystemSettingsService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.geocoding.dto.CustomGeocodingProviderRequest;
import org.github.tess1o.geopulse.geocoding.model.CustomGeocodingProviderEntity;
import org.github.tess1o.geopulse.geocoding.model.common.FormattableGeocodingResult;
import org.github.tess1o.geopulse.geocoding.repository.CustomGeocodingProviderRepository;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestCoordinates;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.locationtech.jts.geom.Point;
import org.mockito.Mockito;

import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.Callable;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicInteger;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.when;

/**
 * Issue #715: timeline generation geocodes on the timeline executor's virtual threads, which have no CDI request
 * context, and {@link GeocodingService} suspends the caller's transaction before calling the provider. A custom
 * provider's configuration must still be readable there, and a provider that fails before its request is sent must
 * still fall back.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class CustomProviderBackgroundGeocodingIntegrationTest {

    private static final String PRIMARY_KEY = "geocoding.primary-provider";
    private static final String FALLBACK_KEY = "geocoding.fallback-provider";

    @Inject
    GeocodingService geocodingService;

    @Inject
    CustomGeocodingProviderService customProviderService;

    @Inject
    SystemSettingsService settingsService;

    @Inject
    CustomGeocodingProviderRepository providerRepository;

    private final List<String> createdProviders = new ArrayList<>();
    private TestCoordinates.Scope coordinateScope;
    private HttpServer photonStub;
    private AtomicInteger photonRequests;

    @BeforeEach
    void setUp() throws IOException {
        coordinateScope = TestCoordinates.newScope();
        photonRequests = new AtomicInteger();
        photonStub = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        photonStub.createContext("/reverse", exchange -> {
            photonRequests.incrementAndGet();
            byte[] body = """
                    {"type":"FeatureCollection","features":[{"type":"Feature",
                     "geometry":{"type":"Point","coordinates":[-1.911413,52.476791]},
                     "properties":{"osm_type":"N","osm_id":715,"osm_key":"tourism","osm_value":"hotel",
                      "name":"Leonardo Royal Hotel","city":"Birmingham","country":"United Kingdom",
                      "countrycode":"GB"}}]}
                    """.getBytes(StandardCharsets.UTF_8);
            exchange.getResponseHeaders().add("Content-Type", "application/json");
            exchange.sendResponseHeaders(200, body.length);
            try (OutputStream out = exchange.getResponseBody()) {
                out.write(body);
            }
        });
        photonStub.start();
    }

    @AfterEach
    void tearDown() {
        settingsService.resetToDefault(PRIMARY_KEY);
        settingsService.resetToDefault(FALLBACK_KEY);
        // Through the repository: the fallback test replaces CustomGeocodingProviderService with a mock.
        QuarkusTransaction.requiringNew().run(() -> createdProviders.forEach(name -> providerRepository.delete("name", name)));
        photonStub.stop(0);
    }

    @Test
    void customPrimaryProviderResolvesOnTimelineWorkerThread() throws Exception {
        configureProviders(createPhotonProvider(), "");

        assertResolvedByStub(geocodeOnTimelineWorkerThread());
    }

    @Test
    void fallbackProviderIsUsedWhenPrimaryProviderLookupThrows() {
        String fallback = createPhotonProvider();
        configureProviders("issue715-broken", fallback);
        CustomGeocodingProviderEntity fallbackEntity = customProviderService.findEnabledByName(fallback).orElseThrow();

        CustomGeocodingProviderService failingLookup = Mockito.mock(CustomGeocodingProviderService.class);
        when(failingLookup.findEnabledByName("issue715-broken"))
                .thenThrow(new PersistenceException("Connection to the database was lost"));
        when(failingLookup.findEnabledByName(fallback)).thenReturn(Optional.of(fallbackEntity));
        when(failingLookup.decryptHeaders(any())).thenReturn(Map.of());
        QuarkusMock.installMockForType(failingLookup, CustomGeocodingProviderService.class);

        Point point = coordinateScope.point(-1.911413, 52.476791);
        assertResolvedByStub(geocodingService.getLocationName(point));
    }

    private void configureProviders(String primary, String fallback) {
        settingsService.setValue(PRIMARY_KEY, primary, null);
        settingsService.setValue(FALLBACK_KEY, fallback, null);
    }

    private FormattableGeocodingResult geocodeOnTimelineWorkerThread() throws Exception {
        Point point = coordinateScope.point(-1.911413, 52.476791);
        // Like RealtimeTimelineProcessor.process: a transaction on a bare timeline-executor thread.
        return onTimelineWorkerThread(() ->
                QuarkusTransaction.requiringNew().call(() -> geocodingService.getLocationName(point)));
    }

    private void assertResolvedByStub(FormattableGeocodingResult result) {
        assertThat(result.getFormattedDisplayName()).startsWith("Leonardo Royal Hotel");
        assertThat(result.getProviderName()).isEqualTo("Issue 715 Photon");
        assertThat(photonRequests).hasValue(1);
    }

    private String createPhotonProvider() {
        String name = "issue715-" + UUID.randomUUID().toString().substring(0, 8);
        CustomGeocodingProviderRequest request = new CustomGeocodingProviderRequest();
        request.setName(name);
        request.setDisplayName("Issue 715 Photon");
        request.setType("photon");
        request.setUrl("http://127.0.0.1:" + photonStub.getAddress().getPort());
        request.setEnabled(true);
        customProviderService.create(request);
        createdProviders.add(name);
        return name;
    }

    private static <T> T onTimelineWorkerThread(Callable<T> work) throws Exception {
        // Same kind of executor as ExecutorServiceProducer's "timeline-processing": plain virtual threads.
        try (ExecutorService executor = Executors.newThreadPerTaskExecutor(Thread.ofVirtual().factory())) {
            return executor.submit(work).get();
        }
    }
}
