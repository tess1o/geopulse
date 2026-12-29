package org.github.tess1o.geopulse.digest.service;

import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Journey;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.time.Instant;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

@Tag("unit")
class ReplayJourneysTest {

    private static final ZoneId KYIV = ZoneId.of("Europe/Kyiv");
    private static final Instant NOW = Instant.parse("2027-01-01T00:00:00Z");

    @Test
    void countsEachLocalNightOnceForTheStayCoveringIt() {
        // 03:00 in Kyiv is 00:00 UTC in summer.
        assertEquals(1, ReplayJourneys.nights(at("2026-08-01T21:00:00Z"), at("2026-08-02T06:00:00Z"), KYIV));
        assertEquals(0, ReplayJourneys.nights(at("2026-08-02T01:00:00Z"), at("2026-08-02T20:00:00Z"), KYIV));
        assertEquals(1, ReplayJourneys.nights(at("2026-08-02T00:00:00Z"), at("2026-08-02T00:00:01Z"), KYIV));
        assertEquals(3, ReplayJourneys.nights(at("2026-08-01T09:00:00Z"), at("2026-08-04T08:00:00Z"), KYIV));
    }

    @Test
    void findsTheTimeAwayBetweenTwoHomeStays() {
        var stays = List.of(
                home("2026-07-01T00:00:00Z", Duration.ofDays(31)),
                lviv(1L, "2026-08-01T09:00:00Z", Duration.ofHours(25)),
                lviv(1L, "2026-08-02T10:30:00Z", Duration.ofHours(45)),
                krakow("2026-08-04T09:00:00Z", Duration.ofHours(20)),
                home("2026-08-05T09:00:00Z", Duration.ofDays(5)));

        List<Journey> journeys = ReplayJourneys.find(stays, KYIV, NOW);

        assertEquals(1, journeys.size());
        Journey journey = journeys.getFirst();
        assertEquals(at("2026-08-01T00:00:00Z"), journey.start(), "leaves when the home stay ends");
        assertEquals(at("2026-08-05T09:00:00Z"), journey.end(), "back when the next home stay starts");
        assertFalse(journey.open());
        assertEquals("Home", journey.home().name());
        assertEquals(4, journey.nightsAway());
        assertEquals("Hotel Lviv", journey.destination().name());
        assertEquals(3, journey.destination().nights());
        assertEquals(at("2026-08-01T09:00:00Z"), journey.destination().arrival());
        assertEquals(at("2026-08-04T07:30:00Z"), journey.destination().departure());
        assertTrue(journey.farthestMeters() > 700_000, "Krakow is further than Lviv");
    }

    @Test
    void aDayOutAndBackIsAJourneyWithoutANightAway() {
        var stays = List.of(
                home("2026-07-01T00:00:00Z", Duration.ofDays(31)),
                lviv(1L, "2026-08-01T09:00:00Z", Duration.ofHours(10)),
                home("2026-08-01T22:00:00Z", Duration.ofDays(5)));

        Journey dayOut = ReplayJourneys.find(stays, KYIV, NOW).getFirst();

        assertEquals(0, dayOut.nightsAway());
        assertEquals("Hotel Lviv", dayOut.destination().name());
        assertEquals("Lviv", dayOut.destination().city());
        assertEquals(at("2026-08-01T22:00:00Z"), dayOut.end());
    }

    @Test
    void anOpenRunWithoutANightIsOnlyWhereTheDataEnds() {
        var stays = List.of(
                home("2026-07-01T00:00:00Z", Duration.ofDays(31)),
                lviv(1L, "2026-08-01T09:00:00Z", Duration.ofHours(10)));

        assertTrue(ReplayJourneys.find(stays, KYIV, NOW).isEmpty());
    }

    @Test
    void homeIsWhereMostNightsAreAroundADepartureNotOnlyBeforeIt() {
        // After a tracking gap the only nights just before leaving Sofia are in Sofia itself.
        var stays = List.of(
                home("2026-01-01T00:00:00Z", Duration.ofDays(74)),
                lviv(1L, "2026-05-27T15:00:00Z", Duration.ofHours(40)),
                home("2026-05-29T12:00:00Z", Duration.ofDays(90)));

        List<Journey> journeys = ReplayJourneys.find(stays, KYIV, NOW);

        assertEquals(1, journeys.size());
        assertEquals("Home", journeys.getFirst().home().name());
        assertEquals("Hotel Lviv", journeys.getFirst().destination().name());
        assertEquals(2, journeys.getFirst().nightsAway());
    }

    @Test
    void aTrackingGapEndsARunAway() {
        var stays = List.of(
                home("2026-01-01T00:00:00Z", Duration.ofDays(120)),
                lviv(1L, "2026-05-01T09:00:00Z", Duration.ofDays(2)),
                // No data for three weeks, then Krakow: not the same trip as Lviv.
                krakow("2026-05-24T09:00:00Z", Duration.ofDays(2)),
                home("2026-05-26T12:00:00Z", Duration.ofDays(120)));

        List<Journey> journeys = ReplayJourneys.find(stays, KYIV, NOW);

        assertEquals(2, journeys.size());
        assertEquals("Hotel Lviv", journeys.get(0).destination().name());
        assertEquals(at("2026-05-03T09:00:00Z"), journeys.get(0).end());
        assertEquals("Krakow", journeys.get(1).destination().name());
        assertEquals(at("2026-05-23T09:00:00Z"), journeys.get(1).start(), "leaves at most a day before the first stay away");
    }

    @Test
    void withoutAnyNightAtHomeThereIsNoHomeAndNoJourney() {
        var stays = List.of(lviv(1L, "2026-08-01T09:00:00Z", Duration.ofDays(3)));

        assertTrue(ReplayJourneys.find(stays, KYIV, NOW).isEmpty());
    }

    @Test
    void movingToAnotherCityIsNotAJourneyAndLaterTripsLeaveFromTheNewHome() {
        List<StayPlace> stays = new ArrayList<>();
        Instant moved = at("2025-07-01T17:00:00Z");
        for (Instant night = at("2025-01-01T17:00:00Z"); night.isBefore(moved); night = night.plus(Duration.ofDays(1))) {
            stays.add(home(night.toString(), Duration.ofHours(14)));
        }
        Instant weekendAway = at("2026-01-16T17:00:00Z");
        for (Instant night = moved; night.isBefore(at("2026-07-01T17:00:00Z")); night = night.plus(Duration.ofDays(1))) {
            boolean inKrakow = !night.isBefore(weekendAway) && night.isBefore(weekendAway.plus(Duration.ofDays(2)));
            stays.add(inKrakow ? krakow(night.toString(), Duration.ofHours(14)) : lvivFlat(night.toString()));
        }

        List<Journey> journeys = ReplayJourneys.find(stays, KYIV, NOW);

        assertEquals(1, journeys.size(), "the move is not a journey: " + journeys);
        Journey weekend = journeys.getFirst();
        assertEquals("Flat Lviv", weekend.home().name());
        assertEquals("Krakow", weekend.destination().name());
        assertEquals(2, weekend.nightsAway());
    }

    @Test
    void aMonthAwayNightByNightIsStillAJourneyNotAMove() {
        List<StayPlace> stays = new ArrayList<>();
        Instant left = at("2026-04-01T17:00:00Z");
        Instant back = left.plus(Duration.ofDays(30));
        for (Instant night = at("2026-01-01T17:00:00Z"); night.isBefore(at("2026-07-30T17:00:00Z")); night = night.plus(Duration.ofDays(1))) {
            boolean away = !night.isBefore(left) && night.isBefore(back);
            stays.add(away ? lviv(1L, night.toString(), Duration.ofHours(14)) : home(night.toString(), Duration.ofHours(14)));
        }

        List<Journey> journeys = ReplayJourneys.find(stays, KYIV, NOW);

        assertEquals(1, journeys.size());
        assertEquals("Home", journeys.getFirst().home().name());
        assertEquals(30, journeys.getFirst().nightsAway());
    }

    @Test
    void aLongHolidayBetweenMonthsAtHomeIsStillAway() {
        var stays = List.of(
                home("2026-04-01T00:00:00Z", Duration.ofDays(91)),
                lviv(1L, "2026-07-01T09:00:00Z", Duration.ofDays(40)),
                home("2026-08-10T12:00:00Z", Duration.ofDays(90)));

        List<Journey> journeys = ReplayJourneys.find(stays, KYIV, NOW);

        assertEquals(1, journeys.size());
        assertEquals("Home", journeys.getFirst().home().name());
        assertEquals(40, journeys.getFirst().nightsAway());
    }

    @Test
    void anOpenJourneyEndsWithItsLastStayButNeverAfterNow() {
        var stays = List.of(
                home("2026-10-01T00:00:00Z", Duration.ofDays(20)),
                lviv(1L, "2026-10-21T09:00:00Z", Duration.ofDays(10)));

        Journey journey = ReplayJourneys.find(stays, KYIV, at("2026-10-25T00:00:00Z")).getFirst();

        assertTrue(journey.open());
        assertEquals(at("2026-10-25T00:00:00Z"), journey.end());
        // Nights after what has been observed are not counted, and the stay ends where the journey does.
        assertEquals(3, journey.nightsAway());
        assertEquals(3, journey.destination().nights());
        assertEquals(at("2026-10-25T00:00:00Z"), journey.destination().departure());
    }

    @Test
    void summarizesANamedTripsWindowAgainstHomeBeforeIt() {
        var stays = List.of(
                home("2026-07-01T00:00:00Z", Duration.ofDays(31)),
                lviv(1L, "2026-08-01T09:00:00Z", Duration.ofDays(2)),
                home("2026-08-03T12:00:00Z", Duration.ofDays(5)));

        var summary = ReplayJourneys.summarize(stays, at("2026-08-01T00:00:00Z"), at("2026-08-04T00:00:00Z"), KYIV);

        assertEquals("Home", summary.home().name());
        assertEquals(2, summary.nightsAway());
        assertEquals("Hotel Lviv", summary.destination().name());
        assertNull(ReplayJourneys.summarize(List.of(), at("2026-08-01T00:00:00Z"), at("2026-08-04T00:00:00Z"), KYIV)
                .destination());
    }

    private static StayPlace home(String start, Duration duration) {
        return new StayPlace(at(start), duration.toSeconds(), 50.4501, 30.5234, "Home", 10L, null, "Kyiv");
    }

    private static StayPlace lviv(Long geocodingId, String start, Duration duration) {
        return new StayPlace(at(start), duration.toSeconds(), 49.8397, 24.0297, "Hotel Lviv", null, geocodingId, "Lviv");
    }

    private static StayPlace lvivFlat(String start) {
        return new StayPlace(at(start), Duration.ofHours(14).toSeconds(), 49.8419, 24.0315, "Flat Lviv", 20L, null, "Lviv");
    }

    private static StayPlace krakow(String start, Duration duration) {
        return new StayPlace(at(start), duration.toSeconds(), 50.0647, 19.9450, "Krakow", null, null, null);
    }

    private static Instant at(String value) {
        return Instant.parse(value);
    }
}
