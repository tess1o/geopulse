package org.github.tess1o.geopulse.immich.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Event;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.shared.service.SecretMask;
import org.github.tess1o.geopulse.geocoding.model.GeonamesNormalizedLocation;
import org.github.tess1o.geopulse.geocoding.service.GeonamesLocationNormalizationService;
import org.github.tess1o.geopulse.immich.client.ImmichApiException;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.*;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.shared.http.OutboundUrlPolicy;
import org.github.tess1o.geopulse.shared.http.OutboundUrlRejectedException;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;

import java.time.Duration;
import java.time.Instant;
import java.time.format.DateTimeFormatter;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CompletionException;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.TimeUnit;
import java.util.stream.Collectors;

@ApplicationScoped
@Slf4j
public class ImmichService {
    private static final int PHOTO_SEARCH_RESPONSE_MAX_LIMIT = 5000;

    private final ConcurrentHashMap<PhotoSearchCacheKey, CachedPhotoSearchResult> photoSearchCache = new ConcurrentHashMap<>();
    private final ConcurrentHashMap<PhotoSearchCacheKey, CompletableFuture<PhotoSearchResult>> inFlightPhotoSearches = new ConcurrentHashMap<>();

    static final int PREVIEW_PAGE_SIZE = 50;
    static final int PREVIEW_MAX_PHOTOS = 6;
    static final int PREVIEW_CACHE_MAX_ENTRIES = 500;
    /** A preview is decoration: it gives up after this long rather than keep a page waiting. */
    Duration previewTimeout = Duration.ofSeconds(4);
    private final ConcurrentHashMap<PreviewKey, CachedPreview> previewCache = new ConcurrentHashMap<>();

    @Inject
    ImmichClient immichClient;

    @Inject
    UserRepository userRepository;

    @Inject
    GeonamesLocationNormalizationService geonamesLocationNormalizationService;

    @Inject
    Event<SettingsChanged> settingsChanged;

    @ConfigProperty(name = "immich.photos.search-cache-ttl-seconds", defaultValue = "300")
    long photoSearchCacheTtlSeconds;

    @ConfigProperty(name = "immich.photos.search-cache-max-entries", defaultValue = "200")
    int photoSearchCacheMaxEntries;

    @ConfigProperty(name = "immich.photos.geonames-normalization.max-distance-meters", defaultValue = "50000")
    double geonamesNormalizationMaxDistanceMeters;

    public CompletableFuture<ImmichPhotoSearchResponse> searchPhotos(UUID userId, ImmichPhotoSearchRequest searchRequest) {
        log.debug("Searching Immich photos for user {}", userId);
        return loadAllFilteredPhotos(userId, searchRequest)
                .thenApply(result -> buildSearchResponse(result.photos(), searchRequest.getLimit(), result.truncated()));
    }

    /** Photos of a preview, how many the one page held, and whether that was all of them. */
    public record PhotoPreview(List<ImmichPhotoDto> photos, int found, boolean complete) {
        static final PhotoPreview EMPTY = new PhotoPreview(List.of(), 0, true);
    }

    /**
     * Up to {@code limit} photos taken in {@code [start, end)}, spread over it, for a preview such as a memory card.
     * One small page of one search, never paging through, so a long or busy range costs the same as a short one; it
     * also tells how many photos that page held and whether Immich has more. Empty when Immich is off, slower than
     * {@link #previewTimeout} or failing. The full search and its totals are unaffected.
     */
    public CompletableFuture<PhotoPreview> previewPhotos(UUID userId, Instant start, Instant end, int limit) {
        int count = Math.clamp(limit, 1, PREVIEW_MAX_PHOTOS);
        UserEntity user = userRepository.findById(userId);
        ImmichPreferences preferences = user == null ? null : user.getImmichPreferences();
        if (preferences == null || !Boolean.TRUE.equals(preferences.getEnabled())) {
            return CompletableFuture.completedFuture(PhotoPreview.EMPTY);
        }
        PreviewKey key = new PreviewKey(userId, start, end, count);
        CachedPreview cached = previewCache.get(key);
        long now = System.currentTimeMillis();
        if (cached != null && cached.expiresAtEpochMillis() > now) {
            return CompletableFuture.completedFuture(cached.preview());
        }
        ImmichSearchRequest request = ImmichSearchRequest.builder()
                .takenAfter(start.toString())
                .takenBefore(end.toString())
                .type("IMAGE")
                .page(1)
                .size(PREVIEW_PAGE_SIZE)
                .withExif(false)
                .build();
        return immichClient.searchAssets(preferences.getServerUrl(), preferences.getApiKey(), request)
                .orTimeout(previewTimeout.toMillis(), TimeUnit.MILLISECONDS)
                .thenApply(response -> {
                    List<ImmichPhotoDto> photos = byTime(response);
                    boolean complete = response == null || response.getAssets() == null
                            || response.getAssets().getNextPage() == null;
                    PhotoPreview preview = new PhotoPreview(spread(photos, count), photos.size(), complete);
                    if (previewCache.size() >= PREVIEW_CACHE_MAX_ENTRIES) {
                        previewCache.clear();
                    }
                    previewCache.put(key, new CachedPreview(preview,
                            System.currentTimeMillis() + photoSearchCacheTtlSeconds * 1000));
                    return preview;
                })
                .exceptionally(error -> {
                    log.debug("Immich photo preview failed for user {}: {}", userId, error.getMessage());
                    return PhotoPreview.EMPTY;
                });
    }

    /** The page's photos by time, without duplicates. */
    private List<ImmichPhotoDto> byTime(ImmichSearchResponse response) {
        return (response == null || response.getAssets() == null
                || response.getAssets().getItems() == null ? List.<ImmichAsset>of() : response.getAssets().getItems())
                .stream()
                .map(this::mapToPhotoDto)
                .collect(Collectors.toMap(ImmichPhotoDto::getId, photo -> photo, (first, second) -> first,
                        LinkedHashMap::new))
                .values().stream()
                .sorted(Comparator.comparing(ImmichPhotoDto::getTakenAt, Comparator.nullsLast(Comparator.naturalOrder())))
                .toList();
    }

    /** {@code count} photos evenly over {@code photos}: the first, the last and those between. */
    private static List<ImmichPhotoDto> spread(List<ImmichPhotoDto> photos, int count) {
        if (photos.size() <= count) {
            return photos;
        }
        if (count == 1) {
            return List.of(photos.get(photos.size() / 2));
        }
        List<ImmichPhotoDto> picked = new java.util.ArrayList<>();
        for (int i = 0; i < count; i++) {
            picked.add(photos.get((int) Math.round(i * (photos.size() - 1) / (double) (count - 1))));
        }
        return picked;
    }

    private record PreviewKey(UUID userId, Instant start, Instant end, int count) {
    }

    private record CachedPreview(PhotoPreview preview, long expiresAtEpochMillis) {
    }

    public CompletableFuture<Boolean> isPhotoInSearch(UUID userId, ImmichPhotoSearchRequest searchRequest, String photoId) {
        return loadAllFilteredPhotos(userId, searchRequest)
                .thenApply(result -> result.photos().stream().anyMatch(photo -> photo.getId() != null && photo.getId().equals(photoId)));
    }

    public CompletableFuture<ImmichPhotoMapMarkersResponse> getPhotoMapMarkers(
            UUID userId,
            ImmichPhotoSearchRequest searchRequest,
            Integer coordinatePrecision
    ) {
        int safePrecision = sanitizeCoordinatePrecision(coordinatePrecision);

        return loadAllFilteredPhotos(userId, searchRequest).thenApply(result -> {
            Map<String, MapMarkerAccumulator> groups = new LinkedHashMap<>();
            int geotaggedCount = 0;

            for (ImmichPhotoDto photo : result.photos()) {
                if (photo.getLatitude() == null || photo.getLongitude() == null) {
                    continue;
                }

                geotaggedCount++;
                double roundedLat = roundCoordinate(photo.getLatitude(), safePrecision);
                double roundedLon = roundCoordinate(photo.getLongitude(), safePrecision);
                String key = buildMarkerKey(roundedLat, roundedLon);

                groups.compute(key, (ignored, existing) -> {
                    if (existing == null) {
                        return new MapMarkerAccumulator(roundedLat, roundedLon, photo.getTakenAt(), 1, photo);
                    }
                    return existing.add(photo);
                });
            }

            List<ImmichPhotoMapMarkerDto> markers = groups.values().stream()
                    .map(group -> ImmichPhotoMapMarkerDto.builder()
                            .latitude(group.latitude())
                            .longitude(group.longitude())
                            .count(group.count())
                            .latestTakenAt(group.latestTakenAt())
                            .singlePhoto(group.count() == 1 ? group.singlePhoto() : null)
                            .build())
                    .sorted(Comparator.comparing(
                            ImmichPhotoMapMarkerDto::getLatestTakenAt,
                            Comparator.nullsLast(Comparator.reverseOrder())
                    ))
                    .toList();

            return ImmichPhotoMapMarkersResponse.builder()
                    .markers(markers)
                    .totalPhotos(result.photos().size())
                    .geotaggedPhotos(geotaggedCount)
                    .build();
        });
    }

    public CompletableFuture<ImmichPhotoSearchResponse> getPhotosForMapMarker(
            UUID userId,
            ImmichPhotoSearchRequest searchRequest,
            double markerLatitude,
            double markerLongitude,
            Integer coordinatePrecision,
            Integer limit
    ) {
        int safePrecision = sanitizeCoordinatePrecision(coordinatePrecision);
        double roundedMarkerLat = roundCoordinate(markerLatitude, safePrecision);
        double roundedMarkerLon = roundCoordinate(markerLongitude, safePrecision);
        String markerKey = buildMarkerKey(roundedMarkerLat, roundedMarkerLon);

        return loadAllFilteredPhotos(userId, searchRequest).thenApply(result -> {
            List<ImmichPhotoDto> markerPhotos = result.photos().stream()
                    .filter(photo -> photo.getLatitude() != null && photo.getLongitude() != null)
                    .filter(photo -> {
                        double roundedLat = roundCoordinate(photo.getLatitude(), safePrecision);
                        double roundedLon = roundCoordinate(photo.getLongitude(), safePrecision);
                        return buildMarkerKey(roundedLat, roundedLon).equals(markerKey);
                    })
                    .toList();

            return buildSearchResponse(markerPhotos, limit, result.truncated());
        });
    }

    public CompletableFuture<byte[]> getPhotoThumbnail(UUID userId, String photoId) {
        return getPhotoBytes(userId, photoId, PhotoAssetSize.THUMBNAIL);
    }

    public CompletableFuture<byte[]> getPhotoPreview(UUID userId, String photoId) {
        return getPhotoBytes(userId, photoId, PhotoAssetSize.PREVIEW);
    }

    public CompletableFuture<byte[]> getPhotoOriginal(UUID userId, String photoId) {
        return getPhotoBytes(userId, photoId, PhotoAssetSize.ORIGINAL);
    }

    public Optional<ImmichConfigResponse> getUserImmichConfig(UUID userId) {
        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            return Optional.empty();
        }

        ImmichPreferences immichPrefs = user.getImmichPreferences();
        if (immichPrefs == null) {
            return Optional.empty();
        }

        return Optional.of(ImmichConfigResponse.builder()
                .serverUrl(immichPrefs.getServerUrl())
                .enabled(immichPrefs.getEnabled())
                .apiKey(SecretMask.mask(immichPrefs.getApiKey()))
                .build());
    }

    @Transactional
    public void updateUserImmichConfig(UUID userId, UpdateImmichConfigRequest request) {
        log.debug("Updating Immich config for user {}", userId);

        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            throw new IllegalArgumentException("User not found: " + userId);
        }

        String apiKey = request.getApiKey();
        if (SecretMask.isUnchanged(apiKey) && user.getImmichPreferences() != null) {
            apiKey = user.getImmichPreferences().getApiKey();
        }

        String serverUrl = normalizeServerUrl(request.getServerUrl());
        if (serverUrl != null && !serverUrl.isBlank()) {
            OutboundUrlPolicy.requireAllowedUrl(serverUrl);
        }

        ImmichPreferences immichPrefs = ImmichPreferences.builder()
                .serverUrl(serverUrl)
                .apiKey(apiKey)
                .enabled(request.getEnabled())
                .revision(UUID.randomUUID())
                .build();

        user.setImmichPreferences(immichPrefs);
        userRepository.persist(user);
        invalidateSearchCacheForUser(userId);
        settingsChanged.fire(new SettingsChanged(userId));

        log.info("Updated Immich config for user {}", userId);
    }

    public CompletableFuture<List<ImmichAlbum>> listAlbums(UUID userId) {
        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            return CompletableFuture.completedFuture(List.of());
        }

        ImmichPreferences immichPrefs = user.getImmichPreferences();
        if (immichPrefs == null || !Boolean.TRUE.equals(immichPrefs.getEnabled())) {
            return CompletableFuture.completedFuture(List.of());
        }

        return immichClient.listAlbums(immichPrefs.getServerUrl(), immichPrefs.getApiKey());
    }

    public CompletableFuture<TestImmichConnectionResponse> testImmichConnection(UUID userId, TestImmichConnectionRequest request) {
        log.debug("Testing Immich connection for user {} with server URL: {}", userId, request.getServerUrl());

        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            return CompletableFuture.completedFuture(TestImmichConnectionResponse.builder()
                    .success(false)
                    .status(ImmichConnectionStatus.USER_NOT_FOUND)
                    .build());
        }

        String serverUrl = normalizeServerUrl(request.getServerUrl());
        String apiKey = request.getApiKey();

        // If no API key provided in request, try to use the saved one from DB
        if (SecretMask.isUnchanged(apiKey)) {
            ImmichPreferences immichPrefs = user.getImmichPreferences();
            if (immichPrefs != null && immichPrefs.getApiKey() != null && !immichPrefs.getApiKey().isBlank()) {
                apiKey = immichPrefs.getApiKey();
                log.debug("Using saved API key from database for connection test");
            } else {
                return CompletableFuture.completedFuture(TestImmichConnectionResponse.builder()
                        .success(false)
                        .status(ImmichConnectionStatus.API_KEY_REQUIRED)
                        .details("No API key provided and no saved API key found in database")
                        .build());
            }
        }

        // Create a minimal search request to test the connection
        ImmichSearchRequest testSearchRequest = ImmichSearchRequest.builder()
                .type("IMAGE")
                .withExif(false)
                .build();

        return immichClient.searchAssets(serverUrl, apiKey, testSearchRequest)
                .thenApply(response -> {
                    log.info("Successfully connected to Immich server at {} for user {}", serverUrl, userId);
                    // Assets in the first page; Immich 4 dropped "total", which had always equalled "count"
                    int totalAssets = response != null
                            && response.getAssets() != null
                            && response.getAssets().getCount() != null
                            ? response.getAssets().getCount()
                            : 0;
                    return TestImmichConnectionResponse.builder()
                            .success(true)
                            .status(ImmichConnectionStatus.CONNECTED)
                            .totalAssets(totalAssets)
                            .build();
                })
                .exceptionally(throwable -> {
                    log.error("Failed to connect to Immich server at {} for user {}: {}",
                            serverUrl, userId, throwable.getMessage());
                    return connectionFailure(throwable);
                });
    }

    /** Describes a failed connection test by status code or failure type; the server's response body is never shown. */
    private static TestImmichConnectionResponse connectionFailure(Throwable throwable) {
        Throwable cause = throwable instanceof CompletionException && throwable.getCause() != null
                ? throwable.getCause() : throwable;

        ImmichConnectionStatus status = ImmichConnectionStatus.CONNECTION_FAILED;
        String details = cause.getMessage();

        if (cause instanceof ImmichApiException apiError) {
            int code = apiError.statusCode();
            if (code == 401 || code == 403) {
                status = ImmichConnectionStatus.AUTHENTICATION_FAILED;
                details = "Invalid API key or unauthorized access";
            } else if (code == 404) {
                status = ImmichConnectionStatus.SERVER_NOT_FOUND;
                details = "Could not reach the Immich server at the provided URL";
            } else {
                details = "The Immich server responded with HTTP " + code;
            }
        } else if (cause instanceof OutboundUrlRejectedException) {
            details = cause.getMessage();
        } else if (details != null && (details.contains("timeout") || details.contains("Connection refused"))) {
            status = ImmichConnectionStatus.CONNECTION_TIMEOUT;
            details = "Unable to connect to the server. Please check the URL and network connection";
        }

        return TestImmichConnectionResponse.builder()
                .success(false)
                .status(status)
                .details(details)
                .build();
    }

    private CompletableFuture<byte[]> getPhotoBytes(UUID userId, String photoId, PhotoAssetSize size) {
        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            throw new IllegalArgumentException("User not found: " + userId);
        }

        ImmichPreferences immichPrefs = user.getImmichPreferences();
        if (immichPrefs == null || !Boolean.TRUE.equals(immichPrefs.getEnabled())) {
            throw new IllegalStateException("Immich not configured or disabled for user: " + userId);
        }

        return switch (size) {
            case THUMBNAIL -> immichClient.getThumbnail(immichPrefs.getServerUrl(), immichPrefs.getApiKey(), photoId);
            case PREVIEW -> immichClient.getPreview(immichPrefs.getServerUrl(), immichPrefs.getApiKey(), photoId);
            case ORIGINAL -> immichClient.getOriginal(immichPrefs.getServerUrl(), immichPrefs.getApiKey(), photoId);
        };
    }

    public record SettingsChanged(UUID userId) {
    }

    public record PhotoSearchResult(List<ImmichPhotoDto> photos, boolean truncated) {
    }

    public CompletableFuture<PhotoSearchResult> searchOwnedPhotos(UserEntity user, String ownerId,
                                                                 ImmichPhotoSearchRequest request, long deadlineNanos) {
        return loadAllFilteredPhotos(user, request, Objects.requireNonNull(ownerId), deadlineNanos);
    }

    private CompletableFuture<PhotoSearchResult> loadAllFilteredPhotos(UUID userId, ImmichPhotoSearchRequest searchRequest) {
        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            throw new IllegalArgumentException("User not found: " + userId);
        }

        return loadAllFilteredPhotos(user, searchRequest, null, Long.MAX_VALUE);
    }

    private CompletableFuture<PhotoSearchResult> loadAllFilteredPhotos(UserEntity user, ImmichPhotoSearchRequest searchRequest,
                                                                     String ownerId, long deadlineNanos) {
        UUID userId = user.getId();
        ImmichPreferences immichPrefs = user.getImmichPreferences();
        if (immichPrefs == null || !Boolean.TRUE.equals(immichPrefs.getEnabled())) {
            log.debug("Immich not configured or disabled for user {}", userId);
            return CompletableFuture.completedFuture(new PhotoSearchResult(List.of(), false));
        }

        ImmichSearchRequest immichSearchRequest = createImmichSearchRequest(searchRequest);
        PhotoSearchCacheKey cacheKey = PhotoSearchCacheKey.from(userId, immichPrefs.getRevision(), ownerId,
                searchRequest, immichSearchRequest);

        PhotoSearchResult cached = getCachedSearchResult(cacheKey);
        if (cached != null) {
            log.debug("Returning cached Immich search result for user {} with {} photos", userId, cached.photos().size());
            return CompletableFuture.completedFuture(cached);
        }

        CompletableFuture<PhotoSearchResult> searchFuture = inFlightPhotoSearches.computeIfAbsent(cacheKey, ignored -> {
            CompletableFuture<ImmichSearchResponse> searchResponseFuture =
                    deadlineNanos == Long.MAX_VALUE
                            ? immichClient.searchAssetsAllPages(immichPrefs.getServerUrl(), immichPrefs.getApiKey(), immichSearchRequest)
                            : immichClient.searchAssetsAllPages(immichPrefs.getServerUrl(), immichPrefs.getApiKey(),
                                    immichSearchRequest, deadlineNanos);
            return searchResponseFuture.thenApply(response -> {
                var result = extractAndFilterPhotos(response, searchRequest, ownerId);
                if (!result.truncated()) {
                    cacheSearchResult(cacheKey, result);
                }
                return result;
            });
        });
        return searchFuture.whenComplete((ignoredResult, throwable) -> {
            inFlightPhotoSearches.remove(cacheKey, searchFuture);
            if (throwable != null) {
                log.error("Failed to search photos for user {}: {}", userId, throwable.getMessage(), throwable);
            }
        });
    }

    private ImmichSearchRequest createImmichSearchRequest(ImmichPhotoSearchRequest searchRequest) {
        SearchLocationFilter locationFilter = resolveSearchLocationFilter(searchRequest);
        // A blank album ID is still an album filter: the search fails rather than returning every photo
        String albumId = searchRequest.getAlbumId() == null ? null : searchRequest.getAlbumId().trim();

        return ImmichSearchRequest.builder()
                .takenAfter(searchRequest.getStartDate().format(DateTimeFormatter.ISO_INSTANT))
                .takenBefore(searchRequest.getEndDate().format(DateTimeFormatter.ISO_INSTANT))
                .type("IMAGE")
                .city(locationFilter.city())
                .country(locationFilter.country())
                .albumIds(albumId == null ? null : List.of(albumId))
                .withExif(true)
                .build();
    }

    private SearchLocationFilter resolveSearchLocationFilter(ImmichPhotoSearchRequest searchRequest) {
        String fallbackCity = trimToNull(searchRequest.getCity());
        String fallbackCountry = trimToNull(searchRequest.getCountry());
        boolean countryOnlySearch = fallbackCity == null && fallbackCountry != null;

        if (searchRequest.getLatitude() == null || searchRequest.getLongitude() == null) {
            if (countryOnlySearch) {
                return new SearchLocationFilter(null, fallbackCountry);
            }
            return new SearchLocationFilter(fallbackCity, fallbackCountry);
        }

        double maxDistance = geonamesNormalizationMaxDistanceMeters > 0
                ? geonamesNormalizationMaxDistanceMeters
                : 50000.0;

        try {
            Optional<GeonamesNormalizedLocation> normalizedLocation = geonamesLocationNormalizationService.normalizeByCoordinates(
                    searchRequest.getLatitude(),
                    searchRequest.getLongitude(),
                    maxDistance
            );
            if (normalizedLocation.isPresent()) {
                GeonamesNormalizedLocation location = normalizedLocation.get();
                String normalizedCity = trimToNull(location.city());
                String normalizedCountry = trimToNull(location.country());

                if (countryOnlySearch) {
                    String effectiveCountry = normalizedCountry != null ? normalizedCountry : fallbackCountry;
                    if (effectiveCountry != null) {
                        log.debug("Resolved GeoNames country-only filter for Immich search: geonameId={}, country='{}', distance={}m",
                                location.geonameId(), effectiveCountry, location.distanceMeters());
                        return new SearchLocationFilter(null, effectiveCountry);
                    }
                }

                if (normalizedCity != null || normalizedCountry != null) {
                    log.debug("Resolved GeoNames location filter for Immich search: geonameId={}, city='{}', country='{}', distance={}m",
                            location.geonameId(), normalizedCity, normalizedCountry, location.distanceMeters());
                    return new SearchLocationFilter(normalizedCity, normalizedCountry);
                }
            }
        } catch (Exception e) {
            log.warn("Failed to resolve GeoNames normalization", e);
        }

        if (countryOnlySearch) {
            return new SearchLocationFilter(null, fallbackCountry);
        }
        return new SearchLocationFilter(fallbackCity, fallbackCountry);
    }

    private boolean filterByLocation(ImmichAsset asset, ImmichPhotoSearchRequest searchRequest) {
        if (searchRequest.getLatitude() == null || searchRequest.getLongitude() == null || searchRequest.getRadiusMeters() == null) {
            return true;
        }

        ImmichExifInfo exifInfo = asset.getExifInfo();
        if (exifInfo == null || exifInfo.getLatitude() == null || exifInfo.getLongitude() == null) {
            return false;
        }

        double distance = GeoUtils.haversine(
                searchRequest.getLatitude(), searchRequest.getLongitude(),
                exifInfo.getLatitude(), exifInfo.getLongitude()
        );

        return distance <= searchRequest.getRadiusMeters();
    }

    private ImmichPhotoDto mapToPhotoDto(ImmichAsset asset) {
        ImmichExifInfo exifInfo = asset.getExifInfo();
        Integer width = asset.getWidth() != null ? asset.getWidth() : exifInfo != null ? exifInfo.getExifImageWidth() : null;
        Integer height = asset.getHeight() != null ? asset.getHeight() : exifInfo != null ? exifInfo.getExifImageHeight() : null;
        ImmichPhotoDto.ImmichPhotoDtoBuilder builder = ImmichPhotoDto.builder()
                .id(asset.getId())
                .originalFileName(asset.getOriginalFileName())
                .takenAt(asset.getTakenAt())
                .width(width)
                .height(height)
                .isFavorite(asset.getIsFavorite())
                .rating(exifInfo != null ? exifInfo.getRating() : null)
                .thumbnailUrl("/api/v1/integrations/immich/photos/" + asset.getId() + "/thumbnail")
                .previewUrl("/api/v1/integrations/immich/photos/" + asset.getId() + "/preview")
                .downloadUrl("/api/v1/integrations/immich/photos/" + asset.getId() + "/download");

        if (exifInfo != null) {
            builder.latitude(exifInfo.getLatitude())
                    .longitude(exifInfo.getLongitude());
        }

        return builder.build();
    }

    private String normalizeServerUrl(String serverUrl) {
        if (serverUrl == null || serverUrl.isBlank()) {
            return serverUrl;
        }

        String normalized = serverUrl.trim();
        if (normalized.endsWith("/")) {
            normalized = normalized.substring(0, normalized.length() - 1);
        }

        return normalized;
    }

    private int resolveLimit(Integer requestedLimit) {
        if (requestedLimit == null || requestedLimit <= 0) {
            return Integer.MAX_VALUE;
        }
        return Math.min(requestedLimit, PHOTO_SEARCH_RESPONSE_MAX_LIMIT);
    }

    private String trimToNull(String value) {
        if (value == null) {
            return null;
        }
        String trimmed = value.trim();
        return trimmed.isEmpty() ? null : trimmed;
    }

    private ImmichPhotoDto pickMostRecentPhoto(ImmichPhotoDto first, ImmichPhotoDto second) {
        if (first == null) {
            return second;
        }
        if (second == null) {
            return first;
        }
        if (first.getTakenAt() == null) {
            return second;
        }
        if (second.getTakenAt() == null) {
            return first;
        }
        return first.getTakenAt().isAfter(second.getTakenAt()) ? first : second;
    }

    private PhotoSearchResult extractAndFilterPhotos(ImmichSearchResponse response, ImmichPhotoSearchRequest searchRequest,
                                                     String ownerId) {
        List<ImmichAsset> assets = response.getAssets() != null && response.getAssets().getItems() != null
                ? response.getAssets().getItems()
                : List.of();

        var photos = assets.stream()
                .filter(asset -> ownerId == null || ownerId.equals(asset.getOwnerId()))
                .filter(asset -> filterByLocation(asset, searchRequest))
                .map(asset -> mapToPhotoDto(asset))
                .collect(Collectors.toMap(
                        ImmichPhotoDto::getId,
                        photo -> photo,
                        this::pickMostRecentPhoto,
                        LinkedHashMap::new
                ))
                .values()
                .stream()
                .sorted(Comparator.comparing(
                        ImmichPhotoDto::getTakenAt,
                        Comparator.nullsLast(Comparator.reverseOrder())
                ))
                .toList();
        return new PhotoSearchResult(photos, response.isTruncated());
    }

    private ImmichPhotoSearchResponse buildSearchResponse(List<ImmichPhotoDto> allFilteredPhotos, Integer limit, boolean truncated) {
        List<ImmichPhotoDto> filteredPhotos = allFilteredPhotos.stream()
                .limit(resolveLimit(limit))
                .collect(Collectors.toList());

        return ImmichPhotoSearchResponse.builder()
                .photos(filteredPhotos)
                .totalCount(allFilteredPhotos.size())
                .truncated(truncated)
                .build();
    }

    private int sanitizeCoordinatePrecision(Integer precision) {
        int defaultPrecision = 4;
        if (precision == null) {
            return defaultPrecision;
        }
        return Math.max(3, Math.min(6, precision));
    }

    private double roundCoordinate(double value, int precision) {
        double factor = Math.pow(10, precision);
        return Math.round(value * factor) / factor;
    }

    private String buildMarkerKey(double roundedLatitude, double roundedLongitude) {
        return roundedLatitude + "," + roundedLongitude;
    }

    private PhotoSearchResult getCachedSearchResult(PhotoSearchCacheKey cacheKey) {
        evictExpiredSearchCacheEntries();
        long nowEpochMillis = Instant.now().toEpochMilli();
        CachedPhotoSearchResult cachedResult = photoSearchCache.computeIfPresent(cacheKey, (ignored, value) -> {
            if (value.expiresAtEpochMillis() <= nowEpochMillis) {
                return null;
            }
            return value.touch(nowEpochMillis);
        });
        if (cachedResult == null) {
            return null;
        }
        return cachedResult.result();
    }

    private void cacheSearchResult(PhotoSearchCacheKey cacheKey, PhotoSearchResult result) {
        long nowEpochMillis = Instant.now().toEpochMilli();
        long ttlSeconds = Math.max(photoSearchCacheTtlSeconds, 1L);
        long expiresAtEpochMillis = nowEpochMillis + ttlSeconds * 1000L;
        photoSearchCache.put(cacheKey, new CachedPhotoSearchResult(
                result,
                expiresAtEpochMillis,
                nowEpochMillis
        ));

        evictExpiredSearchCacheEntries();
        evictSearchCacheEntriesForSizeLimit();
    }

    private void invalidateSearchCacheForUser(UUID userId) {
        int before = photoSearchCache.size();
        photoSearchCache.entrySet().removeIf(entry -> entry.getKey().userId().equals(userId));
        int removed = before - photoSearchCache.size();
        if (removed > 0) {
            log.debug("Invalidated {} Immich photo cache entries for user {}", removed, userId);
        }
        inFlightPhotoSearches.entrySet().removeIf(entry -> entry.getKey().userId().equals(userId));
    }

    private void evictExpiredSearchCacheEntries() {
        long nowEpochMillis = Instant.now().toEpochMilli();
        photoSearchCache.entrySet().removeIf(entry -> entry.getValue().expiresAtEpochMillis() <= nowEpochMillis);
    }

    private void evictSearchCacheEntriesForSizeLimit() {
        int maxEntries = Math.max(photoSearchCacheMaxEntries, 1);
        int overflow = photoSearchCache.size() - maxEntries;
        if (overflow <= 0) {
            return;
        }

        List<PhotoSearchCacheKey> keysToRemove = photoSearchCache.entrySet().stream()
                .sorted(
                        Comparator.<Map.Entry<PhotoSearchCacheKey, CachedPhotoSearchResult>>comparingLong(
                                        entry -> entry.getValue().lastAccessEpochMillis())
                                .thenComparingLong(entry -> entry.getValue().expiresAtEpochMillis())
                )
                .limit(overflow)
                .map(Map.Entry::getKey)
                .collect(Collectors.toList());

        keysToRemove.forEach(photoSearchCache::remove);
        if (!keysToRemove.isEmpty()) {
            log.debug("Evicted {} Immich photo cache entries due to size limit {}", keysToRemove.size(), maxEntries);
        }
    }

    private record CachedPhotoSearchResult(PhotoSearchResult result, long expiresAtEpochMillis,
                                           long lastAccessEpochMillis) {
        private CachedPhotoSearchResult touch(long touchedAtEpochMillis) {
            return new CachedPhotoSearchResult(result, expiresAtEpochMillis, touchedAtEpochMillis);
        }
    }

    private record SearchLocationFilter(
            String city,
            String country
    ) {
    }

    private enum PhotoAssetSize {
        THUMBNAIL,
        PREVIEW,
        ORIGINAL
    }

    private record MapMarkerAccumulator(
            double latitude,
            double longitude,
            java.time.OffsetDateTime latestTakenAt,
            int count,
            ImmichPhotoDto singlePhoto
    ) {
        private MapMarkerAccumulator add(ImmichPhotoDto photo) {
            java.time.OffsetDateTime takenAt = photo != null ? photo.getTakenAt() : null;
            java.time.OffsetDateTime latest = latestTakenAt;
            if (latest == null || (takenAt != null && takenAt.isAfter(latest))) {
                latest = takenAt;
            }
            return new MapMarkerAccumulator(latitude, longitude, latest, count + 1, null);
        }
    }

    private record PhotoSearchCacheKey(
            UUID userId,
            UUID revision,
            String ownerId,
            String takenAfter,
            String takenBefore,
            Double latitude,
            Double longitude,
            Double radiusMeters,
            String city,
            String country,
            List<String> albumIds
    ) {
        static PhotoSearchCacheKey from(UUID userId, UUID revision, String ownerId, ImmichPhotoSearchRequest request,
                                       ImmichSearchRequest immichRequest) {
            return new PhotoSearchCacheKey(
                    userId,
                    revision,
                    ownerId,
                    immichRequest.getTakenAfter(),
                    immichRequest.getTakenBefore(),
                    request.getLatitude(),
                    request.getLongitude(),
                    request.getRadiusMeters(),
                    trim(immichRequest.getCity()),
                    trim(immichRequest.getCountry()),
                    immichRequest.getAlbumIds()
            );
        }

        private static String trim(String value) {
            if (value == null) {
                return null;
            }
            String trimmed = value.trim();
            return trimmed.isEmpty() ? null : trimmed;
        }
    }
}
