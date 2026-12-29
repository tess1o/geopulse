package org.github.tess1o.geopulse.ai.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.SerializationFeature;
import com.fasterxml.jackson.databind.json.JsonMapper;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.geofencing.service.GeofenceEventService;
import org.github.tess1o.geopulse.gps.service.GpsPointService;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoDto;
import org.github.tess1o.geopulse.immich.model.ImmichPreferences;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoSearchResponse;
import org.github.tess1o.geopulse.immich.service.ImmichService;
import org.github.tess1o.geopulse.notes.service.TimelineNoteService;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.EvidenceKind;
import org.github.tess1o.geopulse.search.service.TimelineSearchService;
import org.github.tess1o.geopulse.shared.api.ApiErrorCode;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.streaming.service.explanation.TimelineEventExplanationService;
import org.github.tess1o.geopulse.timelinelabels.service.TimelineLabelService;
import org.github.tess1o.geopulse.trips.service.TripPlanItemService;
import org.github.tess1o.geopulse.trips.service.TripService;
import org.github.tess1o.geopulse.trips.service.TripSummaryService;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.weather.dto.WeatherSamplesResponse;
import org.github.tess1o.geopulse.weather.service.WeatherService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.mockito.Mockito;

import java.time.Instant;
import java.time.LocalDate;
import java.time.OffsetDateTime;
import java.util.Arrays;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.stream.IntStream;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@Tag("unit")
class AIContextToolsTest {

    private static final UUID USER_ID = UUID.randomUUID();

    private TripService tripService;
    private ImmichService immichService;
    private WeatherService weatherService;
    private TimelineEventExplanationService explanationService;
    private TimelineSearchService timelineSearchService;
    private AIContextTools tools;
    private UserEntity user;

    @BeforeEach
    void setUp() {
        CurrentUserService currentUserService = Mockito.mock(CurrentUserService.class);
        tripService = Mockito.mock(TripService.class);
        immichService = Mockito.mock(ImmichService.class);
        weatherService = Mockito.mock(WeatherService.class);
        explanationService = Mockito.mock(TimelineEventExplanationService.class);
        timelineSearchService = Mockito.mock(TimelineSearchService.class);
        tools = new AIContextTools(currentUserService, tripService, Mockito.mock(TripSummaryService.class),
                Mockito.mock(TripPlanItemService.class), Mockito.mock(TimelineLabelService.class),
                Mockito.mock(TimelineNoteService.class), immichService, weatherService,
                Mockito.mock(GeofenceEventService.class), explanationService, Mockito.mock(GpsPointService.class),
                timelineSearchService);

        user = new UserEntity();
        user.setId(USER_ID);
        user.setTimezone("UTC");
        user.setImmichPreferences(ImmichPreferences.builder().enabled(true).serverUrl("http://immich").apiKey("key").build());
        when(currentUserService.getCurrentUserId()).thenReturn(USER_ID);
        when(currentUserService.getCurrentUser()).thenReturn(user);
    }

    @Test
    void listTrips_rejectsUnknownStatus() {
        AIToolException error = assertThrows(AIToolException.class, () -> tools.listTrips("someday"));

        assertEquals("INVALID_ARGUMENT", error.getCode());
    }

    @Test
    void searchTimeline_usesTheCurrentUserAndEnforcesTheToolPageSize() {
        var query = new TimelineSearchQuery(1, null, null, null, null, null, null, null, true, null, null);
        when(timelineSearchService.search(eq(user), any())).thenReturn(new TimelineSearchResponse(query, "UTC",
                List.of(), null, null, true, false, null, null));

        tools.searchTimeline(new TimelineSearchRequest(query, null, null));
        tools.searchTimeline(new TimelineSearchRequest(query, "next", 20));

        verify(timelineSearchService).search(user, new TimelineSearchRequest(query, null, 10));
        verify(timelineSearchService).search(user, new TimelineSearchRequest(query, "next", 20));
        GeoPulseException error = assertThrows(GeoPulseException.class,
                () -> tools.searchTimeline(new TimelineSearchRequest(query, null, 21)));
        assertEquals("limit", error.parameters().get("field"));
        assertTrue(error.detail().contains("20"));
    }

    @Test
    void searchTimeline_keepsCountsButCapsEachEvidenceKindAndNoteSnippets() {
        LocalDate date = LocalDate.parse("2026-01-01");
        Instant start = Instant.parse("2026-01-01T09:30:00Z");
        Instant end = start.plusSeconds(600);
        String note = "📝".repeat(199) + "📍" + "x".repeat(80);
        List<TimelineSearchResponse.Evidence> evidence = Arrays.stream(EvidenceKind.values())
                .flatMap(kind -> IntStream.rangeClosed(1, 5).mapToObj(i -> new TimelineSearchResponse.Evidence(
                        kind, kind == EvidenceKind.PHOTO ? null : (long) i, kind == EvidenceKind.PHOTO ? "asset-" + i : null,
                        kind == EvidenceKind.PHOTO ? List.of("photos") : List.of(), start,
                        kind == EvidenceKind.TRIP ? end : null, "file-" + i + ".jpg",
                        kind == EvidenceKind.NOTE ? note : null, 50.0, 30.0, null)))
                .toList();
        var counts = new TimelineSearchResponse.Counts(5, 5, 5, 5);
        var status = new TimelineSearchResponse.SourceStatus(TimelineSearchResponse.WeatherStatus.OK,
                TimelineSearchResponse.PhotoStatus.SOURCE_LIMIT);
        var day = new TimelineSearchResponse.Day(date, Instant.EPOCH, Instant.EPOCH, counts, evidence, Map.of());
        var query = new TimelineSearchQuery(1, null, null, null, null, null, null, null, null, null,
                new TimelineSearchQuery.Photos(true, null));
        LocalDate blockedDay = date.minusDays(1);
        when(timelineSearchService.search(user, new TimelineSearchRequest(query, null, 10)))
                .thenReturn(new TimelineSearchResponse(query, "UTC", List.of(day), null, status, true, false, "retry", blockedDay));

        var result = tools.searchTimeline(new TimelineSearchRequest(query, null, null));
        var compactDay = result.days().getFirst();

        assertEquals(counts, compactDay.counts());
        for (EvidenceKind kind : EvidenceKind.values()) {
            assertEquals(3, compactDay.evidence().stream().filter(item -> item.kind() == kind).count());
        }
        assertEquals(List.of("file-1.jpg", "file-2.jpg", "file-3.jpg"), compactDay.evidence().stream()
                .filter(item -> item.kind() == EvidenceKind.PHOTO).map(item -> item.title()).toList());
        String snippet = compactDay.evidence().stream().filter(item -> item.kind() == EvidenceKind.NOTE)
                .findFirst().orElseThrow().snippet();
        assertEquals("📝".repeat(199) + "📍", snippet);
        JsonNode json = JsonMapper.builder().addModule(new JavaTimeModule())
                .disable(SerializationFeature.WRITE_DATES_AS_TIMESTAMPS).build().valueToTree(compactDay);
        JsonNode photo = json.path("evidence").valueStream().filter(item -> "PHOTO".equals(item.path("kind").asText()))
                .findFirst().orElseThrow();
        assertEquals("asset-1", photo.path("id").textValue());
        assertEquals("photos", photo.at("/matched/0").textValue());
        assertEquals(start.toString(), photo.path("startUtc").textValue());
        assertFalse(photo.has("endUtc"));
        assertFalse(photo.has("assetId"));
        JsonNode trip = json.path("evidence").valueStream().filter(item -> "TRIP".equals(item.path("kind").asText()))
                .findFirst().orElseThrow();
        assertTrue(trip.path("id").isIntegralNumber());
        assertEquals(1L, trip.path("id").longValue());
        assertEquals(start.toString(), trip.path("startUtc").textValue());
        assertEquals(end.toString(), trip.path("endUtc").textValue());
        assertFalse(trip.has("matched"));
        assertNull(result.nextCursor());
        assertEquals("retry", result.retryCursor());
        assertEquals(blockedDay, result.sourceLimitDay());
        assertEquals(status, result.sourceStatus());
        assertTrue(result.complete());
        assertFalse(result.approximate());
    }

    @Test
    void getTripDetails_missingTripIsToolError() {
        when(tripService.getTrip(USER_ID, 5L)).thenThrow(new GeoPulseException(ApiErrorCode.TRIP_NOT_FOUND, "Trip not found"));

        AIToolException error = assertThrows(AIToolException.class, () -> tools.getTripDetails(5L));

        assertEquals("TRIP_NOT_FOUND", error.getCode());
        assertTrue(error.getMessage().contains("listTrips"), error.getMessage());
    }

    @Test
    void searchPhotos_stripsImageUrlsAndCoversWholeDays() {
        when(immichService.searchPhotos(eq(USER_ID), any())).thenReturn(CompletableFuture.completedFuture(
                ImmichPhotoSearchResponse.builder()
                        .photos(List.of(ImmichPhotoDto.builder().id("p1").thumbnailUrl("/thumb")
                                .previewUrl("/preview").downloadUrl("/download").build()))
                        .totalCount(1)
                        .build()));

        ImmichPhotoSearchResponse response = tools.searchPhotos("2026-03-01", "2026-03-02",
                null, null, null, null, null, null);

        ImmichPhotoDto photo = response.getPhotos().get(0);
        assertEquals("p1", photo.getId());
        assertNull(photo.getThumbnailUrl());
        assertNull(photo.getDownloadUrl());
        ArgumentCaptor<ImmichPhotoSearchRequest> request = ArgumentCaptor.forClass(ImmichPhotoSearchRequest.class);
        verify(immichService).searchPhotos(eq(USER_ID), request.capture());
        assertEquals(OffsetDateTime.parse("2026-03-01T00:00Z"), request.getValue().getStartDate());
        assertEquals(OffsetDateTime.parse("2026-03-02T23:59:59.999Z"), request.getValue().getEndDate());
        assertEquals(AIContextTools.DEFAULT_PHOTOS_LIMIT, request.getValue().getLimit());
    }

    @Test
    void searchPhotos_asyncDomainErrorKeepsItsCode() {
        when(immichService.searchPhotos(eq(USER_ID), any())).thenReturn(CompletableFuture.failedFuture(
                new GeoPulseException(ApiErrorCode.INVALID_IMMICH_SEARCH, "Immich is not configured")));

        AIToolException error = assertThrows(AIToolException.class,
                () -> tools.searchPhotos("2026-03-01", "2026-03-02", null, null, null, null, null, null));

        assertEquals("INVALID_IMMICH_SEARCH", error.getCode());
    }

    @Test
    void searchPhotos_withoutImmichIsToolError() {
        user.setImmichPreferences(null);

        AIToolException error = assertThrows(AIToolException.class,
                () -> tools.searchPhotos("2026-03-01", "2026-03-02", null, null, null, null, null, null));

        assertEquals("IMMICH_NOT_CONFIGURED", error.getCode());
    }

    @Test
    void searchPhotos_requiresCompleteSearchCircle() {
        AIToolException error = assertThrows(AIToolException.class,
                () -> tools.searchPhotos("2026-03-01", "2026-03-02", 50.0, null, null, null, null, null));

        assertEquals("INVALID_ARGUMENT", error.getCode());
    }

    @Test
    void getWeather_disabledIntegrationIsToolError() {
        when(weatherService.findSamples(eq(USER_ID), any(), any(), any(), any(), any(), any()))
                .thenReturn(WeatherSamplesResponse.builder().enabled(false).configured(false).build());

        AIToolException error = assertThrows(AIToolException.class,
                () -> tools.getWeather("2026-03-01", "2026-03-02", null, null, null, null));

        assertEquals("WEATHER_NOT_CONFIGURED", error.getCode());
    }

    @Test
    void explainTimelineEvent_unknownEventIsToolError() {
        when(explanationService.explainTrip(9L, USER_ID)).thenReturn(Optional.empty());

        AIToolException error = assertThrows(AIToolException.class, () -> tools.explainTimelineEvent("trip", 9L));

        assertEquals("TIMELINE_EVENT_NOT_FOUND", error.getCode());
    }

    @Test
    void thinEvenly_keepsFirstAndLastAndRequestedCount() {
        List<Integer> items = IntStream.range(0, 101).boxed().toList();

        List<Integer> thinned = AIContextTools.thinEvenly(items, 5);

        assertEquals(List.of(0, 25, 50, 75, 100), thinned);
    }
}
