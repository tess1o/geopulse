package org.github.tess1o.geopulse.immich.timelineimport;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusMock;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.gps.model.GpsPointDeleteResult;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.gps.service.GpsPointService;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichPreferences;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSearchResponse;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.service.ImportDataService;
import org.github.tess1o.geopulse.importdata.service.ImportJobService;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineDataGapEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineDataGapRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;

import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlannerTest.photo;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * Photos become stays through the real import job and timeline engine: a single photo is a stay, the time between
 * two photo stays is a data gap rather than a trip, days with tracked GPS data are left alone, and deleting the
 * IMMICH source removes only what the import added.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class ImmichTimelineImportIntegrationTest {

    private static final double PLACE_A_LAT = 50.4501;
    private static final double PLACE_A_LON = 30.5234;
    private static final double PLACE_B_LAT = 50.4700;
    private static final double PLACE_B_LON = 30.5600;

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    UserRepository userRepository;

    @Inject
    GpsPointRepository gpsPointRepository;

    @Inject
    GpsPointService gpsPointService;

    @Inject
    ImmichTimelineImportService immichTimelineImportService;

    @Inject
    ImportDataService importDataService;

    @Inject
    ImportJobService importJobService;

    @Inject
    TimelineStayRepository timelineStayRepository;

    @Inject
    TimelineTripRepository timelineTripRepository;

    @Inject
    TimelineDataGapRepository timelineDataGapRepository;

    private ImmichClient immichClient;
    private UUID userId;
    private ImportJob job;

    @BeforeEach
    void setUp() {
        GeocodingTestMocks.install();
        immichClient = mock(ImmichClient.class);
        QuarkusMock.installMockForType(immichClient, ImmichClient.class);

        userId = testUserFactory.createUser("immich-import").userId();
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = userRepository.findById(userId);
            user.setImmichPreferences(ImmichPreferences.builder()
                    .serverUrl("http://immich.test")
                    .apiKey("test-key")
                    .enabled(true)
                    .build());
        });
    }

    @AfterEach
    void tearDown() {
        if (job != null) {
            importJobService.deleteImportJob(job.getJobId(), userId);
        }
    }

    @Test
    void photosBecomeStaysWithGapsBetweenThemAndLeaveTrackedDaysAlone() throws Exception {
        // 3 June is tracked: an hour at place B, recorded every minute
        persistTrackedHour(Instant.parse("2015-06-03T08:00:00Z"));
        stubImmich(List.of(
                photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("b", "2015-06-01T11:00:00Z", PLACE_B_LAT, PLACE_B_LON),
                photo("c", "2015-06-03T12:00:00Z", PLACE_A_LAT, PLACE_A_LON)));
        ImmichTimelineImportRequest request = new ImmichTimelineImportRequest(List.of(), null, null);

        ImmichTimelineImportPreview preview = immichTimelineImportService.preview(userId, request);
        assertThat(preview.photosFound()).isEqualTo(3);
        assertThat(preview.stayCount()).isEqualTo(2);
        assertThat(preview.skipped().dayHasTracking()).isEqualTo(1);
        assertThat(preview.stays()).extracting(ImmichTimelineImportPreview.Stay::photoId).containsExactly("a", "b");

        job = immichTimelineImportService.startImport(userId, request);
        job.setDetectedDataTypes(importDataService.validateAndDetectDataTypes(job));
        importDataService.processImportData(job);

        Instant dayStart = Instant.parse("2015-06-01T00:00:00Z");
        Instant dayEnd = Instant.parse("2015-06-02T00:00:00Z");
        List<TimelineStayEntity> stays = timelineStayRepository.findByUserAndDateRange(userId, dayStart, dayEnd);
        assertThat(stays).extracting(TimelineStayEntity::getTimestamp).containsExactly(
                Instant.parse("2015-06-01T10:00:00Z"), Instant.parse("2015-06-01T11:00:00Z"));
        // A single photo is a stay of the minimum photo stay length
        assertThat(stays).extracting(TimelineStayEntity::getStayDuration).containsExactly(900L, 900L);

        List<TimelineTripEntity> trips = timelineTripRepository.findByUser(userId).stream()
                .filter(trip -> trip.getTimestamp().isBefore(dayEnd))
                .toList();
        assertThat(trips).as("no trip is drawn between photo stays").isEmpty();
        List<TimelineDataGapEntity> gaps = timelineDataGapRepository.findByUserId(userId);
        assertThat(gaps).anySatisfy(gap -> {
            assertThat(gap.getStartTime()).isEqualTo(Instant.parse("2015-06-01T10:15:00Z"));
            assertThat(gap.getEndTime()).isEqualTo(Instant.parse("2015-06-01T11:00:00Z"));
        });

        // The tracked day kept only its own points
        assertThat(countPoints(GpsSourceType.IMMICH)).isEqualTo(8);
        assertThat(countPoints(GpsSourceType.OWNTRACKS)).isEqualTo(61);

        GpsPointDeleteResult removed = gpsPointService.deleteGpsPointsBySource(userId, GpsSourceType.IMMICH);
        assertThat(removed.deletedCount()).isEqualTo(8);
        assertThat(removed.earliestAffectedTimestamp()).isEqualTo(Instant.parse("2015-06-01T10:00:00Z"));
        assertThat(countPoints(GpsSourceType.IMMICH)).isZero();
        assertThat(countPoints(GpsSourceType.OWNTRACKS)).isEqualTo(61);
    }

    @Test
    void reimportingAPeriodReplacesTheEarlierImmichPoints() throws Exception {
        stubImmich(List.of(photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON)));
        ImmichTimelineImportRequest request = new ImmichTimelineImportRequest(List.of(),
                Instant.parse("2015-06-01T00:00:00Z"), Instant.parse("2015-06-30T23:59:59Z"));
        runImport(request);
        assertThat(countPoints(GpsSourceType.IMMICH)).isEqualTo(4);

        // The photo's location was corrected in Immich
        stubImmich(List.of(photo("a", "2015-06-01T10:00:00Z", PLACE_B_LAT, PLACE_B_LON)));
        runImport(request);

        List<GpsPointEntity> points = gpsPointRepository.list("user.id = ?1 and sourceType = ?2",
                userId, GpsSourceType.IMMICH);
        assertThat(points).hasSize(4)
                .allSatisfy(point -> assertThat(point.getCoordinates().getY()).isEqualTo(PLACE_B_LAT));
    }

    private void runImport(ImmichTimelineImportRequest request) throws Exception {
        if (job != null) {
            importJobService.deleteImportJob(job.getJobId(), userId);
        }
        job = immichTimelineImportService.startImport(userId, request);
        job.setDetectedDataTypes(importDataService.validateAndDetectDataTypes(job));
        importDataService.processImportData(job);
    }

    private void stubImmich(List<ImmichAsset> assets) {
        ImmichSearchResponse response = new ImmichSearchResponse();
        ImmichSearchResponse.ImmichSearchAssets page = new ImmichSearchResponse.ImmichSearchAssets();
        page.setItems(new ArrayList<>(assets));
        page.setCount(assets.size());
        page.setTotal(assets.size());
        response.setAssets(page);
        when(immichClient.getCurrentUserId(anyString(), anyString()))
                .thenReturn(CompletableFuture.completedFuture("owner-1"));
        when(immichClient.searchAssetsAllPages(anyString(), anyString(), any(ImmichSearchRequest.class)))
                .thenReturn(CompletableFuture.completedFuture(response));
        when(immichClient.getAlbumAssetIds(anyString(), anyString(), anyString()))
                .thenReturn(CompletableFuture.completedFuture(Set.of()));
    }

    private void persistTrackedHour(Instant start) {
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = userRepository.findById(userId);
            for (int minute = 0; minute <= 60; minute++) {
                GpsPointEntity point = new GpsPointEntity();
                point.setUser(user);
                point.setTimestamp(start.plusSeconds(minute * 60L));
                point.setCoordinates(GeoUtils.createPoint(PLACE_B_LON, PLACE_B_LAT));
                point.setAccuracy(10.0);
                point.setSourceType(GpsSourceType.OWNTRACKS);
                point.setCreatedAt(Instant.now());
                gpsPointRepository.persist(point);
            }
        });
    }

    private long countPoints(GpsSourceType sourceType) {
        return gpsPointRepository.count("user.id = ?1 and sourceType = ?2", userId, sourceType);
    }
}
