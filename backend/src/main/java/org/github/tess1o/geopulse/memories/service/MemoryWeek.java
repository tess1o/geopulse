package org.github.tess1o.geopulse.memories.service;

import org.github.tess1o.geopulse.digest.service.PlaceContext;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Place;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.dto.MemoryVisitDto;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Stay;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Trip;
import org.github.tess1o.geopulse.memories.service.MemoryCandidate.Kind;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.Comparator;
import java.util.List;
import java.util.Objects;

/**
 * Tells a whole ordinary week of an earlier year, for editions without a memory of their own (section 5.5 of
 * docs/design/memory-inbox.md). It takes the most recent year with anything recorded in the profile timezone's week.
 */
final class MemoryWeek {
    /** A shorter visit does not stand out. */
    static final Duration LONGEST_VISIT_MIN = Duration.ofMinutes(30);

    private final MemoryEdition edition;
    private final ZoneId zone;
    private final List<Stay> stays;
    private final List<Trip> trips;
    private final PlaceContext places;
    private final List<HiddenMemoryEntity> rules;

    MemoryWeek(MemoryEdition edition, ZoneId zone, List<Stay> stays, List<Trip> trips, PlaceContext places,
               List<HiddenMemoryEntity> rules) {
        this.edition = edition;
        this.zone = zone;
        this.stays = stays;
        this.trips = trips;
        this.places = places;
        this.rules = rules;
    }

    /** The week found, null without one, and whether a hide rule kept a week with something recorded from it. */
    record Found(MemoryCandidate week, boolean hidden) {
    }

    Found find(List<Integer> offsets) {
        boolean hidden = false;
        for (int years : offsets) {
            LocalDate first = edition.date().minusYears(years);
            LocalDate last = edition.lastDay().minusYears(years);
            Instant from = first.atStartOfDay(zone).toInstant();
            Instant to = last.plusDays(1).atStartOfDay(zone).toInstant();
            List<Stay> inWeek = stays.stream()
                    .filter(stay -> stay.start().isBefore(to) && stay.end().isAfter(from)).toList();
            List<Trip> travelled = trips.stream()
                    .filter(trip -> !trip.start().isBefore(from) && trip.start().isBefore(to)).toList();
            if (inWeek.isEmpty() && travelled.isEmpty()) {
                continue;
            }
            List<Stay> visible = inWeek.stream()
                    .filter(stay -> rules.stream().noneMatch(rule -> hidesPlaceOf(rule, stay))).toList();
            List<Stay> out = visible.stream().filter(stay -> !atHome(stay)).toList();
            boolean partlyHidden = visible.size() < inWeek.size();
            // A week that only looks like one at home, because the rest of it is hidden, is not told.
            if (rules.stream().anyMatch(rule -> hidesWeek(rule, first, last)) || (partlyHidden && out.isEmpty())) {
                hidden = true;
                continue;
            }
            // The distance would tell of the way to a hidden place.
            return new Found(week(years, first, last, from, to, out, partlyHidden ? List.of() : travelled), hidden);
        }
        return new Found(null, hidden);
    }

    private MemoryCandidate week(int years, LocalDate first, LocalDate last, Instant from, Instant to, List<Stay> out,
                                 List<Trip> travelled) {
        MemoryCandidate week = new MemoryCandidate(Kind.WEEK, first.toEpochDay(), from, to);
        week.memoryKey = "week:" + first;
        week.zone = zone;
        week.localStart = first;
        week.localEnd = last;
        week.yearsAgo = years;
        week.startsInWeek = true;
        week.qualifies = true;
        week.placeCount = (int) out.stream().map(stay -> PlaceContext.placeKey(stay.place())).distinct().count();
        MemoryFinder.describeMovement(week, travelled);
        week.distanceFromHomeMeters = out.stream().map(this::metersFromHome).filter(Objects::nonNull)
                .max(Comparator.naturalOrder()).orElse(null);
        Stay longest = out.stream()
                .filter(stay -> stay.name() != null && !stay.name().isBlank())
                .filter(stay -> stay.durationSeconds() >= LONGEST_VISIT_MIN.toSeconds())
                .filter(stay -> !places.isRoutineAt(PlaceContext.placeKey(stay.place()), stay.start()))
                .max(Comparator.comparingLong(Stay::durationSeconds)
                        .thenComparing(Stay::start, Comparator.reverseOrder()))
                .orElse(null);
        String name = null;
        if (longest != null) {
            name = MemoryCandidate.splitName(longest.name(), longest.personalName())[0];
            week.longestVisit = new MemoryVisitDto(name, longest.durationSeconds() / 60,
                    longest.start().atZone(zone).toLocalDate());
            week.setLocation(MemoryFinder.placeKey(longest), name, null, null);
        }
        week.places = MemoryFinder.namedPlaces(out, name);
        return week;
    }

    private boolean atHome(Stay stay) {
        Place home = places.homeAt(stay.start());
        return home != null && home.key().equals(PlaceContext.placeKey(stay.place()));
    }

    private Long metersFromHome(Stay stay) {
        Place home = places.homeAt(stay.start());
        return home == null ? null : Math.round(GeoUtils.haversine(home.latitude(), home.longitude(),
                stay.latitude(), stay.longitude()));
    }

    private static boolean hidesPlaceOf(HiddenMemoryEntity rule, Stay stay) {
        String key = rule.getSubjectKey();
        return switch (rule.getKind()) {
            case PLACE -> key.equals(MemoryFinder.placeKey(stay));
            case CITY -> stay.city() != null && stay.country() != null
                    && key.equals(MemoryCandidate.cityKey(stay.country(), stay.city()));
            case COUNTRY -> stay.country() != null && key.equals(MemoryCandidate.countryKey(stay.country()));
            default -> false;
        };
    }

    /** The week itself, or any date in it: also those of a hidden event, whose places the week would name. */
    private static boolean hidesWeek(HiddenMemoryEntity rule, LocalDate first, LocalDate last) {
        return switch (rule.getKind()) {
            case MEMORY -> rule.getSubjectKey().equals("week:" + first);
            case EVENT, DATES -> !rule.getDateFrom().isAfter(last) && !rule.getDateTo().isBefore(first);
            default -> false;
        };
    }
}
