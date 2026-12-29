package org.github.tess1o.geopulse.search;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusMock;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.QuarkusTestProfile;
import io.quarkus.test.junit.TestProfile;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.auth.service.ApiTokenService;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.notes.client.MemosClient;
import org.github.tess1o.geopulse.notes.model.MemosMemo;
import org.github.tess1o.geopulse.notes.model.MemosPreferences;
import org.github.tess1o.geopulse.notes.model.NoteAnchorType;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.timelinelabels.model.entity.TimelineLabelEntity;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.github.tess1o.geopulse.user.service.UserService;
import org.github.tess1o.geopulse.weather.service.WeatherConfigurationService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.MethodSource;

import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.stream.Stream;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.hamcrest.Matchers.containsString;
import static org.hamcrest.Matchers.equalTo;
import static org.hamcrest.Matchers.nullValue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyList;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;
import static org.mockito.Mockito.mock;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@TestProfile(TimelineSearchIntegrationTest.NonUtcDatabase.class)
@SerializedDatabaseTest
class TimelineSearchIntegrationTest {

    private static final String PATH = "/api/v1/timeline/search";
    private static final String ZONE = "America/New_York";

    public static class NonUtcDatabase implements QuarkusTestProfile {
        @Override
        public Map<String, String> getConfigOverrides() {
            return Map.of("quarkus.datasource.jdbc.new-connection-sql", "SET TIME ZONE 'Pacific/Honolulu'; SET jit = off");
        }
    }

    @Inject TimelineSeeder seed;
    @Inject EntityManager entityManager;
    @Inject AuthenticationService authentication;
    @Inject ApiTokenService apiTokenService;
    @Inject UserService users;
    @Inject UserRepository userRepository;
    private WeatherConfigurationService weatherConfiguration;
    private MemosClient memosClient;

    private UserEntity owner;
    private String token;

    @BeforeEach
    void setUp() {
        weatherConfiguration = mock(WeatherConfigurationService.class);
        memosClient = mock(MemosClient.class);
        QuarkusMock.installMockForType(weatherConfiguration, WeatherConfigurationService.class);
        QuarkusMock.installMockForType(memosClient, MemosClient.class);
        String email = TestIds.uniqueEmail("timeline-search");
        users.registerUser(email, "password123", "Timeline Search", ZONE);
        owner = userRepository.findByEmail(email).orElseThrow();
        token = authentication.authenticate(email, "password123").getAccessToken();
        when(weatherConfiguration.isEnabled()).thenReturn(true);
    }

    @Test
    void capabilitiesReflectWeatherConfigurationAndUnconfiguredImmich() {
        given().auth().oauth2(token).get(PATH + "/capabilities").then().statusCode(200)
                .body("weather", equalTo(true)).body("photos", equalTo(false)).body("photoTextSearch", equalTo(false));

        when(weatherConfiguration.isEnabled()).thenReturn(false);
        given().auth().oauth2(token).get(PATH + "/capabilities").then().statusCode(200)
                .body("weather", equalTo(false)).body("photos", equalTo(false)).body("photoTextSearch", equalTo(false));
    }

    @Test
    void capabilitiesRequireAuthenticationAndReadScope() {
        var expiry = Instant.now().plusSeconds(3600);
        String read = apiTokenService.createToken(owner.getId(), "search-read", expiry,
                List.of("read"), "127.0.0.1").getToken();
        String ingest = apiTokenService.createToken(owner.getId(), "search-ingest", expiry,
                List.of("gps:ingest"), "127.0.0.1").getToken();

        given().get(PATH + "/capabilities").then().statusCode(401);
        given().header("X-API-Key", read).get(PATH + "/capabilities").then().statusCode(200);
        given().header("X-API-Key", ingest).get(PATH + "/capabilities").then().statusCode(403)
                .header("X-GeoPulse-Required-Scope", "read");
    }

    @Test
    void attributesOverlapAndZeroDurationByProfileMidnight() {
        assertThat(entityManager.createNativeQuery("SELECT current_setting('TimeZone')").getSingleResult())
                .isEqualTo("Pacific/Honolulu");
        QuarkusTransaction.joiningExisting().run(() -> {
            var place = favorite(owner, "Station", "Boston", "United States");
            seed.stay(owner, place, instant("2025-01-01T04:50:00Z"), 1200);
            seed.stay(owner, place, instant("2025-01-02T04:50:00Z"), 600);
            seed.stay(owner, place, instant("2025-01-03T05:00:00Z"), 0);
            seed.trip(owner, instant("2025-01-04T05:00:00Z"), 0, 0, "WALK");
        });

        Response response = search(Map.of());
        assertDates(response, "2025-01-04", "2025-01-03", "2025-01-01", "2024-12-31");
        response.then()
                .body("timezone", equalTo(ZONE))
                .body("days[2].counts.stays", equalTo(2))
                .body("days[3].evidence[0].startUtc", equalTo("2025-01-01T04:50:00Z"))
                .body("days[3].evidence[0].endUtc", equalTo("2025-01-01T05:00:00Z"));
        assertDates(search(Map.of("fromDate", "2025-01-03", "toDate", "2025-01-03")), "2025-01-03");
        assertDates(search(Map.of("fromDate", "2025-01-04", "toDate", "2025-01-04")), "2025-01-04");
    }

    @Test
    void resolvesBothDstTransitionsAtLocalMidnight() {
        seed.note(owner, "Fall's extra hour", instant("2025-11-03T04:30:00Z"), null, null);
        seed.note(owner, "Spring evening", instant("2025-03-10T03:59:00Z"), null, null);
        Response response = search(Map.of());
        assertDates(response, "2025-11-02", "2025-03-09");
        response.then()
                .body("days[0].startUtc", equalTo("2025-11-02T04:00:00Z"))
                .body("days[0].endUtc", equalTo("2025-11-03T05:00:00Z"))
                .body("days[1].startUtc", equalTo("2025-03-09T05:00:00Z"))
                .body("days[1].endUtc", equalTo("2025-03-10T04:00:00Z"));
    }

    @Test
    void usesNonWholeHourFixedOffsetForDayAndEvidence() {
        QuarkusTransaction.joiningExisting().run(() -> {
            entityManager.find(UserEntity.class, owner.getId()).setTimezone("+05:30");
            var place = favorite(owner, "Station", null, null);
            seed.stay(owner, place, instant("2025-03-01T18:29:59Z"), 1);
            seed.stay(owner, place, instant("2025-03-01T19:00:00Z"), 60);
        });

        Response response = search(Map.of("fromDate", "2025-03-01", "toDate", "2025-03-02"));
        assertDates(response, "2025-03-02", "2025-03-01");
        response.then()
                .body("timezone", equalTo("+05:30"))
                .body("days[0].startUtc", equalTo("2025-03-01T18:30:00Z"))
                .body("days[0].counts.stays", equalTo(1))
                .body("days[0].evidence[0].startUtc", equalTo("2025-03-01T19:00:00Z"))
                .body("days[1].counts.stays", equalTo(1))
                .body("days[1].evidence[0].startUtc", equalTo("2025-03-01T18:29:59Z"))
                .body("days[1].evidence[0].endUtc", equalTo("2025-03-01T18:30:00Z"));
    }

    @Test
    void handlesATimezoneThatMovesBackAcrossMidnight() {
        QuarkusTransaction.joiningExisting().run(() ->
                entityManager.find(UserEntity.class, owner.getId()).setTimezone("America/St_Johns"));
        seed.note(owner, "During the repeated hour", instant("2009-11-01T02:45:00Z"), null, null);

        Response response = search(Map.of("fromDate", "2009-10-31", "toDate", "2009-11-01"));
        assertDates(response, "2009-11-01");
        response.then().body("days[0].startUtc", equalTo("2009-11-01T02:30:00Z"))
                .body("days[0].counts.notes", equalTo(1));
        assertDates(search(Map.of("fromDate", "2009-11-01", "toDate", "2009-11-01")), "2009-11-01");
    }

    @Test
    void notesUseTheirEventTimeAndLabelEndsDoNotIncludeTheNextDay() {
        long[] labels = QuarkusTransaction.joiningExisting().call(() -> {
            var stay = seed.stay(owner, favorite(owner, "Home", null, null), instant("2025-08-01T10:00:00Z"), 1200);
            var note = seed.note(owner, "Anchored note", instant("2025-08-02T10:00:00Z"), null, null);
            note.setAnchorType(NoteAnchorType.STAY);
            note.setStay(stay);
            seed.note(owner, "Other note", instant("2025-08-03T10:00:00Z"), null, null);
            var closed = label(owner, "First", "2025-08-01T00:00:00Z", "2025-08-02T04:00:00Z");
            var open = label(owner, "Second", "2025-08-02T04:00:00Z", null);
            return new long[]{closed.getId(), open.getId()};
        });

        assertDates(search(Map.of("text", "Anchored note")), "2025-08-02");
        assertDates(search(Map.of("labelIds", List.of(labels[0]))), "2025-08-01");
        assertDates(search(Map.of("labelIds", List.of(labels[1]))), "2025-08-03", "2025-08-02");
        assertDates(search(Map.of("labelIds", List.of(labels[0], labels[1]))), "2025-08-03", "2025-08-02", "2025-08-01");
    }

    @Test
    void requiresOneTripOneStayAndOneSampleForTheirRespectiveGroups() {
        long placeId = QuarkusTransaction.joiningExisting().call(() -> {
            var park = favorite(owner, "Park", "Cambridge", "United States");
            var home = favorite(owner, "Home", "Cambridge", "United Kingdom");
            seed.stay(owner, park, instant("2025-05-01T09:00:00Z"), 60);
            seed.stay(owner, home, instant("2025-05-01T10:00:00Z"), 3600);
            seed.trip(owner, instant("2025-05-01T12:00:00Z"), 500, 400, "WALK");
            seed.trip(owner, instant("2025-05-01T13:00:00Z"), 20000, 1000, "CAR");
            seed.weatherSample(owner, instant("2025-05-01T12:00:00Z"), 50, 30, 5).setRain(1.0);
            seed.weatherSample(owner, instant("2025-05-01T13:00:00Z"), 50, 30, 20);
            seed.stay(owner, park, instant("2025-05-02T09:00:00Z"), 3600);
            seed.trip(owner, instant("2025-05-02T12:00:00Z"), 12000, 9000, "WALK");
            seed.weatherSample(owner, instant("2025-05-02T12:00:00Z"), 50, 30, 21).setWeatherCode(51);
            seed.note(owner, "Picnic", instant("2025-05-02T12:20:00Z"), null, null);
            return park.getId();
        });
        var places = List.of(Map.of("type", "FAVORITE", "id", placeId));
        var stay = Map.of("minDurationSeconds", 900);
        var trip = Map.of("types", List.of("WALK", "BOAT"), "minDistanceMeters", 10000, "minDurationSeconds", 500);
        var weather = Map.of("conditions", List.of("RAIN"), "minTempC", 15, "maxTempC", 22);

        assertDates(search(Map.of("places", places, "stay", stay)), "2025-05-02");
        assertDates(search(Map.of("trip", trip)), "2025-05-02");
        assertDates(search(Map.of("weather", weather)), "2025-05-02");
        assertDates(search(Map.of("text", "Picnic", "weather", weather, "places", places, "stay", stay, "trip", trip,
                "hasNote", true)), "2025-05-02");
        assertDates(search(Map.of("places", List.of(Map.of("type", "CITY", "name", "Cambridge", "country", "United Kingdom")))),
                "2025-05-01");
        assertDates(search(Map.of("places", List.of(Map.of("type", "COUNTRY", "name", "United States")))),
                "2025-05-02", "2025-05-01");
        assertDates(search(Map.of("hasNote", false)), "2025-05-01");
    }

    @Test
    void matchesLiteralTextAcrossOwnedSourcesAndExcludesDeletedAndRemoteNotes() {
        QuarkusTransaction.joiningExisting().run(() -> {
            var place = favorite(owner, "Museum Favorite", "Québec", "Canada");
            var stay = seed.stay(owner, place, instant("2025-02-01T15:00:00Z"), 60);
            stay.setLocationName("Main Hall");
            stay.setVisitName("Afternoon tour");
            var note = seed.note(owner, "Journal", instant("2025-02-02T15:00:00Z"), null, null);
            note.setContentMarkdown("Pack list 100%_done\\trail");
            seed.note(owner, "Decoy", instant("2025-02-03T15:00:00Z"), null, null)
                    .setContentMarkdown("Pack list 100AxDonetrail");
            seed.note(owner, "Deleted diary", instant("2025-02-01T18:00:00Z"), null, null)
                    .setDeletedAt(instant("2025-02-09T15:00:00Z"));
            label(owner, "Winter trip", "2025-02-03T05:00:00Z", null);
            entityManager.find(UserEntity.class, owner.getId()).setMemosPreferences(MemosPreferences.builder()
                    .enabled(true).serverUrl("http://memos.invalid").apiKey("test-key").build());
        });
        var memo = new MemosMemo();
        memo.setContent("Remote diary");
        when(memosClient.listMemosAllPages(anyString(), anyString(), any(), any(), anyInt(), anyList()))
                .thenReturn(List.of(memo));

        for (String text : List.of("mAiN hAlL", "museum favorite", "québec", "afternoon tour", "canada")) {
            assertDates(search(Map.of("text", text)), "2025-02-01");
        }
        for (String text : List.of("pack list 100%_done\\trail", "%", "_", "\\")) {
            assertDates(search(Map.of("text", text)), "2025-02-02");
        }
        assertDates(search(Map.of("text", "Winter trip")), "2025-02-03");
        assertDates(search(Map.of("text", "Main\0Hall")));
        assertDates(search(Map.of("places", List.of(Map.of("type", "CITY", "name", "Qué\0bec")))));
        assertDates(search(Map.of("text", "Deleted diary")));
        assertDates(search(Map.of("text", "Remote diary")));
        verifyNoInteractions(memosClient);
    }

    @Test
    void textMatchAnswersExactlyWhetherTextSearchFindsDays() {
        QuarkusTransaction.joiningExisting().run(() -> {
            var place = favorite(owner, "Museum Favorite", "Québec", "Canada");
            seed.stay(owner, place, instant("2025-02-01T15:00:00Z"), 60).setLocationName("Main Hall");
            seed.note(owner, "Journal", instant("2025-02-02T15:00:00Z"), null, null).setContentMarkdown("100%_done");
            seed.note(owner, "Deleted diary", instant("2025-02-01T18:00:00Z"), null, null)
                    .setDeletedAt(instant("2025-02-09T15:00:00Z"));
            seed.note(owner, "Future plan", Instant.now().plus(java.time.Duration.ofDays(3)), null, null);
            label(owner, "Winter trip", "2025-02-02T05:00:00Z", "2025-02-03T05:00:00Z");
            label(owner, "Empty label", "2024-06-01T05:00:00Z", "2024-06-02T05:00:00Z");
            seed.note(seed.user("search-text-other", "UTC"), "Other note", instant("2025-02-01T15:00:00Z"), null, null);
        });
        var expected = new java.util.LinkedHashMap<String, Boolean>();
        for (String text : List.of("main hall", "québec", "canada", "100%_done", "  winter  ", "%")) {
            expected.put(text, true);
        }
        for (String text : List.of("QWE", "100A_done", "Deleted diary", "Future plan", "Empty label", "Other note", "Main\0Hall")) {
            expected.put(text, false);
        }
        expected.forEach((text, matches) -> {
            assertThat(search(Map.of("text", text)).jsonPath().getList("days").isEmpty()).as(text).isEqualTo(!matches);
            textMatch(text).then().statusCode(200).body("matches", equalTo(matches));
        });
        textMatch("  ").then().statusCode(400).body("detail", containsString("text"));
        textMatch("x".repeat(201)).then().statusCode(400).body("detail", containsString("text"));
        given().queryParam("text", "Main Hall").get(PATH + "/text-match").then().statusCode(401);
    }

    @Test
    void trimsTextBeforeMatchingAndHashingWithoutChangingInternalWhitespace() {
        seed.note(owner, "Picnic", instant("2025-05-02T12:00:00Z"), null, null);
        seed.note(owner, "Picnic  basket", instant("2025-05-01T12:00:00Z"), null, null);
        Response first = post(Map.of("query", query(Map.of("text", "  Picnic  ")), "limit", 1));
        assertDates(first, "2025-05-02");
        first.then().body("query.text", equalTo("Picnic"));
        assertDates(post(Map.of("query", query(Map.of("text", "Picnic")), "cursor",
                first.jsonPath().getString("nextCursor"))), "2025-05-01");
        assertDates(search(Map.of("text", "  Picnic  basket  ")), "2025-05-01");
        assertDates(search(Map.of("text", "Picnic basket")));
    }

    @Test
    void excludesOtherUsersSourcesAndChecksSharedGeocodingVisibility() {
        long[] ids = QuarkusTransaction.joiningExisting().call(() -> {
            UserEntity other = seed.user("search-other", "UTC");
            var otherFavorite = favorite(other, "Other stay", "City", "Country");
            var shared = seed.geocoding(null, "Shared streets", "Boston", "United States", 45, 30);
            var hidden = seed.geocoding(null, "Other shared streets", "Lviv", "Ukraine", 46, 31);
            var copied = seed.geocoding(owner, "Owned copy", "Kyiv", "Ukraine", 47, 32);
            seed.stay(owner, shared, instant("2025-04-01T12:00:00Z"), 600);
            seed.stay(other, hidden, instant("2025-04-01T12:00:00Z"), 600);
            seed.stay(other, otherFavorite, instant("2025-04-01T15:00:00Z"), 500);
            seed.trip(other, instant("2025-04-01T15:00:00Z"), 12000, 9000, "WALK");
            seed.note(other, "Other note", instant("2025-04-01T15:00:00Z"), null, null);
            var otherLabel = label(other, "Other label", "2025-04-01T10:00:00Z", null);
            seed.weatherSample(other, instant("2025-04-01T13:00:00Z"), 50, 30, 20).setRain(10.0);
            return new long[]{shared.getId(), hidden.getId(), copied.getId(), otherFavorite.getId(), otherLabel.getId()};
        });
        Response response = search(Map.of());
        assertDates(response, "2025-04-01");
        assertThat(response.jsonPath().getList("days[0].evidence.kind", String.class)).containsExactly("STAY");
        for (String text : List.of("Other stay", "Other note", "Other label", "Other shared streets")) {
            assertDates(search(Map.of("text", text)));
        }
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("RAIN")))));
        assertDates(search(Map.of("trip", Map.of("types", List.of("WALK")))));
        assertDates(search(place("GEOCODING", ids[0])), "2025-04-01");
        assertDates(search(place("GEOCODING", ids[2])));
        invalid(post(Map.of("query", query(place("GEOCODING", ids[1])))), "places");
        invalid(post(Map.of("query", query(place("GEOCODING", -1)))), "places");
        invalid(post(Map.of("query", query(place("FAVORITE", ids[3])))), "places");
        invalid(post(Map.of("query", query(Map.of("labelIds", List.of(ids[4]))))), "labelIds");
    }

    @Test
    void onlyLocalNotesStaysAndTripsCreateBaseDays() {
        long labelId = QuarkusTransaction.joiningExisting().call(() -> {
            var entry = label(owner, "Label day", "2025-06-01T08:00:00Z", "2025-06-02T04:00:00Z");
            seed.weatherSample(owner, instant("2025-06-02T13:00:00Z"), 50, 30, 20).setSnowfall(1.0);
            seed.note(owner, "Solo note", instant("2025-06-03T15:00:00Z"), null, null);
            return entry.getId();
        });
        assertDates(search(Map.of("fromDate", "2025-06-01", "toDate", "2025-06-04")), "2025-06-03");
        assertDates(search(Map.of("fromDate", "2025-06-01", "labelIds", List.of(labelId))));
        assertDates(search(Map.of("fromDate", "2025-06-01", "weather", Map.of("conditions", List.of("SNOW")))));
        assertDates(search(Map.of("hasNote", true)), "2025-06-03");
    }

    @Test
    void weatherRequiresKnownFieldsAndDisabledWeatherReportsItsStatus() {
        seed.note(owner, "Missing weather", instant("2025-07-01T15:00:00Z"), null, null);
        seed.note(owner, "Missing precipitation", instant("2025-07-02T15:00:00Z"), null, null);
        seed.weatherSample(owner, instant("2025-07-02T12:00:00Z"), 50, 30, 1);
        seed.note(owner, "Snow showers", instant("2025-07-03T15:00:00Z"), null, null);
        QuarkusTransaction.joiningExisting().run(() ->
                seed.weatherSample(owner, instant("2025-07-03T12:00:00Z"), 50, 30, 0).setWeatherCode(85));
        seed.note(owner, "Long ago", instant("2024-01-01T15:00:00Z"), null, null);
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("SNOW")))), "2025-07-03");

        when(weatherConfiguration.isEnabled()).thenReturn(false);
        Response disabled = search(Map.of("weather", Map.of("conditions", List.of("SNOW"))));
        assertDates(disabled);
        disabled.then().body("sourceStatus.weather", equalTo("DISABLED")).body("complete", equalTo(true));
        var unfiltered = search(Map.of());
        assertDates(unfiltered, "2025-07-03", "2025-07-02", "2025-07-01", "2024-01-01");
        assertThat(unfiltered.jsonPath().getList("days.evidence.kind.flatten()", String.class)).doesNotContain("WEATHER");
    }

    @Test
    void skyConditionsNeedMostDaylightSamplesWhilePrecipitationNeedsOne() {
        // Samples at 50°N 30°E: the sun is up from about 02:00 to 18:00 UTC in June, so 23:00 and 00:30 UTC are night.
        QuarkusTransaction.joiningExisting().run(() -> {
            sky("2025-06-10", 0, 1, 3);
            seed.weatherSample(owner, instant("2025-06-10T23:00:00Z"), 50, 30, 15).setWeatherCode(3);
            seed.weatherSample(owner, instant("2025-06-11T00:30:00Z"), 50, 30, 15).setWeatherCode(3);
            sky("2025-06-11", 0, 3, 3);
            sky("2025-06-12", 0, 2, 3);
            seed.weatherSample(owner, instant("2025-06-12T16:00:00Z"), 50, 30, 9).setRain(2.0);
            sky("2025-06-13", 2, 2, 0);
            seed.note(owner, "Clear night", instant("2025-06-14T15:00:00Z"), null, null);
            seed.weatherSample(owner, instant("2025-06-14T23:00:00Z"), 50, 30, 15).setWeatherCode(0);
        });

        assertDates(search(Map.of("weather", Map.of("conditions", List.of("SUNNY")))), "2025-06-10");
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("CLOUDY")))), "2025-06-11");
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("PARTLY_CLOUDY")))), "2025-06-13");
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("SUNNY", "CLOUDY")))), "2025-06-11", "2025-06-10");
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("RAIN")))), "2025-06-12");
        // Temperature must hold on a sample of the matched sky: the only 26°C sample on the 10th is cloudy.
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("SUNNY"), "minTempC", 25))));
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("SUNNY"), "minTempC", 22))), "2025-06-10");
        assertDates(search(Map.of("weather", Map.of("conditions", List.of("RAIN"), "minTempC", 10))));

        Response sunny = search(Map.of("weather", Map.of("conditions", List.of("SUNNY"))));
        String witness = "days[0].evidence.find { it.kind == 'WEATHER' }";
        sunny.then().body(witness + ".startUtc", equalTo("2025-06-10T10:00:00Z"))
                .body(witness + ".metrics.weatherCode", equalTo(0));
        assertThat(sunny.jsonPath().getList(witness + ".matched", String.class)).containsExactly("weather");
    }

    @Test
    void skyWithTemperatureNeedsASampleOfThatSkyInRangeAndShowsIt() {
        // 50°N 30°E in June: all three samples are in daylight. Two sunny at 15°C, one cloudy at 25°C.
        QuarkusTransaction.joiningExisting().run(() -> {
            seed.note(owner, "Warm cloud", instant("2025-06-20T15:00:00Z"), null, null);
            seed.weatherSample(owner, instant("2025-06-20T08:00:00Z"), 50, 30, 25).setWeatherCode(3);
            seed.weatherSample(owner, instant("2025-06-20T10:00:00Z"), 50, 30, 15).setWeatherCode(0);
            seed.weatherSample(owner, instant("2025-06-20T12:00:00Z"), 50, 30, 15).setWeatherCode(1);
            seed.note(owner, "Warm sun", instant("2025-06-21T15:00:00Z"), null, null);
            seed.weatherSample(owner, instant("2025-06-21T08:00:00Z"), 50, 30, 26).setWeatherCode(3);
            seed.weatherSample(owner, instant("2025-06-21T10:00:00Z"), 50, 30, 15).setWeatherCode(0);
            seed.weatherSample(owner, instant("2025-06-21T12:00:00Z"), 50, 30, 22).setWeatherCode(1);
        });
        String witness = "days[0].evidence.find { it.kind == 'WEATHER' }";

        // The sunny day is too cool in every sunny sample; only the cloudy minority is warm.
        Response warmSunny = search(Map.of("weather", Map.of("conditions", List.of("SUNNY"), "minTempC", 20)));
        assertDates(warmSunny, "2025-06-21");
        warmSunny.then().body(witness + ".startUtc", equalTo("2025-06-21T12:00:00Z"))
                .body(witness + ".metrics.weatherCode", equalTo(1));
        assertThat(warmSunny.jsonPath().getList(witness + ".matched", String.class)).containsExactly("weather");

        // With both skies asked, the cloudy minority sample is never the witness of a sunny day.
        Response either = search(Map.of("toDate", "2025-06-20", "weather", Map.of("conditions", List.of("SUNNY", "CLOUDY"))));
        assertDates(either, "2025-06-20");
        either.then().body(witness + ".startUtc", equalTo("2025-06-20T10:00:00Z"))
                .body(witness + ".metrics.weatherCode", equalTo(0));
    }

    @Test
    void weatherEvidenceNamesTheConditionItWasCountedFor() {
        QuarkusTransaction.joiningExisting().run(() -> {
            seed.note(owner, "Sleet", instant("2025-06-25T15:00:00Z"), null, null);
            var sleet = seed.weatherSample(owner, instant("2025-06-25T12:00:00Z"), 50, 30, 1);
            sleet.setWeatherCode(3);
            sleet.setRain(1.0);
            sleet.setSnowfall(0.5);
            seed.note(owner, "Sun shower", instant("2025-06-26T15:00:00Z"), null, null);
            seed.weatherSample(owner, instant("2025-06-26T10:00:00Z"), 50, 30, 20).setWeatherCode(1);
            seed.weatherSample(owner, instant("2025-06-26T12:00:00Z"), 50, 30, 20).setWeatherCode(0);
        });
        String weather = "days[0].evidence.find { it.kind == 'WEATHER' }";
        Map<String, String> sleetDay = Map.of("fromDate", "2025-06-25", "toDate", "2025-06-25");

        for (String condition : List.of("RAIN", "SNOW")) {
            var response = search(Map.of("fromDate", "2025-06-25", "toDate", "2025-06-25",
                    "weather", Map.of("conditions", List.of(condition))));
            assertDates(response, "2025-06-25");
            response.then().body(weather + ".title", equalTo(condition));
        }
        var sunny = search(Map.of("fromDate", "2025-06-26", "toDate", "2025-06-26",
                "weather", Map.of("conditions", List.of("RAIN", "SUNNY"))));
        assertDates(sunny, "2025-06-26");
        sunny.then().body(weather + ".title", equalTo("SUNNY")).body(weather + ".metrics.weatherCode", equalTo(1));
        // Without a weather filter nothing was matched, so no condition is claimed.
        search(sleetDay).then().body(weather + ".title", nullValue());
    }

    @Test
    void weatherSummaryPrefersPrecipitationThenTemperatureAndStillShowsAFilterWitness() {
        seed.note(owner, "Weather check", instant("2025-07-04T15:00:00Z"), null, null);
        QuarkusTransaction.joiningExisting().run(() -> {
            seed.weatherSample(owner, instant("2025-07-04T10:00:00Z"), 50, 30, 30);
            seed.weatherSample(owner, instant("2025-07-04T11:00:00Z"), 50, 30, 2).setSnowfall(4.0);
            var mixed = seed.weatherSample(owner, instant("2025-07-04T12:00:00Z"), 50, 30, 5);
            mixed.setRain(3.0);
            mixed.setSnowfall(1.0);
            seed.weatherSample(owner, instant("2025-07-04T13:00:00Z"), 50, 30, 15).setRain(3.0);
        });
        String summary = "days[0].evidence.find { it.kind == 'WEATHER' }";
        search(Map.of()).then().statusCode(200).body(summary + ".startUtc", equalTo("2025-07-04T12:00:00Z"));
        search(Map.of("weather", Map.of("conditions", List.of("RAIN"), "minTempC", 10)))
                .then().statusCode(200).body(summary + ".startUtc", equalTo("2025-07-04T13:00:00Z"));
    }

    @Test
    void prefersWitnessesBeforeCappingEvidenceAndKeepsWholeEventMetrics() {
        long witness = QuarkusTransaction.joiningExisting().call(() -> {
            var place = favorite(owner, "Gallery", "Boston", "United States");
            for (int i = 0; i < 6; i++) {
                Instant start = instant("2025-08-02T05:00:00Z").plusSeconds(i * 600L);
                seed.stay(owner, place, start, 500);
                seed.trip(owner, start, 100, 500, "WALK");
                seed.note(owner, "Visit " + i, start, null, null);
                label(owner, "Label " + i, start.toString(), null);
                seed.weatherSample(owner, start, 50, 30, 15);
            }
            seed.weatherSample(owner, instant("2025-08-03T00:00:00Z"), 50, 30, 20).setRain(1.0);
            return seed.stay(owner, place, instant("2025-08-03T03:00:00Z"), 7200).getId();
        });
        Response response = search(Map.of("toDate", "2025-08-02", "stay", Map.of("minDurationSeconds", 7000),
                "weather", Map.of("conditions", List.of("RAIN"))));
        assertDates(response, "2025-08-02");
        String firstStay = "days[0].evidence.find { it.kind == 'STAY' }";
        response.then()
                .body("days[0].counts.stays", equalTo(7))
                .body("days[0].counts.trips", equalTo(6))
                .body("days[0].counts.notes", equalTo(6))
                .body("days[0].hasMore.STAY", equalTo(true))
                .body("days[0].hasMore.TRIP", equalTo(true))
                .body("days[0].hasMore.NOTE", equalTo(true))
                .body("days[0].hasMore.LABEL", equalTo(true))
                .body("days[0].hasMore.WEATHER", equalTo(true))
                .body("days[0].evidence.findAll { it.kind == 'STAY' }.size()", equalTo(5))
                .body("days[0].evidence.findAll { it.kind == 'TRIP' }.size()", equalTo(5))
                .body("days[0].evidence.findAll { it.kind == 'NOTE' }.size()", equalTo(3))
                .body("days[0].evidence.findAll { it.kind == 'LABEL' }.size()", equalTo(5))
                .body("days[0].evidence.findAll { it.kind == 'WEATHER' }.size()", equalTo(1))
                .body(firstStay + ".id", equalTo((int) witness))
                .body(firstStay + ".startUtc", equalTo("2025-08-03T03:00:00Z"))
                .body(firstStay + ".endUtc", equalTo("2025-08-03T04:00:00Z"))
                .body(firstStay + ".metrics.durationSeconds", equalTo(7200))
                .body(firstStay + ".metrics.clippedDurationSeconds", equalTo(3600))
                .body("days[0].evidence.find { it.kind == 'WEATHER' }.startUtc", equalTo("2025-08-03T00:00:00Z"));
        assertThat(response.jsonPath().getList(firstStay + ".matched", String.class)).containsExactly("stay");
    }

    @Test
    void keysetPagesFreezeTheRangeAndRejectQueryAndTimezoneChanges() {
        seed.note(owner, "Third", instant("2025-09-03T15:00:00Z"), null, null);
        seed.note(owner, "Second", instant("2025-09-02T15:00:00Z"), null, null);
        seed.note(owner, "First", instant("2025-09-01T15:00:00Z"), null, null);
        Response first = post(Map.of("query", query(Map.of("places", List.of(), "trip", Map.of("types", List.of()))),
                "limit", 1));
        assertDates(first, "2025-09-03");
        first.then().body("complete", equalTo(true)).body("query.places", nullValue()).body("query.trip", nullValue());
        String cursor = first.jsonPath().getString("nextCursor");
        assertThat(cursor).isNotBlank();

        seed.note(owner, "Inserted before resolved lower bound", instant("2025-08-30T15:00:00Z"), null, null);
        Response second = post(Map.of("query", query(Map.of()), "limit", 2, "cursor", cursor));
        assertDates(second, "2025-09-02", "2025-09-01");
        second.then().body("nextCursor", nullValue()).body("complete", equalTo(true));
        assertThat(first.jsonPath().getString("query.toDate")).isNull();

        invalid(post(Map.of("query", query(Map.of("text", "First")), "cursor", cursor)), "cursor");
        QuarkusTransaction.joiningExisting().run(() -> entityManager.find(UserEntity.class, owner.getId()).setTimezone("UTC"));
        invalid(post(Map.of("query", query(Map.of()), "cursor", cursor)), "cursor");
    }

    static Stream<String[]> invalidQueries() {
        return Stream.of(
                new String[]{"{\"query\":{},\"maxResults\":10}", "maxResults"},
                new String[]{"{\"query\":{\"hasNotes\":true}}", "query.hasNotes"},
                new String[]{"{\"query\":{\"trip\":{\"minDistance\":10}}}", "query.trip.minDistance"},
                new String[]{"{\"query\":{\"version\":2}}", "version"},
                new String[]{"{\"query\":{\"version\":1,\"fromDate\":\"2025-2-01\"}}", "fromDate"},
                new String[]{"{\"query\":{\"version\":1,\"toDate\":\"2025-02-29\"}}", "toDate"},
                new String[]{"{\"query\":{\"version\":1,\"fromDate\":\"2025-05-02\",\"toDate\":\"2025-05-01\"}}", "fromDate"},
                new String[]{"{\"query\":{\"version\":1},\"limit\":0}", "limit"},
                new String[]{"{\"query\":{\"version\":1},\"limit\":51}", "limit"},
                new String[]{"{\"query\":{\"version\":1},\"limit\":2.5}", "limit"},
                new String[]{"{\"query\":{\"version\":1,\"text\":\"\"}}", "text"},
                new String[]{"{\"query\":{\"version\":1,\"text\":\"  \\t  \"}}", "text"},
                new String[]{"{\"query\":{\"version\":1,\"text\":123}}", "text"},
                new String[]{"{\"query\":{\"version\":1,\"text\":\"" + "x".repeat(201) + "\"}}", "text"},
                new String[]{"{\"query\":{\"version\":1,\"stay\":{\"minDurationSeconds\":-1}}}", "minDurationSeconds"},
                new String[]{"{\"query\":{\"version\":1,\"trip\":{\"minDurationSeconds\":-1}}}", "minDurationSeconds"},
                new String[]{"{\"query\":{\"version\":1,\"trip\":{\"minDistanceMeters\":-1}}}", "minDistanceMeters"},
                new String[]{"{\"query\":{\"version\":1,\"trip\":{\"types\":[\"HIKE\"]}}}", "types"},
                new String[]{"{\"query\":{\"version\":1,\"trip\":{\"types\":[0]}}}", "types"},
                new String[]{"{\"query\":{\"version\":1,\"places\":[{\"type\":\"UNKNOWN\"}]}}", "type"},
                new String[]{"{\"query\":{\"version\":1,\"places\":[{\"type\":\"CITY\"}]}}", "name"},
                new String[]{"{\"query\":{\"version\":1,\"places\":[{\"type\":\"COUNTRY\",\"name\":\" \"}]}}", "name"},
                new String[]{"{\"query\":{\"version\":1,\"places\":[{\"type\":\"FAVORITE\"}]}}", "id"},
                new String[]{"{\"query\":{\"version\":1,\"labelIds\":[" + "1,".repeat(20) + "1]}}", "labelIds"},
                new String[]{"{\"query\":{\"version\":1,\"weather\":{\"minTempC\":5,\"maxTempC\":4}}}", "minTempC"},
                new String[]{"{\"query\":{\"version\":1,\"weather\":{\"conditions\":[\"HAIL\"]}}}", "conditions"},
                new String[]{"{\"query\":{\"version\":1,\"weather\":{\"conditions\":\"RAIN\"}}}", "conditions"},
                new String[]{"{\"query\":{\"version\":1,\"hasNote\":\"true\"}}", "hasNote"},
                new String[]{"{\"query\":{\"version\":1,\"weather\":{\"rain\":true}}}", "query.weather.rain"},
                new String[]{"{\"query\":{\"photos\":{\"hasPhotos\":false,\"text\":\"beach\"}}}", "photos.hasPhotos"},
                new String[]{"{\"query\":{\"photos\":{\"hasPhotos\":\"true\"}}}", "photos.hasPhotos"},
                new String[]{"{\"query\":{\"photos\":{\"text\":\"  \"}}}", "photos.text"},
                new String[]{"{\"query\":{\"photos\":{\"text\":123}}}", "photos.text"},
                new String[]{"{\"query\":{\"photos\":{\"text\":\"" + "x".repeat(201) + "\"}}}", "photos.text"},
                new String[]{"{\"query\":{\"version\":1},\"cursor\":\"invalid!\"}", "cursor"}
        );
    }

    @ParameterizedTest
    @MethodSource("invalidQueries")
    void validatesRequest(String body, String field) {
        invalid(post(body), field);
    }

    @Test
    void normalizesEmptyPhotoFiltersAndReportsUnconfiguredImmich() {
        seed.note(owner, "Photo trip", instant("2025-07-01T15:00:00Z"), null, null);
        for (String photos : List.of("null", "{}")) {
            var result = post("{\"query\":{\"photos\":" + photos + "}}");
            assertDates(result, "2025-07-01");
            result.then().body("query.photos", nullValue()).body("sourceStatus.photos", equalTo("NOT_CONFIGURED"));
        }
        var result = search(Map.of("photos", Map.of("text", "  mountains  ")));
        assertDates(result);
        result.then().body("query.photos.text", equalTo("mountains")).body("query.photos.hasPhotos", equalTo(true))
                .body("sourceStatus.photos", equalTo("NOT_CONFIGURED")).body("approximate", equalTo(false));
    }

    private Response search(Map<String, ?> filters) {
        return post(Map.of("query", query(filters)));
    }

    private Response textMatch(String text) {
        return given().auth().oauth2(token).queryParam("text", text).get(PATH + "/text-match");
    }

    private Response post(Object body) {
        return given().auth().oauth2(token).contentType(ContentType.JSON).body(body).post(PATH);
    }

    private static Map<String, Object> query(Map<String, ?> filters) {
        var query = new java.util.LinkedHashMap<String, Object>(filters);
        query.put("version", 1);
        return query;
    }

    private static void assertDates(Response response, String... dates) {
        response.then().statusCode(200);
        assertThat(response.jsonPath().getList("days.date", String.class)).containsExactly(dates);
    }

    private static void invalid(Response response, String field) {
        response.then().statusCode(400).body("detail", containsString(field));
    }

    private static Map<String, ?> place(String type, long id) {
        return Map.of("places", List.of(Map.of("type", type, "id", id)));
    }

    private FavoritesEntity favorite(UserEntity user, String name, String city, String country) {
        return seed.favorite(user, name, city, country, 50, 30);
    }

    private TimelineLabelEntity label(UserEntity user, String name, String start, String end) {
        var label = TimelineLabelEntity.builder().user(user).name(name).startTime(instant(start))
                .endTime(end == null ? null : instant(end)).build();
        entityManager.persist(label);
        return label;
    }

    /** A day with a note and daylight samples at 10:00, 12:00 and 14:00 UTC with these weather codes. */
    private void sky(String date, int... codes) {
        seed.note(owner, "Sky " + date, instant(date + "T15:00:00Z"), null, null);
        for (int i = 0; i < codes.length; i++) {
            seed.weatherSample(owner, instant(date + "T1" + (2 * i) + ":00:00Z"), 50, 30, 20 + 3 * i).setWeatherCode(codes[i]);
        }
    }

    private static Instant instant(String value) {
        return Instant.parse(value);
    }
}
