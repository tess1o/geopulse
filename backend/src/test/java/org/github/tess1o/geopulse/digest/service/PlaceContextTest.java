package org.github.tess1o.geopulse.digest.service;

import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.DayOfWeek;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalTime;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

@Tag("unit")
class PlaceContextTest {

    private static final ZoneId KYIV = ZoneId.of("Europe/Kyiv");
    private static final LocalDate FIRST_DAY = LocalDate.of(2025, 1, 1);
    private static final Instant MIDDLE = at(LocalDate.of(2025, 4, 1), 12);

    private static final Spot HOME = new Spot(1L, "Home", 50.45, 30.52);
    private static final Spot WORK = new Spot(2L, "Office", 50.44, 30.50);
    private static final Spot GYM = new Spot(3L, "Gym", 50.46, 30.51);
    private static final Spot PARENTS = new Spot(4L, "Parents", 50.40, 30.60);
    private static final Spot CAFE = new Spot(5L, "Cafe", 50.45, 30.53);
    private static final Spot NEW_HOME = new Spot(6L, "New home", 49.84, 24.03);

    @Test
    void homeAndTheTopThreeRegularPlacesByTimeAreRoutine() {
        PlaceContext context = PlaceContext.of(routineLife(HOME, 180), KYIV, at(FIRST_DAY.plusDays(400), 0));

        assertEquals(HOME.key(), context.homeAt(MIDDLE).key());
        assertTrue(context.isRoutineAt(HOME.key(), MIDDLE));
        assertTrue(context.isRoutineAt(WORK.key(), MIDDLE));
        assertTrue(context.isRoutineAt(GYM.key(), MIDDLE));
        assertTrue(context.isRoutineAt(PARENTS.key(), MIDDLE));
    }

    @Test
    void aWeeklyCafeBehindThreeBiggerRegularPlacesIsNotRoutine() {
        PlaceContext context = PlaceContext.of(routineLife(HOME, 180), KYIV, at(FIRST_DAY.plusDays(400), 0));

        assertFalse(context.isRoutineAt(CAFE.key(), MIDDLE), "Saturday cafe is a memory, not a routine");
    }

    @Test
    void aTwoWeekHotelStayIsNotRoutineHoweverLong() {
        Spot hotel = new Spot(7L, "Hotel", 50.47, 30.49);
        List<StayPlace> stays = new ArrayList<>(nightsAt(HOME, FIRST_DAY, 180));
        // Two weeks of whole days in a hotel in the same city: more time than any other place but home.
        stays.removeIf(stay -> !stay.start().isBefore(at(LocalDate.of(2025, 3, 20), 0))
                && stay.start().isBefore(at(LocalDate.of(2025, 4, 3), 0)));
        for (int day = 0; day < 14; day++) {
            stays.add(stay(hotel, at(LocalDate.of(2025, 3, 20).plusDays(day), 0), Duration.ofHours(23)));
        }
        PlaceContext context = PlaceContext.of(sorted(stays), KYIV, at(FIRST_DAY.plusDays(400), 0));

        assertFalse(context.isRoutineAt(hotel.key(), MIDDLE), "14 dates over 14 days do not span 28 days");
    }

    @Test
    void homeAndRoutineFollowTheUserWhenTheyMove() {
        List<StayPlace> stays = new ArrayList<>(routineLife(HOME, 180));
        stays.addAll(nightsAt(NEW_HOME, FIRST_DAY.plusDays(180), 365));
        PlaceContext context = PlaceContext.of(sorted(stays), KYIV, at(FIRST_DAY.plusDays(600), 0));
        Instant later = at(FIRST_DAY.plusDays(450), 12);

        assertEquals(HOME.key(), context.homeAt(MIDDLE).key());
        assertEquals(NEW_HOME.key(), context.homeAt(later).key());
        assertTrue(context.isRoutineAt(NEW_HOME.key(), later));
        assertFalse(context.isRoutineAt(HOME.key(), later));
        assertFalse(context.isRoutineAt(WORK.key(), later), "the old office is no longer routine");
    }

    @Test
    void answersMomentsInAnyOrder() {
        PlaceContext context = PlaceContext.of(routineLife(HOME, 180), KYIV, at(FIRST_DAY.plusDays(400), 0));

        assertEquals(HOME.key(), context.homeAt(at(FIRST_DAY.plusDays(150), 0)).key());
        assertEquals(HOME.key(), context.homeAt(at(FIRST_DAY.plusDays(20), 0)).key());
    }

    /** Nights at home, office on weekdays, gym three times a week, parents on Sundays, a cafe on Saturdays. */
    private static List<StayPlace> routineLife(Spot home, int days) {
        List<StayPlace> stays = new ArrayList<>(nightsAt(home, FIRST_DAY, days));
        for (int offset = 0; offset < days; offset++) {
            LocalDate day = FIRST_DAY.plusDays(offset);
            DayOfWeek weekday = day.getDayOfWeek();
            if (weekday.getValue() <= 5) {
                stays.add(stay(WORK, at(day, 9), Duration.ofHours(8)));
            }
            if (weekday == DayOfWeek.MONDAY || weekday == DayOfWeek.WEDNESDAY || weekday == DayOfWeek.FRIDAY) {
                stays.add(stay(GYM, at(day, 18), Duration.ofMinutes(90)));
            }
            if (weekday == DayOfWeek.SUNDAY) {
                stays.add(stay(PARENTS, at(day, 12), Duration.ofHours(5)));
            }
            if (weekday == DayOfWeek.SATURDAY) {
                stays.add(stay(CAFE, at(day, 11), Duration.ofHours(2)));
            }
        }
        return sorted(stays);
    }

    /** Evenings and nights at {@code spot}, 20:00 to 08:00. */
    private static List<StayPlace> nightsAt(Spot spot, LocalDate first, int days) {
        List<StayPlace> stays = new ArrayList<>();
        for (int offset = 0; offset < days; offset++) {
            stays.add(stay(spot, at(first.plusDays(offset), 20), Duration.ofHours(12)));
        }
        return stays;
    }

    private static List<StayPlace> sorted(List<StayPlace> stays) {
        return stays.stream().sorted(Comparator.comparing(StayPlace::start)).toList();
    }

    private static StayPlace stay(Spot spot, Instant start, Duration duration) {
        return new StayPlace(start, duration.toSeconds(), spot.latitude(), spot.longitude(), spot.name(), spot.id(),
                null, "Kyiv");
    }

    private static Instant at(LocalDate day, int hour) {
        return day.atTime(LocalTime.of(hour, 0)).atZone(KYIV).toInstant();
    }

    private record Spot(Long id, String name, double latitude, double longitude) {
        String key() {
            return "favorite:" + id;
        }
    }
}
