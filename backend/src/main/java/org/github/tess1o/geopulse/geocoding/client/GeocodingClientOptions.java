package org.github.tess1o.geopulse.geocoding.client;

import java.time.Duration;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * How one geocoding REST client is built: base URL, timeouts, client properties and extra providers
 * (for example custom header filters). The proxy is not part of it; {@link GeocodingRestClientFactory}
 * applies that the same way to every client.
 */
public record GeocodingClientOptions(String baseUrl,
                                     Duration connectTimeout,
                                     Duration readTimeout,
                                     Map<String, Object> properties,
                                     List<Object> providers) {

    /**
     * Clients whose URL can change at runtime (Nominatim, Photon, ChibiGeo, custom providers). They map
     * HTTP errors themselves, so the default exception mapper stays off as it always was.
     */
    public static GeocodingClientOptions runtimeUrl(String baseUrl) {
        return new GeocodingClientOptions(baseUrl, Duration.ofSeconds(10), Duration.ofSeconds(30), Map.of(), List.of())
                .withProperty("microprofile.rest.client.disable.default.mapper", true);
    }

    /**
     * Google Maps, Mapbox and Geoapify. These were CDI-injected REST clients, so they keep Quarkus's default
     * timeouts and the default exception mapper that turns HTTP errors into failures.
     */
    public static GeocodingClientOptions startupUrl(String baseUrl) {
        return new GeocodingClientOptions(baseUrl, Duration.ofSeconds(15), Duration.ofSeconds(30), Map.of(), List.of());
    }

    public GeocodingClientOptions withProperty(String name, Object value) {
        Map<String, Object> merged = new LinkedHashMap<>(properties);
        merged.put(name, value);
        return new GeocodingClientOptions(baseUrl, connectTimeout, readTimeout, Map.copyOf(merged), providers);
    }

    public GeocodingClientOptions withProvider(Object provider) {
        List<Object> merged = new ArrayList<>(providers);
        merged.add(provider);
        return new GeocodingClientOptions(baseUrl, connectTimeout, readTimeout, properties, List.copyOf(merged));
    }
}
