package org.github.tess1o.geopulse.gps.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.gps.integrations.colota.model.ColotaLocationMessage;
import org.github.tess1o.geopulse.gps.integrations.dawarich.model.point.DawarichLocation;
import org.github.tess1o.geopulse.gps.integrations.dawarich.model.point.DawarichPayload;
import org.github.tess1o.geopulse.gps.integrations.homeassistant.model.HomeAssistantGpsData;
import org.github.tess1o.geopulse.gps.integrations.traccar.model.TraccarPositionData;
import org.github.tess1o.geopulse.geocoding.service.LocationTimezoneService;
import org.github.tess1o.geopulse.geofencing.service.GeofenceEvaluationService;
import org.github.tess1o.geopulse.gps.mapper.GpsPointMapper;
import org.github.tess1o.geopulse.gps.model.*;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.gps.service.filter.GpsDataFilteringService;
import org.github.tess1o.geopulse.gpssource.model.GpsSourceConfigEntity;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.github.tess1o.geopulse.shared.api.PageResponse;
import org.github.tess1o.geopulse.gps.integrations.overland.model.OverlandLocationMessage;
import org.github.tess1o.geopulse.gps.integrations.owntracks.model.OwnTracksLocationMessage;
import org.github.tess1o.geopulse.shared.service.TimestampUtils;
import org.github.tess1o.geopulse.shared.service.LocationPointResolver;
import org.github.tess1o.geopulse.shared.service.LocationResolutionResult;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.streaming.config.TimelineConfig;
import org.github.tess1o.geopulse.streaming.service.trips.GpsPointEnvironmentService;
import org.github.tess1o.geopulse.streaming.util.TimelineGpsAccuracyFilter;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineRebuildRequestRepository;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import org.eclipse.microprofile.config.inject.ConfigProperty;

import java.time.*;
import java.util.ArrayList;
import java.util.Collection;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.function.Function;
import java.util.stream.Collectors;
import java.util.UUID;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.GPS_POINT_ACCESS_DENIED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.GPS_POINT_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_GPS_POINT_EDIT;

@ApplicationScoped
@Slf4j
public class GpsPointService {

    /**
     * Outcome counts of one ingest request, plus the latest skipped point's reason and the GPS time of the
     * newest stored point (both feed the per-source ingest status).
     */
    public record GpsIngestSummary(int accepted, int saved, int duplicate, int filtered,
                                   GpsIngestRejection lastRejection, Instant newestSavedTimestamp) {
        public GpsIngestSummary(int accepted, int saved, int duplicate, int filtered) {
            this(accepted, saved, duplicate, filtered, null, null);
        }

        public static GpsIngestSummary of(GpsIngestOutcome outcome) {
            return of(outcome, null, null);
        }

        static GpsIngestSummary of(GpsIngestOutcome outcome, GpsIngestRejection rejection, Instant savedTimestamp) {
            return new GpsIngestSummary(1, outcome == GpsIngestOutcome.SAVED ? 1 : 0,
                    outcome == GpsIngestOutcome.DUPLICATE ? 1 : 0,
                    outcome == GpsIngestOutcome.FILTERED ? 1 : 0,
                    rejection, savedTimestamp);
        }

        static GpsIngestSummary invalid(int count) {
            return count <= 0
                    ? new GpsIngestSummary(0, 0, 0, 0)
                    : new GpsIngestSummary(count, 0, 0, count,
                            GpsIngestRejection.of(GpsIngestRejectionCode.INVALID_PAYLOAD), null);
        }

        public GpsIngestSummary plus(GpsIngestSummary other) {
            if (other == null) return this;
            Instant newest = newestSavedTimestamp;
            if (other.newestSavedTimestamp != null && (newest == null || other.newestSavedTimestamp.isAfter(newest))) {
                newest = other.newestSavedTimestamp;
            }
            return new GpsIngestSummary(accepted + other.accepted, saved + other.saved,
                    duplicate + other.duplicate, filtered + other.filtered,
                    other.lastRejection != null ? other.lastRejection : lastRejection, newest);
        }

        public void logCompletion(GpsSourceType source, long startedNanos) {
            log.info("GPS ingestion completed: source={}, accepted={}, saved={}, duplicate={}, filtered={}, durationMs={}",
                    source, accepted, saved, duplicate, filtered,
                    (System.nanoTime() - startedNanos) / 1_000_000);
        }
    }

    public enum GpsIngestOutcome { SAVED, DUPLICATE, FILTERED }

    private record PersistResult(GpsIngestOutcome outcome, GpsPointEntity point, GpsIngestRejection rejection) {
        GpsIngestSummary toSummary() {
            return GpsIngestSummary.of(outcome, rejection, point != null ? point.getTimestamp() : null);
        }
    }

    /** Upper bound for one Home Assistant batch request. */
    public static final int HOME_ASSISTANT_BATCH_MAX_POINTS = 1000;
    private final GpsPointMapper gpsPointMapper;
    private final GpsPointRepository gpsPointRepository;
    private final GpsPointDuplicateDetectionService duplicateDetectionService;
    private final EntityManager em;
    private final TimelineRebuildRequestRepository rebuildRequestRepository;
    private final GpsDataFilteringService filteringService;
    private final GpsTelemetryRenderingService telemetryRenderingService;
    private final GeofenceEvaluationService geofenceEvaluationService;
    private final TimelineConfigurationProvider timelineConfigurationProvider;
    private final GpsPointEnvironmentService gpsPointEnvironmentService;

    @Inject
    LocationPointResolver locationPointResolver;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    @Inject
    LocationTimezoneService locationTimezoneService;

    @ConfigProperty(name = "geopulse.gps.duplicate-detection.location-time-threshold-minutes", defaultValue = "2")
    int globalDuplicateDetectionThresholdMinutes;

    @Inject
    public GpsPointService(GpsPointMapper gpsPointMapper, GpsPointRepository gpsPointRepository,
                           GpsPointDuplicateDetectionService duplicateDetectionService, EntityManager em,
                           GpsDataFilteringService filteringService,
                           GpsTelemetryRenderingService telemetryRenderingService,
                           GeofenceEvaluationService geofenceEvaluationService,
                           TimelineConfigurationProvider timelineConfigurationProvider,
                           GpsPointEnvironmentService gpsPointEnvironmentService,
                           TimelineRebuildRequestRepository rebuildRequestRepository) {
        this.gpsPointMapper = gpsPointMapper;
        this.gpsPointRepository = gpsPointRepository;
        this.duplicateDetectionService = duplicateDetectionService;
        this.em = em;
        this.filteringService = filteringService;
        this.telemetryRenderingService = telemetryRenderingService;
        this.geofenceEvaluationService = geofenceEvaluationService;
        this.timelineConfigurationProvider = timelineConfigurationProvider;
        this.gpsPointEnvironmentService = gpsPointEnvironmentService;
        this.rebuildRequestRepository = rebuildRequestRepository;
    }

    /**
     * Common logic for filtering and persisting a GPS point entity.
     * This method should be called after entity mapping.
     *
     * @param entity The mapped GPS point entity to filter and persist
     * @param config The GPS source configuration containing filter settings
     * @return saved point if persisted, otherwise empty when rejected by filters or duplicate detection
     */
    private PersistResult filterAndPersistGpsPoint(GpsPointEntity entity, GpsSourceConfigEntity config) {
        GpsSourceType sourceType = entity.getSourceType();
        long stageStart = metricsStart();
        var filterResult = filteringService.filter(entity, config);
        recordGpsStage(stageStart, sourceType, "filter", filterResult.isRejected() ? "filtered" : "success");
        if (filterResult.isRejected()) {
            // Already logged in filtering service
            countGpsPoint(sourceType, "filtered");
            return new PersistResult(GpsIngestOutcome.FILTERED, null, filterResult.getRejection());
        }

        // Check for existing point with the same unique key
        stageStart = metricsStart();
        Optional<GpsPointEntity> existingPoint = gpsPointRepository.findByUniqueKey(
                entity.getUser().getId(),
                entity.getTimestamp(),
                entity.getCoordinates()
        );
        recordGpsStage(stageStart, sourceType, "exact_duplicate_lookup", existingPoint.isPresent() ? "duplicate" : "success");

        if (existingPoint.isPresent()) {
            // It's a duplicate, reject it
            countGpsPoint(sourceType, "duplicate");
            return new PersistResult(GpsIngestOutcome.DUPLICATE, null,
                    GpsIngestRejection.of(GpsIngestRejectionCode.DUPLICATE));
        } else {
            // Persist the new entity
            stageStart = metricsStart();
            gpsPointRepository.persist(entity);
            // The real-time job only rebuilds timelines that asked for it; this point is new data.
            rebuildRequestRepository.request(entity.getUser().getId(), entity.getTimestamp());
            recordGpsStage(stageStart, sourceType, "persist", "success");
            stageStart = metricsStart();
            geofenceEvaluationService.handlePersistedPoint(entity);
            recordGpsStage(stageStart, sourceType, "geofence", "success");
            countGpsPoint(sourceType, "saved");
            return new PersistResult(GpsIngestOutcome.SAVED, entity, null);
        }
    }

    private GpsIngestSummary finishSingle(PersistResult result, UUID userId) {
        if (result.point() != null) {
            enrichSavedGpsPointsIfBoatReady(userId, List.of(result.point()));
        }
        return result.toSummary();
    }

    /**
     * Counts a point skipped before mapping: a duplicate, or (for {@code FILTERED}) a payload that is missing
     * required data.
     */
    private GpsIngestSummary countAndSummarize(GpsSourceType sourceType, GpsIngestOutcome outcome) {
        return countAndReject(sourceType, outcome).toSummary();
    }

    private PersistResult countAndReject(GpsSourceType sourceType, GpsIngestOutcome outcome) {
        countGpsPoint(sourceType, outcome == GpsIngestOutcome.DUPLICATE ? "duplicate" : "filtered");
        GpsIngestRejectionCode code = outcome == GpsIngestOutcome.DUPLICATE
                ? GpsIngestRejectionCode.DUPLICATE
                : GpsIngestRejectionCode.INVALID_PAYLOAD;
        return new PersistResult(outcome, null, GpsIngestRejection.of(code));
    }

    private void enrichSavedGpsPointsIfBoatReady(UUID userId, Collection<GpsPointEntity> savedPoints) {
        if (savedPoints == null || savedPoints.isEmpty() || timelineConfigurationProvider == null || gpsPointEnvironmentService == null) {
            return;
        }

        try {
            long stageStart = metricsStart();
            String datasetVersion = gpsPointEnvironmentService.getCurrentEnvironmentDatasetVersion();
            recordGpsStage(stageStart, null, "boat_dataset_version_lookup", datasetVersion == null ? "skipped" : "success");
            if (datasetVersion == null) {
                countBoatEnrichment("skipped");
                return;
            }

            if (!timelineConfigurationProvider.isBoatEnabledForUser(userId)) {
                countBoatEnrichment("skipped");
                return;
            }

            stageStart = metricsStart();
            em.flush();
            recordGpsStage(stageStart, null, "flush_before_boat_enrichment", "success");
            List<Long> savedPointIds = savedPoints.stream()
                    .map(GpsPointEntity::getId)
                    .filter(id -> id != null)
                    .toList();
            if (!savedPointIds.isEmpty()) {
                stageStart = metricsStart();
                gpsPointEnvironmentService.enrichPoints(userId, savedPointIds, datasetVersion);
                recordGpsStage(stageStart, null, "boat_enrichment", "success");
                countBoatEnrichment("success");
            }
        } catch (Exception e) {
            countBoatEnrichment("error");
            log.warn("Failed to enrich Boat water evidence for newly saved GPS points for user {}", userId, e);
        }
    }

    @Transactional
    public GpsIngestSummary saveOwnTracksGpsPoint(OwnTracksLocationMessage message, UUID userId, String deviceId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        Instant timestamp = Instant.ofEpochSecond(message.getTst());

        // Check for location-based duplicates first (before creating entity) if enabled
        if (config.isEnableDuplicateDetection()) {
            // Use per-source threshold if set, otherwise fall back to global config
            int threshold = config.getDuplicateDetectionThresholdMinutes() != null
                ? config.getDuplicateDetectionThresholdMinutes()
                : globalDuplicateDetectionThresholdMinutes;

            long stageStart = metricsStart();
            if (duplicateDetectionService.isLocationDuplicate(userId, message.getLat(), message.getLon(), timestamp, sourceType, threshold)) {
                recordGpsStage(stageStart, sourceType, "duplicate_detection", "duplicate");
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
            recordGpsStage(stageStart, sourceType, "duplicate_detection", "success");
        }

        // Map message to entity (mapper handles unit conversions)
        UserEntity user = em.getReference(UserEntity.class, userId);
        GpsPointEntity entity = gpsPointMapper.toEntity(message, user, deviceId, sourceType);

        return finishSingle(filterAndPersistGpsPoint(entity, config), userId);
    }

    @Transactional
    public GpsIngestSummary saveOverlandGpsPoint(OverlandLocationMessage message, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        if (!isValidMessage(message)) {
            return countAndSummarize(sourceType, GpsIngestOutcome.FILTERED);
        }
        Instant timestamp = message.getProperties().getTimestamp();

        // Check for location-based duplicates if enabled, otherwise use exact timestamp check
        if (config.isEnableDuplicateDetection()) {
            // Use per-source threshold if set, otherwise fall back to global config
            int threshold = config.getDuplicateDetectionThresholdMinutes() != null
                ? config.getDuplicateDetectionThresholdMinutes()
                : globalDuplicateDetectionThresholdMinutes;

            double lon = message.getGeometry().getCoordinates()[0];
            double lat = message.getGeometry().getCoordinates()[1];

            if (duplicateDetectionService.isLocationDuplicate(userId, lat, lon, timestamp, sourceType, threshold)) {
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        } else {
            // Fallback to exact timestamp duplicate check
            if (duplicateDetectionService.isDuplicatePoint(userId, timestamp, sourceType)) {
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        }

        // Map message to entity (mapper handles m/s → km/h conversion)
        UserEntity user = em.getReference(UserEntity.class, userId);
        GpsPointEntity entity = gpsPointMapper.toEntity(message, user, sourceType);

        return finishSingle(filterAndPersistGpsPoint(entity, config), userId);
    }

    private boolean isValidMessage(OverlandLocationMessage message) {
        return message != null &&
                message.getProperties() != null &&
                message.getProperties().getTimestamp() != null &&
                message.getGeometry() != null &&
                message.getGeometry().getCoordinates() != null &&
                message.getType() != null;

    }

    @Transactional
    public GpsIngestSummary saveDarawichGpsPoints(DawarichPayload payload, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        UserEntity user = em.getReference(UserEntity.class, userId);

        // Pre-calculate threshold if duplicate detection is enabled
        Integer threshold = null;
        if (config.isEnableDuplicateDetection()) {
            threshold = config.getDuplicateDetectionThresholdMinutes() != null
                ? config.getDuplicateDetectionThresholdMinutes()
                : globalDuplicateDetectionThresholdMinutes;
        }

        List<GpsPointEntity> savedPoints = new ArrayList<>();
        GpsIngestSummary summary = new GpsIngestSummary(0, 0, 0, 0);
        for (DawarichLocation location : payload.getLocations()) {
            Instant timestamp = location.getProperties().getTimestamp();
            double lon = location.getGeometry().getCoordinates().get(0);
            double lat = location.getGeometry().getCoordinates().get(1);

            // Check for location-based duplicates if enabled, otherwise use exact timestamp check
            if (config.isEnableDuplicateDetection()) {
                if (duplicateDetectionService.isLocationDuplicate(userId, lat, lon, timestamp, sourceType, threshold)) {
                    summary = summary.plus(countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE));
                    continue;
                }
            } else {
                // Fallback to exact timestamp duplicate check
                if (duplicateDetectionService.isDuplicatePoint(userId, timestamp, sourceType)) {
                    summary = summary.plus(countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE));
                    continue;
                }
            }

            // Avoid negative velocity - use 0 to say it's a stationary value
            if (location.getProperties().getSpeed() != null && location.getProperties().getSpeed() < 0) {
                location.getProperties().setSpeed(0.0);
            }

            // Map message to entity (mapper handles m/s → km/h conversion)
            GpsPointEntity entity = gpsPointMapper.toEntity(location, user, sourceType);

            PersistResult result = filterAndPersistGpsPoint(entity, config);
            summary = summary.plus(result.toSummary());
            if (result.point() != null) savedPoints.add(result.point());
        }
        enrichSavedGpsPointsIfBoatReady(userId, savedPoints);
        return summary;
    }

    @Transactional
    public GpsIngestSummary saveHomeAssitantGpsPoint(HomeAssistantGpsData data, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        return finishSingle(saveHomeAssistantGpsPointInternal(data, userId, sourceType, config), userId);
    }

    /**
     * Stores a batch of Home Assistant locations, e.g. points queued while GeoPulse was unreachable.
     * Points without a timestamp are skipped because "now" would misplace a queued point.
     */
    @Transactional
    public GpsIngestSummary saveHomeAssistantGpsPoints(List<HomeAssistantGpsData> data, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        if (data == null || data.isEmpty()) {
            return new GpsIngestSummary(0, 0, 0, 0);
        }

        List<HomeAssistantGpsData> validPoints = data.stream()
                .filter(point -> point != null && point.getTimestamp() != null)
                .sorted(Comparator.comparing(HomeAssistantGpsData::getTimestamp))
                .toList();
        int missingTimestampCount = data.size() - validPoints.size();
        for (int i = 0; i < missingTimestampCount; i++) countGpsPoint(sourceType, "filtered");

        List<GpsPointEntity> savedPoints = new ArrayList<>();
        GpsIngestSummary summary = GpsIngestSummary.invalid(missingTimestampCount);
        for (HomeAssistantGpsData point : validPoints) {
            PersistResult result = saveHomeAssistantGpsPointInternal(point, userId, sourceType, config);
            summary = summary.plus(result.toSummary());
            if (result.point() != null) savedPoints.add(result.point());
        }
        enrichSavedGpsPointsIfBoatReady(userId, savedPoints);
        return summary;
    }

    private PersistResult saveHomeAssistantGpsPointInternal(HomeAssistantGpsData data, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        if (data == null || data.getLocation() == null
                || data.getLocation().getLatitude() == null || data.getLocation().getLongitude() == null) {
            log.warn("Skipping Home Assistant payload for user {}: missing latitude/longitude", userId);
            return countAndReject(sourceType, GpsIngestOutcome.FILTERED);
        }
        if (data.getTimestamp() == null) {
            data.setTimestamp(Instant.now());
        }
        Instant timestamp = data.getTimestamp();

        // Check for location-based duplicates if enabled, otherwise use exact timestamp check
        if (config.isEnableDuplicateDetection()) {
            // Use per-source threshold if set, otherwise fall back to global config
            int threshold = config.getDuplicateDetectionThresholdMinutes() != null
                ? config.getDuplicateDetectionThresholdMinutes()
                : globalDuplicateDetectionThresholdMinutes;

            double lat = data.getLocation().getLatitude();
            double lon = data.getLocation().getLongitude();

            if (duplicateDetectionService.isLocationDuplicate(userId, lat, lon, timestamp, sourceType, threshold)) {
                return countAndReject(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        } else {
            // Fallback to exact timestamp duplicate check
            if (duplicateDetectionService.isDuplicatePoint(userId, timestamp, sourceType)) {
                return countAndReject(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        }

        // Map message to entity (mapper handles m/s → km/h conversion)
        UserEntity user = em.getReference(UserEntity.class, userId);
        GpsPointEntity entity = gpsPointMapper.toEntity(data, user, sourceType);

        return filterAndPersistGpsPoint(entity, config);
    }

    @Transactional
    public GpsIngestSummary saveColotaGpsPoint(ColotaLocationMessage message, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        Instant timestamp = Instant.ofEpochSecond(message.getTst());

        // Check for location-based duplicates if enabled, otherwise use exact timestamp check
        if (config.isEnableDuplicateDetection()) {
            int threshold = config.getDuplicateDetectionThresholdMinutes() != null
                ? config.getDuplicateDetectionThresholdMinutes()
                : globalDuplicateDetectionThresholdMinutes;

            if (duplicateDetectionService.isLocationDuplicate(userId, message.getLat(), message.getLon(), timestamp, sourceType, threshold)) {
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        } else {
            if (duplicateDetectionService.isDuplicatePoint(userId, timestamp, sourceType)) {
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        }

        // Map message to entity (mapper handles m/s -> km/h conversion)
        UserEntity user = em.getReference(UserEntity.class, userId);
        GpsPointEntity entity = gpsPointMapper.toEntity(message, user, sourceType);

        return finishSingle(filterAndPersistGpsPoint(entity, config), userId);
    }

    @Transactional
    public GpsIngestSummary saveTraccarGpsPoint(TraccarPositionData data, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        if (data == null || data.getPosition() == null) {
            log.warn("Skipping Traccar payload for user {}: missing position", userId);
            return countAndSummarize(sourceType, GpsIngestOutcome.FILTERED);
        }

        var position = data.getPosition();
        if (position.getLatitude() == null || position.getLongitude() == null) {
            log.warn("Skipping Traccar payload for user {}: missing latitude/longitude", userId);
            return countAndSummarize(sourceType, GpsIngestOutcome.FILTERED);
        }

        Instant timestamp = position.resolveTimestamp();
        if (timestamp == null) {
            log.warn("Skipping Traccar payload for user {}: missing timestamp", userId);
            return countAndSummarize(sourceType, GpsIngestOutcome.FILTERED);
        }

        double lat = position.getLatitude();
        double lon = position.getLongitude();

        if (config.isEnableDuplicateDetection()) {
            int threshold = config.getDuplicateDetectionThresholdMinutes() != null
                    ? config.getDuplicateDetectionThresholdMinutes()
                    : globalDuplicateDetectionThresholdMinutes;

            if (duplicateDetectionService.isLocationDuplicate(userId, lat, lon, timestamp, sourceType, threshold)) {
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        } else {
            if (duplicateDetectionService.isDuplicatePoint(userId, timestamp, sourceType)) {
                return countAndSummarize(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        }

        UserEntity user = em.getReference(UserEntity.class, userId);
        GpsPointEntity entity = gpsPointMapper.toEntity(data, user, sourceType);
        return finishSingle(filterAndPersistGpsPoint(entity, config), userId);
    }

    @Transactional
    public GpsIngestSummary saveMobileAppGpsPoints(List<GpsPointDTO> data, String deviceId, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        if (data == null || data.isEmpty()) {
            return new GpsIngestSummary(0, 0, 0, 0);
        }

        List<GpsPointEntity> savedPoints = new ArrayList<>();
        List<GpsPointDTO> validPoints = data.stream()
                .filter(point -> point.getTimestamp() != null)
                .sorted(Comparator.comparing(GpsPointDTO::getTimestamp))
                .toList();
        int missingTimestampCount = data.size() - validPoints.size();
        GpsIngestSummary summary = GpsIngestSummary.invalid(missingTimestampCount);
        for (int i = 0; i < missingTimestampCount; i++) countGpsPoint(sourceType, "filtered");
        for (GpsPointDTO point : validPoints) {
            PersistResult result = saveMobileAppGpsPointInternal(point, deviceId, userId, sourceType, config);
            summary = summary.plus(result.toSummary());
            if (result.point() != null) savedPoints.add(result.point());
        }
        enrichSavedGpsPointsIfBoatReady(userId, savedPoints);
        return summary;
    }

    @Transactional
    public void saveMobileAppGpsPoint(GpsPointDTO data, String deviceId, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        finishSingle(saveMobileAppGpsPointInternal(data, deviceId, userId, sourceType, config), userId);
    }

    private PersistResult saveMobileAppGpsPointInternal(GpsPointDTO data, String deviceId, UUID userId, GpsSourceType sourceType, GpsSourceConfigEntity config) {
        Instant timestamp = data.getTimestamp();

        double lat = data.getCoordinates().getLat();
        double lon = data.getCoordinates().getLng();

        if (config.isEnableDuplicateDetection()) {
            int threshold = config.getDuplicateDetectionThresholdMinutes() != null
                    ? config.getDuplicateDetectionThresholdMinutes()
                    : globalDuplicateDetectionThresholdMinutes;

            if (duplicateDetectionService.isLocationDuplicate(userId, lat, lon, timestamp, sourceType, threshold)) {
                return countAndReject(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        } else {
            if (duplicateDetectionService.isDuplicatePoint(userId, timestamp, sourceType)) {
                return countAndReject(sourceType, GpsIngestOutcome.DUPLICATE);
            }
        }

        UserEntity user = em.getReference(UserEntity.class, userId);
        GpsPointEntity entity = gpsPointMapper.toEntity(data, deviceId, user, sourceType);
        return filterAndPersistGpsPoint(entity, config);
    }

    /**
     * Get a GPS point path for a user within a specified time period.
     * This method retrieves individual GPS points and constructs a path from them.
     *
     * @param userId    The ID of the user
     * @param startTime The start of the time period
     * @param endTime   The end of the time period
     * @return A GpsPointPathDTO containing the path points
     */
    public GpsPointPathDTO getGpsPointPath(UUID userId, Instant startTime, Instant endTime) {
        TimelineConfig config = timelineConfigurationProvider.getConfigurationForUser(userId);
        Double maxAccuracy = TimelineGpsAccuracyFilter.getActiveMaxAccuracyThreshold(config);
        var rows = gpsPointRepository.findPathRows(userId, startTime, endTime, maxAccuracy);
        List<GpsPointPathPointDTO> pathPoints = new java.util.ArrayList<>(rows.size());
        var telemetry = telemetryRenderingService.renderForPathRows(userId, rows);
        for (var row : rows) {
            var point = new GpsPointPathPointDTO(row.id(), row.longitude(), row.latitude(), row.timestamp(),
                    row.accuracy(), row.altitude(), row.velocity(), userId,
                    row.sourceType() == null ? null : row.sourceType().name());
            var rendered = telemetry.get(row.id());
            if (rendered != null) {
                point.setTelemetryGpsData(rendered.gpsData());
                point.setTelemetryCurrentPopup(rendered.currentPopup());
            }
            pathPoints.add(point);
        }

        return new GpsPointPathDTO(userId, pathPoints);
    }

    public RawGpsPointMapResponseDTO getRawGpsMapPoints(UUID userId, Instant startTime, Instant endTime, int limit) {
        TimelineConfig config = timelineConfigurationProvider.getConfigurationForUser(userId);
        Double maxAccuracy = TimelineGpsAccuracyFilter.getActiveMaxAccuracyThreshold(config);
        long totalCount = gpsPointRepository.countEligibleByUserIdAndTimePeriod(userId, startTime, endTime, maxAccuracy);
        List<RawGpsPointMapPointDTO> points = gpsPointRepository.findRawMapPoints(userId, startTime, endTime, limit, maxAccuracy);

        return RawGpsPointMapResponseDTO.builder()
                .points(points)
                .totalCount(totalCount)
                .returnedCount(points.size())
                .limit(limit)
                .limited(totalCount > points.size())
                .build();
    }

    public RawGpsPointLocationDTO resolveRawGpsPointLocation(UUID userId, Long pointId) {
        return resolveRawGpsPointLocation(userId, pointId, false);
    }

    public RawGpsPointLocationDTO resolveRawGpsPointLocation(UUID userId, Long pointId,
                                                             boolean includeLocationTimezones) {
        Optional<GpsPointEntity> optionalPoint = gpsPointRepository.findByIdOptional(pointId);
        if (optionalPoint.isEmpty()) {
            throw new GeoPulseException(GPS_POINT_NOT_FOUND, "GPS point not found");
        }

        GpsPointEntity gpsPoint = optionalPoint.get();
        if (!gpsPoint.getUser().getId().equals(userId)) {
            throw new GeoPulseException(GPS_POINT_ACCESS_DENIED, "Access denied");
        }

        if (gpsPoint.getCoordinates() == null) {
            throw new GeoPulseException(GPS_POINT_NOT_FOUND, "GPS point has no coordinates");
        }

        LocationResolutionResult result = locationPointResolver.resolveLocationWithReferences(userId, gpsPoint.getCoordinates());
        String sourceType = result.getFavoriteId() != null
                ? "favorite"
                : result.getGeocodingId() != null ? "geocoding" : "unknown";

        return RawGpsPointLocationDTO.builder()
                .locationName(result.getLocationName())
                .sourceType(sourceType)
                .favoriteId(result.getFavoriteId())
                .geocodingId(result.getGeocodingId())
                .anchorLatitude(result.getAnchorLatitude())
                .anchorLongitude(result.getAnchorLongitude())
                .locationTimezone(includeLocationTimezones
                        ? locationTimezoneService.resolve(gpsPoint.getCoordinates().getY(),
                                gpsPoint.getCoordinates().getX(), "gps_point_location")
                        : null)
                .build();
    }

    /**
     * Get summary statistics for GPS points for a user.
     *
     * @param userId The ID of the user
     * @return Summary statistics
     */
    public GpsPointSummaryDTO getGpsPointSummary(UUID userId) {
        return getGpsPointSummary(userId, ZoneId.of("UTC"));
    }

    /**
     * Get summary statistics for GPS points for a user with timezone support.
     *
     * @param userId       The ID of the user
     * @param userTimezone The user's timezone for calculating "today"
     * @return Summary statistics
     */
    public GpsPointSummaryDTO getGpsPointSummary(UUID userId, ZoneId userTimezone) {
        // Calculate "today" in the user's timezone, not UTC
        ZonedDateTime nowInUserTz = ZonedDateTime.now(userTimezone);
        ZonedDateTime todayStartInUserTz = nowInUserTz.toLocalDate().atStartOfDay(userTimezone);
        ZonedDateTime todayEndInUserTz = todayStartInUserTz.plusDays(1);

        // Convert to UTC for database query (since timestamps are stored in UTC)
        Instant todayStart = todayStartInUserTz.toInstant();
        Instant todayEnd = todayEndInUserTz.toInstant();

        // Get all summary data in a single optimized query
        Object[] summaryData = gpsPointRepository.getGpsPointSummaryData(userId, todayStart, todayEnd);


        long totalPoints = ((Number) summaryData[0]).longValue();
        long pointsToday = ((Number) summaryData[1]).longValue();
        Instant firstTimestamp = TimestampUtils.getInstantSafe(summaryData[2]);
        Instant lastTimestamp = TimestampUtils.getInstantSafe(summaryData[3]);

        return new GpsPointSummaryDTO(totalPoints, pointsToday, firstTimestamp, lastTimestamp, null);
    }

    /**
     * Update a GPS point for a user.
     * This method allows updating location (latitude/longitude), speed, and accuracy.
     * Timeline regeneration is not run here; see {@link #updateGpsPoints}.
     *
     * @param pointId The ID of the GPS point to update
     * @param dto     The update data
     * @param userId  The ID of the user (for security check)
     * @return Updated point, earliest affected timestamp, and whether coordinates moved
     */
    @Transactional
    public GpsPointUpdateResult updateGpsPoint(Long pointId, EditGpsPointDto dto, UUID userId) {
        return updateGpsPoints(List.of(new GpsPointEditItem(pointId, dto)), userId);
    }

    /**
     * Apply several GPS point corrections in one transaction.
     * <p>
     * Commits a timeline rebuild request from the earliest edited point instead of regenerating the timeline
     * synchronously; the caller schedules the background job (same contract as {@link #deleteGpsPoints}).
     *
     * @param edits  The corrections, one per point
     * @param userId The ID of the user (for security check)
     * @return Updated points, earliest affected timestamp, and whether any coordinates moved
     */
    @Transactional
    public GpsPointUpdateResult updateGpsPoints(List<GpsPointEditItem> edits, UUID userId) {
        log.info("Updating {} GPS points for user {}", edits.size(), userId);

        List<Long> pointIds = edits.stream().map(GpsPointEditItem::getId).toList();
        Set<Long> uniqueIds = Set.copyOf(pointIds);
        if (uniqueIds.size() != pointIds.size()) {
            throw new GeoPulseException(INVALID_GPS_POINT_EDIT, "Each GPS point can be edited only once per request");
        }

        Map<Long, GpsPointEntity> pointsById = gpsPointRepository.list("id in ?1", pointIds).stream()
                .collect(Collectors.toMap(GpsPointEntity::getId, Function.identity()));
        if (pointsById.size() != pointIds.size()) {
            throw new GeoPulseException(GPS_POINT_NOT_FOUND, "GPS point not found");
        }
        for (GpsPointEntity point : pointsById.values()) {
            if (!point.getUser().getId().equals(userId)) {
                throw new GeoPulseException(GPS_POINT_ACCESS_DENIED, "Access denied");
            }
        }

        boolean coordinatesChanged = false;
        Instant earliestTimestamp = null;
        List<GpsPointEntity> updatedPoints = new ArrayList<>(edits.size());
        for (GpsPointEditItem edit : edits) {
            GpsPointEntity gpsPoint = pointsById.get(edit.getId());
            double lat = edit.getCoordinates().getLat();
            double lng = edit.getCoordinates().getLng();
            if (gpsPoint.getCoordinates() == null
                    || gpsPoint.getCoordinates().getY() != lat
                    || gpsPoint.getCoordinates().getX() != lng) {
                coordinatesChanged = true;
            }

            gpsPoint.setCoordinates(GeoUtils.createPoint(lng, lat));
            gpsPoint.setVelocity(edit.getVelocity());
            gpsPoint.setAccuracy(edit.getAccuracy());
            gpsPointRepository.persist(gpsPoint);
            updatedPoints.add(gpsPoint);

            if (earliestTimestamp == null || gpsPoint.getTimestamp().isBefore(earliestTimestamp)) {
                earliestTimestamp = gpsPoint.getTimestamp();
            }
        }
        enrichSavedGpsPointsIfBoatReady(userId, updatedPoints);
        // Committed with the edit, so the timeline still catches up if the scheduled regeneration never runs.
        rebuildRequestRepository.request(userId, earliestTimestamp);

        List<GpsPointDTO> dtos = updatedPoints.stream().map(gpsPointMapper::toGpsPointDTO).toList();
        return new GpsPointUpdateResult(dtos, earliestTimestamp, coordinatesChanged);
    }

    /**
     * Delete a GPS point for a user.
     *
     * @param pointId The ID of the GPS point to delete
     * @param userId  The ID of the user (for security check)
     */
    @Transactional
    public GpsPointDeleteResult deleteGpsPoint(Long pointId, UUID userId) {
        log.info("Deleting GPS point {} for user {}", pointId, userId);

        // Find the GPS point and verify ownership
        Optional<GpsPointEntity> optionalPoint = gpsPointRepository.findByIdOptional(pointId);
        if (optionalPoint.isEmpty()) {
            throw new GeoPulseException(GPS_POINT_NOT_FOUND, "GPS point not found");
        }

        GpsPointEntity gpsPoint = optionalPoint.get();
        if (!gpsPoint.getUser().getId().equals(userId)) {
            throw new GeoPulseException(GPS_POINT_ACCESS_DENIED, "Access denied");
        }

        // Store timestamp for timeline recalculation
        Instant pointTimestamp = gpsPoint.getTimestamp();

        // Delete the GPS point
        gpsPointRepository.delete(gpsPoint);
        // Committed with the delete, so the timeline still catches up if the scheduled regeneration never runs.
        rebuildRequestRepository.request(userId, pointTimestamp);

        return new GpsPointDeleteResult(1, pointTimestamp);
    }

    /**
     * Delete multiple GPS points for a user.
     *
     * @param pointIds List of GPS point IDs to delete
     * @param userId   The ID of the user (for security check)
     * @return Number of points deleted
     */
    @Transactional
    public GpsPointDeleteResult deleteGpsPoints(List<Long> pointIds, UUID userId) {
        log.info("Deleting {} GPS points for user {}", pointIds.size(), userId);

        if (pointIds.isEmpty()) {
            return new GpsPointDeleteResult(0, null);
        }

        // Find all GPS points and verify ownership
        List<GpsPointEntity> gpsPoints = gpsPointRepository.list("id in ?1", pointIds);

        // Verify all points belong to the user
        for (GpsPointEntity point : gpsPoints) {
            if (!point.getUser().getId().equals(userId)) {
                throw new GeoPulseException(GPS_POINT_ACCESS_DENIED, "Access denied");
            }
        }

        // Find the earliest timestamp among all points to be deleted
        Instant earliestTimestamp = gpsPoints.stream()
                .map(GpsPointEntity::getTimestamp)
                .min(Instant::compareTo)
                .orElse(null);

        // Delete all points
        int deletedCount = 0;
        for (GpsPointEntity point : gpsPoints) {
            gpsPointRepository.delete(point);
            deletedCount++;
        }
        // Committed with the delete, so the timeline still catches up if the scheduled regeneration never runs.
        rebuildRequestRepository.request(userId, earliestTimestamp);

        log.info("Successfully deleted {} GPS points for user {}", deletedCount, userId);
        return new GpsPointDeleteResult(deletedCount, earliestTimestamp);
    }

    /**
     * Delete all GPS points of the user that came from one source, for example everything an Immich import added.
     */
    @Transactional
    public GpsPointDeleteResult deleteGpsPointsBySource(UUID userId, GpsSourceType sourceType) {
        Instant earliestTimestamp = em.createQuery("""
                        SELECT MIN(gp.timestamp) FROM GpsPointEntity gp
                        WHERE gp.user.id = :userId AND gp.sourceType = :sourceType
                        """, Instant.class)
                .setParameter("userId", userId)
                .setParameter("sourceType", sourceType)
                .getSingleResult();
        if (earliestTimestamp == null) {
            return new GpsPointDeleteResult(0, null);
        }

        int deletedCount = em.createQuery("DELETE FROM GpsPointEntity gp WHERE gp.user.id = :userId AND gp.sourceType = :sourceType")
                .setParameter("userId", userId)
                .setParameter("sourceType", sourceType)
                .executeUpdate();
        // Committed with the delete, so the timeline still catches up if the scheduled regeneration never runs.
        rebuildRequestRepository.request(userId, earliestTimestamp);

        log.info("Deleted {} {} GPS points for user {}", deletedCount, sourceType, userId);
        return new GpsPointDeleteResult(deletedCount, earliestTimestamp);
    }

    public Optional<GpsPointDTO> getLastKnownPosition(UUID userId) {
        return gpsPointRepository.findLatest(userId).map(point -> {
            GpsPointDTO dto = gpsPointMapper.toGpsPointDTO(point);
            applyTelemetryToGpsPoints(userId, List.of(point), List.of(dto));
            return dto;
        });
    }

    public GpsStatusDTO getGpsStatus(UUID userId) {
        Instant generatedAt = Instant.now();
        long stageStart = metricsStart();
        long totalGpsPoints = gpsPointRepository.countByUser(userId);
        recordGpsStatusStage(stageStart, "count", "success");

        long latestStageStart = metricsStart();
        return gpsPointRepository.findLatest(userId)
                .map(latestPoint -> {
                    recordGpsStatusStage(latestStageStart, "latest", "success");
                    Instant latestTimestamp = latestPoint.getTimestamp();
                    Long ageSeconds = latestTimestamp == null
                            ? null
                            : Duration.between(latestTimestamp, generatedAt).getSeconds();
                    Long ageMinutes = latestTimestamp == null
                            ? null
                            : Duration.between(latestTimestamp, generatedAt).toMinutes();

                    return new GpsStatusDTO(
                            generatedAt,
                            true,
                            latestTimestamp,
                            latestTimestamp == null ? null : latestTimestamp.getEpochSecond(),
                            ageSeconds,
                            ageMinutes,
                            latestPoint.getCreatedAt(),
                            latestPoint.getSourceType() == null ? null : latestPoint.getSourceType().name(),
                            latestPoint.getDeviceId(),
                            totalGpsPoints
                    );
                })
                .orElseGet(() -> {
                    recordGpsStatusStage(latestStageStart, "latest", "empty");
                    return new GpsStatusDTO(
                            generatedAt,
                            false,
                            null,
                            null,
                            null,
                            null,
                            null,
                            null,
                            null,
                            totalGpsPoints
                    );
                });
    }

    /**
     * Get paginated GPS points with filters.
     *
     * @param userId    The ID of the user
     * @param filters   Filter criteria
     * @param page      Page number (1-based)
     * @param limit     Number of items per page
     * @param sortBy    Field to sort by
     * @param sortOrder Sort order (asc or desc)
     * @return Paginated GPS points
     */
    public PageResponse<GpsPointDTO> getGpsPointsPageWithFilters(UUID userId, GpsPointFilterDTO filters,
                                                        int page, int limit, String sortBy, String sortOrder) {
        return getGpsPointsPageWithFilters(userId, filters, page, limit, sortBy, sortOrder, false);
    }

    public PageResponse<GpsPointDTO> getGpsPointsPageWithFilters(UUID userId, GpsPointFilterDTO filters,
                                                        int page, int limit, String sortBy, String sortOrder,
                                                        boolean includeLocationTimezones) {
        int pageIndex = page - 1; // Convert to 0-based for repository

        List<GpsPointEntity> points = gpsPointRepository.findByUserAndFilters(userId, filters,
                pageIndex, limit, sortBy, sortOrder);
        long total = gpsPointRepository.countByUserAndFilters(userId, filters);

        List<GpsPointDTO> pointDTOs = gpsPointMapper.toGpsPointDTOs(points);
        applyTelemetryToGpsPoints(userId, points, pointDTOs);
        if (includeLocationTimezones) {
            applyLocationTimezones(pointDTOs);
        }

        return new PageResponse<>(pointDTOs, page, limit, total, (int) ((total + limit - 1) / limit));
    }

    private void applyLocationTimezones(List<GpsPointDTO> pointDTOs) {
        List<GpsPointDTO> withCoordinates = pointDTOs.stream()
                .filter(point -> point != null && point.getCoordinates() != null)
                .toList();
        locationTimezoneService.assign(withCoordinates,
                point -> point.getCoordinates().getLat(),
                point -> point.getCoordinates().getLng(),
                GpsPointDTO::setLocationTimezone,
                "gps_points");
    }

    /**
     * Get summary statistics with optional filters.
     *
     * @param userId       The ID of the user
     * @param userTimezone The user's timezone for calculating "today"
     * @param filters      Optional filter criteria
     * @return Summary statistics
     */
    public GpsPointSummaryDTO getGpsPointSummaryWithFilters(UUID userId, ZoneId userTimezone, GpsPointFilterDTO filters) {
        // Calculate "today" in the user's timezone
        ZonedDateTime nowInUserTz = ZonedDateTime.now(userTimezone);
        ZonedDateTime todayStartInUserTz = nowInUserTz.toLocalDate().atStartOfDay(userTimezone);
        ZonedDateTime todayEndInUserTz = todayStartInUserTz.plusDays(1);

        Instant todayStart = todayStartInUserTz.toInstant();
        Instant todayEnd = todayEndInUserTz.toInstant();

        // Get total summary data (no filters)
        Object[] summaryData = gpsPointRepository.getGpsPointSummaryData(userId, todayStart, todayEnd);

        long totalPoints = ((Number) summaryData[0]).longValue();
        long pointsToday = ((Number) summaryData[1]).longValue();
        Instant firstTimestamp = TimestampUtils.getInstantSafe(summaryData[2]);
        Instant lastTimestamp = TimestampUtils.getInstantSafe(summaryData[3]);

        GpsPointSummaryDTO summary = new GpsPointSummaryDTO(totalPoints, pointsToday, firstTimestamp, lastTimestamp, null);

        // If filters are active, get filtered count
        if (filters != null && filters.hasFilters()) {
            long filteredPoints = gpsPointRepository.countByUserAndFilters(userId, filters);
            summary.setFilteredPoints(filteredPoints);
        }

        return summary;
    }

    /**
     * Delete ALL GPS points and timeline data for a user.
     * Uses native SQL for maximum efficiency with large datasets (millions of records).
     * Does not trigger timeline regeneration since everything is being deleted.
     *
     * @param userId The ID of the user whose data to delete
     */
    @Transactional
    public void deleteAllGpsData(UUID userId) {
        log.info("Deleting ALL GPS and timeline data for user {}", userId);

        // Delete timeline data first (before GPS points)
            em.createNativeQuery("DELETE FROM timeline_stays WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate();

        em.createNativeQuery("DELETE FROM timeline_trips WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate();

        em.createNativeQuery("DELETE FROM timeline_data_gaps WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate();

        em.createNativeQuery("DELETE FROM gps_points WHERE user_id = :userId")
                .setParameter("userId", userId)
                .executeUpdate();

        // Nothing is left to rebuild.
        rebuildRequestRepository.delete(userId);

        log.info("Successfully deleted all GPS and timeline data for user {}", userId);
    }

    private void applyTelemetryToGpsPoints(UUID userId, List<GpsPointEntity> sourcePoints, List<GpsPointDTO> targetDtos) {
        if (sourcePoints == null || sourcePoints.isEmpty() || targetDtos == null || targetDtos.isEmpty()) {
            return;
        }

        var telemetryByPointId = telemetryRenderingService.renderForPoints(userId, sourcePoints);
        if (telemetryByPointId.isEmpty()) {
            return;
        }

        for (GpsPointDTO dto : targetDtos) {
            GpsTelemetryRenderingService.RenderedTelemetry rendered = telemetryByPointId.get(dto.getId());
            if (rendered == null) {
                continue;
            }
            dto.setTelemetryGpsData(rendered.gpsData());
            dto.setTelemetryCurrentPopup(rendered.currentPopup());
        }
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordGpsStage(long startedAtNanos, GpsSourceType sourceType, String stage, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.gps.ingest.stage.duration", startedAtNanos,
                "component", "gps",
                "source", sourceType == null ? "UNKNOWN" : sourceType.name(),
                "stage", stage,
                "result", result);
    }

    private void recordGpsStatusStage(long startedAtNanos, String stage, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.gps.ingest.stage.duration", startedAtNanos,
                "component", "gps",
                "source", "STATUS",
                "stage", "status_" + stage,
                "result", result);
    }

    private void countGpsPoint(GpsSourceType sourceType, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.increment("geopulse.gps.ingest.points",
                "component", "gps",
                "source", sourceType == null ? "UNKNOWN" : sourceType.name(),
                "transport", "service",
                "result", result);
    }

    private void countBoatEnrichment(String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.increment("geopulse.gps.ingest.boat_enriched",
                "component", "gps",
                "source", "UNKNOWN",
                "result", result);
    }
}
