package org.github.tess1o.geopulse.geocoding.service;

import org.github.tess1o.geopulse.geocoding.model.common.GeocodingCandidate;
import io.smallrye.mutiny.Uni;
import io.smallrye.mutiny.infrastructure.Infrastructure;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.geocoding.adapter.NominatimResponseAdapter;
import org.github.tess1o.geopulse.geocoding.adapter.PhotonResponseAdapter;
import org.github.tess1o.geopulse.geocoding.client.CustomHeadersRequestFilter;
import org.github.tess1o.geopulse.geocoding.client.GeocodingClientOptions;
import org.github.tess1o.geopulse.geocoding.client.GeocodingRestClientFactory;
import org.github.tess1o.geopulse.geocoding.client.NominatimRestClient;
import org.github.tess1o.geopulse.geocoding.client.PhotonRestClient;
import org.github.tess1o.geopulse.geocoding.config.GeocodingConfigurationService;
import org.github.tess1o.geopulse.geocoding.exception.GeocodingException;
import org.github.tess1o.geopulse.geocoding.model.CustomGeocodingProviderEntity;
import org.github.tess1o.geopulse.geocoding.model.common.FormattableGeocodingResult;
import org.github.tess1o.geopulse.geocoding.model.common.GeocodingSearchResult;
import org.github.tess1o.geopulse.geocoding.model.photon.PhotonResponse;
import org.github.tess1o.geopulse.geocoding.service.external.GoogleMapsGeocodingService;
import org.github.tess1o.geopulse.geocoding.service.external.ChibiGeoGeocodingService;
import org.github.tess1o.geopulse.geocoding.service.external.GeoapifyGeocodingService;
import org.github.tess1o.geopulse.geocoding.service.external.MapboxGeocodingService;
import org.github.tess1o.geopulse.geocoding.service.external.NominatimGeocodingService;
import org.github.tess1o.geopulse.geocoding.service.external.PhotonGeocodingService;
import org.github.tess1o.geopulse.integration.model.ExternalIntegrationHealthStatus;
import org.github.tess1o.geopulse.integration.model.ExternalIntegrationType;
import org.github.tess1o.geopulse.integration.service.ExternalIntegrationHealthService;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.locationtech.jts.geom.Point;

import java.util.*;
import java.util.function.Function;

/**
 * Factory service to handle multiple geocoding providers with failover.
 * Now uses dedicated provider services that return structured results.
 */
@ApplicationScoped
@Slf4j
public class GeocodingProviderFactory {

    private final NominatimGeocodingService nominatimService;
    private final GoogleMapsGeocodingService googleMapsService;
    private final MapboxGeocodingService mapboxService;
    private final PhotonGeocodingService photonService;
    private final GeoapifyGeocodingService geoapifyService;
    private final ChibiGeoGeocodingService chibiGeoService;
    private final GeocodingConfigurationService configService;
    private final CustomGeocodingProviderService customProviderService;
    private final PhotonResponseAdapter photonAdapter;
    private final NominatimResponseAdapter nominatimAdapter;
    private final String nominatimUserAgent;
    private final ExternalIntegrationHealthService integrationHealthService;
    private final GeocodingRestClientFactory clientFactory;

    @Inject
    public GeocodingProviderFactory(NominatimGeocodingService nominatimService,
                                    GoogleMapsGeocodingService googleMapsService,
                                    MapboxGeocodingService mapboxService,
                                    PhotonGeocodingService photonService,
                                    GeoapifyGeocodingService geoapifyService,
                                    ChibiGeoGeocodingService chibiGeoService,
                                    GeocodingConfigurationService configService,
                                    CustomGeocodingProviderService customProviderService,
                                    PhotonResponseAdapter photonAdapter,
                                    NominatimResponseAdapter nominatimAdapter,
                                    ExternalIntegrationHealthService integrationHealthService,
                                    GeocodingRestClientFactory clientFactory,
                                    @ConfigProperty(name = "quarkus.rest-client.nominatim-api.user-agent", defaultValue = "GeoPulse/1.0") String nominatimUserAgent) {
        this.nominatimService = nominatimService;
        this.googleMapsService = googleMapsService;
        this.mapboxService = mapboxService;
        this.photonService = photonService;
        this.geoapifyService = geoapifyService;
        this.chibiGeoService = chibiGeoService;
        this.configService = configService;
        this.customProviderService = customProviderService;
        this.photonAdapter = photonAdapter;
        this.nominatimAdapter = nominatimAdapter;
        this.integrationHealthService = integrationHealthService;
        this.clientFactory = clientFactory;
        this.nominatimUserAgent = nominatimUserAgent;
    }

    /**
     * Reverse geocode coordinates using primary provider with optional fallback.
     *
     * @param requestCoordinates The coordinates to reverse geocode
     * @return Structured geocoding result
     */
    public Uni<FormattableGeocodingResult> reverseGeocode(Point requestCoordinates) {
        String primaryProvider = configService.getPrimaryProvider();
        log.debug("Reverse geocoding using primary provider {}", primaryProvider);

        // Try primary provider
        Uni<FormattableGeocodingResult> primaryResult = callProvider(primaryProvider, requestCoordinates);

        // If fallback is configured, try it on primary failure
        String fallbackProvider = configService.getFallbackProvider();
        if (!fallbackProvider.isEmpty() && !fallbackProvider.equalsIgnoreCase(primaryProvider)) {
            return primaryResult.onFailure().recoverWithUni(failure -> {
                log.warn("Primary provider '{}' failed, trying fallback provider '{}'",
                        primaryProvider, fallbackProvider, failure);
                return callProvider(fallbackProvider, requestCoordinates);
            });
        } else {
            log.debug("No valid fallback provider configured, returning primary result");
            return primaryResult;
        }
    }

    /**
     * Call a specific provider by name. Errors raised before the request is sent, such as a failed custom provider
     * lookup, become failures of the returned Uni so the fallback provider still gets its turn.
     */
    private Uni<FormattableGeocodingResult> callProvider(String providerName, Point requestCoordinates) {
        return trackHealth(Uni.createFrom().deferred(() -> requestProvider(providerName, requestCoordinates)), providerName);
    }

    private Uni<FormattableGeocodingResult> requestProvider(String providerName, Point requestCoordinates) {
        return switch (providerName.toLowerCase(Locale.ROOT)) {
            case "nominatim" -> {
                if (!nominatimService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Nominatim provider is disabled"));
                }
                yield nominatimService.reverseGeocode(requestCoordinates);
            }
            case "googlemaps" -> {
                if (!googleMapsService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Google Maps provider is disabled or not configured"));
                }
                yield googleMapsService.reverseGeocode(requestCoordinates);
            }
            case "mapbox" -> {
                if (!mapboxService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Mapbox provider is disabled or not configured"));
                }
                yield mapboxService.reverseGeocode(requestCoordinates);
            }
            case "photon" -> {
                if (!photonService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Photon provider is disabled or not configured"));
                }
                yield photonService.reverseGeocode(requestCoordinates);
            }
            case "geoapify" -> {
                if (!geoapifyService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Geoapify provider is disabled or not configured"));
                }
                yield geoapifyService.reverseGeocode(requestCoordinates);
            }
            case "chibigeo" -> {
                if (!chibiGeoService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("ChibiGeo provider is disabled or not configured"));
                }
                yield chibiGeoService.reverseGeocode(requestCoordinates);
            }
            default -> callCustomProvider(providerName, requestCoordinates);
        };
    }

    public Uni<List<GeocodingCandidate>> reconciliationCandidates(String providerName, Point requestCoordinates) {
        Uni<List<GeocodingCandidate>> request = switch (providerName.toLowerCase(Locale.ROOT)) {
            case "nominatim" -> {
                if (!nominatimService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Nominatim provider is disabled"));
                }
                yield nominatimService.reverseCandidates(requestCoordinates);
            }
            case "googlemaps" -> {
                if (!googleMapsService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Google Maps provider is disabled or not configured"));
                }
                yield googleMapsService.reverseCandidates(requestCoordinates);
            }
            case "mapbox" -> {
                if (!mapboxService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Mapbox provider is disabled or not configured"));
                }
                yield mapboxService.reverseCandidates(requestCoordinates);
            }
            case "photon" -> {
                if (!photonService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Photon provider is disabled or not configured"));
                }
                yield photonService.reverseCandidates(requestCoordinates);
            }
            case "geoapify" -> {
                if (!geoapifyService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Geoapify provider is disabled or not configured"));
                }
                yield geoapifyService.reverseCandidates(requestCoordinates);
            }
            case "chibigeo" -> {
                if (!chibiGeoService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("ChibiGeo provider is disabled or not configured"));
                }
                yield chibiGeoService.reverseCandidates(requestCoordinates);
            }
            default -> callCustomCandidates(providerName, requestCoordinates);
        };
        return trackHealth(request, providerName);
    }

    /** Providers are named in the settings and shown to users in different ways, which must not be two for the health. */
    static String healthKey(String providerName) {
        return providerName.toLowerCase(Locale.ROOT);
    }

    private <T> Uni<T> trackHealth(Uni<T> request, String provider) {
        String providerName = healthKey(provider);
        return request
                .emitOn(Infrastructure.getDefaultWorkerPool())
                .onItem().invoke(ignored -> integrationHealthService.recordSuccess(ExternalIntegrationType.GEOCODING, providerName))
                .onFailure().invoke(failure -> integrationHealthService.recordFailure(
                        ExternalIntegrationType.GEOCODING,
                        providerName,
                        isCircuitOpen(failure) ? ExternalIntegrationHealthStatus.CIRCUIT_OPEN : ExternalIntegrationHealthStatus.PROVIDER_UNAVAILABLE,
                        isCircuitOpen(failure) ? "CIRCUIT_OPEN" : failure.getClass().getSimpleName(),
                        failure.getMessage(),
                        null,
                        null));
    }

   private Uni<List<GeocodingCandidate>> callCustomCandidates(String providerName, Point point) {
       var provider = customProviderService.findEnabledByName(providerName);
       if (provider.isEmpty()) return Uni.createFrom().failure(new GeocodingException("Unknown or disabled provider: " + providerName));
       var entity = provider.get();
       return switch (entity.getType().toLowerCase(Locale.ROOT)) {
           case "photon" -> withPhotonClient(entity, client -> client
                           .getAddressCandidates(point.getX(), point.getY(), sanitizePhotonLanguage(entity.getLanguage()), null, 10))
                   .map(response -> photonAdapter.adaptCandidates(response, point, providerDisplayName(entity)));
           case "nominatim" -> callCustomNominatim(entity, point)
                   .map(result -> List.of(new GeocodingCandidate(result, null, result.getFormattedDisplayName())));
           default -> Uni.createFrom().failure(new GeocodingException("Unsupported custom provider type: " + entity.getType()));
       };
   }


    /**
     * Get available enabled providers for informational purposes.
     */
    /**
     * Whether any enabled provider can currently answer forward (place-name) searches.
     *
     * <p>Distinct from {@link #getEnabledProviders()}: a provider may be enabled and
     * serving reverse geocoding while being unable to do forward search — Nominatim on
     * the public host is exactly that case.
     */
    public boolean isForwardSearchAvailable() {
        if (nominatimService.isEnabled() && nominatimService.isForwardSearchAvailable()) {
            return true;
        }
        if (googleMapsService.isEnabled() || mapboxService.isEnabled()
                || photonService.isEnabled() || geoapifyService.isEnabled()
                || chibiGeoService.isEnabled()) {
            return true;
        }
        return !customProviderService.listEnabledEntities().isEmpty();
    }

    /** Configured primary forward-search provider name. */
    public String getPrimaryProvider() {
        return configService.getPrimaryProvider();
    }

    /** Configured fallback forward-search provider name, or empty when none is set. */
    public String getFallbackProvider() {
        return configService.getFallbackProvider();
    }

    public List<String> getEnabledProviders() {
        List<String> enabled = new ArrayList<>();
        if (nominatimService.isEnabled()) enabled.add("Nominatim");
        if (googleMapsService.isEnabled()) enabled.add("GoogleMaps");
        if (mapboxService.isEnabled()) enabled.add("Mapbox");
        if (photonService.isEnabled()) enabled.add("Photon");
        if (geoapifyService.isEnabled()) enabled.add("Geoapify");
        if (chibiGeoService.isEnabled()) enabled.add("ChibiGeo");
        customProviderService.listEnabledEntities().stream()
                .map(CustomGeocodingProviderEntity::getName)
                .forEach(enabled::add);
        return enabled;
    }

    private boolean isCircuitOpen(Throwable failure) {
        for (Throwable cause = failure; cause != null; cause = cause.getCause()) {
            if (cause instanceof org.eclipse.microprofile.faulttolerance.exceptions.CircuitBreakerOpenException) return true;
        }
        return false;
    }

    /**
     * Reconcile coordinates with a specific provider (for manual reconciliation).
     * Does not use fallback - only uses the specified provider.
     *
     * @param providerName       The specific provider to use
     * @param requestCoordinates The coordinates to reconcile
     * @return Structured geocoding result
     */
    public Uni<FormattableGeocodingResult> reconcileWithProvider(String providerName, Point requestCoordinates) {
        log.debug("Reconciling location with provider {}", providerName);

        return callProvider(providerName, requestCoordinates);
    }

    /**
     * Forward search by query text using primary provider with optional fallback.
     */
    public Uni<List<GeocodingSearchResult>> forwardSearch(String query, Point biasCenter, int limit) {
        String primaryProvider = configService.getPrimaryProvider();
        log.info("Primary provider: {}", primaryProvider);
        Uni<List<GeocodingSearchResult>> primaryResult = callProviderForward(primaryProvider, query, biasCenter, limit);

        String fallbackProvider = configService.getFallbackProvider();
        Uni<List<GeocodingSearchResult>> result;
        if (!fallbackProvider.isEmpty() && !fallbackProvider.equalsIgnoreCase(primaryProvider)) {
            result = primaryResult.onFailure().recoverWithUni(failure -> {
                log.warn("Primary provider '{}' forward search failed, trying fallback provider '{}'",
                        primaryProvider, fallbackProvider, failure);
                log.warn("Forward search failure details: type={}, message={}",
                        failure.getClass().getName(),
                        failure.getMessage());
                return callProviderForward(fallbackProvider, query, biasCenter, limit);
            });
        } else {
            result = primaryResult;
        }

        // Mirror the health reporting that callProvider() already does. Without this,
        // forward-search failures never reached the admin integration-health dashboard.
        return result
                .emitOn(Infrastructure.getDefaultWorkerPool())
                .onItem().invoke(ignored -> integrationHealthService.recordSuccess(ExternalIntegrationType.GEOCODING, primaryProvider))
                .onFailure().invoke(failure -> integrationHealthService.recordFailure(
                        ExternalIntegrationType.GEOCODING,
                        primaryProvider,
                        isCircuitOpen(failure) ? ExternalIntegrationHealthStatus.CIRCUIT_OPEN : ExternalIntegrationHealthStatus.PROVIDER_UNAVAILABLE,
                        isCircuitOpen(failure) ? "CIRCUIT_OPEN" : failure.getClass().getSimpleName(),
                        failure.getMessage(),
                        null,
                        null));
    }

    private Uni<List<GeocodingSearchResult>> callProviderForward(String providerName, String query, Point biasCenter, int limit) {
        log.info("Calling {} with query {}", providerName, query);
        return switch (providerName.toLowerCase(Locale.ROOT)) {
            case "nominatim" -> {
                if (!nominatimService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Nominatim provider is disabled"));
                }
                yield nominatimService.forwardSearch(query, biasCenter, limit);
            }
            case "googlemaps" -> {
                if (!googleMapsService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Google Maps provider is disabled or not configured"));
                }
                yield googleMapsService.forwardSearch(query, biasCenter, limit);
            }
            case "mapbox" -> {
                if (!mapboxService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Mapbox provider is disabled or not configured"));
                }
                yield mapboxService.forwardSearch(query, biasCenter, limit);
            }
            case "photon" -> {
                if (!photonService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Photon provider is disabled or not configured"));
                }
                yield photonService.forwardSearch(query, biasCenter, limit);
            }
            case "geoapify" -> {
                if (!geoapifyService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("Geoapify provider is disabled or not configured"));
                }
                yield geoapifyService.forwardSearch(query, biasCenter, limit);
            }
            case "chibigeo" -> {
                if (!chibiGeoService.isEnabled()) {
                    yield Uni.createFrom().failure(new GeocodingException("ChibiGeo provider is disabled or not configured"));
                }
                yield chibiGeoService.forwardSearch(query, biasCenter, limit);
            }
            default -> callCustomProviderForward(providerName, query, biasCenter, limit);
        };
    }

    private Uni<FormattableGeocodingResult> callCustomProvider(String providerName, Point requestCoordinates) {
        Optional<CustomGeocodingProviderEntity> provider = customProviderService.findEnabledByName(providerName);
        if (provider.isEmpty()) {
            log.error("Unknown provider: {}", providerName);
            return Uni.createFrom().failure(new GeocodingException("Unknown provider: " + providerName));
        }

        CustomGeocodingProviderEntity entity = provider.get();
        return switch (entity.getType().toLowerCase(Locale.ROOT)) {
            case "photon" -> callCustomPhoton(entity, requestCoordinates);
            case "nominatim" -> callCustomNominatim(entity, requestCoordinates);
            default -> Uni.createFrom().failure(new GeocodingException("Unsupported custom provider type: " + entity.getType()));
        };
    }

    private Uni<List<GeocodingSearchResult>> callCustomProviderForward(String providerName, String query, Point biasCenter, int limit) {
        Optional<CustomGeocodingProviderEntity> provider = customProviderService.findEnabledByName(providerName);
        if (provider.isEmpty()) {
            return Uni.createFrom().failure(new GeocodingException("Unknown provider: " + providerName));
        }

        CustomGeocodingProviderEntity entity = provider.get();
        return switch (entity.getType().toLowerCase(Locale.ROOT)) {
            case "photon" -> callCustomPhotonForward(entity, query, biasCenter, limit);
            case "nominatim" -> callCustomNominatimForward(entity, query, biasCenter, limit);
            default -> Uni.createFrom().failure(new GeocodingException("Unsupported custom provider type: " + entity.getType()));
        };
    }

    private Uni<FormattableGeocodingResult> callCustomPhoton(CustomGeocodingProviderEntity entity, Point requestCoordinates) {
        String language = sanitizePhotonLanguage(entity.getLanguage());
        return withPhotonClient(entity, client -> client
                        .getAddress(requestCoordinates.getX(), requestCoordinates.getY(), language, null))
                .map(response -> photonAdapter.adapt(response, requestCoordinates, providerDisplayName(entity)))
                .onItem().ifNull().failWith(() -> new GeocodingException(providerDisplayName(entity) + " adapter returned null result"))
                .onFailure().transform(failure -> new GeocodingException(providerDisplayName(entity) + " geocoding failed", failure));
    }

    private Uni<List<GeocodingSearchResult>> callCustomPhotonForward(CustomGeocodingProviderEntity entity, String query, Point biasCenter, int limit) {
        String safeQuery = query == null ? "" : query.trim();
        if (safeQuery.length() < 2) {
            return Uni.createFrom().item(List.of());
        }

        String language = sanitizePhotonLanguage(entity.getLanguage());
        Double biasLat = biasCenter == null ? null : biasCenter.getY();
        Double biasLon = biasCenter == null ? null : biasCenter.getX();
        int safeLimit = Math.max(1, Math.min(limit, 20));

        return withPhotonClient(entity, client -> client
                        .search(safeQuery, safeLimit, biasLat, biasLon, biasCenter == null ? null : 12, language, language, null))
                .map(response -> mapCustomPhotonSearchResponse(response, biasCenter, providerDisplayName(entity)))
                .onFailure().transform(failure -> new GeocodingException(providerDisplayName(entity) + " forward search failed", failure));
    }

    private Uni<FormattableGeocodingResult> callCustomNominatim(CustomGeocodingProviderEntity entity, Point requestCoordinates) {
        return withNominatimClient(entity, client -> client
                        .getAddress("json", requestCoordinates.getX(), requestCoordinates.getY(), entity.getLanguage()))
                .map(response -> nominatimAdapter.adapt(response, requestCoordinates, providerDisplayName(entity)))
                .onItem().ifNull().failWith(() -> new GeocodingException(providerDisplayName(entity) + " adapter returned null result"))
                .onFailure().transform(failure -> new GeocodingException(providerDisplayName(entity) + " geocoding failed", failure));
    }

    private Uni<List<GeocodingSearchResult>> callCustomNominatimForward(CustomGeocodingProviderEntity entity, String query, Point biasCenter, int limit) {
        String safeQuery = query == null ? "" : query.trim();
        if (safeQuery.length() < 2) {
            return Uni.createFrom().item(List.of());
        }

        return withNominatimClient(entity, client -> client
                        .search("jsonv2", safeQuery, Math.max(1, Math.min(limit, 20)), 1, buildSearchViewbox(biasCenter), 0, entity.getLanguage()))
                .map(results -> {
                    List<GeocodingSearchResult> mapped = new ArrayList<>();
                    if (results == null) {
                        return mapped;
                    }
                    for (var response : results) {
                        Point requestPoint = createNominatimRequestPoint(response, biasCenter);
                        if (requestPoint == null) {
                            continue;
                        }
                        FormattableGeocodingResult adapted = nominatimAdapter.adapt(response, requestPoint, providerDisplayName(entity));
                        Point resultPoint = adapted.getResultCoordinates() != null ? adapted.getResultCoordinates() : requestPoint;
                        mapped.add(GeocodingSearchResult.builder()
                                .title(adapted.getFormattedDisplayName())
                                .latitude(resultPoint.getY())
                                .longitude(resultPoint.getX())
                                .city(adapted.getCity())
                                .country(adapted.getCountry())
                                .providerName(providerDisplayName(entity))
                                .build());
                    }
                    return mapped;
                })
                .onFailure().transform(failure -> new GeocodingException(providerDisplayName(entity) + " forward search failed", failure));
    }

    private <T> Uni<T> withPhotonClient(CustomGeocodingProviderEntity entity, Function<PhotonRestClient, Uni<T>> call) {
        return clientFactory.withClient(PhotonRestClient.class, GeocodingClientOptions.runtimeUrl(entity.getUrl())
                .withProvider(new CustomHeadersRequestFilter(customProviderService.decryptHeaders(entity))), call);
    }

    private <T> Uni<T> withNominatimClient(CustomGeocodingProviderEntity entity, Function<NominatimRestClient, Uni<T>> call) {
        Map<String, String> headers = new LinkedHashMap<>(customProviderService.decryptHeaders(entity));
        headers.putIfAbsent("User-Agent", nominatimUserAgent);
        return clientFactory.withClient(NominatimRestClient.class, GeocodingClientOptions.runtimeUrl(entity.getUrl())
                .withProvider(new CustomHeadersRequestFilter(headers)), call);
    }

    private String providerDisplayName(CustomGeocodingProviderEntity entity) {
        return entity.getDisplayName() == null || entity.getDisplayName().isBlank()
                ? entity.getName()
                : entity.getDisplayName();
    }

    private String sanitizePhotonLanguage(String configuredLanguage) {
        String sanitized = org.github.tess1o.geopulse.geocoding.service.external.PhotonLanguageValidator.sanitizeForPhoton(configuredLanguage);
        if (configuredLanguage != null && !configuredLanguage.isBlank() && sanitized == null) {
            log.warn("Custom Photon provider language '{}' is invalid; ignoring language parameter", configuredLanguage);
        }
        return sanitized;
    }

    private List<GeocodingSearchResult> mapCustomPhotonSearchResponse(PhotonResponse response, Point fallbackPoint, String providerName) {
        List<GeocodingSearchResult> mapped = new ArrayList<>();
        if (response == null || response.getFeatures() == null || response.getFeatures().isEmpty()) {
            return mapped;
        }

        for (PhotonResponse.Feature feature : response.getFeatures()) {
            Point requestPoint = createPhotonRequestPoint(feature, fallbackPoint);
            if (requestPoint == null) {
                continue;
            }
            PhotonResponse single = new PhotonResponse();
            single.setType(response.getType());
            single.setFeatures(List.of(feature));
            FormattableGeocodingResult adapted = photonAdapter.adapt(single, requestPoint, providerName);
            Point resultPoint = adapted.getResultCoordinates() != null ? adapted.getResultCoordinates() : requestPoint;
            mapped.add(GeocodingSearchResult.builder()
                    .title(adapted.getFormattedDisplayName())
                    .latitude(resultPoint.getY())
                    .longitude(resultPoint.getX())
                    .city(adapted.getCity())
                    .country(adapted.getCountry())
                    .providerName(providerName)
                    .build());
        }
        return mapped;
    }

    private Point createPhotonRequestPoint(PhotonResponse.Feature feature, Point fallbackPoint) {
        if (feature == null || feature.getGeometry() == null
                || feature.getGeometry().getLongitude() == null
                || feature.getGeometry().getLatitude() == null) {
            return fallbackPoint;
        }
        try {
            return GeoUtils.createPoint(feature.getGeometry().getLongitude(), feature.getGeometry().getLatitude());
        } catch (Exception ignored) {
            return fallbackPoint;
        }
    }

    private Point createNominatimRequestPoint(org.github.tess1o.geopulse.geocoding.model.nominatim.NominatimResponse response,
                                             Point fallback) {
        if (response != null && response.getLon() != null && response.getLat() != null) {
            try {
                return GeoUtils.createPoint(Double.parseDouble(response.getLon()), Double.parseDouble(response.getLat()));
            } catch (Exception ignored) {
                return fallback;
            }
        }
        return fallback;
    }

    private String buildSearchViewbox(Point biasCenter) {
        if (biasCenter == null) {
            return null;
        }
        double lon = biasCenter.getX();
        double lat = biasCenter.getY();
        return String.format("%.6f,%.6f,%.6f,%.6f",
                Math.max(-180.0, lon - 0.35),
                Math.max(-90.0, lat - 0.35),
                Math.min(180.0, lon + 0.35),
                Math.min(90.0, lat + 0.35));
    }
}
