package org.github.tess1o.geopulse.favorites.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.runtime.annotations.StaticInitSafe;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.context.control.ActivateRequestContext;
import jakarta.enterprise.event.Event;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.eclipse.microprofile.context.ManagedExecutor;
import org.github.tess1o.geopulse.favorites.mapper.FavoriteLocationMapper;
import org.github.tess1o.geopulse.favorites.model.*;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.geocoding.dto.NormalizationRuleDto;
import org.github.tess1o.geopulse.shared.api.ApiErrorCode;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.geocoding.model.common.FormattableGeocodingResult;
import org.github.tess1o.geopulse.geocoding.service.GeocodingService;
import org.github.tess1o.geopulse.geocoding.service.ReconciliationJobProgressService;
import org.github.tess1o.geopulse.geocoding.service.UserLocationNormalizationService;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.streaming.events.FavoriteRenamedEvent;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.streaming.service.StreamingTimelineGenerationService;
import org.locationtech.jts.geom.Coordinate;
import org.locationtech.jts.geom.Point;
import org.locationtech.jts.geom.Polygon;

import java.time.Instant;
import java.time.temporal.ChronoUnit;
import java.util.*;
import java.util.concurrent.CompletableFuture;
import java.util.stream.Collectors;
import java.util.stream.Stream;

@ApplicationScoped
@Slf4j
public class FavoriteLocationService {

    private static final int DEFAULT_STAYPOINT_RADIUS_METERS = 50;

    @ConfigProperty(name = "geopulse.favorites.max-distance-from-area", defaultValue = "15")
    @StaticInitSafe
    int maxDistanceFromArea;

    private final FavoritesRepository repository;
    private final FavoriteLocationMapper mapper;
    private final GeocodingService geocodingService;
    private final Event<FavoriteRenamedEvent> favoriteRenamedEvent;
    private final org.github.tess1o.geopulse.streaming.service.AsyncTimelineGenerationService asyncTimelineGenerationService;
    private final ReconciliationJobProgressService reconciliationProgressService;
    private final TimelineConfigurationProvider timelineConfigurationProvider;
    private final ManagedExecutor managedExecutor;
    private final UserLocationNormalizationService userLocationNormalizationService;
    private final TimelineRebuildRequestRepository rebuildRequestRepository;
    private final FavoriteHistoryService historyService;

    public FavoriteLocationService(FavoritesRepository repository,
                                   FavoriteLocationMapper mapper,
                                   GeocodingService geocodingService,
                                   Event<FavoriteRenamedEvent> favoriteRenamedEvent,
                                   org.github.tess1o.geopulse.streaming.service.AsyncTimelineGenerationService asyncTimelineGenerationService,
                                   ReconciliationJobProgressService reconciliationProgressService,
                                   TimelineConfigurationProvider timelineConfigurationProvider,
                                   ManagedExecutor managedExecutor,
                                   UserLocationNormalizationService userLocationNormalizationService,
                                   TimelineRebuildRequestRepository rebuildRequestRepository,
                                   FavoriteHistoryService historyService) {
        this.repository = repository;
        this.mapper = mapper;
        this.geocodingService = geocodingService;
        this.favoriteRenamedEvent = favoriteRenamedEvent;
        this.asyncTimelineGenerationService = asyncTimelineGenerationService;
        this.reconciliationProgressService = reconciliationProgressService;
        this.timelineConfigurationProvider = timelineConfigurationProvider;
        this.managedExecutor = managedExecutor;
        this.userLocationNormalizationService = userLocationNormalizationService;
        this.rebuildRequestRepository = rebuildRequestRepository;
        this.historyService = historyService;
    }

    /** Every version of every favorite of the user, with its history, revision and status now. */
    public FavoriteLocationsDto getFavorites(UUID userId) {
        List<FavoritesEntity> favorites = new ArrayList<>();
        Map<UUID, Long> revisions = new HashMap<>();
        for (var row : repository.findWithRevisions(userId, null)) {
            favorites.add(row.version());
            revisions.put(row.version().getHistoryId(), row.revision());
        }
        return mapper.toFavoriteLocationDto(favorites, revisions, Instant.now());
    }

    /**
     * Every version of the user's favorite areas, for stay detection: their shapes and periods, without what the
     * favorites page shows about their histories.
     */
    public List<FavoriteAreaDto> getFavoriteAreas(UUID userId) {
        return repository.findAreasByUserId(userId).stream().map(mapper::toFavoriteAreaDto).toList();
    }

    @Transactional
    public FavoriteChange addFavorite(UUID userId, AddPointToFavoritesDto favorite) {
        validatePointFavorite(favorite);
        validatePeriod(favorite.getValidFrom(), favorite.getValidUntil());

        log.debug("Adding point favorite for user {}", userId);

        FavoritesEntity entity = mapper.toEntity(favorite, userId);

        // Get geocoding data to populate city and country
        try {
            Point point = GeoUtils.createPoint(favorite.getLon(), favorite.getLat());
            FormattableGeocodingResult geocodingResult = geocodingService.getLocationName(point);
            UserLocationNormalizationService.NormalizedLocation normalized =
                    userLocationNormalizationService.normalizeForUser(userId, geocodingResult.getCity(), geocodingResult.getCountry());
            entity.setCity(normalized.city());
            entity.setCountry(normalized.country());

            log.debug("Populated geocoding data for favorite");
        } catch (Exception e) {
            log.warn("Failed to get geocoding data for favorite", e);
            // Continue without geocoding data - city and country will be null
        }

        repository.persist(entity);
        repository.flush();

        log.info("Successfully added point favorite for user {}", userId);
        return created(userId, entity);
    }

    @Transactional
    public FavoriteChange addFavorite(UUID userId, AddAreaToFavoritesDto favorite) {
        validateAreaFavorite(favorite);
        validatePeriod(favorite.getValidFrom(), favorite.getValidUntil());

        log.debug("Adding area favorite for user {}", userId);

        FavoritesEntity entity = mapper.toEntity(favorite, userId);

        // Get geocoding data using the center point of the area
        try {
            Point centerPoint = entity.getGeometry().getInteriorPoint();

            FormattableGeocodingResult geocodingResult = geocodingService.getLocationName(centerPoint);
            UserLocationNormalizationService.NormalizedLocation normalized =
                    userLocationNormalizationService.normalizeForUser(userId, geocodingResult.getCity(), geocodingResult.getCountry());
            entity.setCity(normalized.city());
            entity.setCountry(normalized.country());

            log.debug("Populated geocoding data for area favorite");
        } catch (Exception e) {
            log.warn("Failed to get geocoding data for area favorite: {}", e.getMessage());
            // Continue without geocoding data - city and country will be null
        }

        repository.persist(entity);
        repository.flush();

        log.info("Successfully added area favorite {} for user {}", favorite.getName(), userId);
        return created(userId, entity);
    }

    /**
     * A new favorite starts a history of its own and changes the timeline from when it starts to apply.
     */
    private FavoriteChange created(UUID userId, FavoritesEntity entity) {
        Instant rebuildFrom = entity.getValidFrom() != null
                ? entity.getValidFrom() : StreamingTimelineGenerationService.DEFAULT_START_DATE;
        rebuildRequestRepository.request(userId, rebuildFrom);
        return new FavoriteChange(rebuildFrom, Set.of(entity.getHistoryId()), entity.getId());
    }

    /**
     * Applies the batch atomically: additions, edits, history changes in their order, then deletions. Every history
     * the batch changes is locked once and checked against the revision the client saw; the periods are checked as
     * the batch leaves them, and the timeline is rebuilt from the earliest date any change affects.
     */
    @Transactional
    public FavoriteChange applyBulkChanges(UUID userId, BulkApplyFavoritesDto request) {
        if (request.getPoints().isEmpty() && request.getAreas().isEmpty() && request.getUpdates().isEmpty()
                && request.getOperations().isEmpty() && request.getDeleteIds().isEmpty()) {
            throw new IllegalArgumentException("No favorite changes provided");
        }
        var ids = new HashSet<Long>();
        for (var update : request.getUpdates()) {
            var changes = update.getChanges();
            long boundsCount = Stream.of(changes.getNorthEastLat(), changes.getNorthEastLon(),
                    changes.getSouthWestLat(), changes.getSouthWestLon()).filter(Objects::nonNull).count();
            if (boundsCount != 0 && boundsCount != 4) {
                throw new IllegalArgumentException("All four area bounds must be provided together");
            }
            if (!ids.add(update.getFavoriteId())) {
                throw new IllegalArgumentException("Duplicate favorite change");
            }
        }
        for (Long id : request.getDeleteIds()) {
            if (!ids.add(id)) {
                throw new IllegalArgumentException("Duplicate or conflicting favorite change");
            }
        }

        // Every favorite the batch changes, and the histories they belong to, locked once at the client's revision
        Map<Long, FavoritesEntity> targets = new HashMap<>();
        List<Long> targetIds = new ArrayList<>(ids);
        for (var operation : request.getOperations()) {
            if (operation.getType() == BulkApplyFavoritesDto.OperationType.UNDO_CHANGE && ids.contains(operation.getFavoriteId())) {
                throw new IllegalArgumentException("An update and removal cannot target the same favorite");
            }
            targetIds.add(operation.getFavoriteId());
        }
        for (Long id : targetIds) {
            if (!targets.containsKey(id)) {
                FavoritesEntity target = repository.findById(id);
                // A batch names what it changes: a favorite it cannot find is a bad batch, not a missing resource
                if (target == null) throw new IllegalArgumentException("Favorite not found");
                if (!target.getUser().getId().equals(userId)) {
                    throw new SecurityException("Not authorized to change this favorite");
                }
                targets.put(id, target);
            }
        }
        Map<UUID, Long> expected = new HashMap<>();
        for (FavoritesEntity target : targets.values()) {
            expected.put(target.getHistoryId(), request.getHistoryRevisions().get(target.getHistoryId()));
        }
        for (var operation : request.getOperations()) {
            if (expected.get(targets.get(operation.getFavoriteId()).getHistoryId()) == null) {
                throw new IllegalArgumentException("History operations require the revision of every affected history");
            }
            if (!operation.isBothBoundsGiven()) {
                throw new IllegalArgumentException("PERIOD requires both validFrom and validUntil");
            }
        }
        historyService.lockVersions(userId, expected, targets.values(), null);

        FavoriteChange change = new FavoriteChange(null, expected.keySet(), null);
        for (var point : request.getPoints()) change = change.and(addFavorite(userId, point));
        for (var area : request.getAreas()) change = change.and(addFavorite(userId, area));
        for (var update : request.getUpdates()) {
            change = change.and(applyEdit(userId, targets.get(update.getFavoriteId()), update.getChanges()));
        }
        Set<Long> removed = new HashSet<>();
        for (int index = 0; index < request.getOperations().size(); index++) {
            var operation = request.getOperations().get(index);
            try {
                change = change.and(applyOperation(userId, operation, targets, removed));
            } catch (GeoPulseException exception) {
                Map<String, Object> parameters = new HashMap<>(exception.parameters());
                parameters.put("operationIndex", index);
                throw new GeoPulseException(exception.code(), "Change " + (index + 1) + ": " + exception.detail(),
                        parameters, exception);
            } catch (IllegalArgumentException exception) {
                throw new GeoPulseException(ApiErrorCode.INVALID_FAVORITE, exception.getMessage(),
                        Map.of("operationIndex", index), exception);
            }
        }
        for (Long id : request.getDeleteIds()) {
            if (removed.contains(id)) {
                throw new IllegalArgumentException("Duplicate or conflicting favorite change");
            }
            change = change.and(historyService.applyDelete(userId, targets.get(id)));
        }
        try {
            return historyService.finish(userId, change);
        } catch (GeoPulseException exception) {
            Map<String, Object> parameters = new HashMap<>(exception.parameters());
            for (int index = request.getOperations().size() - 1; index >= 0; index--) {
                Long id = request.getOperations().get(index).getFavoriteId();
                if (id.equals(parameters.get("favoriteId")) || id.equals(parameters.get("otherFavoriteId"))) {
                    parameters.put("operationIndex", index);
                    break;
                }
            }
            throw new GeoPulseException(exception.code(), exception.detail(), parameters, exception);
        }
    }

    private FavoriteChange applyOperation(UUID userId, BulkApplyFavoritesDto.Operation operation,
                                          Map<Long, FavoritesEntity> targets, Set<Long> removed) {
        if (removed.contains(operation.getFavoriteId())) {
            throw new GeoPulseException(ApiErrorCode.FAVORITE_NOT_FOUND, "An earlier change removed this favorite");
        }
        FavoritesEntity version = targets.get(operation.getFavoriteId());
        Instant at = operation.getAt();
        return switch (operation.getType()) {
            case PERIOD -> historyService.applyPeriod(userId, version, operation.getValidFrom(), operation.getValidUntil());
            case SPLIT -> {
                validateName(operation.getName());
                yield historyService.applySplit(userId, version, new SplitFavoriteDto(required(at), operation.getName(),
                        operation.getCity(), operation.getCountry(), operation.getLatitude(), operation.getLongitude(),
                        operation.getGeometry(), null));
            }
            case RESUME -> historyService.applyResume(userId, version, required(at));
            case UNDO_CHANGE -> {
                removed.add(version.getId());
                yield historyService.applyUndoChange(userId, version);
            }

        };
    }

    private static Instant required(Instant at) {
        if (at == null) {
            throw new IllegalArgumentException("The change needs a date");
        }
        return at;
    }

    @Transactional
    public BulkAddFavoritesResult bulkAddFavorites(UUID userId, BulkAddFavoritesDto bulkDto) {
        log.info("Starting bulk add favorites for user {}: {} points, {} areas",
                userId, bulkDto.getPoints().size(), bulkDto.getAreas().size());

        List<Long> createdFavoriteIds = new java.util.ArrayList<>();
        Map<Integer, String> failures = new java.util.HashMap<>();
        int index = 0;
        int totalRequested = bulkDto.getPoints().size() + bulkDto.getAreas().size();
        Instant rebuildFrom = null;

        // Process points
        for (AddPointToFavoritesDto pointDto : bulkDto.getPoints()) {
            try {
                validatePointFavorite(pointDto);
                validatePeriod(pointDto.getValidFrom(), pointDto.getValidUntil());

                FavoritesEntity entity = mapper.toEntity(pointDto, userId);

                // Get geocoding data to populate city and country
                try {
                    Point point = GeoUtils.createPoint(pointDto.getLon(), pointDto.getLat());
                    FormattableGeocodingResult geocodingResult = geocodingService.getLocationName(point);
                    UserLocationNormalizationService.NormalizedLocation normalized =
                            userLocationNormalizationService.normalizeForUser(userId, geocodingResult.getCity(), geocodingResult.getCountry());
                    entity.setCity(normalized.city());
                    entity.setCountry(normalized.country());
                } catch (Exception e) {
                    log.warn("Failed to get geocoding data for point favorite in bulk operation", e);
                    // Continue without geocoding data
                }

                repository.persist(entity);
                rebuildFrom = FavoriteChange.earliest(rebuildFrom, startOf(entity));

                createdFavoriteIds.add(entity.getId());
                log.debug("Successfully added point favorite ID {} in bulk operation", entity.getId());

            } catch (Exception e) {
                log.warn("Failed to add point favorite at index {}: {}", index, e.getMessage());
                failures.put(index, e.getMessage());
            }
            index++;
        }

        // Process areas
        for (AddAreaToFavoritesDto areaDto : bulkDto.getAreas()) {
            try {
                validateAreaFavorite(areaDto);
                validatePeriod(areaDto.getValidFrom(), areaDto.getValidUntil());

                FavoritesEntity entity = mapper.toEntity(areaDto, userId);

                // Get geocoding data using the center point of the area
                try {
                    Point centerPoint = entity.getGeometry().getInteriorPoint();

                    FormattableGeocodingResult geocodingResult = geocodingService.getLocationName(centerPoint);
                    UserLocationNormalizationService.NormalizedLocation normalized =
                            userLocationNormalizationService.normalizeForUser(userId, geocodingResult.getCity(), geocodingResult.getCountry());
                    entity.setCity(normalized.city());
                    entity.setCountry(normalized.country());
                } catch (Exception e) {
                    log.warn("Failed to get geocoding data for area favorite '{}': {}",
                            areaDto.getName(), e.getMessage());
                    // Continue without geocoding data
                }

                repository.persist(entity);
                rebuildFrom = FavoriteChange.earliest(rebuildFrom, startOf(entity));

                createdFavoriteIds.add(entity.getId());
                log.debug("Successfully added area favorite '{}' (ID: {}) in bulk operation",
                        areaDto.getName(), entity.getId());

            } catch (Exception e) {
                log.warn("Failed to add area favorite at index {}: {}", index, e.getMessage());
                failures.put(index, e.getMessage());
            }
            index++;
        }

        int successCount = createdFavoriteIds.size();
        int failedCount = failures.size();
        if (successCount > 0) {
            rebuildRequestRepository.request(userId, rebuildFrom);
        }

        log.info("Bulk add favorites completed for user {}: {} successful, {} failed out of {} total",
                userId, successCount, failedCount, totalRequested);

        return BulkAddFavoritesResult.builder()
                .totalRequested(totalRequested)
                .successCount(successCount)
                .failedCount(failedCount)
                .createdFavoriteIds(createdFavoriteIds)
                .failures(failures)
                .rebuildFrom(successCount > 0 ? rebuildFrom : null)
                .build();
    }

    /** When a new favorite starts to change the timeline: when it starts to apply. */
    private static Instant startOf(FavoritesEntity favorite) {
        return favorite.getValidFrom() != null
                ? favorite.getValidFrom() : StreamingTimelineGenerationService.DEFAULT_START_DATE;
    }

    /** The favorite that names the point now. */
    public FavoriteLocationsDto findByPoint(UUID userId, Point point) {
        return findByPoint(userId, point, Instant.now());
    }

    /** The favorite valid at {@code at} that names the point, or null if none does. */
    public FavoriteLocationsDto findByPoint(UUID userId, Point point, Instant at) {
        int maxDistanceFromPoint = getFavoritePointMatchingDistanceMeters(userId);
        Optional<FavoritesEntity> favorite = repository.findByPoint(
                userId,
                point,
                at,
                maxDistanceFromPoint,
                maxDistanceFromArea
        );
        if (favorite.isEmpty()) {
            return null;
        }
        List<FavoritesEntity> favorites = List.of(favorite.get());
        return mapper.toFavoriteLocationDto(favorites);
    }

    /**
     * Batch find favorites by multiple points with spatial matching, each among the favorites valid at its instant.
     * Uses true batch processing to avoid N+1 query problem.
     *
     * @param userId   User ID for favorite location lookup
     * @param points   Points to search for
     * @param instants When each point was visited, in the same order
     * @return the favorite of each point in the order of {@code points}, as a single-entry FavoriteLocationsDto; null
     * where none matches
     */
    public List<FavoriteLocationsDto> findByPointsBatch(UUID userId, List<Point> points, List<Instant> instants) {
        int maxDistanceFromPoint = getFavoritePointMatchingDistanceMeters(userId);

        // Stays at one coordinate share their favorite while the same favorites apply: each coordinate is matched once
        // per period between two of the user's favorite dates, so once in all when no favorite has dates.
        long[] bounds = repository.periodBoundsMicros(userId);
        Map<CoordinateInPeriod, Integer> lookupOf = new HashMap<>();
        List<Point> lookupPoints = new ArrayList<>();
        List<Instant> lookupInstants = new ArrayList<>();
        int[] lookups = new int[points.size()];
        for (int i = 0; i < points.size(); i++) {
            Point point = points.get(i);
            Instant at = instants.get(i);
            CoordinateInPeriod key = new CoordinateInPeriod(point.getX(), point.getY(), period(bounds, at));
            Integer lookup = lookupOf.get(key);
            if (lookup == null) {
                lookup = lookupPoints.size();
                lookupOf.put(key, lookup);
                lookupPoints.add(point);
                lookupInstants.add(at);
            }
            lookups[i] = lookup;
        }
        List<FavoritesEntity> entities = repository.findByPointsBatch(
                userId,
                lookupPoints,
                lookupInstants,
                maxDistanceFromPoint,
                maxDistanceFromArea
        );

        // Convert each entity to a single-entry DTO once (same format as findByPoint)
        Map<Long, FavoriteLocationsDto> dtos = new HashMap<>();
        List<FavoriteLocationsDto> results = new ArrayList<>(points.size());
        for (int lookup : lookups) {
            FavoritesEntity entity = entities.get(lookup);
            results.add(entity == null ? null
                    : dtos.computeIfAbsent(entity.getId(), id -> mapper.toFavoriteLocationDto(List.of(entity))));
        }
        return results;
    }

    private record CoordinateInPeriod(double longitude, double latitude, int period) {
    }

    /** Which period between the bounds the instant falls in: how many bounds are at or before it. */
    private static int period(long[] bounds, Instant at) {
        int index = Arrays.binarySearch(bounds, ChronoUnit.MICROS.between(Instant.EPOCH, at));
        return index >= 0 ? index + 1 : -index - 1;
    }

    /**
     * Favorite point matching radius is tied to the user's stay detection radius.
     * This keeps favorite matching behavior consistent with timeline stay detection.
     */
    public int getFavoritePointMatchingDistanceMeters(UUID userId) {
        Integer staypointRadiusMeters = timelineConfigurationProvider
                .getConfigurationForUser(userId)
                .getStaypointRadiusMeters();

        if (staypointRadiusMeters == null || staypointRadiusMeters <= 0) {
            log.warn("Invalid staypoint radius for user {} (value={}), using fallback {}m",
                    userId, staypointRadiusMeters, DEFAULT_STAYPOINT_RADIUS_METERS);
            return DEFAULT_STAYPOINT_RADIUS_METERS;
        }

        return staypointRadiusMeters;
    }

    /**
     * Renames one version of a favorite, keeping its city, country and location: every stay named after this version
     * gets the new name, whenever it was.
     */
    @Transactional
    public FavoriteChange renameFavorite(UUID userId, long favoriteId, String newName, Long expectedRevision) {
        FavoritesEntity favorite = historyService.lockedVersion(userId, favoriteId, expectedRevision);
        EditFavoriteDto dto = new EditFavoriteDto();
        dto.setName(newName);
        dto.setCity(favorite.getCity());
        dto.setCountry(favorite.getCountry());
        dto.setExpectedRevision(expectedRevision);
        return historyService.finish(userId, applyEdit(userId, favorite, dto));
    }

    @Transactional
    public BulkUpdateFavoritesResult bulkUpdateFavorites(UUID userId, BulkUpdateFavoritesDto bulkDto) {
        log.info("Starting bulk update favorites for user {}: {} favorites, updateCity={}, updateCountry={}",
                userId, bulkDto.getFavoriteIds().size(), bulkDto.getUpdateCity(), bulkDto.getUpdateCountry());

        Map<Long, String> failures = new java.util.HashMap<>();
        int successCount = 0;
        List<FavoritesEntity> targets = repository.findByIdsAndUserId(bulkDto.getFavoriteIds(), userId);
        lockVersions(userId, targets);
        Set<UUID> changedHistories = new HashSet<>();

        for (Long favoriteId : bulkDto.getFavoriteIds()) {
            try {
                FavoritesEntity favoritesEntity = repository.findById(favoriteId);
                if (favoritesEntity == null) {
                    failures.put(favoriteId, "Favorite not found");
                    continue;
                }

                if (!favoritesEntity.getUser().getId().equals(userId)) {
                    failures.put(favoriteId, "Not authorized to edit this favorite");
                    continue;
                }

                // Update only the selected fields
                if (Boolean.TRUE.equals(bulkDto.getUpdateCity())) {
                    favoritesEntity.setCity(bulkDto.getCity().trim());
                }
                if (Boolean.TRUE.equals(bulkDto.getUpdateCountry())) {
                    favoritesEntity.setCountry(bulkDto.getCountry().trim());
                }

                repository.persistAndFlush(favoritesEntity);
                changedHistories.add(favoritesEntity.getHistoryId());
                successCount++;

                log.debug("Successfully updated favorite {} for user {}", favoriteId, userId);

            } catch (Exception e) {
                log.warn("Failed to update favorite {} in bulk operation: {}", favoriteId, e.getMessage());
                failures.put(favoriteId, e.getMessage());
            }
        }

        historyService.finish(userId, changedHistories, null, null);
        int failedCount = failures.size();
        log.info("Bulk update favorites completed for user {}: {} successful, {} failed out of {} total",
                userId, successCount, failedCount, bulkDto.getFavoriteIds().size());

        return BulkUpdateFavoritesResult.builder()
                .totalRequested(bulkDto.getFavoriteIds().size())
                .successCount(successCount)
                .failedCount(failedCount)
                .failures(failures)
                .build();
    }

    public DistinctValuesDto getDistinctValues(UUID userId) {
        List<FavoritesEntity> favorites = repository.findByUserId(userId);

        List<String> cities = favorites.stream()
                .map(FavoritesEntity::getCity)
                .filter(city -> city != null && !city.trim().isEmpty())
                .distinct()
                .sorted()
                .collect(Collectors.toList());

        List<String> countries = favorites.stream()
                .map(FavoritesEntity::getCountry)
                .filter(country -> country != null && !country.trim().isEmpty())
                .distinct()
                .sorted()
                .collect(Collectors.toList());

        return DistinctValuesDto.builder()
                .cities(cities)
                .countries(countries)
                .build();
    }

    /**
     * Changes one version of a favorite: name, city, country, a point's position or an area's shape. Its period is
     * not changed here (see {@link FavoriteHistoryService}). A new name is written to the stays directly; a new
     * location changes which stays the version names, so the timeline from when the version applies is rebuilt.
     */
    @Transactional
    public FavoriteChange updateFavorite(UUID userId, long favoriteId, EditFavoriteDto dto) {
        validateName(dto.getName());

        log.debug("User {} attempting to update favorite {}: name='{}', city='{}', country='{}'",
                userId, favoriteId, dto.getName(), dto.getCity(), dto.getCountry());

        FavoritesEntity favoritesEntity = historyService.lockedVersion(userId, favoriteId, dto.getExpectedRevision());
        return historyService.finish(userId, applyEdit(userId, favoritesEntity, dto));
    }

    /** Applies an edit to a version whose history the caller has locked; see {@link #updateFavorite}. */
    FavoriteChange applyEdit(UUID userId, FavoritesEntity favoritesEntity, EditFavoriteDto dto) {
        validateName(dto.getName());
        long favoriteId = favoritesEntity.getId();
        boolean locationChanged = false;

        // Update basic fields
        String oldName = favoritesEntity.getName();
        favoritesEntity.setName(dto.getName());
        favoritesEntity.setCity(dto.getCity());
        favoritesEntity.setCountry(dto.getCountry());

        boolean hasBounds = dto.getNorthEastLat() != null || dto.getNorthEastLon() != null
                || dto.getSouthWestLat() != null || dto.getSouthWestLon() != null;
        if (dto.getGeometry() != null || hasBounds) {
            if (favoritesEntity.getType() != FavoriteLocationType.AREA) {
                throw new IllegalArgumentException("Can only update geometry for area favorites");
            }
            Polygon polygon = AreaGeometry.resolve(dto.getGeometry(), dto.getNorthEastLat(), dto.getNorthEastLon(),
                    dto.getSouthWestLat(), dto.getSouthWestLon());
            locationChanged = !favoritesEntity.getGeometry().equalsTopo(polygon);
            if (!favoritesEntity.getGeometry().equalsExact(polygon)) {
                favoritesEntity.setGeometry(polygon);
            }
        }
        if (dto.getLatitude() != null || dto.getLongitude() != null) {
            if (favoritesEntity.getType() != FavoriteLocationType.POINT
                    || dto.getLatitude() == null || dto.getLongitude() == null) {
                throw new IllegalArgumentException("Only a point favorite takes a position, with both coordinates");
            }
            Point position = GeoUtils.createPoint(dto.getLongitude(), dto.getLatitude());
            locationChanged |= !favoritesEntity.getGeometry().equalsExact(position);
            favoritesEntity.setGeometry(position);
        }

        repository.persistAndFlush(favoritesEntity);

        // Fire event for timeline system (only if name changed)
        if (!oldName.equals(dto.getName())) {
            favoriteRenamedEvent.fire(FavoriteRenamedEvent.builder()
                    .favoriteId(favoriteId)
                    .userId(userId)
                    .oldName(oldName)
                    .newName(dto.getName())
                    .favoriteType(favoritesEntity.getType())
                    .geometry(favoritesEntity.getGeometry())
                    .build());
        }

        log.info("User {} successfully updated favorite {}: name='{}', city='{}', country='{}', locationChanged={}",
                userId, favoriteId, dto.getName(), dto.getCity(), dto.getCountry(), locationChanged);

        // The location only matters for the stays that start while the version applies
        return new FavoriteChange(locationChanged ? startOf(favoritesEntity) : null,
                Set.of(favoritesEntity.getHistoryId()), favoriteId);
    }

    /** Deletes a version of a favorite; see {@link FavoriteHistoryService#delete}. */
    @Transactional
    public FavoriteChange deleteFavorite(UUID userId, long id) {
        return historyService.delete(userId, id, null);
    }

    /**
     * Schedules the timeline regeneration a committed change recorded, and describes the outcome. Not transactional:
     * call it after the change commits.
     */
    public FavoriteMutationResult afterCommit(UUID userId, FavoriteChange change) {
        UUID jobId = null;
        boolean queued = false;
        if (change.rebuildFrom() != null) {
            var regeneration = asyncTimelineGenerationService.requestRegeneration(userId, change.rebuildFrom());
            jobId = regeneration.jobId();
            queued = regeneration.queued();
            log.info("Timeline regeneration from {} for user {}: job {}{}", change.rebuildFrom(), userId, jobId,
                    queued ? " (queued)" : "");
        }
        return new FavoriteMutationResult(jobId, change.rebuildFrom(), queued, change.favoriteId(),
                historyService.histories(userId, change.historyIds()));
    }

    // Reconciliation methods

    /**
     * Start async bulk reconciliation job and return job ID immediately.
     *
     * @param currentUserId Current user ID
     * @param request       Reconciliation request
     * @return Job ID for progress tracking
     */
    public UUID reconcileWithProviderAsync(UUID currentUserId, FavoriteReconcileRequest request) {
        List<Long> idsToReconcile = determineIdsToReconcile(currentUserId, request);

        // Create job
        UUID jobId = reconciliationProgressService.createJob(
                currentUserId, request.getProviderName(), idsToReconcile.size());

        log.info("Starting async favorite reconciliation job {} for user {} ({} items)",
                jobId, currentUserId, idsToReconcile.size());

        // Run reconciliation asynchronously using ManagedExecutor
        CompletableFuture.runAsync(() -> {
            try {
                processFavoriteReconciliationJob(jobId, currentUserId, request.getProviderName(), idsToReconcile);
            } catch (Exception e) {
                log.error("Failed to process favorite reconciliation job {}", jobId, e);
                reconciliationProgressService.failJob(jobId, e.getMessage());
            }
        }, managedExecutor);

        return jobId;
    }

    /**
     * Process reconciliation job with progress tracking.
     * This method runs in a separate thread and updates progress after each item. Each favorite has a transaction of its
     * own, so one that fails does not undo the others.
     *
     * @param jobId       Job ID
     * @param userId      User ID
     * @param provider    the provider to ask
     * @param favoriteIds List of favorite IDs to reconcile
     */
    @ActivateRequestContext
    void processFavoriteReconciliationJob(UUID jobId, UUID userId, String provider, List<Long> favoriteIds) {
        int successCount = 0;
        int failedCount = 0;

        log.info("Processing favorite reconciliation job {} with {} items", jobId, favoriteIds.size());

        for (int i = 0; i < favoriteIds.size(); i++) {
            Long favoriteId = favoriteIds.get(i);

            try {
                QuarkusTransaction.requiringNew().run(() -> reconcileSingleFavorite(userId, provider, favoriteId));
                successCount++;
            } catch (Exception e) {
                failedCount++;
                log.warn("Failed to reconcile favorite {} in job {}: {}", favoriteId, jobId, e.getMessage());
            }

            // Update progress after each item
            reconciliationProgressService.updateProgress(jobId, i + 1, successCount, failedCount);
        }

        // Mark complete
        reconciliationProgressService.completeJob(jobId);
        log.info("Favorite reconciliation job {} completed: {} success, {} failed",
                jobId, successCount, failedCount);
    }

    /**
     * Reconcile a single favorite with reverse geocoding.
     * Updates ONLY city and country - all other fields unchanged.
     *
     * @param userId     User ID
     * @param favoriteId Favorite ID to reconcile
     */
    void reconcileSingleFavorite(UUID userId, String provider, Long favoriteId) {
        FavoritesEntity favorite = repository.findById(favoriteId);
        if (favorite == null) {
            throw new IllegalArgumentException("Favorite not found: " + favoriteId);
        }

        // Security check
        if (!favorite.getUser().getId().equals(userId)) {
            throw new SecurityException("Cannot reconcile another user's favorite");
        }

        lockVersions(userId, List.of(favorite));
        try {
            Point point;
            if (favorite.getType() == FavoriteLocationType.POINT) {
                // For points, use the point coordinates directly
                Point geomPoint = (Point) favorite.getGeometry();
                point = GeoUtils.createPoint(geomPoint.getX(), geomPoint.getY());
            } else {
                // For areas, use the center point
                Polygon polygon = (Polygon) favorite.getGeometry();
                Coordinate centroid = polygon.getInteriorPoint().getCoordinate();
                point = GeoUtils.createPoint(centroid.x, centroid.y);
            }

            // Fetch fresh geocoding data. When the provider does not answer, the favorite keeps what it has.
            FormattableGeocodingResult geocodingResult = geocodingService.getLocationNameFrom(provider, point);
            UserLocationNormalizationService.NormalizedLocation normalized =
                    userLocationNormalizationService.normalizeForUser(userId, geocodingResult.getCity(), geocodingResult.getCountry());

            // Update ONLY city and country
            favorite.setCity(normalized.city());
            favorite.setCountry(normalized.country());
            repository.persistAndFlush(favorite);
            historyService.finish(userId, Set.of(favorite.getHistoryId()), null, favoriteId);

            log.debug("Reconciled favorite {}: city='{}', country='{}'",
                    favoriteId, normalized.city(), normalized.country());

        } catch (Exception e) {
            log.error("Failed to reconcile favorite {}: {}", favoriteId, e.getMessage(), e);
            throw new IllegalStateException("Reconciliation failed: " + e.getMessage(), e);
        }
    }

    /**
     * Determine which IDs to reconcile based on request.
     *
     * @param userId  User ID
     * @param request Reconciliation request
     * @return List of favorite IDs to reconcile
     */
    private List<Long> determineIdsToReconcile(UUID userId, FavoriteReconcileRequest request) {
        if (Boolean.TRUE.equals(request.getReconcileAll())) {
            // Get all favorites for user with filters
            List<FavoritesEntity> favorites = repository.findByUserId(userId);

            return favorites.stream()
                    .filter(f -> {
                        // Filter by type if specified
                        if (request.getFilterByType() != null && f.getType() != request.getFilterByType()) {
                            return false;
                        }
                        // Filter by search text if specified
                        if (request.getFilterBySearchText() != null && !request.getFilterBySearchText().trim().isEmpty()) {
                            String searchLower = request.getFilterBySearchText().toLowerCase(Locale.ROOT);
                            return f.getName().toLowerCase(Locale.ROOT).contains(searchLower) ||
                                    (f.getCity() != null && f.getCity().toLowerCase(Locale.ROOT).contains(searchLower)) ||
                                    (f.getCountry() != null && f.getCountry().toLowerCase(Locale.ROOT).contains(searchLower));
                        }
                        return true;
                    })
                    .map(FavoritesEntity::getId)
                    .collect(Collectors.toList());
        } else {
            // Reconcile only specified IDs
            return request.getFavoriteIds();
        }
    }

    @Transactional
    public BulkDomainApplyResult applyNormalizationRulesToFavorites(UUID userId) {
        int processed = 0;
        int updated = 0;
        int failed = 0;

        List<FavoritesEntity> favorites = repository.findByUserId(userId);
        lockVersions(userId, favorites);
        Set<UUID> changedHistories = new HashSet<>();
        for (FavoritesEntity favorite : favorites) {
            processed++;
            try {
                UserLocationNormalizationService.NormalizedLocation normalized =
                        userLocationNormalizationService.normalizeForUser(userId, favorite.getCity(), favorite.getCountry());
                if (normalized.changed()) {
                    favorite.setCity(normalized.city());
                    favorite.setCountry(normalized.country());
                    repository.persist(favorite);
                    changedHistories.add(favorite.getHistoryId());
                    updated++;
                }
            } catch (Exception e) {
                failed++;
                log.warn("Failed to normalize favorite {} for user {}: {}", favorite.getId(), userId, e.getMessage());
            }
        }

        historyService.finish(userId, changedHistories, null, null);
        return new BulkDomainApplyResult(processed, updated, failed);
    }

    @Transactional
    public BulkDomainApplyResult applyNormalizationRuleToFavorites(UUID userId, NormalizationRuleDto rule) {
        int processed = 0;
        int updated = 0;
        int failed = 0;

        List<FavoritesEntity> favorites = repository.findByUserId(userId);
        lockVersions(userId, favorites);
        Set<UUID> changedHistories = new HashSet<>();
        for (FavoritesEntity favorite : favorites) {
            processed++;
            try {
                UserLocationNormalizationService.NormalizedLocation normalized =
                        userLocationNormalizationService.applySingleRule(rule, favorite.getCity(), favorite.getCountry());
                if (normalized.changed()) {
                    favorite.setCity(normalized.city());
                    favorite.setCountry(normalized.country());
                    repository.persist(favorite);
                    changedHistories.add(favorite.getHistoryId());
                    updated++;
                }
            } catch (Exception e) {
                failed++;
                log.warn("Failed to apply normalization rule {} to favorite {} for user {}: {}",
                        rule.getId(), favorite.getId(), userId, e.getMessage());
            }
        }

        historyService.finish(userId, changedHistories, null, null);
        return new BulkDomainApplyResult(processed, updated, failed);
    }

    private void lockVersions(UUID userId, List<FavoritesEntity> versions) {
        historyService.lockVersions(userId, Map.of(), versions, null);
    }

    public record BulkDomainApplyResult(int processed, int updated, int failed) {
    }

    // Validation methods
    private void validatePointFavorite(AddPointToFavoritesDto favorite) {
        if (favorite == null) {
            throw new IllegalArgumentException("Favorite data cannot be null");
        }

        validateName(favorite.getName());
        validateCoordinate("latitude", favorite.getLat(), -90.0, 90.0);
        validateCoordinate("longitude", favorite.getLon(), -180.0, 180.0);
    }

    private void validateAreaFavorite(AddAreaToFavoritesDto favorite) {
        if (favorite == null) {
            throw new IllegalArgumentException("Favorite data cannot be null");
        }

        validateName(favorite.getName());

        AreaGeometry.resolve(favorite.getGeometry(), favorite.getNorthEastLat(), favorite.getNorthEastLon(),
                favorite.getSouthWestLat(), favorite.getSouthWestLon());
    }

    private static void validatePeriod(Instant from, Instant until) {
        if (from != null && until != null && !from.isBefore(until)) {
            throw new IllegalArgumentException("A favorite must start to apply before it stops");
        }
    }

    private void validateName(String name) {
        if (name == null || name.trim().isEmpty()) {
            throw new IllegalArgumentException("Favorite name cannot be empty");
        }

        if (name.length() > 100) {
            throw new IllegalArgumentException("Favorite name cannot exceed 100 characters");
        }
    }

    private void validateCoordinate(String coordinateName, double value, double min, double max) {
        if (Double.isNaN(value) || Double.isInfinite(value)) {
            throw new IllegalArgumentException(coordinateName + " must be a valid number");
        }

        if (value < min || value > max) {
            throw new IllegalArgumentException(coordinateName + " must be between " + min + " and " + max);
        }
    }
}
