package org.github.tess1o.geopulse.memories.service;

import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.LocalDate;
import java.util.OptionalInt;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

@Tag("unit")
class MemoryEditionTest {

    @Test
    void anEditionIsTheLatestSundayOnOrBeforeToday() {
        assertEquals(LocalDate.of(2026, 12, 13), MemoryEdition.current(LocalDate.of(2026, 12, 17)).date());
        assertEquals(LocalDate.of(2026, 12, 13), MemoryEdition.current(LocalDate.of(2026, 12, 13)).date());
        assertEquals(LocalDate.of(2026, 12, 13), MemoryEdition.current(LocalDate.of(2026, 12, 19)).date());
        assertThrows(IllegalArgumentException.class, () -> new MemoryEdition(LocalDate.of(2026, 12, 14)));
    }

    @Test
    void aDateBelongsToTheWeekHoldingItsAnniversary() {
        MemoryEdition edition = new MemoryEdition(LocalDate.of(2025, 12, 14));

        assertEquals(OptionalInt.of(3), edition.offsetOf(LocalDate.of(2022, 12, 14)));
        assertEquals(OptionalInt.of(3), edition.offsetOf(LocalDate.of(2022, 12, 20)));
        assertEquals(OptionalInt.empty(), edition.offsetOf(LocalDate.of(2022, 12, 13)));
        assertEquals(OptionalInt.empty(), edition.offsetOf(LocalDate.of(2022, 12, 21)));
        assertEquals(OptionalInt.empty(), edition.offsetOf(LocalDate.of(2025, 12, 15)), "this year is not a memory");
    }

    @Test
    void weeksAcrossTheNewYearNeedNoSpecialCase() {
        MemoryEdition edition = new MemoryEdition(LocalDate.of(2025, 12, 28));

        assertEquals(OptionalInt.of(3), edition.offsetOf(LocalDate.of(2023, 1, 2)));
        assertEquals(OptionalInt.of(3), edition.offsetOf(LocalDate.of(2022, 12, 28)));
        assertEquals(OptionalInt.of(1), edition.offsetOf(LocalDate.of(2025, 1, 3)));
    }

    @Test
    void adjacentEditionsNeverShowTheSameDayTwice() {
        MemoryEdition before = new MemoryEdition(LocalDate.of(2032, 2, 22));
        MemoryEdition leapDay = new MemoryEdition(LocalDate.of(2032, 2, 29));

        assertEquals(OptionalInt.of(1), before.offsetOf(LocalDate.of(2031, 2, 28)));
        assertEquals(OptionalInt.empty(), leapDay.offsetOf(LocalDate.of(2031, 2, 28)));
        assertEquals(OptionalInt.of(4), leapDay.offsetOf(LocalDate.of(2028, 2, 29)));
        assertEquals(OptionalInt.empty(), before.offsetOf(LocalDate.of(2028, 2, 29)));
    }

    @Test
    void aHistoricalLeapDayBelongsToTheWeekWithFebruary28InOtherYears() {
        MemoryEdition endsOn28 = new MemoryEdition(LocalDate.of(2026, 2, 22));
        MemoryEdition startsOn28 = new MemoryEdition(LocalDate.of(2027, 2, 28));
        MemoryEdition startsOnMarch1Week = new MemoryEdition(LocalDate.of(2026, 3, 1));

        assertEquals(OptionalInt.of(2), endsOn28.offsetOf(LocalDate.of(2024, 2, 29)));
        assertEquals(OptionalInt.empty(), startsOnMarch1Week.offsetOf(LocalDate.of(2024, 2, 29)));
        assertEquals(OptionalInt.of(3), startsOn28.offsetOf(LocalDate.of(2024, 2, 29)));
        assertEquals(OptionalInt.of(3), startsOn28.offsetOf(LocalDate.of(2024, 3, 1)));
    }

    @Test
    void anEventMatchesWhenAnyOfItsDatesDoes() {
        MemoryEdition edition = new MemoryEdition(LocalDate.of(2025, 12, 14));

        MemoryEdition.Match continuing = edition.overlap(LocalDate.of(2022, 12, 9), LocalDate.of(2022, 12, 16)).orElseThrow();
        assertEquals(3, continuing.yearsAgo());
        assertFalse(continuing.startsInWeek());

        MemoryEdition.Match starting = edition.overlap(LocalDate.of(2022, 12, 15), LocalDate.of(2022, 12, 30)).orElseThrow();
        assertTrue(starting.startsInWeek());

        assertTrue(edition.overlap(LocalDate.of(2022, 12, 1), LocalDate.of(2022, 12, 13)).isEmpty());
        assertTrue(edition.overlap(LocalDate.of(2025, 12, 1), LocalDate.of(2025, 12, 16)).isEmpty(),
                "an event of this year is not a memory");
    }

    @Test
    void offsetsRunFromLastYearBackToTheFirstRecordedYear() {
        MemoryEdition edition = new MemoryEdition(LocalDate.of(2025, 12, 28));

        assertEquals(java.util.List.of(1, 2, 3), edition.offsets(LocalDate.of(2022, 6, 1)));
        assertEquals(java.util.List.of(1, 2, 3), edition.offsets(LocalDate.of(2023, 1, 1)),
                "the week reaches into 2026, so January 2023 is three years ago");
        assertEquals(java.util.List.of(), edition.offsets(LocalDate.of(2025, 12, 1)));
    }

    @Test
    void numbersEditionsByWeek() {
        assertEquals(0, new MemoryEdition(LocalDate.of(1970, 1, 4)).number());
        assertEquals(1, new MemoryEdition(LocalDate.of(1970, 1, 11)).number());
    }
}
