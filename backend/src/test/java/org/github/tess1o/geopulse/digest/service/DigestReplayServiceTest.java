package org.github.tess1o.geopulse.digest.service;

import org.github.tess1o.geopulse.digest.service.DigestReplayService.Candidate;
import org.github.tess1o.geopulse.digest.service.DigestReplayService.NamedTrip;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Journey;
import org.github.tess1o.geopulse.gps.model.GpsRoutePoint;
import org.github.tess1o.geopulse.shared.geo.GpsPoint;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository.TripStartAndDistance;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.time.ZoneId;
import java.util.List;
import java.util.function.Function;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;

@Tag("unit")
class DigestReplayServiceTest {

    private static final Function<Instant, Integer> KYIV_MONTH =
            instant -> instant.atZone(ZoneId.of("Europe/Kyiv")).getMonthValue();
    private static final Function<Instant, Integer> UTC_MONTH =
            instant -> instant.atZone(ZoneId.of("UTC")).getMonthValue();

    private static final Instant YEAR_START = Instant.parse("2025-12-01T00:00:00Z");
    private static final Instant YEAR_END = Instant.parse("2027-02-01T00:00:00Z");

    /** The first candidate of each chapter, as the film picks it when every candidate has a route. */
    private static List<Chapter> select(List<TripStartAndDistance> trips, List<NamedTrip> namedTrips,
                                        Function<Instant, Integer> chapterOf) {
        return DigestReplayService.rankCandidates(trips, namedTrips, List.of(), YEAR_START, YEAR_END, chapterOf)
                .values().stream()
                .map(candidates -> new Chapter(candidates.getFirst().tripId(), candidates.getFirst().namedTrip()))
                .toList();
    }

    private record Chapter(Long tripId, NamedTrip namedTrip) {
    }

    @Test
    void selectsLongestTripPerUserLocalMonthWithDeterministicTies() {
        var shorterJanuary = candidate(1, "2026-01-10T12:00:00Z", 100);
        var earlierLongestJanuary = candidate(2, "2026-01-11T12:00:00Z", 500);
        var laterLongestJanuary = candidate(3, "2026-01-20T12:00:00Z", 500);
        var localFebruary = candidate(4, "2026-01-31T22:30:00Z", 300);

        var chapters = select(
                List.of(shorterJanuary, laterLongestJanuary, localFebruary, earlierLongestJanuary), List.of(), KYIV_MONTH);

        assertEquals(List.of(2L, 4L), chapters.stream().map(Chapter::tripId).toList());
    }

    @Test
    void breaksExactTiesById() {
        var chapters = select(
                List.of(candidate(8, "2026-06-10T12:00:00Z", 500), candidate(7, "2026-06-10T12:00:00Z", 500)),
                List.of(), UTC_MONTH);

        assertEquals(7L, chapters.getFirst().tripId());
    }

    @Test
    void aNamedTripIsItsMonthsChapterAndItsLegsAreNotPickedForAnotherMonth() {
        var lisbon = new NamedTrip(40L, "Lisbon", Instant.parse("2026-03-28T00:00:00Z"), Instant.parse("2026-04-04T00:00:00Z"));
        var flightOut = candidate(1, "2026-03-28T08:00:00Z", 3_000_000);
        var shortMarchWalk = candidate(2, "2026-03-05T08:00:00Z", 900);
        var flightBack = candidate(3, "2026-04-03T18:00:00Z", 3_000_000); // April, but part of the Lisbon trip
        var aprilCommute = candidate(4, "2026-04-10T08:00:00Z", 12_000);

        var chapters = select(
                List.of(flightOut, shortMarchWalk, flightBack, aprilCommute), List.of(lisbon), UTC_MONTH);

        assertEquals(2, chapters.size());
        assertEquals(lisbon, chapters.get(0).namedTrip());
        assertNull(chapters.get(0).tripId());
        assertEquals(4L, chapters.get(1).tripId());
    }

    @Test
    void ignoresANamedTripWithoutTimelineTripsAndKeepsTheFirstNamedTripOfAMonth() {
        var empty = new NamedTrip(1L, "Never tracked", Instant.parse("2026-05-01T00:00:00Z"), Instant.parse("2026-05-03T00:00:00Z"));
        var first = new NamedTrip(2L, "Carpathians", Instant.parse("2026-05-10T00:00:00Z"), Instant.parse("2026-05-12T00:00:00Z"));
        var second = new NamedTrip(3L, "Odesa", Instant.parse("2026-05-20T00:00:00Z"), Instant.parse("2026-05-22T00:00:00Z"));

        var chapters = select(
                List.of(candidate(1, "2026-05-10T09:00:00Z", 200_000), candidate(2, "2026-05-20T09:00:00Z", 450_000)),
                List.of(second, empty, first), UTC_MONTH);

        assertEquals(1, chapters.size());
        assertEquals(first, chapters.getFirst().namedTrip());
    }

    @Test
    void groupsByTheGivenChapterFunction() {
        Function<Instant, Integer> week = instant -> (instant.atZone(ZoneId.of("UTC")).getDayOfMonth() - 1) / 7;

        var chapters = select(List.of(
                candidate(1, "2026-03-02T10:00:00Z", 100),
                candidate(2, "2026-03-07T10:00:00Z", 300),
                candidate(3, "2026-03-08T10:00:00Z", 50),
                candidate(4, "2026-03-31T10:00:00Z", 10)), List.of(), week);

        assertEquals(List.of(2L, 3L, 4L), chapters.stream().map(Chapter::tripId).toList());
    }

    @Test
    void aJourneyOutranksSingleTripsAndKeepsItsLegsOutOfOtherChapters() {
        var journey = journey("2026-08-30T08:00:00Z", "2026-09-02T10:00:00Z", 3, 470_000);
        var shortTrip = journey("2026-08-10T08:00:00Z", "2026-08-11T10:00:00Z", 1, 900_000);
        var augustDrive = candidate(1, "2026-08-20T08:00:00Z", 60_000);
        var wayBack = candidate(2, "2026-09-02T09:00:00Z", 540_000); // September, but part of the journey
        var septemberWalk = candidate(3, "2026-09-10T08:00:00Z", 2_000);

        var chapters = DigestReplayService.rankCandidates(List.of(augustDrive, wayBack, septemberWalk), List.of(),
                List.of(shortTrip, journey), YEAR_START, YEAR_END, UTC_MONTH);

        assertEquals(List.of(8, 9), List.copyOf(chapters.keySet()));
        assertEquals(List.of(journey, shortTrip), chapters.get(8).stream().map(Candidate::journey).limit(2).toList());
        assertEquals(1L, chapters.get(8).get(2).tripId());
        assertEquals(List.of(3L), chapters.get(9).stream().map(Candidate::tripId).toList());
    }

    @Test
    void aNamedTripWinsOverAJourneyItOverlaps() {
        var named = new NamedTrip(5L, "Lviv", Instant.parse("2026-08-01T00:00:00Z"), Instant.parse("2026-08-05T00:00:00Z"));
        var sameTime = journey("2026-08-01T08:00:00Z", "2026-08-04T09:00:00Z", 3, 470_000);

        var chapters = DigestReplayService.rankCandidates(List.of(candidate(1, "2026-08-01T08:00:00Z", 540_000)),
                List.of(named), List.of(sameTime), YEAR_START, YEAR_END, UTC_MONTH);

        assertEquals(List.of(Candidate.named(named)), chapters.get(8));
    }

    @Test
    void keepsEverySingleTripOfAChapterLongestFirst() {
        var trips = java.util.stream.LongStream.rangeClosed(1, 8)
                .mapToObj(id -> candidate(id, "2026-03-0" + id + "T10:00:00Z", id * 100))
                .toList();

        var chapters = DigestReplayService.rankCandidates(trips, List.of(), List.of(), YEAR_START, YEAR_END, UTC_MONTH);

        assertEquals(List.of(8L, 7L, 6L, 5L, 4L, 3L, 2L, 1L), chapters.get(3).stream().map(Candidate::tripId).toList());
    }

    @Test
    void capsLegsTogetherKeepingEveryLegsEnds() {
        List<GpsPoint> longLeg = points(0, 1_500);
        List<GpsPoint> shortLeg = points(10, 500);

        var capped = DigestReplayService.capLegs(List.of(longLeg, shortLeg), 1_000);

        assertEquals(1_000, capped.get(0).size() + capped.get(1).size());
        assertEquals(3d, (double) capped.get(0).size() / capped.get(1).size(), 0.05, "shared by size");
        assertEquals(longLeg.getLast(), capped.get(0).getLast());
        assertEquals(shortLeg.getFirst(), capped.get(1).getFirst());
    }

    @Test
    void neverExceedsTheLimitWhileEveryLegKeepsItsEnds() {
        List<List<GpsPoint>> legs = new java.util.ArrayList<>(List.of(points(0, 10_000)));
        for (int leg = 1; leg <= 10; leg++) {
            legs.add(points(leg, 2));
        }

        var capped = DigestReplayService.capLegs(legs, 1_000);

        assertEquals(1_000, capped.stream().mapToInt(List::size).sum());
        assertEquals(legs.getFirst().getLast(), capped.getFirst().getLast());
        capped.subList(1, 11).forEach(leg -> assertEquals(2, leg.size()));
    }

    private static List<GpsPoint> points(double latitude, int count) {
        return java.util.stream.IntStream.range(0, count)
                .mapToObj(index -> (GpsPoint) new GpsRoutePoint(index / 1_000d, latitude, null, null))
                .toList();
    }

    private static Journey journey(String start, String end, int nights, double farthestMeters) {
        return new Journey(Instant.parse(start), Instant.parse(end), false, null, nights, null, farthestMeters);
    }

    private static TripStartAndDistance candidate(long id, String timestamp, long distanceMeters) {
        return new TripStartAndDistance(id, Instant.parse(timestamp), distanceMeters);
    }

}
