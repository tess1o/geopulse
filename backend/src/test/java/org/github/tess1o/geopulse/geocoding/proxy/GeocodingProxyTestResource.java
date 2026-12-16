package org.github.tess1o.geopulse.geocoding.proxy;

import io.quarkus.test.common.QuarkusTestResourceLifecycleManager;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.util.Map;

/**
 * Starts the fake geocoding provider and the recording SOCKS proxy before Quarkus boots, so the startup-bound
 * Google Maps, Mapbox and Geoapify base URLs can point at hostnames only the proxy resolves. Retries are off and
 * the circuit breaker never opens, so a deliberately failing call cannot leak into the next test.
 * Use with {@code restrictToAnnotatedClass = true}.
 */
public class GeocodingProxyTestResource implements QuarkusTestResourceLifecycleManager {

    public static final String TEST_DOMAIN = ".geocoding-proxy-test.invalid";

    static FakeGeocodingProviderServer provider;
    static RecordingSocksServer socks;

    @Override
    public Map<String, String> start() {
        try {
            provider = new FakeGeocodingProviderServer();
            socks = new RecordingSocksServer();
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
        return Map.of(
                "quarkus.rest-client.googlemaps-api.url", providerUrl("google") + "/maps/api",
                "quarkus.rest-client.mapbox-api.url", providerUrl("mapbox"),
                "quarkus.rest-client.geoapify-api.url", providerUrl("geoapify"),
                "quarkus.fault-tolerance.global.retry.max-retries", "0",
                "quarkus.fault-tolerance.global.circuit-breaker.request-volume-threshold", "100000"
        );
    }

    /** A provider base URL on a hostname that does not resolve outside the test SOCKS proxy. */
    static String providerUrl(String name) {
        return "http://" + name + TEST_DOMAIN + ":" + provider.port();
    }

    @Override
    public void stop() {
        if (provider != null) {
            provider.close();
        }
        if (socks != null) {
            try {
                socks.close();
            } catch (IOException ignored) {
                // Test shutdown.
            }
        }
    }
}
