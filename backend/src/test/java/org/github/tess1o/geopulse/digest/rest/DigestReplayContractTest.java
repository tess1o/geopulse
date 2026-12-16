package org.github.tess1o.geopulse.digest.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.geocoding.model.ReverseGeocodingLocationEntity;
import org.github.tess1o.geopulse.gps.model.GpsRoutePoint;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository;
import org.github.tess1o.geopulse.trips.model.entity.TripEntity;
import org.github.tess1o.geopulse.trips.model.entity.TripStatus;
import org.github.tess1o.geopulse.trips.repository.TripRepository;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.service.UserService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import org.github.tess1o.geopulse.shared.geo.GeoUtils;

import java.time.Duration;
import java.time.Instant;
import java.util.List;
import java.util.Map;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.offset;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

/**
 * HTTP contract for {@code /api/v1/digests/yearly-replay} and {@code /api/v1/digests/monthly-replay}. The owner lives in Europe/Kyiv (UTC+2 in winter), so
 * trips just before and after midnight UTC on New Year's Eve land in different calendar years than in UTC.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class DigestReplayContractTest {

    private static final String REPLAY = "/api/v1/digests/yearly-replay";
    private static final String MONTHLY_REPLAY = "/api/v1/digests/monthly-replay";
    private static final double[] KYIV = {50.4501, 30.5234};
    private static final double[] LVIV = {49.8397, 24.0297};
    private static final double[] LVIV_CENTRE = {49.8419, 24.0315};
    private static final double[] LISBON = {38.7223, -9.1393};
    private static final double[] TERNOPIL = {49.5535, 25.5948};
    private static final double[] TERNOPIL_PARK = {49.5565, 25.5877};
    private static final double[] SOFIA = {42.6977, 23.3219};
    private static final double[] KHMELNYTSKYI = {49.4229, 26.9871};
    private static final double[] KHMELNYTSKYI_SQUARE = {49.4216, 26.9965};
    private static final String PASSWORD = "password123";

    @Inject UserService userService;
    @Inject AuthenticationService authenticationService;
    @Inject TimelineSeeder seed;
    @Inject TimelineTripRepository tripRepository;
    @Inject TripRepository namedTripRepository;
    @Inject GpsPointRepository gpsPointRepository;

    private UserEntity owner;
    private String ownerToken;

    @BeforeEach
    void setUp() {
        owner = register("replay-owner", "Europe/Kyiv");
        ownerToken = token(owner);
    }

    @Test
    void picksTheLongestTripPerLocalMonthForTheCurrentUserOnly() {
        TimelineTripEntity localJanuaryFirst = seed.trip(owner, Instant.parse("2025-12-31T22:30:00Z"), 7_000, 1_800, "CAR");
        seed.trip(owner, Instant.parse("2026-01-20T10:00:00Z"), 5_000, 1_200, "WALK");
        TimelineTripEntity march = seed.trip(owner, Instant.parse("2026-03-10T10:00:00Z"), 4_000, 3_600, "BICYCLE");
        TimelineTripEntity lastLocalEvening = seed.trip(owner, Instant.parse("2026-12-31T21:30:00Z"), 3_000, 600, "CAR");
        seed.trip(owner, Instant.parse("2026-12-31T22:00:00Z"), 99_000, 600, "CAR"); // Jan 1 2027 00:00 local
        seed.trip(owner, Instant.parse("2025-12-31T21:30:00Z"), 99_000, 600, "CAR"); // Dec 31 2025 23:30 local

        UserEntity stranger = register("replay-stranger", "Europe/Kyiv");
        seed.trip(stranger, Instant.parse("2026-02-10T10:00:00Z"), 50_000, 1_800, "CAR");

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getInt("year")).isEqualTo(2026);
        assertThat(response.jsonPath().getList("trips.id", Long.class))
                .as("chronological, one per local month, no trips from another user or another local year")
                .containsExactly(localJanuaryFirst.getId(), march.getId(), lastLocalEvening.getId());
    }

    @Test
    void buildsPathsFromGpsPointsAndFallsBackToTripEndpoints() {
        TimelineTripEntity withGps = seed.trip(owner, Instant.parse("2026-04-10T10:00:00Z"), 4_000, 3_600, "CAR");
        seed.gpsPoint(owner, Instant.parse("2026-04-10T09:50:00Z"), 10.0, 10.0, 5.0); // before the trip
        seed.gpsPoint(owner, Instant.parse("2026-04-10T10:00:00Z"), 50.4501, 30.5234, 5.0);
        seed.gpsPoint(owner, Instant.parse("2026-04-10T10:20:00Z"), 50.4700, 30.6000, 5.0);
        seed.gpsPoint(owner, Instant.parse("2026-04-10T10:40:00Z"), 50.5200, 30.5000, 5.0);
        seed.gpsPoint(owner, Instant.parse("2026-04-10T11:00:00Z"), 50.5500, 30.7000, 5.0);
        seed.trip(owner, Instant.parse("2026-05-10T10:00:00Z"), 2_000, 600, "WALK");

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).hasSize(2);

        Map<String, Object> april = trips.get(0);
        assertThat(((Number) april.get("id")).longValue()).isEqualTo(withGps.getId());
        List<Map<String, Object>> aprilPath = path(april);
        assertThat(aprilPath).hasSizeGreaterThanOrEqualTo(2);
        assertThat(aprilPath).extracting(point -> ((Number) point.get("latitude")).doubleValue())
                .as("only points inside the trip window").doesNotContain(10.0);
        assertThat(((Number) aprilPath.getFirst().get("latitude")).doubleValue()).isCloseTo(50.4501, offset(1e-5));
        assertThat(((Number) aprilPath.getLast().get("longitude")).doubleValue()).isCloseTo(30.7000, offset(1e-5));

        List<Map<String, Object>> mayPath = path(trips.get(1));
        assertThat(mayPath).as("no GPS points: the trip endpoints").hasSize(2);
        assertThat(((Number) mayPath.getFirst().get("latitude")).doubleValue()).isCloseTo(50.4501, offset(1e-5));
        assertThat(((Number) mayPath.getLast().get("longitude")).doubleValue()).isCloseTo(30.5300, offset(1e-5));
    }

    @Test
    void omitsTripsWithoutTwoDistinctCoordinates() {
        TimelineTripEntity collapsed = seed.trip(owner, Instant.parse("2026-06-10T10:00:00Z"), 4_000, 600, "CAR");
        QuarkusTransaction.requiringNew().run(() -> {
            TimelineTripEntity trip = tripRepository.findById(collapsed.getId());
            trip.setEndPoint(trip.getStartPoint());
        });
        Instant start = Instant.parse("2026-06-10T10:00:00Z");
        seed.gpsPoint(owner, start, 50.4501, 30.5234, 5.0);
        seed.gpsPoint(owner, start.plusSeconds(300), 50.4501, 30.5234, 5.0);
        TimelineTripEntity july = seed.trip(owner, Instant.parse("2026-07-10T10:00:00Z"), 1_000, 600, "WALK");

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getList("trips.id", Long.class)).containsExactly(july.getId());
    }

    @Test
    void keepsALoopTripThatEndsWhereItStarted() {
        Instant start = Instant.parse("2026-06-10T10:00:00Z");
        TimelineTripEntity loop = seed.trip(owner, start, 12_000, 3_600, "BICYCLE");
        QuarkusTransaction.requiringNew().run(() -> {
            TimelineTripEntity trip = tripRepository.findById(loop.getId());
            trip.setEndPoint(trip.getStartPoint());
        });
        seed.gpsPoint(owner, start, 50.4501, 30.5234, 5.0);
        seed.gpsPoint(owner, start.plusSeconds(1_200), 50.4800, 30.6000, 5.0);
        seed.gpsPoint(owner, start.plusSeconds(2_400), 50.5000, 30.5000, 5.0);
        seed.gpsPoint(owner, start.plusSeconds(3_600), 50.4501, 30.5234, 5.0);

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).extracting(trip -> ((Number) trip.get("id")).longValue()).containsExactly(loop.getId());
        assertThat(path(trips.getFirst())).extracting(point -> Math.round(((Number) point.get("latitude")).doubleValue() * 10_000) / 10_000d)
                .contains(50.48, 50.5);
    }

    @Test
    void fallsBackToTheNextLongestTripWhenTheLongestHasNoRoute() {
        TimelineTripEntity collapsed = seed.trip(owner, Instant.parse("2026-06-10T10:00:00Z"), 40_000, 600, "CAR");
        QuarkusTransaction.requiringNew().run(() -> {
            TimelineTripEntity trip = tripRepository.findById(collapsed.getId());
            trip.setEndPoint(trip.getStartPoint());
        });
        TimelineTripEntity shorter = seed.trip(owner, Instant.parse("2026-06-20T10:00:00Z"), 3_000, 600, "WALK");

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getList("trips.id", Long.class))
                .as("June keeps a chapter: the longest trip cannot be drawn, the next one can")
                .containsExactly(shorter.getId());
    }

    @Test
    void namedTripRouteFollowsGpsPointsOfItsTimelineTrips() {
        // Since 1.3.0 timeline trips store no path, so a named trip's route must come from GPS points.
        Instant start = Instant.parse("2026-08-01T00:00:00Z");
        Instant end = Instant.parse("2026-08-05T00:00:00Z");
        Instant outbound = Instant.parse("2026-08-01T08:00:00Z");
        Instant back = Instant.parse("2026-08-04T08:00:00Z");
        seed.trip(owner, outbound, 200_000, 3_600, "CAR");
        seed.trip(owner, back, 200_000, 3_600, "CAR");
        seed.gpsPoint(owner, outbound, 50.4501, 30.5234, 5.0);
        seed.gpsPoint(owner, outbound.plusSeconds(1_800), 50.1000, 28.9000, 5.0); // the bend on the way out
        seed.gpsPoint(owner, outbound.plusSeconds(3_600), 49.8397, 24.0297, 5.0);
        seed.gpsPoint(owner, Instant.parse("2026-08-02T12:00:00Z"), 49.8400, 24.0300, 5.0); // during the stay
        seed.gpsPoint(owner, back, 49.8397, 24.0297, 5.0);
        seed.gpsPoint(owner, back.plusSeconds(1_800), 49.6000, 27.0000, 5.0); // the bend on the way back
        seed.gpsPoint(owner, back.plusSeconds(3_600), 50.4501, 30.5234, 5.0);
        namedTrip(owner, "Lviv", start, end, TripStatus.COMPLETED);

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).hasSize(1);
        assertThat(trips.getFirst()).containsEntry("name", "Lviv");
        assertThat(path(trips.getFirst())).extracting(point -> Math.round(((Number) point.get("latitude")).doubleValue() * 10_000) / 10_000d)
                .as("both legs follow their GPS bends; the stay in between adds no travel")
                .containsExactly(50.4501, 50.1, 49.8397, 49.8397, 49.6, 50.4501);
    }

    @Test
    void namesThePlacesStayedAtJustBeforeAndAfterATrip() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Kyiv", "Ukraine", 50.4501, 30.5234);
        ReverseGeocodingLocationEntity office = seed.geocoding(owner, "Office", "Kyiv", "Ukraine", 50.4550, 30.5300);
        seed.stay(owner, home, Instant.parse("2026-02-10T07:00:00Z"), 3 * 3_600);
        TimelineTripEntity named = seed.trip(owner, Instant.parse("2026-02-10T10:00:00Z"), 9_000, 1_800, "CAR");
        seed.stay(owner, office, Instant.parse("2026-02-10T10:30:00Z"), 8 * 3_600);
        // March: the last stay ended a day before the trip and the next one starts two days after it.
        seed.stay(owner, home, Instant.parse("2026-03-01T07:00:00Z"), 3_600);
        TimelineTripEntity unknown = seed.trip(owner, Instant.parse("2026-03-02T10:00:00Z"), 9_000, 1_800, "CAR");
        seed.stay(owner, office, Instant.parse("2026-03-04T10:00:00Z"), 3_600);

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).extracting(trip -> ((Number) trip.get("id")).longValue())
                .containsExactly(named.getId(), unknown.getId());
        assertThat(trips.get(0)).containsEntry("originName", "Home").containsEntry("destinationName", "Office")
                .containsEntry("legCount", 1).containsEntry("name", null);
        assertThat(trips.get(1)).containsEntry("originName", null).containsEntry("destinationName", null);
    }

    @Test
    void replaysANamedTripAsOneChapterJoiningItsTimelineTrips() {
        Instant start = Instant.parse("2026-03-27T22:00:00Z"); // March 28 local
        Instant end = Instant.parse("2026-04-03T21:00:00Z");
        TimelineTripEntity flightOut = trip(owner, Instant.parse("2026-03-28T08:00:00Z"), 3_000_000, "FLIGHT", KYIV, LISBON);
        TimelineTripEntity walk = seed.trip(owner, Instant.parse("2026-03-30T10:00:00Z"), 4_000, 3_600, "WALK");
        TimelineTripEntity flightBack = trip(owner, Instant.parse("2026-04-03T15:00:00Z"), 3_000_000, "FLIGHT", LISBON, KYIV);
        TimelineTripEntity aprilCommute = seed.trip(owner, Instant.parse("2026-04-10T08:00:00Z"), 12_000, 1_800, "CAR");
        namedTrip(owner, "Lisbon", start, end, TripStatus.COMPLETED);
        namedTrip(owner, "Next year", Instant.parse("2026-05-01T00:00:00Z"), Instant.parse("2026-05-05T00:00:00Z"),
                TripStatus.UPCOMING);
        seed.trip(owner, Instant.parse("2026-05-02T08:00:00Z"), 1_000, 600, "WALK");

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).as("Lisbon, April without the flight back, and May: an upcoming trip is not a chapter")
                .hasSize(3);
        Map<String, Object> lisbon = trips.get(0);
        assertThat(lisbon).containsEntry("name", "Lisbon").containsEntry("legCount", 3)
                .containsEntry("movementType", "FLIGHT").containsEntry("kind", "JOURNEY");
        assertThat(((Number) lisbon.get("distanceMeters")).longValue()).isEqualTo(6_004_000L);
        assertThat(((Number) lisbon.get("tripDuration")).longValue()).isEqualTo(end.getEpochSecond() - start.getEpochSecond());
        assertThat(Instant.parse((String) lisbon.get("startTime"))).isEqualTo(start);
        List<Map<String, Object>> route = path(lisbon);
        assertThat(route).extracting(point -> Math.round(((Number) point.get("longitude")).doubleValue() * 10_000) / 10_000d)
                .as("legs without GPS points by their endpoints, in order")
                .containsExactly(30.5234, -9.1393, 30.5234, 30.53, -9.1393, 30.5234);
        assertThat(route).extracting(point -> point.get("breakBefore"))
                .as("no line is drawn between one leg and the next")
                .containsExactly(false, false, true, false, true, false);
        assertThat(route).extracting(point -> point.get("timestamp")).containsOnlyNulls();
        assertThat(((Number) trips.get(1).get("id")).longValue()).isEqualTo(aprilCommute.getId());
        assertThat(trips.get(1)).containsEntry("kind", "TRIP");
        assertThat(trips.get(2)).containsEntry("name", null);
        assertThat(List.of(flightOut.getId(), walk.getId(), flightBack.getId()))
                .contains(((Number) lisbon.get("id")).longValue());
    }

    @Test
    void replaysAStayAwayFromHomeAsOneJourneyWithItsDestination() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Kyiv", "Ukraine", KYIV[0], KYIV[1]);
        ReverseGeocodingLocationEntity hotel = seed.geocoding(owner, "Hotel Lviv", "Lviv", "Ukraine", LVIV[0], LVIV[1]);
        seed.stay(owner, home, Instant.parse("2026-07-01T00:00:00Z"), Duration.ofDays(31).plusHours(8).toSeconds());
        Instant outbound = Instant.parse("2026-08-01T08:00:00Z");
        trip(owner, outbound, 540_000, 3_600, "CAR", KYIV, LVIV);
        seed.gpsPoint(owner, outbound, KYIV[0], KYIV[1], 5.0);
        seed.gpsPoint(owner, outbound.plusSeconds(1_800), 50.1000, 28.9000, 5.0);
        seed.gpsPoint(owner, outbound.plusSeconds(3_600), LVIV[0], LVIV[1], 5.0);
        seed.stay(owner, hotel, Instant.parse("2026-08-01T09:00:00Z"), Duration.ofHours(25).toSeconds());
        Instant local = Instant.parse("2026-08-02T10:00:00Z");
        trip(owner, local, 3_000, 1_800, "WALK", LVIV, LVIV_CENTRE);
        seed.gpsPoint(owner, local, LVIV[0], LVIV[1], 5.0);
        seed.gpsPoint(owner, local.plusSeconds(1_800), LVIV_CENTRE[0], LVIV_CENTRE[1], 5.0);
        seed.stay(owner, hotel, Instant.parse("2026-08-02T10:30:00Z"), Duration.ofHours(45).plusMinutes(30).toSeconds());
        Instant back = Instant.parse("2026-08-04T08:00:00Z");
        trip(owner, back, 540_000, 3_600, "CAR", LVIV, KYIV);
        seed.gpsPoint(owner, back, LVIV[0], LVIV[1], 5.0);
        seed.gpsPoint(owner, back.plusSeconds(1_800), 49.6000, 27.0000, 5.0);
        seed.gpsPoint(owner, back.plusSeconds(3_600), KYIV[0], KYIV[1], 5.0);
        seed.stay(owner, home, Instant.parse("2026-08-04T09:00:00Z"), Duration.ofDays(5).toSeconds());
        seed.trip(owner, Instant.parse("2026-08-20T08:00:00Z"), 60_000, 3_600, "CAR"); // a long day out, no night away

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).as("one August chapter: the journey, not one of its drives").hasSize(1);
        Map<String, Object> journey = trips.getFirst();
        assertThat(journey).containsEntry("kind", "JOURNEY").containsEntry("name", null)
                .containsEntry("legCount", 3).containsEntry("nightsAway", 3)
                .containsEntry("originName", "Home").containsEntry("destinationName", "Hotel Lviv")
                .containsEntry("arrivalPathIndex", 2).containsEntry("departurePathIndex", 5);
        assertThat(Instant.parse((String) journey.get("startTime"))).isEqualTo(Instant.parse("2026-08-01T08:00:00Z"));
        assertThat(Instant.parse((String) journey.get("endTime"))).isEqualTo(Instant.parse("2026-08-04T09:00:00Z"));
        @SuppressWarnings("unchecked")
        Map<String, Object> destination = (Map<String, Object>) journey.get("destination");
        assertThat(destination).containsEntry("name", "Hotel Lviv").containsEntry("nights", 3);
        assertThat(Instant.parse((String) destination.get("arrivalTime"))).isEqualTo(Instant.parse("2026-08-01T09:00:00Z"));
        assertThat(Instant.parse((String) destination.get("departureTime"))).isEqualTo(back);
        assertThat(path(journey)).extracting(point -> Math.round(((Number) point.get("latitude")).doubleValue() * 10_000) / 10_000d)
                .containsExactly(KYIV[0], 50.1, LVIV[0], LVIV[0], LVIV_CENTRE[0], LVIV[0], 49.6, KYIV[0]);
        assertThat(path(journey)).extracting(point -> point.get("breakBefore"))
                .containsExactly(false, false, false, true, false, true, false, false);
    }

    @Test
    void replaysADayOutAndBackAsOneJourneyEvenWhenTheWayBackIsLonger() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Тернопіль", "Україна", TERNOPIL[0], TERNOPIL[1]);
        ReverseGeocodingLocationEntity square = seed.geocoding(owner, "сквер Шевченка", "Khmelnytskyi", "Україна",
                KHMELNYTSKYI_SQUARE[0], KHMELNYTSKYI_SQUARE[1]);
        ReverseGeocodingLocationEntity cafe = seed.geocoding(owner, "Цукерня Потоцких", "Khmelnytskyi", "Україна",
                KHMELNYTSKYI[0], KHMELNYTSKYI[1]);
        Instant leftHome = Instant.parse("2026-06-20T07:44:10Z");
        seed.stay(owner, home, Instant.parse("2026-06-01T00:00:00Z"),
                Duration.between(Instant.parse("2026-06-01T00:00:00Z"), leftHome).toSeconds());
        TimelineTripEntity there = trip(owner, leftHome, 112_040, 5_338, "CAR", TERNOPIL, KHMELNYTSKYI_SQUARE);
        seed.stay(owner, square, Instant.parse("2026-06-20T09:13:08Z"), 3_690);
        trip(owner, Instant.parse("2026-06-20T10:55:08Z"), 117, 360, "WALK", KHMELNYTSKYI_SQUARE, KHMELNYTSKYI);
        seed.stay(owner, cafe, Instant.parse("2026-06-20T11:01:08Z"), 6_120);
        TimelineTripEntity back = trip(owner, Instant.parse("2026-06-20T14:14:38Z"), 113_670, 6_120, "CAR",
                KHMELNYTSKYI, TERNOPIL);
        seed.stay(owner, home, Instant.parse("2026-06-20T16:07:08Z"), 80_100);

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = response.jsonPath().getList("trips");
        assertThat(trips).as("June is the day out, there and back, not only its longer way back").hasSize(1);
        Map<String, Object> dayOut = trips.getFirst();
        assertThat(dayOut).containsEntry("kind", "JOURNEY").containsEntry("nightsAway", 0)
                .containsEntry("legCount", 3).containsEntry("originName", "Home")
                .containsEntry("arrivalPathIndex", 1).containsEntry("departurePathIndex", 4);
        assertThat(Instant.parse((String) dayOut.get("startTime"))).isEqualTo(there.getTimestamp());
        @SuppressWarnings("unchecked")
        Map<String, Object> destination = (Map<String, Object>) dayOut.get("destination");
        assertThat(destination).containsEntry("name", "Цукерня Потоцких").containsEntry("city", "Khmelnytskyi")
                .containsEntry("nights", 0);
        assertThat(List.of(there.getId(), back.getId())).contains(((Number) dayOut.get("id")).longValue());
    }

    @Test
    void aShortTripRightAfterATrackingGapDoesNotBecomeHome() {
        // Home until mid-March, no data until late May, two nights in Sofia, then home all summer.
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Тернопіль", "Україна", TERNOPIL[0], TERNOPIL[1]);
        ReverseGeocodingLocationEntity sofia = seed.geocoding(owner, "Apartments in Sofia", "Sofia", "Bulgaria", SOFIA[0], SOFIA[1]);
        seed.stay(owner, home, Instant.parse("2026-01-01T00:00:00Z"), Duration.ofDays(74).toSeconds());
        seed.stay(owner, sofia, Instant.parse("2026-05-27T15:00:00Z"), Duration.ofHours(40).toSeconds());
        trip(owner, Instant.parse("2026-05-29T07:00:00Z"), 1_100_000, 3_600 * 3, "FLIGHT", SOFIA, TERNOPIL);
        seed.stay(owner, home, Instant.parse("2026-05-29T12:00:00Z"), Duration.ofDays(40).toSeconds());
        TimelineTripEntity park = trip(owner, Instant.parse("2026-07-08T12:00:00Z"), 3_000, 1_800, "WALK", TERNOPIL, TERNOPIL_PARK);
        seed.stay(owner, home, Instant.parse("2026-07-08T13:00:00Z"), Duration.ofDays(40).toSeconds());

        Response july = authenticated(ownerToken).queryParam("year", 2026).queryParam("month", 7).when().get(MONTHLY_REPLAY);
        Response may = authenticated(ownerToken).queryParam("year", 2026).queryParam("month", 5).when().get(MONTHLY_REPLAY);

        assertThat(july.statusCode()).isEqualTo(200);
        assertThat(july.jsonPath().getList("trips.id", Long.class)).as("July at home still has its trips")
                .containsExactly(park.getId());
        Map<String, Object> sofiaTrip = may.jsonPath().<Map<String, Object>>getList("trips").getFirst();
        assertThat(sofiaTrip).containsEntry("kind", "JOURNEY").containsEntry("originName", "Home")
                .containsEntry("destinationName", "Apartments in Sofia").containsEntry("nightsAway", 2);
    }

    @Test
    void aJourneyBelongsToTheMonthItLeftInAndItsWayBackIsNotAnotherChapter() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Kyiv", "Ukraine", KYIV[0], KYIV[1]);
        ReverseGeocodingLocationEntity hotel = seed.geocoding(owner, "Hotel Lviv", "Lviv", "Ukraine", LVIV[0], LVIV[1]);
        seed.stay(owner, home, Instant.parse("2026-08-01T00:00:00Z"), Duration.ofDays(29).toSeconds());
        TimelineTripEntity out = trip(owner, Instant.parse("2026-08-30T08:00:00Z"), 540_000, 3_600, "CAR", KYIV, LVIV);
        seed.stay(owner, hotel, Instant.parse("2026-08-30T09:00:00Z"), Duration.ofDays(3).toSeconds());
        trip(owner, Instant.parse("2026-09-02T09:00:00Z"), 540_000, 3_600, "CAR", LVIV, KYIV);
        seed.stay(owner, home, Instant.parse("2026-09-02T10:00:00Z"), Duration.ofDays(20).toSeconds());
        TimelineTripEntity septemberWalk = seed.trip(owner, Instant.parse("2026-09-10T08:00:00Z"), 2_000, 1_800, "WALK");

        Response yearly = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);
        Response september = authenticated(ownerToken)
                .queryParam("year", 2026).queryParam("month", 9).when().get(MONTHLY_REPLAY);

        assertThat(yearly.statusCode()).isEqualTo(200);
        List<Map<String, Object>> trips = yearly.jsonPath().getList("trips");
        assertThat(trips).extracting(trip -> trip.get("kind")).containsExactly("JOURNEY", "TRIP");
        assertThat(((Number) trips.get(0).get("id")).longValue()).isEqualTo(out.getId());
        assertThat(trips.get(0)).containsEntry("nightsAway", 3);
        assertThat(((Number) trips.get(1).get("id")).longValue()).isEqualTo(septemberWalk.getId());
        assertThat(september.jsonPath().getList("trips.id", Long.class)).containsExactly(septemberWalk.getId());
    }

    @Test
    void anOpenJourneyHasNoWayBack() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Kyiv", "Ukraine", KYIV[0], KYIV[1]);
        ReverseGeocodingLocationEntity hotel = seed.geocoding(owner, "Hotel Lviv", "Lviv", "Ukraine", LVIV[0], LVIV[1]);
        seed.stay(owner, home, Instant.parse("2026-10-01T00:00:00Z"), Duration.ofDays(20).toSeconds());
        trip(owner, Instant.parse("2026-10-21T08:00:00Z"), 540_000, 3_600, "CAR", KYIV, LVIV);
        seed.stay(owner, hotel, Instant.parse("2026-10-21T09:00:00Z"), Duration.ofDays(2).toSeconds());

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        Map<String, Object> journey = response.jsonPath().<Map<String, Object>>getList("trips").getFirst();
        assertThat(journey).containsEntry("kind", "JOURNEY").containsEntry("nightsAway", 2)
                .containsEntry("arrivalPathIndex", 1).containsEntry("departurePathIndex", null);
        assertThat(Instant.parse((String) journey.get("endTime"))).isEqualTo(Instant.parse("2026-10-23T09:00:00Z"));
    }

    @Test
    void findsHomeFromAStayThatBeganBeforeTheLookback() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Kyiv", "Ukraine", KYIV[0], KYIV[1]);
        ReverseGeocodingLocationEntity hotel = seed.geocoding(owner, "Hotel Lviv", "Lviv", "Ukraine", LVIV[0], LVIV[1]);
        // At home since January: the stay began long before August's 60-day lookback.
        Instant january = Instant.parse("2026-01-01T00:00:00Z");
        seed.stay(owner, home, january, Duration.between(january, Instant.parse("2026-08-01T08:00:00Z")).toSeconds());
        TimelineTripEntity out = trip(owner, Instant.parse("2026-08-01T08:00:00Z"), 540_000, "CAR", KYIV, LVIV);
        seed.stay(owner, hotel, Instant.parse("2026-08-01T09:00:00Z"), Duration.ofDays(3).toSeconds());
        trip(owner, Instant.parse("2026-08-04T09:00:00Z"), 540_000, "CAR", LVIV, KYIV);
        seed.stay(owner, home, Instant.parse("2026-08-04T10:00:00Z"), Duration.ofDays(5).toSeconds());

        Response response = authenticated(ownerToken)
                .queryParam("year", 2026).queryParam("month", 8).when().get(MONTHLY_REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        Map<String, Object> journey = response.jsonPath().<Map<String, Object>>getList("trips").getFirst();
        assertThat(journey).containsEntry("kind", "JOURNEY").containsEntry("originName", "Home")
                .containsEntry("destinationName", "Hotel Lviv");
        assertThat(((Number) journey.get("id")).longValue()).isEqualTo(out.getId());
    }

    @Test
    void aNamedTripCountsOnlyTheNightsAndStayInsideItsDates() {
        ReverseGeocodingLocationEntity home = seed.geocoding(owner, "Home", "Kyiv", "Ukraine", KYIV[0], KYIV[1]);
        ReverseGeocodingLocationEntity hotel = seed.geocoding(owner, "Hotel Lviv", "Lviv", "Ukraine", LVIV[0], LVIV[1]);
        seed.stay(owner, home, Instant.parse("2026-07-01T00:00:00Z"), Duration.ofDays(31).plusHours(8).toSeconds());
        seed.stay(owner, hotel, Instant.parse("2026-08-01T09:00:00Z"), Duration.ofDays(9).toSeconds());
        trip(owner, Instant.parse("2026-08-02T10:00:00Z"), 3_000, 1_800, "WALK", LVIV, LVIV_CENTRE);
        Instant start = Instant.parse("2026-08-02T00:00:00Z");
        Instant end = Instant.parse("2026-08-04T00:00:00Z");
        namedTrip(owner, "Lviv weekend", start, end, TripStatus.COMPLETED);

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        Map<String, Object> named = response.jsonPath().<Map<String, Object>>getList("trips").getFirst();
        assertThat(named).containsEntry("name", "Lviv weekend").containsEntry("nightsAway", 2);
        @SuppressWarnings("unchecked")
        Map<String, Object> destination = (Map<String, Object>) named.get("destination");
        assertThat(destination).as("the hotel stay began before the trip's dates").isNotNull()
                .containsEntry("name", "Hotel Lviv").containsEntry("nights", 2);
        assertThat(Instant.parse((String) destination.get("arrivalTime"))).isEqualTo(start);
        assertThat(Instant.parse((String) destination.get("departureTime"))).isEqualTo(end);
    }

    @Test
    void keepsLookingPastManyUndrawableTripsForOneThatCanBeDrawn() {
        for (int day = 1; day <= 6; day++) {
            TimelineTripEntity collapsed = seed.trip(owner, Instant.parse("2026-06-0" + day + "T10:00:00Z"),
                    90_000 - day, 600, "CAR");
            QuarkusTransaction.requiringNew().run(() -> {
                TimelineTripEntity trip = tripRepository.findById(collapsed.getId());
                trip.setEndPoint(trip.getStartPoint());
            });
        }
        TimelineTripEntity drawable = seed.trip(owner, Instant.parse("2026-06-20T10:00:00Z"), 3_000, 600, "WALK");

        Response response = authenticated(ownerToken).queryParam("year", 2026).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getList("trips.id", Long.class)).containsExactly(drawable.getId());
    }

    @Test
    void samplesEachLegInTheDatabaseKeepingItsEnds() {
        Instant first = Instant.parse("2026-09-01T08:00:00Z");
        Instant second = Instant.parse("2026-09-01T12:00:00Z");
        for (int minute = 0; minute <= 40; minute++) {
            seed.gpsPoint(owner, first.plusSeconds(minute * 60L), 50.0 + minute / 1_000d, 30.0, 5.0);
        }
        seed.gpsPoint(owner, Instant.parse("2026-09-01T10:00:00Z"), 10.0, 10.0, 5.0); // between the legs
        seed.gpsPoint(owner, second, 49.0, 24.0, 5.0);
        seed.gpsPoint(owner, second.plusSeconds(60), 49.1, 24.1, 5.0);

        List<List<GpsRoutePoint>> legs = gpsPointRepository.findSampledLegRoutes(owner.getId(), List.of(
                new GpsPointRepository.TimeInterval(first, first.plusSeconds(2_400)),
                new GpsPointRepository.TimeInterval(second, second.plusSeconds(60))), null, 10);

        assertThat(legs).hasSize(2);
        assertThat(legs.get(0)).hasSizeBetween(9, 11);
        assertThat(legs.get(0).getFirst().timestamp()).isEqualTo(first);
        assertThat(legs.get(0).getLast().timestamp()).isEqualTo(first.plusSeconds(2_400));
        assertThat(legs.get(1)).extracting(GpsRoutePoint::latitude).containsExactly(49.0, 49.1);
    }

    @Test
    void monthlyReplayHasOneChapterPerSevenDaysOfTheLocalMonth() {
        seed.trip(owner, Instant.parse("2026-03-02T10:00:00Z"), 1_000, 600, "WALK");
        TimelineTripEntity firstWeek = seed.trip(owner, Instant.parse("2026-03-06T10:00:00Z"), 5_000, 600, "CAR");
        TimelineTripEntity localEighth = seed.trip(owner, Instant.parse("2026-03-07T22:30:00Z"), 2_000, 600, "CAR");
        TimelineTripEntity lastDays = seed.trip(owner, Instant.parse("2026-03-31T10:00:00Z"), 800, 600, "WALK");
        seed.trip(owner, Instant.parse("2026-03-31T21:30:00Z"), 99_000, 600, "CAR"); // April 1 local

        Response response = authenticated(ownerToken)
                .queryParam("year", 2026).queryParam("month", 3).when().get(MONTHLY_REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getInt("year")).isEqualTo(2026);
        assertThat(response.jsonPath().getInt("month")).isEqualTo(3);
        assertThat(response.jsonPath().getList("trips.id", Long.class))
                .containsExactly(firstWeek.getId(), localEighth.getId(), lastDays.getId());
    }

    @Test
    void monthlyReplayRejectsInvalidPeriodsAndAnonymousCallers() {
        assertProblemEnvelope(authenticated(ownerToken).queryParam("year", 2026).queryParam("month", 13)
                .when().get(MONTHLY_REPLAY), 400, "INVALID_DIGEST_MONTH");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("year", 1999).queryParam("month", 3)
                .when().get(MONTHLY_REPLAY), 400, "INVALID_DIGEST_YEAR");
        assertThat(given().queryParam("year", 2026).queryParam("month", 3).when().get(MONTHLY_REPLAY).statusCode())
                .isEqualTo(401);
    }

    @Test
    void answersAnEmptyYearWithNoTrips() {
        Response response = authenticated(ownerToken).queryParam("year", 2030).when().get(REPLAY);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getInt("year")).isEqualTo(2030);
        assertThat(response.jsonPath().getList("trips")).isEmpty();
    }

    @Test
    void rejectsYearsOutsideTheDigestRangeAndAnonymousCallers() {
        assertProblemEnvelope(authenticated(ownerToken).queryParam("year", 1999).when().get(REPLAY),
                400, "INVALID_DIGEST_YEAR");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("year", 2101).when().get(REPLAY),
                400, "INVALID_DIGEST_YEAR");

        assertThat(given().queryParam("year", 2026).when().get(REPLAY).statusCode()).isEqualTo(401);
    }

    /** A timeline trip between two [latitude, longitude] points. */
    private TimelineTripEntity trip(UserEntity user, Instant start, long distanceMeters, long durationSeconds,
                                    String movementType, double[] from, double[] to) {
        TimelineTripEntity trip = seed.trip(user, start, distanceMeters, durationSeconds, movementType);
        QuarkusTransaction.requiringNew().run(() -> {
            TimelineTripEntity stored = tripRepository.findById(trip.getId());
            stored.setStartPoint(GeoUtils.createPoint(from[1], from[0]));
            stored.setEndPoint(GeoUtils.createPoint(to[1], to[0]));
        });
        return trip;
    }

    private TimelineTripEntity trip(UserEntity user, Instant start, long distanceMeters, String movementType,
                                    double[] from, double[] to) {
        return trip(user, start, distanceMeters, 3_600, movementType, from, to);
    }

    private void namedTrip(UserEntity user, String name, Instant start, Instant end, TripStatus status) {
        QuarkusTransaction.requiringNew().run(() -> namedTripRepository.persist(TripEntity.builder()
                .user(namedTripRepository.getEntityManager().getReference(UserEntity.class, user.getId()))
                .name(name)
                .startTime(start)
                .endTime(end)
                .status(status)
                .build()));
    }

    @SuppressWarnings("unchecked")
    private static List<Map<String, Object>> path(Map<String, Object> trip) {
        return (List<Map<String, Object>>) trip.get("path");
    }

    private UserEntity register(String prefix, String timezone) {
        return userService.registerUser(TestIds.uniqueEmail(prefix), PASSWORD, prefix + " User", timezone);
    }

    private String token(UserEntity user) {
        return authenticationService.authenticate(user.getEmail(), PASSWORD).getAccessToken();
    }

    private static RequestSpecification authenticated(String token) {
        return given()
                .contentType(ContentType.JSON)
                .header("Authorization", "Bearer " + token);
    }
}
