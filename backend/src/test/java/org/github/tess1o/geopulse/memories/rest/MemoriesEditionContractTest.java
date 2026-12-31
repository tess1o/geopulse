package org.github.tess1o.geopulse.memories.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.path.json.JsonPath;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.geocoding.model.ReverseGeocodingLocationEntity;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.timelinelabels.model.entity.TimelineLabelEntity;
import org.github.tess1o.geopulse.trips.model.entity.TripEntity;
import org.github.tess1o.geopulse.trips.model.entity.TripStatus;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.service.UserService;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Test;

import java.time.DayOfWeek;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.List;
import java.util.Map;
import java.util.function.Predicate;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

/**
 * HTTP contract for {@code /api/v1/memories}. Histories are seeded around past editions, so the tests do not depend
 * on today's date: the week of Sunday 14 Dec 2025 and, for the new year, of Sunday 28 Dec 2025.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class MemoriesEditionContractTest {

    private static final String MEMORIES = "/api/v1/memories";
    private static final String PASSWORD = "password123";
    private static final String EDITION = "2025-12-14";
    private static final ZoneId KYIV_ZONE = ZoneId.of("Europe/Kyiv");
    private static final int GEONAME_ID_BASE = 990_000_000;

    @Inject UserService userService;
    @Inject AuthenticationService authenticationService;
    @Inject TimelineSeeder seed;
    @Inject TimelineTripRepository timelineTripRepository;
    @Inject EntityManager entityManager;

    private UserEntity user;
    private String token;
    private ZoneId zone = KYIV_ZONE;

    @AfterEach
    void deleteSeededCities() {
        QuarkusTransaction.requiringNew().run(() -> entityManager
                .createNativeQuery("DELETE FROM geonames_city WHERE geonameid > :base")
                .setParameter("base", GEONAME_ID_BASE).executeUpdate());
    }

    @Test
    void aJourneyThreeYearsAgoThisWeekIsOneCardWithItsFirstVisits() {
        signIn("Europe/Kyiv");
        var home = home();
        var lisbon = place("Hotel Lisbon", "Lisbon", "Portugal", 38.7223, -9.1393);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-15"))
                    || day.isAfter(date("2022-12-18")));
            for (LocalDate day = date("2022-12-15"); !day.isAfter(date("2022-12-18")); day = day.plusDays(1)) {
                stay(lisbon, at(day, "19:00"), Duration.ofHours(13));
            }
            trip(at(date("2022-12-15"), "09:00"), 3_500_000, "FLIGHT", HOME_POINT, LISBON_POINT);
            trip(at(date("2022-12-19"), "09:00"), 3_500_000, "FLIGHT", LISBON_POINT, HOME_POINT);
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getString("editionDate")).isEqualTo(EDITION);
        assertThat(edition.getString("nextEditionDate")).isEqualTo("2025-12-21");
        assertThat(edition.getBoolean("current")).isFalse();
        assertThat(edition.getString("historyStart")).isEqualTo("2022-09-01");
        assertThat(edition.getList("cards")).hasSize(1);
        Map<String, Object> card = edition.getMap("cards[0]");
        assertThat(card).containsEntry("type", "PAST_WEEK").containsEntry("subject", "JOURNEY")
                .containsEntry("headline", "Lisbon").containsEntry("yearsAgo", 3).containsEntry("startsInWeek", true)
                .containsEntry("localStart", "2022-12-15").containsEntry("localEnd", "2022-12-19");
        assertThat(edition.getInt("cards[0].facts.nights")).isEqualTo(4);
        assertThat(edition.getBoolean("cards[0].facts.nightsAtLeast")).isFalse();
        assertThat(edition.getBoolean("cards[0].lead")).isTrue();
        assertThat(edition.getInt("cards[0].facts.distanceFromHomeKm")).isBetween(3300, 3600);
        assertThat(edition.getList("cards[0].facts.places")).containsExactly("Hotel Lisbon");
        assertThat(edition.getInt("cards[0].facts.distanceKm")).isEqualTo(7_000);
        assertThat(edition.getString("cards[0].facts.movementType")).isEqualTo("FLIGHT");
        assertThat(edition.getList("cards[0].badges.type")).contains("FIRST_COUNTRY");
        assertThat(edition.getString("cards[0].action.type")).isEqualTo("TIMELINE");
        assertThat(edition.getString("cards[0].action.start")).isEqualTo("2022-12-15");
        assertThat(edition.getString("cards[0].action.end")).isEqualTo("2022-12-19");
        assertThat(edition.getList("cards[0].hideTargets.subjectKey")).contains(
                "city:Portugal:Lisbon@2022-12-15/2022-12-19", "city:Portugal:Lisbon", "country:Portugal",
                "dates:2022-12-15/2022-12-19");
    }

    @Test
    void aWeekOfHomeAndWorkIsToldAsAWeek() {
        signIn("Europe/Kyiv");
        var home = home();
        var office = place("Office", "Kyiv", "Ukraine", 50.4400, 30.5000);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            for (LocalDate day = date("2022-09-01"); day.isBefore(date("2023-03-01")); day = day.plusDays(1)) {
                if (day.getDayOfWeek().getValue() <= 5) {
                    stay(office, at(day, "09:00"), Duration.ofHours(8));
                }
            }
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.<String, Object>getMap("cards[0]")).containsEntry("key", "week:2022-12-14")
                .containsEntry("type", "PAST_WEEK").containsEntry("subject", "WEEK").containsEntry("yearsAgo", 3)
                .containsEntry("localStart", "2022-12-14").containsEntry("localEnd", "2022-12-20")
                .containsEntry("lead", true).doesNotContainKey("headline");
        assertThat(edition.<String, Object>getMap("cards[0].facts")).containsEntry("placeCount", 1)
                .containsEntry("places", List.of("Office")).doesNotContainKeys("longestVisit", "distanceKm");
        assertThat(edition.<String, Object>getMap("cards[0].action")).containsEntry("type", "TIMELINE")
                .containsEntry("start", "2022-12-14").containsEntry("end", "2022-12-20");
        assertThat(edition.<String, Object>getMap("cards[0].photoWindow"))
                .containsEntry("start", "2022-12-13T22:00:00Z").containsEntry("end", "2022-12-20T22:00:00Z");
        assertThat(edition.getList("cards[0].hideTargets.subjectKey"))
                .containsExactly("week:2022-12-14", "dates:2022-12-14/2022-12-20");
    }

    @Test
    void aWeekTellsWhatWasUnusualInItWithoutHiddenPlaces() {
        signIn("Europe/Kyiv");
        var home = home();
        var theatre = sharedPlace("Theatre (Main street 1)", "Kyiv", "Ukraine", 50.4466, 30.5131);
        var street = sharedPlace("Second street 5", "Kyiv", "Ukraine", 50.42, 30.52);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            stay(theatre, at(date("2022-12-16"), "10:00"), Duration.ofMinutes(104));
            stay(street, at(date("2022-12-17"), "10:00"), Duration.ofHours(1));
            trip(at(date("2022-12-17"), "09:00"), 12_000, "CAR", HOME_POINT, HOME_POINT);
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards.subject")).containsExactly("WEEK");
        assertThat(edition.<String, Object>getMap("cards[0].facts")).containsEntry("placeCount", 2)
                .containsEntry("distanceKm", 12).containsEntry("movementType", "CAR")
                .containsEntry("distanceFromHomeKm", 3).containsEntry("longestVisit",
                        Map.of("name", "Theatre", "durationMinutes", 104, "date", "2022-12-16"));
        assertThat(edition.getList("cards[0].hideTargets.subjectKey")).contains("geo:" + theatre.getId());

        // Without the hidden place the week tells of the other one, and no distance, which would tell of the way there.
        hide("PLACE", "geo:" + theatre.getId(), null, null);
        edition = edition(EDITION);
        assertThat(edition.<String, Object>getMap("cards[0].facts")).containsEntry("placeCount", 1)
                .doesNotContainKey("distanceKm");
        assertThat(edition.getString("cards[0].facts.longestVisit.name")).isEqualTo("Second street 5");

        hide("MEMORY", "week:2022-12-14", null, null);
        edition = edition(EDITION);
        assertThat(edition.getList("cards")).isEmpty();
        assertThat(edition.getInt("hiddenCount")).isEqualTo(1);
    }

    @Test
    void theLastYearWithSomethingRecordedTellsTheWeek() {
        signIn("Europe/Kyiv");
        var home = home();
        transaction(() -> {
            livesAt(home, date("2021-12-01"), date("2022-01-01"), day -> true);
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            livesAt(home, date("2024-01-15"), date("2024-05-01"), day -> true);
        });

        assertThat(edition(EDITION).getInt("cards[0].yearsAgo")).isEqualTo(3);
        assertThat(edition(EDITION).getInt("cards[0].facts.placeCount")).isZero();

        hide("DATES", "dates:2022-12-15/2022-12-15", "2022-12-15", "2022-12-15");
        assertThat(edition(EDITION).getInt("cards[0].yearsAgo")).isEqualTo(4);
    }

    @Test
    void homeUnderAnotherNameIsNoOtherCity() {
        signIn("Europe/Kyiv");
        var home = home();
        var beach = sharedPlace("Пляж", "Київ", "Україна", 50.4591, 30.5234);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            stay(beach, at(date("2022-12-16"), "10:00"), Duration.ofHours(6));
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards.subject")).as("neither a city visit nor a first visit")
                .containsExactly("WEEK");
        assertThat(edition.getString("cards[0].facts.longestVisit.name")).isEqualTo("Пляж");
    }

    @Test
    void hoursOutOfTownAreAMemoryWithoutACity() {
        signIn("Europe/Kyiv");
        var home = home();
        var farm = sharedPlace("Agroland (Farm road)", null, "Ukraine", 50.5671, 30.5234);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            stay(farm, at(date("2022-12-17"), "11:00"), Duration.ofMinutes(266));
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.<String, Object>getMap("cards[0]")).containsEntry("subject", "PLACE_VISIT")
                .containsEntry("headline", "Agroland").containsEntry("addressLine", "Farm road")
                .containsEntry("lead", true).containsEntry("localStart", "2022-12-17");
        assertThat(edition.<String, Object>getMap("cards[0].facts")).containsEntry("durationMinutes", 266)
                .containsEntry("distanceFromHomeKm", 13).doesNotContainKey("city");
        assertThat(edition.getList("cards[0].hideTargets.subjectKey")).containsExactly(
                "place:geocoding%3A" + farm.getId() + "@2022-12-17/2022-12-17", "geo:" + farm.getId(),
                "country:Ukraine", "dates:2022-12-17/2022-12-17");
    }

    @Test
    void aNoteIsAMemoryEvenAtHome() {
        signIn("Europe/Kyiv");
        var home = home();
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            seed.note(user, "First snow", at(date("2022-12-16"), "10:00"), HOME_POINT[0], HOME_POINT[1]);
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.getString("cards[0].subject")).isEqualTo("NOTE");
        assertThat(edition.getString("cards[0].note.snippet")).isEqualTo("First snow");
        assertThat(edition.getString("cards[0].localStart")).isEqualTo("2022-12-16");
        assertThat(edition.getString("cards[0].action.start")).isEqualTo("2022-12-16");
        assertThat(edition.getString("cards[0].action.focusTime")).isNull();
    }

    @Test
    void aJourneyContinuingIntoTheWeekShowsTheWholeJourneyAndItsEarlierNote() {
        signIn("Europe/Kyiv");
        var home = home();
        var lisbon = place("Hotel Lisbon", "Lisbon", "Portugal", 38.7223, -9.1393);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-09"))
                    || day.isAfter(date("2022-12-15")));
            for (LocalDate day = date("2022-12-09"); !day.isAfter(date("2022-12-15")); day = day.plusDays(1)) {
                stay(lisbon, at(day, "19:00"), Duration.ofHours(13));
            }
            trip(at(date("2022-12-09"), "09:00"), 3_500_000, "FLIGHT", HOME_POINT, LISBON_POINT);
            trip(at(date("2022-12-16"), "09:00"), 3_500_000, "FLIGHT", LISBON_POINT, HOME_POINT);
            seed.note(user, "best pastel de nata", at(date("2022-12-10"), "11:00"), LISBON_POINT[0], LISBON_POINT[1]);
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.getString("cards[0].subject")).isEqualTo("JOURNEY");
        assertThat(edition.getBoolean("cards[0].startsInWeek")).isFalse();
        assertThat(edition.getString("cards[0].localStart")).isEqualTo("2022-12-09");
        assertThat(edition.getInt("cards[0].facts.nights")).isEqualTo(7);
        assertThat(edition.getInt("cards[0].facts.distanceKm")).isEqualTo(7_000);
        assertThat(edition.getString("cards[0].note.snippet")).isEqualTo("best pastel de nata");
    }

    @Test
    void aLongRideFromHomeBackHomeIsAMemoryOfItsOwn() {
        signIn("Europe/Kyiv");
        var home = home();
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> true);
            trip(at(date("2022-12-17"), "09:00"), 150_000, "BICYCLE", HOME_POINT, HOME_POINT);
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.getString("cards[0].subject")).isEqualTo("LONG_TRIP");
        assertThat(edition.getInt("cards[0].facts.distanceKm")).isEqualTo(150);
        assertThat(edition.getString("cards[0].facts.movementType")).isEqualTo("BICYCLE");
    }

    @Test
    void aWeekAcrossTheNewYearFindsEarlyJanuary() {
        signIn("Europe/Kyiv");
        transaction(() -> seed.note(user, "New year walk", at(date("2023-01-02"), "12:00"), HOME_POINT[0], HOME_POINT[1]));

        JsonPath edition = edition("2025-12-28");

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.getInt("cards[0].yearsAgo")).isEqualTo(3);
        assertThat(edition.getString("cards[0].localStart")).isEqualTo("2023-01-02");
    }

    @Test
    void aJourneyEndingAtMidnightBeforeTheWeekIsNotInIt() {
        signIn("Europe/Kyiv");
        var home = home();
        var lisbon = place("Hotel Lisbon", "Lisbon", "Portugal", 38.7223, -9.1393);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2022-12-09"), day -> true);
            stay(lisbon, at(date("2022-12-10"), "12:00"), Duration.between(at(date("2022-12-10"), "12:00"),
                    at(date("2022-12-14"), "00:00")));
            stay(home, at(date("2022-12-14"), "00:00"), Duration.ofHours(18));
            livesAt(home, date("2022-12-14"), date("2023-03-01"), day -> true);
        });

        assertThat(edition(EDITION).getList("cards.subject")).doesNotContain("JOURNEY");
    }

    @Test
    void aHistoryOfNotesOnlyStillHasMemories() {
        signIn("Europe/Kyiv");
        transaction(() -> seed.note(user, "Old diary", at(date("2021-12-15"), "20:00"), null, null));

        JsonPath edition = edition(EDITION);

        assertThat(edition.getString("historyStart")).isEqualTo("2021-12-15");
        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.getInt("cards[0].yearsAgo")).isEqualTo(4);
        assertThat(edition.getBoolean("cards[0].timezoneFallback")).isTrue();
    }

    @Test
    void aFirstRecordedVisitWithoutAJourneyIsItsOwnCard() {
        signIn("Europe/Kyiv");
        var home = home();
        var tokyo = place("Shinjuku hotel", "Tokyo", "Japan", 35.6938, 139.7034);
        transaction(() -> {
            livesAt(home, date("2021-09-01"), date("2021-12-15"), day -> true);
            // A short first visit at the end of the data: no way home, so no journey, and too short for a city visit.
            stay(tokyo, at(date("2021-12-16"), "15:00"), Duration.ofHours(1));
        });

        JsonPath edition = edition(EDITION);

        List<Map<String, Object>> firsts = edition.getList("cards.findAll { it.type == 'FIRST_VISIT' }");
        assertThat(firsts).hasSize(1);
        assertThat(firsts.getFirst()).containsEntry("subject", "FIRST_COUNTRY").containsEntry("headline", "Japan")
                .containsEntry("yearsAgo", 4).containsEntry("localStart", "2021-12-16");
    }

    @Test
    void namedTripsAndLabelsStartingThisWeekAreAnniversaries() {
        signIn("Europe/Kyiv");
        transaction(() -> {
            TimelineLabelEntity linked = label("Japan 2022 label", at(date("2022-12-16"), "06:00"),
                    at(date("2022-12-24"), "20:00"));
            namedTrip("Japan 2022", at(date("2022-12-16"), "06:00"), at(date("2022-12-24"), "20:00"),
                    TripStatus.COMPLETED, linked);
            namedTrip("Cancelled ski trip", at(date("2022-12-17"), "06:00"), at(date("2022-12-20"), "20:00"),
                    TripStatus.CANCELLED, null);
            label("Winter break", at(date("2022-12-18"), "00:00"), at(date("2022-12-30"), "00:00"));
            label("Year abroad", at(date("2022-06-01"), "00:00"), at(date("2023-06-01"), "00:00"));
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards.headline")).containsExactlyInAnyOrder("Japan 2022", "Winter break");
        assertThat(edition.getList("cards.type")).containsOnly("ANNIVERSARY");
        Map<String, Object> japan = edition.getMap("cards.find { it.headline == 'Japan 2022' }");
        assertThat(japan).containsEntry("subject", "NAMED_TRIP");
        assertThat(edition.getString("cards.find { it.headline == 'Japan 2022' }.action.type")).isEqualTo("TRIP");
    }

    @Test
    void aFormerFavouriteCafeIsRediscoveredButNotTheOldOffice() {
        signIn("Europe/Kyiv");
        var home = home();
        var office = place("Office", "Kyiv", "Ukraine", 50.4400, 30.5000);
        var gym = place("Gym", "Kyiv", "Ukraine", 50.4600, 30.5100);
        var parents = place("Parents", "Kyiv", "Ukraine", 50.4000, 30.6000);
        var cafe = place("Cafe Central", "Kyiv", "Ukraine", 50.4520, 30.5300);
        transaction(() -> {
            livesAt(home, date("2021-01-01"), date("2021-07-01"), day -> true);
            for (LocalDate day = date("2021-01-01"); day.isBefore(date("2021-07-01")); day = day.plusDays(1)) {
                DayOfWeek weekday = day.getDayOfWeek();
                if (weekday.getValue() <= 5) {
                    stay(office, at(day, "09:00"), Duration.ofHours(8));
                }
                if (weekday == DayOfWeek.MONDAY || weekday == DayOfWeek.THURSDAY) {
                    stay(gym, at(day, "17:30"), Duration.ofMinutes(90));
                }
                if (weekday == DayOfWeek.SUNDAY) {
                    stay(parents, at(day, "12:00"), Duration.ofHours(5));
                }
                if (weekday == DayOfWeek.SATURDAY) {
                    stay(cafe, at(day, "11:00"), Duration.ofHours(2));
                }
            }
        });

        // A place comes up in one edition out of four, whichever that is for this user.
        List<JsonPath> withRediscover = fourWeeks().stream()
                .filter(edition -> !edition.getList("cards.findAll { it.type == 'REDISCOVER' }").isEmpty())
                .toList();

        assertThat(withRediscover).hasSize(1);
        JsonPath edition = withRediscover.getFirst();
        List<Map<String, Object>> rediscover = edition.getList("cards.findAll { it.type == 'REDISCOVER' }");
        assertThat(rediscover).hasSize(1);
        assertThat(rediscover.getFirst()).containsEntry("headline", "Cafe Central").containsEntry("lead", false);
        assertThat(edition.getInt("cards.find { it.type == 'REDISCOVER' }.facts.visitDays")).isEqualTo(26);
        assertThat(edition.getString("cards.find { it.type == 'REDISCOVER' }.facts.lastVisit")).isEqualTo("2021-06-26");
        assertThat(edition.getString("cards.find { it.type == 'REDISCOVER' }.action.type")).isEqualTo("PLACE");
    }

    @Test
    void onlyPlacesTheUserMadeTheirOwnAreRediscovered() {
        signIn("Europe/Kyiv");
        var home = home();
        var office = place("Office", "Kyiv", "Ukraine", 50.4400, 30.5000);
        var gym = place("Gym", "Kyiv", "Ukraine", 50.4600, 30.5100);
        var parents = place("Parents", "Kyiv", "Ukraine", 50.4000, 30.6000);
        var officeCentre = sharedPlace("Офісний центр (вулиця Богдана Хмельницького 23)", "Kyiv", "Ukraine", 50.4520, 30.5300);
        transaction(() -> {
            livesAt(home, date("2021-01-01"), date("2021-07-01"), day -> true);
            for (LocalDate day = date("2021-01-01"); day.isBefore(date("2021-07-01")); day = day.plusDays(1)) {
                DayOfWeek weekday = day.getDayOfWeek();
                if (weekday.getValue() <= 5) {
                    stay(office, at(day, "09:00"), Duration.ofHours(8));
                }
                if (weekday == DayOfWeek.MONDAY || weekday == DayOfWeek.THURSDAY) {
                    stay(gym, at(day, "17:30"), Duration.ofMinutes(90));
                }
                if (weekday == DayOfWeek.SUNDAY) {
                    stay(parents, at(day, "12:00"), Duration.ofHours(5));
                }
                if (weekday == DayOfWeek.SATURDAY) {
                    stay(officeCentre, at(day, "11:00"), Duration.ofHours(2));
                }
            }
        });

        assertThat(fourWeeks()).allSatisfy(edition ->
                assertThat(edition.getList("cards.findAll { it.type == 'REDISCOVER' }")).isEmpty());

        // An imported address belongs to the user, who has not named it.
        transaction(() -> entityManager.find(ReverseGeocodingLocationEntity.class, officeCentre.getId())
                .setUser(entityManager.getReference(UserEntity.class, user.getId())));
        assertThat(fourWeeks()).allSatisfy(edition ->
                assertThat(edition.getList("cards.findAll { it.type == 'REDISCOVER' }")).isEmpty());
    }

    @Test
    void cityVisitsSplitAtTrackingGapsAndNameTheirPlaces() {
        signIn("Europe/Kyiv");
        var home = home();
        var cafe = sharedPlace("Café Pushka (вулиця Вокзальна 1)", "Bucha", "Ukraine", 50.5436, 30.2125);
        var street = sharedPlace("вулиця Вокзальна 3", "Bucha", "Ukraine", 50.5440, 30.2130);
        var grandma = sharedPlace("вулиця Шевченка 7", "Bucha", "Ukraine", 50.5400, 30.2100);
        transaction(() -> {
            // Nothing is recorded between two visits to Bucha a week apart: they are still two visits.
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-09"))
                    || day.isAfter(date("2022-12-16")));
            stay(cafe, at(date("2022-12-09"), "10:00"), Duration.ofHours(3));
            stay(cafe, at(date("2022-12-16"), "10:00"), Duration.ofHours(1));
            stay(street, at(date("2022-12-16"), "11:30"), Duration.ofMinutes(30));
            var birthday = seed.stay(user, grandma, at(date("2022-12-16"), "12:30"), Duration.ofHours(2).toSeconds());
            birthday.setVisitName("Grandma's birthday");
        });

        JsonPath edition = edition(EDITION);

        Map<String, Object> visit = edition.getMap("cards.find { it.subject == 'CITY_VISIT' }");
        assertThat(visit).containsEntry("headline", "Bucha").containsEntry("localStart", "2022-12-16")
                .containsEntry("localEnd", "2022-12-16").containsEntry("lead", false);
        assertThat(edition.getInt("cards.find { it.subject == 'CITY_VISIT' }.facts.durationMinutes")).isEqualTo(210);
        assertThat(edition.getList("cards.find { it.subject == 'CITY_VISIT' }.facts.places"))
                .as("a visit name, then a provider name that holds a place; a bare address is left out")
                .containsExactly("Grandma's birthday", "Café Pushka");
        assertThat(edition.getInt("cards.find { it.subject == 'CITY_VISIT' }.facts.distanceFromHomeKm"))
                .isBetween(20, 30);
    }

    @Test
    void aGeocodedNameIsSplitFromItsAddress() {
        signIn("Europe/Kyiv");
        var home = home();
        var hut = sharedPlace("Hütte Alpenblick (Bergweg 3)", null, null, 47.2692, 11.4041);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-15"))
                    || day.isAfter(date("2022-12-16")));
            stay(hut, at(date("2022-12-15"), "15:00"), Duration.ofHours(40));
        });

        Map<String, Object> journey = edition(EDITION).getMap("cards.find { it.subject == 'JOURNEY' }");

        assertThat(journey).containsEntry("headline", "Hütte Alpenblick").containsEntry("addressLine", "Bergweg 3")
                .containsEntry("lead", true);
    }

    @Test
    void hiddenCountriesAndEventsStayHiddenAfterARebuildMovesTheStart() {
        signIn("Europe/Kyiv");
        var home = home();
        var lisbon = place("Hotel Lisbon", "Lisbon", "Portugal", 38.7223, -9.1393);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-15"))
                    || day.isAfter(date("2022-12-18")));
            for (LocalDate day = date("2022-12-15"); !day.isAfter(date("2022-12-18")); day = day.plusDays(1)) {
                stay(lisbon, at(day, "19:00"), Duration.ofHours(13));
            }
        });
        assertThat(edition(EDITION).getList("cards")).hasSize(1);

        hide("EVENT", "city:Portugal:Lisbon@2022-12-15/2022-12-19", "2022-12-15", "2022-12-19");
        assertThat(edition(EDITION).getList("cards")).isEmpty();
        assertThat(edition(EDITION).getInt("hiddenCount")).isEqualTo(1);

        // A rebuild that starts the trip just before midnight: still the same trip to Lisbon.
        transaction(() -> {
            entityManager.createQuery("DELETE FROM TimelineStayEntity s WHERE s.user.id = :user")
                    .setParameter("user", user.getId()).executeUpdate();
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-14"))
                    || day.isAfter(date("2022-12-18")));
            stay(lisbon, at(date("2022-12-14"), "23:30"), Duration.ofHours(8));
            for (LocalDate day = date("2022-12-15"); !day.isAfter(date("2022-12-18")); day = day.plusDays(1)) {
                stay(lisbon, at(day, "19:00"), Duration.ofHours(13));
            }
        });
        assertThat(edition(EDITION).getList("cards")).isEmpty();
    }

    @Test
    void aHiddenCountryHidesTheJourneyThatFirstVisitedIt() {
        signIn("Europe/Kyiv");
        var home = home();
        var lisbon = place("Hotel Lisbon", "Lisbon", "Portugal", 38.7223, -9.1393);
        transaction(() -> {
            livesAt(home, date("2022-09-01"), date("2023-03-01"), day -> day.isBefore(date("2022-12-15"))
                    || day.isAfter(date("2022-12-18")));
            for (LocalDate day = date("2022-12-15"); !day.isAfter(date("2022-12-18")); day = day.plusDays(1)) {
                stay(lisbon, at(day, "19:00"), Duration.ofHours(13));
            }
        });

        hide("COUNTRY", "country:Portugal", null, null);

        assertThat(edition(EDITION).getList("cards")).isEmpty();
    }

    @Test
    void datesAreWhereTheUserWasNotInTheirProfileTimezone() {
        signIn("Pacific/Honolulu");
        zone = ZoneId.of("Asia/Tokyo");
        transaction(() -> {
            insertCity(1, "Tokyo", "JP", "Asia/Tokyo", 35.6895, 139.6917);
            insertCity(2, "Honolulu", "US", "Pacific/Honolulu", 21.3069, -157.8583);
            // 01:00 on 14 Dec in Tokyo is still 13 Dec in Honolulu.
            seed.note(user, "Late ramen", at(date("2022-12-14"), "01:00"), 35.6938, 139.7034);
        });

        JsonPath edition = edition(EDITION);

        assertThat(edition.getList("cards")).hasSize(1);
        assertThat(edition.getString("cards[0].localStart")).isEqualTo("2022-12-14");
        assertThat(edition.getString("cards[0].timezone")).isEqualTo("Asia/Tokyo");
        assertThat(edition.getBoolean("cards[0].timezoneFallback")).isFalse();
    }

    @Test
    void anEditionIsASundayThatHasStarted() {
        signIn("Europe/Kyiv");

        assertProblemEnvelope(as().queryParam("edition", "2025-12-15").when().get(MEMORIES), 400,
                "INVALID_MEMORY_EDITION");
        assertProblemEnvelope(as().queryParam("edition", LocalDate.now().plusWeeks(2)
                        .with(java.time.temporal.TemporalAdjusters.previousOrSame(DayOfWeek.SUNDAY)).toString())
                .when().get(MEMORIES), 400, "INVALID_MEMORY_EDITION");
        Response current = as().when().get(MEMORIES);
        assertThat(current.statusCode()).isEqualTo(200);
        assertThat(current.jsonPath().getBoolean("current")).isTrue();
        assertThat(current.jsonPath().getList("cards")).isEmpty();
        assertThat(current.jsonPath().getString("historyStart")).isNull();
    }

    @Test
    void photoPreviewsAreEmptyWithoutImmichAndNeedAValidRange() {
        signIn("Europe/Kyiv");

        Response photos = as().queryParam("start", "2022-12-15T00:00:00Z").queryParam("end", "2022-12-19T00:00:00Z")
                .when().get(MEMORIES + "/photos");
        assertThat(photos.statusCode()).isEqualTo(200);
        assertThat(photos.jsonPath().getList("photos")).isEmpty();
        assertThat(photos.jsonPath().getInt("found")).isZero();
        assertThat(photos.jsonPath().getBoolean("complete")).isTrue();

        assertProblemEnvelope(as().queryParam("start", "2022-12-15T00:00:00Z").queryParam("end", "2022-12-19T00:00:00Z")
                .queryParam("limit", 7).when().get(MEMORIES + "/photos"), 400, "INVALID_MEMORY_PHOTO_RANGE");

        assertProblemEnvelope(as().queryParam("start", "2022-12-19T00:00:00Z").queryParam("end", "2022-12-15T00:00:00Z")
                .when().get(MEMORIES + "/photos"), 400, "INVALID_MEMORY_PHOTO_RANGE");
        assertProblemEnvelope(as().queryParam("start", "yesterday").queryParam("end", "2022-12-15T00:00:00Z")
                .when().get(MEMORIES + "/photos"), 400, "INVALID_MEMORY_PHOTO_RANGE");
        assertProblemEnvelope(as().queryParam("start", "2020-01-01T00:00:00Z").queryParam("end", "2022-01-01T00:00:00Z")
                .when().get(MEMORIES + "/photos"), 400, "INVALID_MEMORY_PHOTO_RANGE");
    }

    // Fixtures -------------------------------------------------------------------------------------------------------

    private static final double[] HOME_POINT = {50.4501, 30.5234};
    private static final double[] LISBON_POINT = {38.7223, -9.1393};

    private void signIn(String timezone) {
        user = userService.registerUser(TestIds.uniqueEmail("memories"), PASSWORD, "Memories user", timezone);
        token = authenticationService.authenticate(user.getEmail(), PASSWORD).getAccessToken();
    }

    private FavoritesEntity home() {
        return seed.favorite(user, "Home", "Kyiv", "Ukraine", HOME_POINT[0], HOME_POINT[1]);
    }

    private ReverseGeocodingLocationEntity place(String name, String city, String country, double lat, double lon) {
        return seed.geocoding(user, name, city, country, lat, lon);
    }

    /** Evenings and nights at home, 19:00 to 08:00, on the days of {@code [from, to)} that {@code atHome} accepts. */
    /** A place as the geocoding provider returned it, shared and not edited by the user. */
    private ReverseGeocodingLocationEntity sharedPlace(String name, String city, String country, double lat, double lon) {
        ReverseGeocodingLocationEntity location = new ReverseGeocodingLocationEntity();
        location.setDisplayName(name);
        location.setCity(city);
        location.setCountry(country);
        location.setProviderName("test");
        location.setRequestCoordinates(GeoUtils.createPoint(lon, lat));
        location.setResultCoordinates(GeoUtils.createPoint(lon, lat));
        QuarkusTransaction.requiringNew().run(() -> entityManager.persist(location));
        return location;
    }

    private List<JsonPath> fourWeeks() {
        return List.of("2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04").stream().map(this::edition).toList();
    }

    private void livesAt(FavoritesEntity home, LocalDate from, LocalDate to, Predicate<LocalDate> atHome) {
        for (LocalDate day = from; day.isBefore(to); day = day.plusDays(1)) {
            if (atHome.test(day)) {
                seed.stay(user, home, at(day, "19:00"), Duration.ofHours(13).toSeconds());
            }
        }
    }

    private void stay(Object place, Instant start, Duration duration) {
        if (place instanceof FavoritesEntity favorite) {
            seed.stay(user, favorite, start, duration.toSeconds());
        } else {
            seed.stay(user, (ReverseGeocodingLocationEntity) place, start, duration.toSeconds());
        }
    }

    private void trip(Instant start, long distanceMeters, String movementType, double[] from, double[] to) {
        TimelineTripEntity trip = seed.trip(user, start, distanceMeters, 3 * 3600, movementType);
        TimelineTripEntity stored = timelineTripRepository.findById(trip.getId());
        stored.setStartPoint(GeoUtils.createPoint(from[1], from[0]));
        stored.setEndPoint(GeoUtils.createPoint(to[1], to[0]));
    }

    private TimelineLabelEntity label(String name, Instant start, Instant end) {
        TimelineLabelEntity label = TimelineLabelEntity.builder()
                .user(entityManager.getReference(UserEntity.class, user.getId()))
                .name(name).startTime(start).endTime(end).source("MANUAL").isActive(false)
                .build();
        entityManager.persist(label);
        return label;
    }

    private void namedTrip(String name, Instant start, Instant end, TripStatus status, TimelineLabelEntity label) {
        entityManager.persist(TripEntity.builder()
                .user(entityManager.getReference(UserEntity.class, user.getId()))
                .timelineLabel(label)
                .name(name).startTime(start).endTime(end).status(status)
                .build());
    }

    private void insertCity(int offset, String name, String countryCode, String timezone, double lat, double lon) {
        entityManager.createNativeQuery("""
                        INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone)
                        VALUES (:id, :name, :lat, :lon, :cc, :tz)""")
                .setParameter("id", GEONAME_ID_BASE + offset)
                .setParameter("name", name)
                .setParameter("lat", lat)
                .setParameter("lon", lon)
                .setParameter("cc", countryCode)
                .setParameter("tz", timezone)
                .executeUpdate();
    }

    private void hide(String kind, String subjectKey, String dateFrom, String dateTo) {
        Map<String, Object> body = new java.util.HashMap<>();
        body.put("kind", kind);
        body.put("subjectKey", subjectKey);
        body.put("label", subjectKey);
        body.put("dateFrom", dateFrom);
        body.put("dateTo", dateTo);
        assertThat(as().body(body).when().post(MEMORIES + "/hidden").statusCode()).isEqualTo(201);
    }

    private JsonPath edition(String date) {
        Response response = as().queryParam("edition", date).when().get(MEMORIES);
        assertThat(response.statusCode()).as(response.asString()).isEqualTo(200);
        return response.jsonPath();
    }

    private void transaction(Runnable work) {
        QuarkusTransaction.requiringNew().run(work);
    }

    private Instant at(LocalDate day, String time) {
        return LocalDateTime.of(day, java.time.LocalTime.parse(time)).atZone(zone).toInstant();
    }

    private static LocalDate date(String value) {
        return LocalDate.parse(value);
    }

    private RequestSpecification as() {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + token);
    }
}
