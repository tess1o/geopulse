package org.github.tess1o.geopulse.memories.service;

import java.time.DayOfWeek;
import java.time.LocalDate;
import java.time.temporal.ChronoUnit;
import java.time.temporal.TemporalAdjusters;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;
import java.util.OptionalInt;

/**
 * A weekly edition of Memories: the seven local dates from its Sunday, matched against the same week in earlier
 * years. A historical date belongs to the edition holding its anniversary, {@code h.plusYears(N)}, so every date
 * belongs to exactly one edition a year; Feb 29 has its anniversary on Feb 28 in years that are not leap years.
 */
public record MemoryEdition(LocalDate date) {

    private static final LocalDate FIRST_EDITION = LocalDate.of(1970, 1, 4);

    public MemoryEdition {
        if (date.getDayOfWeek() != DayOfWeek.SUNDAY) {
            throw new IllegalArgumentException("An edition starts on a Sunday, not " + date);
        }
    }

    /** The edition shown on {@code today}: the one starting on the latest Sunday on or before it. */
    public static MemoryEdition current(LocalDate today) {
        return new MemoryEdition(today.with(TemporalAdjusters.previousOrSame(DayOfWeek.SUNDAY)));
    }

    public LocalDate lastDay() {
        return date.plusDays(6);
    }

    public MemoryEdition next() {
        return new MemoryEdition(date.plusWeeks(1));
    }

    /** Weeks since the Sunday of 1970-01-04. */
    public long number() {
        return ChronoUnit.WEEKS.between(FIRST_EDITION, date);
    }

    /** How many years ago {@code historical} was, if its anniversary falls in this edition. */
    public OptionalInt offsetOf(LocalDate historical) {
        for (int years : new int[]{date.getYear() - historical.getYear(), lastDay().getYear() - historical.getYear()}) {
            if (years >= 1 && contains(historical.plusYears(years))) {
                return OptionalInt.of(years);
            }
        }
        return OptionalInt.empty();
    }

    /** How a span of local dates matches the edition. */
    public record Match(int yearsAgo, boolean startsInWeek) {
    }

    /**
     * Whether any date of {@code [from, to]} has its anniversary in this edition, for the most recent year that does;
     * {@code startsInWeek} tells whether {@code from} itself does.
     */
    public Optional<Match> overlap(LocalDate from, LocalDate to) {
        int fewest = Math.max(1, date.getYear() - to.getYear());
        int most = lastDay().getYear() - from.getYear();
        for (int years = fewest; years <= most; years++) {
            LocalDate start = from.plusYears(years);
            LocalDate end = to.plusYears(years);
            if (!start.isAfter(lastDay()) && !end.isBefore(date)) {
                return Optional.of(new Match(years, contains(start)));
            }
        }
        return Optional.empty();
    }

    /** Offsets with possible memories, from last year back to {@code firstRecorded}; none within the first year. */
    public List<Integer> offsets(LocalDate firstRecorded) {
        List<Integer> offsets = new ArrayList<>();
        for (int years = 1; !fetchTo(years).isBefore(firstRecorded); years++) {
            offsets.add(years);
        }
        return offsets;
    }

    /** Local dates that can hold a match {@code years} ago, a day wider on each side than the projected week. */
    public LocalDate fetchFrom(int years) {
        return date.minusYears(years).minusDays(1);
    }

    public LocalDate fetchTo(int years) {
        return lastDay().minusYears(years).plusDays(1);
    }

    private boolean contains(LocalDate day) {
        return !day.isBefore(date) && !day.isAfter(lastDay());
    }
}
