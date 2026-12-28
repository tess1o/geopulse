package org.github.tess1o.geopulse.immich.timelineimport;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichPreferences;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSearchResponse;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.Plan;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.model.ImportOptions;
import org.github.tess1o.geopulse.importdata.service.ImportJobService;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;

import java.time.DateTimeException;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.stream.Collectors;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.IMPORT_ACTIVE_JOB_CONFLICT;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.IMPORT_FAILED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_IMMICH_CONFIG;

/**
 * Builds timeline stays from the locations of the user's Immich photos: previews them and starts the import job that
 * adds them (see {@link ImmichPhotoStayPlanner} for how photos become stays).
 */
@ApplicationScoped
@Slf4j
public class ImmichTimelineImportService {

    public static final String IMPORT_FORMAT = "immich";
    private static final String SOURCE_NAME = "Immich photos";
    private static final long FETCH_TIMEOUT_MINUTES = 15;

    @Inject
    ImmichClient immichClient;

    @Inject
    UserRepository userRepository;

    @Inject
    GpsPointRepository gpsPointRepository;

    @Inject
    TimelineConfigurationProvider timelineConfigurationProvider;

    @Inject
    ImportJobService importJobService;

    public ImmichTimelineImportPreview preview(UUID userId, ImmichTimelineImportRequest request) {
        return ImmichTimelineImportPreview.from(plan(userId, request));
    }

    public ImportJob startImport(UUID userId, ImmichTimelineImportRequest request) {
        request.validate();
        immichPreferences(userId);
        if (importJobService.hasActiveImportJob(userId)) {
            throw new GeoPulseException(IMPORT_ACTIVE_JOB_CONFLICT,
                    "An import job is already in progress. Please wait for it to complete.");
        }

        ImportOptions options = new ImportOptions();
        options.setImportFormat(IMPORT_FORMAT);
        ImportJob job = ImportJob.fromService(userId, options, SOURCE_NAME);
        job.setImmichImportRequest(request);
        importJobService.registerJob(job);
        log.info("Created Immich photo import job {} for user {}", job.getJobId(), userId);
        return job;
    }

    /**
     * Reads the matching photos from Immich and plans their stays. Blocks while Immich answers.
     */
    public Plan plan(UUID userId, ImmichTimelineImportRequest request) {
        request.validate();
        ImmichPreferences prefs = immichPreferences(userId);
        UserEntity user = userRepository.findById(userId);
        ZoneId zone = userZone(user);

        ImmichSearchRequest.ImmichSearchRequestBuilder search = ImmichSearchRequest.builder()
                .type("IMAGE")
                .withExif(true);
        if (request.hasTimeRange()) {
            search.takenAfter(request.startTime().toString()).takenBefore(request.endTime().toString());
        }

        CompletableFuture<String> ownerFuture = immichClient.getCurrentUserId(prefs.getServerUrl(), prefs.getApiKey());
        // Immich keeps only assets in every album listed in one search, so ask for each album on its own
        List<CompletableFuture<ImmichSearchResponse>> searchFutures = request.albumIds().isEmpty()
                ? List.of(immichClient.searchAssetsAllPages(prefs.getServerUrl(), prefs.getApiKey(), search.build()))
                : request.albumIds().stream()
                .map(albumId -> immichClient.searchAssetsAllPages(prefs.getServerUrl(), prefs.getApiKey(),
                        search.albumIds(List.of(albumId)).build()))
                .toList();

        String ownerId;
        try {
            ownerId = await(ownerFuture);
        } catch (GeoPulseException e) {
            // Needed to leave out photos partners share; keys made for the photo map often lack this permission
            throw new GeoPulseException(IMPORT_FAILED, "GeoPulse could not identify your Immich user. Make sure "
                    + "the Immich API key has the user.read permission. " + e.getMessage(), e);
        }
        Map<String, ImmichAsset> assetsById = new LinkedHashMap<>();
        for (CompletableFuture<ImmichSearchResponse> searchFuture : searchFutures) {
            ImmichSearchResponse response = await(searchFuture);
            if (response.isTruncated()) {
                throw new GeoPulseException(IMPORT_FAILED,
                        "Immich returned more photos than GeoPulse reads at once. Choose a shorter period or some albums.");
            }
            if (response.getAssets() != null && response.getAssets().getItems() != null) {
                response.getAssets().getItems().forEach(asset -> assetsById.putIfAbsent(asset.getId(), asset));
            }
        }
        List<ImmichAsset> assets = List.copyOf(assetsById.values());

        Duration minStay = Duration.ofMinutes(
                timelineConfigurationProvider.getConfigurationForUser(userId).getStaypointMinDurationMinutes());
        Plan plan = ImmichPhotoStayPlanner.plan(assets, ownerId, zone,
                days -> findTrackedDays(userId, days, zone), minStay);
        log.info("Planned {} stays from {} of {} Immich photos for user {}",
                plan.stays().size(), plan.photosUsed(), plan.photosFound(), userId);
        return plan;
    }

    private Set<LocalDate> findTrackedDays(UUID userId, Set<LocalDate> days, ZoneId zone) {
        List<LocalDate> ordered = new ArrayList<>(days);
        List<Instant> starts = ordered.stream().map(day -> day.atStartOfDay(zone).toInstant()).toList();
        List<Instant> ends = ordered.stream().map(day -> day.plusDays(1).atStartOfDay(zone).toInstant()).toList();
        Set<Instant> trackedStarts = gpsPointRepository.findIntervalsWithPointsFromOtherSources(
                userId, starts, ends, GpsSourceType.IMMICH);
        return ordered.stream()
                .filter(day -> trackedStarts.contains(day.atStartOfDay(zone).toInstant()))
                .collect(Collectors.toSet());
    }

    private ImmichPreferences immichPreferences(UUID userId) {
        UserEntity user = userRepository.findById(userId);
        ImmichPreferences prefs = user == null ? null : user.getImmichPreferences();
        if (prefs == null || !Boolean.TRUE.equals(prefs.getEnabled())
                || prefs.getServerUrl() == null || prefs.getApiKey() == null) {
            throw new GeoPulseException(INVALID_IMMICH_CONFIG, "Connect Immich in your profile before importing photos");
        }
        return prefs;
    }

    private static ZoneId userZone(UserEntity user) {
        try {
            return user != null && user.getTimezone() != null ? ZoneId.of(user.getTimezone()) : ZoneOffset.UTC;
        } catch (DateTimeException e) {
            return ZoneOffset.UTC;
        }
    }

    private static <T> T await(CompletableFuture<T> future) {
        try {
            return future.get(FETCH_TIMEOUT_MINUTES, TimeUnit.MINUTES);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new GeoPulseException(IMPORT_FAILED, "Interrupted while reading photos from Immich", e);
        } catch (ExecutionException | TimeoutException e) {
            Throwable cause = e instanceof ExecutionException && e.getCause() != null ? e.getCause() : e;
            throw new GeoPulseException(IMPORT_FAILED, "Could not read photos from Immich: " + cause.getMessage(), e);
        }
    }
}
