package org.github.tess1o.geopulse.memories.service;

import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto;
import org.github.tess1o.geopulse.memories.service.MemoryCandidate.Kind;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

@Tag("unit")
class MemorySelectorTest {

    private static final ZoneId UTC = ZoneOffset.UTC;

    @Test
    void aHiddenKyotoVisitHidesTheTripItMergedIntoEvenWhenTokyoNamesIt() {
        MemoryCandidate trip = named(Kind.NAMED_TRIP, 1, "Japan 2022", "2022-12-14", "2022-12-24");
        MemoryCandidate tokyo = journey(2, "Tokyo", "Japan", "2022-12-14", "2022-12-18");
        MemoryCandidate kyoto = cityVisit(3, "Kyoto", "Japan", "2022-12-16", "2022-12-17");
        HiddenMemoryEntity kyotoHidden = rule(HiddenMemoryKind.EVENT, "city:Japan:Kyoto@2022-12-16/2022-12-17",
                LocalDate.parse("2022-12-16"), LocalDate.parse("2022-12-17"));

        MemorySelector.Selection shown = MemorySelector.select(List.of(trip, tokyo, kyoto), List.of(), UTC);
        MemorySelector.Selection hidden = MemorySelector.select(List.of(trip, tokyo, kyoto), List.of(kyotoHidden), UTC);

        assertEquals(1, shown.cards().size());
        assertEquals("Japan 2022", shown.cards().getFirst().headline());
        assertEquals(0, hidden.cards().size());
        assertEquals(1, hidden.hiddenCount());
    }

    @Test
    void aLabelLongerThanAMonthDoesNotNameTheMemoriesOfItsPeriod() {
        MemoryCandidate yearAbroad = named(Kind.LABEL, 1, "Year abroad", "2022-06-01", "2023-06-01");
        yearAbroad.qualifies = false;
        MemoryCandidate lisbon = journey(2, "Lisbon", "Portugal", "2022-12-15", "2022-12-19");
        MemoryCandidate note = note(3, "First snow", "2022-12-20");

        List<MemoryCardDto> cards = MemorySelector.select(List.of(yearAbroad, lisbon, note), List.of(), UTC).cards();

        assertEquals(List.of("First snow", "Lisbon"), cards.stream().map(MemoryCardDto::headline).toList());
    }

    @Test
    void picksAtMostFiveCards() {
        List<MemoryCandidate> candidates = new ArrayList<>();
        for (int i = 0; i < 7; i++) {
            candidates.add(journey(10 + i, "City " + i, "Country", "2022-12-1" + i, "2022-12-1" + (i + 1)));
        }

        assertEquals(5, MemorySelector.select(candidates, List.of(), UTC).cards().size());
    }

    @Test
    void oneCardPerHeadlineAndOneRediscoverWithSomethingTheUserWroteFirst() {
        List<MemoryCandidate> candidates = List.of(
                journey(10, "Lisbon", "Portugal", "2022-12-15", "2022-12-19"),
                journey(11, "Lisbon", "Portugal", "2021-12-15", "2021-12-17"),
                journey(12, "Porto", "Portugal", "2020-12-16", "2020-12-18"),
                rediscover(30, "Cafe"),
                rediscover(31, "Bakery"),
                note(40, "A note", "2019-12-17"));

        List<String> headlines = MemorySelector.select(candidates, List.of(), UTC).cards().stream()
                .map(MemoryCardDto::headline).toList();

        assertEquals(4, headlines.size(), headlines.toString());
        assertEquals("A note", headlines.getFirst());
        assertEquals(1, headlines.stream().filter("Lisbon"::equals).count());
        assertEquals(1, headlines.stream().filter(name -> name.equals("Cafe") || name.equals("Bakery")).count());
        assertTrue(headlines.getLast().equals("Cafe") || headlines.getLast().equals("Bakery"), "rediscover ranks last");
    }

    @Test
    void onlyMemoriesWithAStoryLead() {
        MemoryCandidate shortVisit = cityVisit(1, "Bucha", "Ukraine", "2022-12-16", "2022-12-17");
        shortVisit.notRoutineSeconds = 3 * 3600;
        MemoryCandidate longVisit = cityVisit(2, "Irpin", "Ukraine", "2022-12-16", "2022-12-17");
        longVisit.notRoutineSeconds = 4 * 3600;
        MemoryCandidate dayOut = journey(3, "Kraków", "Poland", "2022-12-16", "2022-12-17");
        dayOut.nights = 0;
        MemoryCandidate place = rediscover(4, "Cafe");

        assertEquals(false, MemorySelector.lead(new MemorySelector.Cluster(shortVisit)));
        assertEquals(true, MemorySelector.lead(new MemorySelector.Cluster(longVisit)));
        assertEquals(false, MemorySelector.lead(new MemorySelector.Cluster(dayOut)));
        assertEquals(true, MemorySelector.lead(new MemorySelector.Cluster(journey(5, "Lisbon", "Portugal", "2022-12-14", "2022-12-18"))));
        assertEquals(true, MemorySelector.lead(new MemorySelector.Cluster(note(6, "First snow", "2022-12-16"))));
        assertEquals(false, MemorySelector.lead(new MemorySelector.Cluster(place)));
    }

    @Test
    void splitsAProviderNameFromItsAddressButKeepsNamesTheUserChose() {
        assertEquals(List.of("Café Pushka", "вулиця Руська 1"),
                List.of(MemoryCandidate.splitName("Café Pushka (вулиця Руська 1)", false)));
        assertEquals(List.of("Café (old)", "main"), List.of(MemoryCandidate.splitName("Café (old) (main)", false)),
                "the formatter writes \"Name (address)\": the last bracket is the address");
        assertEquals("Mum's (new flat)", MemoryCandidate.splitName("Mum's (new flat)", true)[0]);
        assertTrue(MemoryCandidate.namesAPlace("Café Pushka (вулиця Руська 1)", false));
        assertEquals(false, MemoryCandidate.namesAPlace("вулиця Руська 3", false));
        assertTrue(MemoryCandidate.namesAPlace("Grandma's birthday", true));
    }

    private static MemoryCandidate named(Kind kind, long id, String name, String from, String to) {
        MemoryCandidate candidate = candidate(kind, id, from, to);
        candidate.headline = name;
        candidate.memoryKey = (kind == Kind.LABEL ? "label:" : "trip:") + id;
        return candidate;
    }

    private static MemoryCandidate journey(long id, String city, String country, String from, String to) {
        MemoryCandidate candidate = candidate(Kind.JOURNEY, id, from, to);
        candidate.headline = city;
        candidate.setLocation(null, null, city, country);
        candidate.eventTarget = MemoryCandidate.cityKey(country, city);
        candidate.nights = 1;
        return candidate;
    }

    private static MemoryCandidate cityVisit(long id, String city, String country, String from, String to) {
        MemoryCandidate candidate = journey(id, city, country, from, to);
        return copy(candidate, Kind.CITY_VISIT);
    }

    private static MemoryCandidate note(long id, String title, String day) {
        MemoryCandidate candidate = candidate(Kind.NOTE, id, day, day);
        candidate.headline = title;
        candidate.memoryKey = "note:" + id;
        return candidate;
    }

    private static MemoryCandidate rediscover(long id, String name) {
        MemoryCandidate candidate = candidate(Kind.REDISCOVER, id, "2020-01-01", "2020-01-02");
        candidate.headline = name;
        candidate.memoryKey = "rediscover-geo:" + id;
        candidate.placeType = "geocoding";
        candidate.placeId = id;
        return candidate;
    }

    private static MemoryCandidate candidate(Kind kind, long id, String from, String to) {
        Instant start = LocalDate.parse(from).atStartOfDay(UTC).toInstant();
        Instant end = from.equals(to) ? start : LocalDate.parse(to).atStartOfDay(UTC).toInstant();
        MemoryCandidate candidate = new MemoryCandidate(kind, id, start, end);
        candidate.zone = UTC;
        candidate.localStart = LocalDate.parse(from);
        candidate.localEnd = end.equals(start) ? candidate.localStart : LocalDate.parse(to).minusDays(1);
        candidate.qualifies = true;
        candidate.startsInWeek = true;
        candidate.yearsAgo = 3;
        return candidate;
    }

    private static MemoryCandidate copy(MemoryCandidate from, Kind kind) {
        MemoryCandidate candidate = new MemoryCandidate(kind, from.id, from.start, from.end);
        candidate.zone = from.zone;
        candidate.localStart = from.localStart;
        candidate.localEnd = from.localEnd;
        candidate.qualifies = true;
        candidate.startsInWeek = true;
        candidate.headline = from.headline;
        candidate.setLocation(null, null, from.city, from.country);
        candidate.eventTarget = from.eventTarget;
        return candidate;
    }

    private static HiddenMemoryEntity rule(HiddenMemoryKind kind, String key, LocalDate from, LocalDate to) {
        return HiddenMemoryEntity.builder().kind(kind).subjectKey(key).label(key).dateFrom(from).dateTo(to).build();
    }
}
