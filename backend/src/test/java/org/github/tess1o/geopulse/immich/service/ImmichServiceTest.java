package org.github.tess1o.geopulse.immich.service;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import jakarta.enterprise.event.Event;
import org.github.tess1o.geopulse.geocoding.service.GeonamesLocationNormalizationService;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoDto;
import org.github.tess1o.geopulse.immich.model.ImmichConfigResponse;
import org.github.tess1o.geopulse.immich.model.UpdateImmichConfigRequest;
import org.github.tess1o.geopulse.shared.service.SecretMask;
import org.github.tess1o.geopulse.immich.model.ImmichExifInfo;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoMapMarkerDto;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoMapMarkersResponse;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichPreferences;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSearchResponse;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.Mock;
import org.mockito.ArgumentCaptor;
import org.mockito.junit.jupiter.MockitoExtension;

import java.time.OffsetDateTime;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.when;
import static org.mockito.Mockito.verify;

@ExtendWith(MockitoExtension.class)
@Tag("unit")
class ImmichServiceTest {

    @Mock
    ImmichClient immichClient;

    @Mock
    UserRepository userRepository;

    @Mock
    GeonamesLocationNormalizationService geonamesLocationNormalizationService;

    @Mock
    Event<ImmichService.SettingsChanged> settingsChanged;

    private ImmichService service;

    @BeforeEach
    void setUp() {
        service = new ImmichService();
        service.immichClient = immichClient;
        service.userRepository = userRepository;
        service.geonamesLocationNormalizationService = geonamesLocationNormalizationService;
        service.settingsChanged = settingsChanged;
    }

    @Test
    void configResponseNeverExposesTheStoredApiKey() {
        UUID userId = UUID.randomUUID();
        UserEntity user = userWithImmichKey(userId, "stored-secret");
        when(userRepository.findById(userId)).thenReturn(user);

        assertThat(service.getUserImmichConfig(userId)).get()
                .extracting(ImmichConfigResponse::getApiKey)
                .isEqualTo(SecretMask.MASK);
    }

    @Test
    void savingWithTheMaskKeepsTheStoredApiKey() {
        UUID userId = UUID.randomUUID();
        UserEntity user = userWithImmichKey(userId, "stored-secret");
        when(userRepository.findById(userId)).thenReturn(user);

        UpdateImmichConfigRequest request = new UpdateImmichConfigRequest();
        request.setServerUrl("https://immich.example.test");
        request.setApiKey(SecretMask.MASK);
        request.setEnabled(true);
        service.updateUserImmichConfig(userId, request);

        assertThat(user.getImmichPreferences().getApiKey()).isEqualTo("stored-secret");
    }

    private UserEntity userWithImmichKey(UUID userId, String apiKey) {
        UserEntity user = new UserEntity();
        user.setId(userId);
        user.setImmichPreferences(ImmichPreferences.builder()
                .serverUrl("https://immich.example.test")
                .apiKey(apiKey)
                .enabled(true)
                .build());
        return user;
    }

    @Test
    void getPhotoMapMarkersIncludesSinglePhotoOnlyForSinglePhotoMarkers() {
        UUID userId = UUID.randomUUID();
        UserEntity user = new UserEntity();
        user.setId(userId);
        user.setImmichPreferences(ImmichPreferences.builder()
                .serverUrl("https://immich.example.test")
                .apiKey("test-api-key")
                .enabled(true)
                .build());

        ImmichPhotoSearchRequest request = new ImmichPhotoSearchRequest();
        request.setStartDate(OffsetDateTime.parse("2026-01-01T00:00:00Z"));
        request.setEndDate(OffsetDateTime.parse("2026-01-31T23:59:59Z"));

        ImmichSearchResponse searchResponse = searchResponse(List.of(
                asset("single-photo", "single.jpg", "2026-01-10T12:00:00Z", 10.12345, 20.12345),
                asset("group-a", "group-a.jpg", "2026-01-11T12:00:00Z", 11.12341, 21.12341),
                asset("group-b", "group-b.jpg", "2026-01-12T12:00:00Z", 11.12342, 21.12342)
        ));

        CompletableFuture<ImmichSearchResponse> immichSearchFuture = new CompletableFuture<>();

        when(userRepository.findById(userId)).thenReturn(user);
        when(immichClient.searchAssetsAllPages(
                eq("https://immich.example.test"),
                eq("test-api-key"),
                any(ImmichSearchRequest.class)
        )).thenReturn(immichSearchFuture);

        CompletableFuture<ImmichPhotoMapMarkersResponse> responseFuture = service.getPhotoMapMarkers(userId, request, 4);
        immichSearchFuture.complete(searchResponse);
        ImmichPhotoMapMarkersResponse response = responseFuture.join();

        assertThat(response.getMarkers()).hasSize(2);

        ImmichPhotoMapMarkerDto singleMarker = response.getMarkers().stream()
                .filter(marker -> marker.getCount() == 1)
                .findFirst()
                .orElseThrow();
        assertThat(singleMarker.getSinglePhoto()).isNotNull();
        assertThat(singleMarker.getSinglePhoto().getId()).isEqualTo("single-photo");
        assertThat(singleMarker.getSinglePhoto().getThumbnailUrl())
                .isEqualTo("/api/v1/integrations/immich/photos/single-photo/thumbnail");
        assertThat(singleMarker.getSinglePhoto().getWidth()).isNull();
        ArgumentCaptor<ImmichSearchRequest> searchCaptor = ArgumentCaptor.forClass(ImmichSearchRequest.class);
        verify(immichClient).searchAssetsAllPages(any(), any(), searchCaptor.capture());
        assertThat(searchCaptor.getValue().isWithExif()).isTrue();

        ImmichPhotoMapMarkerDto groupedMarker = response.getMarkers().stream()
                .filter(marker -> marker.getCount() == 2)
                .findFirst()
                .orElseThrow();
        assertThat(groupedMarker.getSinglePhoto()).isNull();
    }

    @Test
    void searchPhotosMapsCurrentImmichMetadataResponse() throws Exception {
        UUID userId = UUID.randomUUID();
        ImmichSearchResponse response = new ObjectMapper()
                .registerModule(new JavaTimeModule())
                .readValue("""
                        {"assets":{"total":1,"count":1,"items":[{
                          "id":"photo","originalFileName":"photo.jpg","fileCreatedAt":"2026-01-10T12:00:00Z",
                          "isFavorite":true,"width":3024,"height":4032,"people":[],
                          "exifInfo":{"latitude":10,"longitude":20,"rating":4,"exifImageWidth":3000,"exifImageHeight":4000}
                        }]}}
                        """, ImmichSearchResponse.class);

        when(userRepository.findById(userId)).thenReturn(configuredUser(userId));
        when(immichClient.searchAssetsAllPages(any(), any(), any(ImmichSearchRequest.class)))
                .thenReturn(CompletableFuture.completedFuture(response));

        var photo = service.searchPhotos(userId, searchRequest()).join().getPhotos().getFirst();

        assertThat(photo.getWidth()).isEqualTo(3024);
        assertThat(photo.getHeight()).isEqualTo(4032);
        assertThat(photo.getIsFavorite()).isTrue();
        assertThat(photo.getRating()).isEqualTo(4);

        ArgumentCaptor<ImmichSearchRequest> searchCaptor = ArgumentCaptor.forClass(ImmichSearchRequest.class);
        verify(immichClient).searchAssetsAllPages(any(), any(), searchCaptor.capture());
        assertThat(searchCaptor.getValue().isWithExif()).isTrue();
    }

    @Test
    void searchPhotosAsksImmichForTheAlbumWhenAlbumIdProvided() {
        UUID userId = UUID.randomUUID();
        ImmichSearchResponse searchResponse = searchResponse(List.of(
                asset("in-album", "in-album.jpg", "2026-01-10T12:00:00Z", 10.1, 20.1)
        ));

        ImmichPhotoSearchRequest request = searchRequest();
        request.setAlbumId("album-1");

        when(userRepository.findById(userId)).thenReturn(configuredUser(userId));
        when(immichClient.searchAssetsAllPages(any(), any(), any(ImmichSearchRequest.class)))
                .thenReturn(CompletableFuture.completedFuture(searchResponse));

        var photos = service.searchPhotos(userId, request).join().getPhotos();

        assertThat(photos).extracting("id").containsExactly("in-album");
        ArgumentCaptor<ImmichSearchRequest> searchCaptor = ArgumentCaptor.forClass(ImmichSearchRequest.class);
        verify(immichClient).searchAssetsAllPages(eq("https://immich.example.test"), eq("test-api-key"),
                searchCaptor.capture());
        assertThat(searchCaptor.getValue().getAlbumIds()).containsExactly("album-1");
    }

    @Test
    void searchPhotosSendsNoAlbumFilterWhenNoAlbumIdProvided() {
        UUID userId = UUID.randomUUID();
        ImmichSearchResponse searchResponse = searchResponse(List.of(
                asset("photo-1", "photo-1.jpg", "2026-01-10T12:00:00Z", 10.1, 20.1)
        ));

        when(userRepository.findById(userId)).thenReturn(configuredUser(userId));
        when(immichClient.searchAssetsAllPages(any(), any(), any(ImmichSearchRequest.class)))
                .thenReturn(CompletableFuture.completedFuture(searchResponse));

        var photos = service.searchPhotos(userId, searchRequest()).join().getPhotos();

        assertThat(photos).hasSize(1);
        ArgumentCaptor<ImmichSearchRequest> searchCaptor = ArgumentCaptor.forClass(ImmichSearchRequest.class);
        verify(immichClient).searchAssetsAllPages(any(), any(), searchCaptor.capture());
        assertThat(searchCaptor.getValue().getAlbumIds()).isNull();
    }

    @Test
    void previewPhotosAsksForOneSmallPageAndSpreadsThreePhotosOverTheRange() {
        UUID userId = UUID.randomUUID();
        when(userRepository.findById(userId)).thenReturn(configuredUser(userId));
        when(immichClient.searchAssets(any(), any(), any(ImmichSearchRequest.class)))
                .thenReturn(CompletableFuture.completedFuture(searchResponse(List.of(
                        asset("d", "d.jpg", "2026-01-13T12:00:00Z", 1, 1),
                        asset("a", "a.jpg", "2026-01-10T12:00:00Z", 1, 1),
                        asset("e", "e.jpg", "2026-01-14T12:00:00Z", 1, 1),
                        asset("b", "b.jpg", "2026-01-11T12:00:00Z", 1, 1),
                        asset("c", "c.jpg", "2026-01-12T12:00:00Z", 1, 1),
                        asset("a", "a.jpg", "2026-01-10T12:00:00Z", 1, 1)))));

        var preview = service.previewPhotos(userId, java.time.Instant.parse("2026-01-10T00:00:00Z"),
                java.time.Instant.parse("2026-01-15T00:00:00Z"), 3).join();

        assertThat(preview.photos()).extracting(ImmichPhotoDto::getId).containsExactly("a", "c", "e");
        assertThat(preview.found()).isEqualTo(5);
        assertThat(preview.complete()).isTrue();
        ArgumentCaptor<ImmichSearchRequest> searchCaptor = ArgumentCaptor.forClass(ImmichSearchRequest.class);
        verify(immichClient).searchAssets(any(), any(), searchCaptor.capture());
        assertThat(searchCaptor.getValue().getSize()).isEqualTo(50);
        assertThat(searchCaptor.getValue().getPage()).isEqualTo(1);
        assertThat(searchCaptor.getValue().getTakenAfter()).isEqualTo("2026-01-10T00:00:00Z");
        verify(immichClient, org.mockito.Mockito.never()).searchAssetsAllPages(any(), any(), any());
    }

    @Test
    void previewPhotosIsEmptyWhenImmichIsOffSlowOrFailing() {
        UUID off = UUID.randomUUID();
        UserEntity offUser = new UserEntity();
        offUser.setId(off);
        when(userRepository.findById(off)).thenReturn(offUser);
        UUID slow = UUID.randomUUID();
        when(userRepository.findById(slow)).thenReturn(configuredUser(slow));
        UUID failing = UUID.randomUUID();
        when(userRepository.findById(failing)).thenReturn(configuredUser(failing));
        when(immichClient.searchAssets(any(), any(), any(ImmichSearchRequest.class)))
                .thenReturn(new CompletableFuture<>())
                .thenReturn(CompletableFuture.failedFuture(new RuntimeException("Immich API error: 500")));
        service.previewTimeout = java.time.Duration.ofMillis(50);
        java.time.Instant start = java.time.Instant.parse("2026-01-10T00:00:00Z");
        java.time.Instant end = java.time.Instant.parse("2026-01-11T00:00:00Z");

        assertThat(service.previewPhotos(off, start, end, 3).join().photos()).isEmpty();
        assertThat(service.previewPhotos(slow, start, end, 3).join().photos()).isEmpty();
        assertThat(service.previewPhotos(failing, start, end, 3).join().photos()).isEmpty();
    }

    @Test
    void previewPhotosSpreadsUpToSixAndSaysWhenThereAreMoreThanOnePage() {
        UUID userId = UUID.randomUUID();
        when(userRepository.findById(userId)).thenReturn(configuredUser(userId));
        List<ImmichAsset> assets = new java.util.ArrayList<>();
        for (int day = 10; day < 20; day++) {
            assets.add(asset("p" + day, "p.jpg", "2026-01-" + day + "T12:00:00Z", 1, 1));
        }
        ImmichSearchResponse page = searchResponse(assets);
        page.getAssets().setNextPage(2);
        when(immichClient.searchAssets(any(), any(), any(ImmichSearchRequest.class)))
                .thenReturn(CompletableFuture.completedFuture(page));

        var preview = service.previewPhotos(userId, java.time.Instant.parse("2026-01-10T00:00:00Z"),
                java.time.Instant.parse("2026-01-20T00:00:00Z"), 6).join();

        assertThat(preview.photos()).extracting(ImmichPhotoDto::getId)
                .containsExactly("p10", "p12", "p14", "p15", "p17", "p19");
        assertThat(preview.found()).isEqualTo(10);
        assertThat(preview.complete()).as("Immich has another page").isFalse();
        verify(immichClient, org.mockito.Mockito.never()).searchAssetsAllPages(any(), any(), any());
    }

    private UserEntity configuredUser(UUID userId) {
        UserEntity user = new UserEntity();
        user.setId(userId);
        user.setImmichPreferences(ImmichPreferences.builder()
                .serverUrl("https://immich.example.test")
                .apiKey("test-api-key")
                .enabled(true)
                .build());
        return user;
    }

    private ImmichPhotoSearchRequest searchRequest() {
        ImmichPhotoSearchRequest request = new ImmichPhotoSearchRequest();
        request.setStartDate(OffsetDateTime.parse("2026-01-01T00:00:00Z"));
        request.setEndDate(OffsetDateTime.parse("2026-01-31T23:59:59Z"));
        return request;
    }

    private ImmichSearchResponse searchResponse(List<ImmichAsset> assets) {
        ImmichSearchResponse response = new ImmichSearchResponse();
        ImmichSearchResponse.ImmichSearchAssets searchAssets = new ImmichSearchResponse.ImmichSearchAssets();
        searchAssets.setTotal(assets.size());
        searchAssets.setCount(assets.size());
        searchAssets.setItems(assets);
        response.setAssets(searchAssets);
        return response;
    }

    private ImmichAsset asset(String id, String fileName, String takenAt, double latitude, double longitude) {
        ImmichAsset asset = new ImmichAsset();
        asset.setId(id);
        asset.setOriginalFileName(fileName);
        asset.setTakenAt(OffsetDateTime.parse(takenAt));

        ImmichExifInfo exifInfo = new ImmichExifInfo();
        exifInfo.setLatitude(latitude);
        exifInfo.setLongitude(longitude);
        asset.setExifInfo(exifInfo);

        return asset;
    }
}
