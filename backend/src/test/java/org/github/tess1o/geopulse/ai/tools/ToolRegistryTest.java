package org.github.tess1o.geopulse.ai.tools;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.github.tess1o.geopulse.ai.model.AIFriendLiveCandidateDTO;
import org.github.tess1o.geopulse.ai.model.AIFriendLiveLocationDTO;
import org.github.tess1o.geopulse.ai.model.AIMovementTimelineDTO;
import org.github.tess1o.geopulse.ai.model.AITimelineFriendCandidateDTO;
import org.github.tess1o.geopulse.ai.model.AITimelineSearchResult;
import org.github.tess1o.geopulse.ai.service.AIContextTools;
import org.github.tess1o.geopulse.ai.service.AIFriendLiveTools;
import org.github.tess1o.geopulse.ai.service.AIInsightsTools;
import org.github.tess1o.geopulse.ai.service.AIPlacesTools;
import org.github.tess1o.geopulse.ai.service.AITimelineTools;
import org.github.tess1o.geopulse.ai.service.AIToolException;
import org.github.tess1o.geopulse.ai.service.SimpleAITools;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse;
import org.github.tess1o.geopulse.shared.api.ApiErrorCode;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.streaming.model.shared.TripType;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.mockito.Mockito;

import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.stream.Collectors;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.ArgumentMatchers.isNull;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@Tag("unit")
class ToolRegistryTest {

    private ToolRegistry toolRegistry;
    private AIFriendLiveTools aiFriendLiveTools;
    private AITimelineTools aiTimelineTools;
    private SimpleAITools simpleAITools;
    private AIPlacesTools aiPlacesTools;
    private AIInsightsTools aiInsightsTools;
    private AIContextTools aiContextTools;
    private ObjectMapper objectMapper;

    @BeforeEach
    void setUp() {
        aiFriendLiveTools = Mockito.mock(AIFriendLiveTools.class);
        aiTimelineTools = Mockito.mock(AITimelineTools.class);
        simpleAITools = Mockito.mock(SimpleAITools.class);
        aiPlacesTools = Mockito.mock(AIPlacesTools.class);
        aiInsightsTools = Mockito.mock(AIInsightsTools.class);
        aiContextTools = Mockito.mock(AIContextTools.class);
        objectMapper = new ObjectMapper();

        toolRegistry = new ToolRegistry(aiTimelineTools, aiFriendLiveTools, simpleAITools,
                aiPlacesTools, aiInsightsTools, aiContextTools, objectMapper);
        toolRegistry.registerTools();
    }

    @Test
    void queryTimeline_defaultsToSelfScopeWhenNoTargetProvided() {
        when(aiTimelineTools.queryTimeline("2026-01-01", "2026-01-02", null, null))
                .thenReturn(new AIMovementTimelineDTO(UUID.randomUUID()));

        toolRegistry.invokeTool("queryTimeline", "{\"startDate\":\"2026-01-01\",\"endDate\":\"2026-01-02\"}");

        verify(aiTimelineTools).queryTimeline(eq("2026-01-01"), eq("2026-01-02"), isNull(), isNull());
    }

    @Test
    void queryTimeline_passesFriendTargetArguments() {
        when(aiTimelineTools.queryTimeline("2026-01-01", "2026-01-02", "FRIEND", "alex@example.com"))
                .thenReturn(new AIMovementTimelineDTO(UUID.randomUUID()));

        toolRegistry.invokeTool(
                "queryTimeline",
                "{\"startDate\":\"2026-01-01\",\"endDate\":\"2026-01-02\",\"targetScope\":\"FRIEND\",\"targetUser\":\"alex@example.com\"}"
        );

        verify(aiTimelineTools).queryTimeline("2026-01-01", "2026-01-02", "FRIEND", "alex@example.com");
    }

    @Test
    void queryTimeline_structuredToolErrorIsSerialized() throws Exception {
        AIToolException toolException = new AIToolException(
                "FRIEND_SELECTION_REQUIRED",
                "Multiple friends shared timeline access. Specify one.",
                java.util.Map.of("candidates", List.of(
                        AITimelineFriendCandidateDTO.builder()
                                .userId(UUID.randomUUID())
                                .email("a@example.com")
                                .fullName("Alice")
                                .timelineAccessGranted(true)
                                .build()
                ))
        );

        when(aiTimelineTools.queryTimeline("2026-01-01", "2026-01-02", "FRIEND", null))
                .thenThrow(toolException);

        String response = toolRegistry.invokeTool(
                "queryTimeline",
                "{\"startDate\":\"2026-01-01\",\"endDate\":\"2026-01-02\",\"targetScope\":\"FRIEND\"}"
        );

        JsonNode json = objectMapper.readTree(response);
        assertEquals("FRIEND_SELECTION_REQUIRED", json.path("error").path("code").asText());
        assertTrue(json.path("error").path("candidates").isArray());
    }

    @Test
    void listAccessibleTimelineFriends_toolIsRegisteredAndInvoked() {
        when(aiTimelineTools.listAccessibleTimelineFriends()).thenReturn(List.of(
                AITimelineFriendCandidateDTO.builder()
                        .userId(UUID.randomUUID())
                        .email("friend@example.com")
                        .fullName("Friend User")
                        .timelineAccessGranted(true)
                        .build()
        ));

        String response = toolRegistry.invokeTool("listAccessibleTimelineFriends", "{}");

        verify(aiTimelineTools).listAccessibleTimelineFriends();
        assertTrue(response.contains("friend@example.com"));
    }

    @Test
    void toolDefinitions_includeNewFriendHelperTool() {
        List<String> toolNames = toolRegistry.getAllToolDefinitions().stream()
                .map(def -> def.function().name())
                .collect(Collectors.toList());

        assertTrue(toolNames.contains("listAccessibleTimelineFriends"));
        assertTrue(toolNames.contains("listAccessibleLiveFriends"));
        assertTrue(toolNames.contains("getFriendLiveLocation"));
    }

    @Test
    void listAccessibleLiveFriends_toolIsRegisteredAndInvoked() {
        when(aiFriendLiveTools.listAccessibleLiveFriends()).thenReturn(List.of(
                AIFriendLiveCandidateDTO.builder()
                        .friendId(UUID.randomUUID())
                        .email("live@example.com")
                        .fullName("Live Friend")
                        .liveLocationAccessGranted(true)
                        .build()
        ));

        String response = toolRegistry.invokeTool("listAccessibleLiveFriends", "{}");

        verify(aiFriendLiveTools).listAccessibleLiveFriends();
        assertTrue(response.contains("live@example.com"));
    }

    @Test
    void getFriendLiveLocation_passesTargetUserArgument() {
        when(aiFriendLiveTools.getFriendLiveLocation("alex@example.com")).thenReturn(
                AIFriendLiveLocationDTO.builder()
                        .friendId(UUID.randomUUID())
                        .email("alex@example.com")
                        .latitude(10.0)
                        .longitude(20.0)
                        .build()
        );

        toolRegistry.invokeTool(
                "getFriendLiveLocation",
                "{\"targetUser\":\"alex@example.com\"}"
        );

        verify(aiFriendLiveTools).getFriendLiveLocation("alex@example.com");
    }

    @Test
    void toolDefinitions_includeReadToolsSharedWithMcp() {
        List<String> toolNames = toolRegistry.getAllToolDefinitions().stream()
                .map(def -> def.function().name())
                .toList();

        assertTrue(toolNames.containsAll(List.of(
                "getCurrentStatus", "searchVisitedPlaces", "getPlaceDetails", "getPlaceVisits",
                "listVisitedCities", "listVisitedCountries", "getCityDetails", "getCountryDetails",
                "listFavoritePlaces", "getPeriodDigest", "getStatistics", "getJourneyInsights",
                "getCoverageSummary", "listTrips", "getTripDetails", "listTimelineLabels", "searchNotes",
                "searchPhotos", "getWeather", "listGeofenceEvents", "explainTimelineEvent", "getGpsStatus")));
        assertEquals(toolNames.size(), toolNames.stream().distinct().count());
    }

    @Test
    void getPlaceVisits_parsesNumericArguments() {
        toolRegistry.invokeTool("getPlaceVisits",
                "{\"type\":\"favorite\",\"id\":42,\"page\":\"1\",\"size\":10,\"sortBy\":\"STAYDURATION\"}");

        verify(aiPlacesTools).getPlaceVisits("favorite", 42L, 1, 10, "STAYDURATION", null);
    }

    @Test
    void searchNotes_parsesDecimalArguments() {
        toolRegistry.invokeTool("searchNotes",
                "{\"latitude\":50.45,\"longitude\":\"30.52\",\"radiusMeters\":500}");

        verify(aiContextTools).searchNotes(null, null, 50.45, 30.52, 500.0, null);
    }

    @Test
    void searchTimeline_describesStrictNestedQuery() {
        var spec = toolRegistry.getAllToolDefinitions().stream().map(def -> def.function())
                .filter(function -> function.name().equals("searchTimeline")).findFirst().orElseThrow();
        JsonNode schema = objectMapper.valueToTree(spec.parameters());
        JsonNode properties = schema.path("properties");
        JsonNode query = properties.path("query").path("properties");

        assertEquals("query", schema.path("required").path(0).asText());
        assertFalse(properties.has("targetUser"));
        assertEquals("object", properties.path("query").path("type").asText());
        assertTrue(query.path("places").path("items").path("properties").path("type").path("enum")
                .toString().contains("FAVORITE"));
        assertTrue(query.path("trip").path("properties").path("types").path("items").path("enum")
                .toString().contains("WALK"));
        assertEquals("integer", query.path("stay").path("properties").path("minDurationSeconds").path("type").asText());
        assertTrue(query.path("weather").path("properties").path("conditions").path("items").path("enum")
                .toString().contains("SUNNY"));
        assertEquals("string", query.path("photos").path("properties").path("text").path("type").asText());
        assertEquals(10, properties.path("limit").path("default").asInt());
        assertEquals(20, properties.path("limit").path("maximum").asInt());
    }

    @Test
    void searchTimeline_rejectsUnknownFieldsAndScalarCoercion() throws Exception {
        assertSearchArgumentError("""
                {"query":{"trip":{"distance":1000}}}
                """, "query.trip.distance");
        assertSearchArgumentError("""
                {"query":{"trip":{"minDistanceMeters":"1000"}}}
                """, "query.trip.minDistanceMeters");
        assertSearchArgumentError("""
                {"query":{"photos":{"text":42}}}
                """, "query.photos.text");
        assertSearchArgumentError("""
                {"query":{},"targetUser":"friend@example.com"}
                """, "targetUser");
        assertSearchArgumentError("""
                {"query":{},"limit":"10"}
                """, "limit");
    }

    @Test
    void searchTimeline_passesNestedQueryAndPagingArgumentsAndSerializesResult() throws Exception {
        var query = new TimelineSearchQuery(1, "2026-01-01", "2026-01-02", "lake",
                List.of(new TimelineSearchQuery.Place(TimelineSearchQuery.PlaceType.FAVORITE, 42L, null, null)),
                new TimelineSearchQuery.Stay(1800L), new TimelineSearchQuery.Trip(List.of(TripType.WALK), 1000L, 600L),
                List.of(7L), false, new TimelineSearchQuery.Weather(List.of(TimelineSearchQuery.WeatherCondition.RAIN,
                        TimelineSearchQuery.WeatherCondition.SUNNY), -5.5, 4.0),
                new TimelineSearchQuery.Photos(true, "duck"));
        var status = new TimelineSearchResponse.SourceStatus(TimelineSearchResponse.WeatherStatus.OK,
                TimelineSearchResponse.PhotoStatus.OK);
        when(aiContextTools.searchTimeline(new TimelineSearchRequest(query, "page-2", 8)))
                .thenReturn(new AITimelineSearchResult(List.of(), null, status, true, true, null, null));

        JsonNode result = objectMapper.readTree(toolRegistry.invokeTool("searchTimeline", """
                {"query":{"version":1,"fromDate":"2026-01-01","toDate":"2026-01-02","text":"lake",
                    "places":[{"type":"FAVORITE","id":42}],"stay":{"minDurationSeconds":1800},
                    "trip":{"types":["WALK"],"minDistanceMeters":1000,"minDurationSeconds":600},
                    "labelIds":[7],"hasNote":false,"weather":{"conditions":["RAIN","SUNNY"],"minTempC":-5.5,"maxTempC":4},
                    "photos":{"hasPhotos":true,"text":"duck"}},"cursor":"page-2","limit":8}
                """));

        assertTrue(result.path("days").isArray());
        assertFalse(result.has("nextCursor"));
        assertEquals("OK", result.at("/sourceStatus/photos").asText());
        assertTrue(result.path("approximate").asBoolean());
        assertTrue(result.path("complete").asBoolean());
    }

    @Test
    void searchTimeline_returnsTheServiceValidationMessage() throws Exception {
        var query = new TimelineSearchQuery(null, null, null, null, null, null, null, null, null,
                new TimelineSearchQuery.Weather(null, 5.0, 4.0), null);
        when(aiContextTools.searchTimeline(new TimelineSearchRequest(query, null, null))).thenThrow(
                new GeoPulseException(ApiErrorCode.INVALID_TIMELINE_REQUEST, "weather.minTempC must be at most maxTempC",
                        Map.of("field", "weather.minTempC")));
        JsonNode error = objectMapper.readTree(toolRegistry.invokeTool("searchTimeline",
                "{\"query\":{\"weather\":{\"minTempC\":5,\"maxTempC\":4}}}")).path("error");
        assertEquals("weather.minTempC must be at most maxTempC", error.path("message").asText());
        assertEquals("weather.minTempC", error.path("field").asText());
    }

    private void assertSearchArgumentError(String arguments, String field) throws Exception {
        JsonNode error = objectMapper.readTree(toolRegistry.invokeTool("searchTimeline", arguments)).path("error");
        assertEquals("INVALID_TIMELINE_REQUEST", error.path("code").asText());
        assertEquals(field, error.path("field").asText());
        assertTrue(error.path("message").asText().contains(field));
    }

    @Test
    void invalidNumber_isReportedAsInvalidArgument() throws Exception {
        String response = toolRegistry.invokeTool("getTripDetails", "{\"tripId\":\"abc\"}");

        JsonNode json = objectMapper.readTree(response);
        assertEquals("INVALID_ARGUMENT", json.path("error").path("code").asText());
        assertEquals("tripId", json.path("error").path("argument").asText());
    }

    @Test
    void domainError_isSerializedWithItsCode() throws Exception {
        when(aiInsightsTools.getCoverageSummary(null))
                .thenThrow(new GeoPulseException(ApiErrorCode.COVERAGE_DISABLED, "Coverage is not enabled"));

        String response = toolRegistry.invokeTool("getCoverageSummary", "{}");

        JsonNode json = objectMapper.readTree(response);
        assertEquals("COVERAGE_DISABLED", json.path("error").path("code").asText());
        assertEquals("Coverage is not enabled", json.path("error").path("message").asText());
    }
}
