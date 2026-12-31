package org.github.tess1o.geopulse.memories.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.digest.service.PlaceContext;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Place;
import org.github.tess1o.geopulse.geocoding.dto.LocationTimezoneDTO;
import org.github.tess1o.geopulse.geocoding.service.LocationTimezoneService;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto.MemoryType;
import org.github.tess1o.geopulse.memories.model.dto.MemoryEditionDto;
import org.github.tess1o.geopulse.memories.repository.HiddenMemoryRepository;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.First;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Named;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Note;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Range;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Stay;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Trip;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Visited;
import org.github.tess1o.geopulse.memories.service.MemoryCandidate.Kind;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.DateTimeException;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.Period;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.OptionalInt;
import java.util.UUID;
import java.util.stream.Stream;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_MEMORY_EDITION;

/**
 * Builds an edition of Memories from live timeline data with a fixed set of statements, whatever the number of years
 * (section 11 of docs/design/memory-inbox.md). Nothing is stored except the user's hide rules.
 */
@ApplicationScoped
public class MemoriesService {

    /** A local date can start or end this far from the same date in UTC. */
    static final Duration DAY_PADDING = Duration.ofHours(26);
    static final Duration CONTEXT = Duration.ofDays(90);
    static final int REDISCOVER_CHECKS = 5;
    static final int REDISCOVER_EVERY_WEEKS = 4;
    static final Period REDISCOVER_AFTER = Period.ofMonths(12);

    private final MemorySourceRepository sources;
    private final HiddenMemoryRepository hiddenMemories;
    private final LocationTimezoneService timezones;

    public MemoriesService(MemorySourceRepository sources, HiddenMemoryRepository hiddenMemories,
                           LocationTimezoneService timezones) {
        this.sources = sources;
        this.hiddenMemories = hiddenMemories;
        this.timezones = timezones;
    }

    /** The edition starting on {@code requested}, or the current one when it is null. */
    @Transactional
    public MemoryEditionDto edition(UUID userId, ZoneId profileZone, String requested) {
        Instant now = Instant.now();
        MemoryEdition current = MemoryEdition.current(now.atZone(profileZone).toLocalDate());
        MemoryEdition edition = requested == null || requested.isBlank() ? current : parse(requested, current);
        return build(userId, profileZone, edition, edition.equals(current), now);
    }

    /** Builds an edition without photos or any other outside service, for the weekly notification. */
    @Transactional
    public MemoryEditionDto build(UUID userId, ZoneId profileZone, MemoryEdition edition, boolean current, Instant now) {
        Instant first = sources.historyStart(userId);
        List<HiddenMemoryEntity> rules = hiddenMemories.findByUserId(userId);
        if (first == null) {
            return new MemoryEditionDto(edition.date(), current, edition.next().date(), null, now, 0, List.of());
        }
        LocalDate historyStart = first.atZone(profileZone).toLocalDate();
        List<Integer> offsets = edition.offsets(historyStart.minusDays(1));
        if (offsets.isEmpty()) {
            return new MemoryEditionDto(edition.date(), current, edition.next().date(), historyStart, now, 0, List.of());
        }
        List<Range> windows = offsets.stream().map(years -> window(edition, years)).toList();

        Instant endedBefore = edition.date().minus(REDISCOVER_AFTER).atStartOfDay(profileZone).toInstant();
        List<Visited> rotation = rotation(userId, edition, sources.rediscoverable(userId, profileZone, endedBefore),
                rules);
        List<Range> contexts = new ArrayList<>(windows.stream()
                .map(range -> new Range(range.from().minus(CONTEXT), range.to().plus(CONTEXT))).toList());
        rotation.forEach(place -> contexts.add(new Range(place.lastStart().minus(CONTEXT), place.lastEnd().plus(CONTEXT))));
        List<Stay> stays = sources.stays(userId, coalesce(contexts));
        PlaceContext places = PlaceContext.of(stays.stream().map(Stay::place).toList(), profileZone, now);

        MemoryFinder finder = new MemoryFinder(windows, stays, places);
        finder.inferFromStays();
        List<Range> annotated = coalesce(Stream.concat(windows.stream(), finder.eventRanges().stream()).toList());
        List<Trip> trips = sources.trips(userId, annotated);
        List<Note> notes = sources.notes(userId, annotated);
        List<Named> labels = sources.labels(userId, annotated);
        List<Named> namedTrips = sources.namedTrips(userId, annotated);
        finder.addTrips(trips, notes, labels, namedTrips);
        finder.addNotes(notes);
        finder.addNamed(labels, namedTrips);
        List<First> firsts = sources.firstVisits(userId);
        finder.addFirstVisits(firsts.stream().filter(visit -> visit.city() == null).toList(),
                firsts.stream().filter(visit -> visit.city() != null).toList());

        List<MemoryCandidate> candidates = new ArrayList<>(finder.candidates());
        resolveZones(candidates, profileZone);
        candidates.forEach(candidate -> match(candidate, edition));
        rediscover(rotation, places, edition, profileZone).ifPresent(candidates::add);

        MemorySelector.Selection selection = MemorySelector.select(candidates, rules, profileZone);
        if (selection.cards().stream().anyMatch(card -> card.type() != MemoryType.REDISCOVER)) {
            return new MemoryEditionDto(edition.date(), current, edition.next().date(), historyStart, now,
                    selection.hiddenCount(), selection.cards());
        }
        // Nothing of this week stands out, so the week itself is told; a place to rediscover is not about it.
        MemoryWeek.Found found = new MemoryWeek(edition, profileZone, stays, trips, places, rules).find(offsets);
        List<MemoryCardDto> cards = new ArrayList<>(selection.cards());
        int hidden = selection.hiddenCount();
        if (found.week() != null) {
            cards.addFirst(MemorySelector.card(found.week(), profileZone));
        } else if (found.hidden()) {
            hidden = Math.max(1, hidden);
        }
        return new MemoryEditionDto(edition.date(), current, edition.next().date(), historyStart, now, hidden, cards);
    }

    private static MemoryEdition parse(String requested, MemoryEdition current) {
        LocalDate date;
        try {
            date = LocalDate.parse(requested);
        } catch (DateTimeException e) {
            throw new GeoPulseException(INVALID_MEMORY_EDITION, "edition must be a date such as 2026-12-13",
                    Map.of("edition", requested), e);
        }
        if (date.getDayOfWeek() != java.time.DayOfWeek.SUNDAY) {
            throw new GeoPulseException(INVALID_MEMORY_EDITION, "An edition starts on a Sunday",
                    Map.of("edition", requested));
        }
        if (date.isAfter(current.date())) {
            throw new GeoPulseException(INVALID_MEMORY_EDITION, "That edition has not started yet",
                    Map.of("edition", requested, "current", current.date().toString()));
        }
        return new MemoryEdition(date);
    }

    /** The instants that can hold a local date of the week {@code years} ago, in any timezone. */
    private static Range window(MemoryEdition edition, int years) {
        return new Range(edition.fetchFrom(years).atStartOfDay(ZoneOffset.UTC).toInstant().minus(DAY_PADDING),
                edition.fetchTo(years).plusDays(1).atStartOfDay(ZoneOffset.UTC).toInstant().plus(DAY_PADDING));
    }

    /** Sorted ranges with overlapping ones joined. */
    static List<Range> coalesce(List<Range> ranges) {
        List<Range> joined = new ArrayList<>();
        for (Range range : ranges.stream().sorted(Comparator.comparing(Range::from)).toList()) {
            Range last = joined.isEmpty() ? null : joined.getLast();
            if (last != null && !range.from().isAfter(last.to())) {
                joined.set(joined.size() - 1, new Range(last.from(),
                        range.to().isAfter(last.to()) ? range.to() : last.to()));
            } else {
                joined.add(range);
            }
        }
        return joined;
    }

    /**
     * The rediscover candidates to check this edition, in rotation order: at most five, starting at this week's. A
     * place can only come up in one edition out of {@link #REDISCOVER_EVERY_WEEKS}, chosen by a stable hash of the
     * user and the place, so the same place never fills week after week; a week without one stays without one.
     */
    private static List<Visited> rotation(UUID userId, MemoryEdition edition, List<Visited> visited,
                                          List<HiddenMemoryEntity> rules) {
        List<Visited> eligible = visited.stream()
                .filter(place -> rules.stream().noneMatch(rule -> hidesPlace(rule, place)))
                .filter(place -> Math.floorMod(edition.number() - phase(userId, place), (long) REDISCOVER_EVERY_WEEKS) == 0)
                .sorted(Comparator.comparing((Visited place) -> hash(userId + "|" + rediscoverKey(place)))
                        .thenComparing(MemoriesService::rediscoverKey))
                .toList();
        if (eligible.isEmpty()) {
            return List.of();
        }
        int start = (int) Math.floorMod(edition.number(), (long) eligible.size());
        List<Visited> order = new ArrayList<>();
        for (int i = 0; i < Math.min(REDISCOVER_CHECKS, eligible.size()); i++) {
            order.add(eligible.get((start + i) % eligible.size()));
        }
        return order;
    }

    /** The first place of the rotation that was not home or routine when last visited. */
    private static java.util.Optional<MemoryCandidate> rediscover(List<Visited> rotation, PlaceContext places,
                                                                  MemoryEdition edition, ZoneId profileZone) {
        for (Visited place : rotation) {
            String key = (place.favorite() ? "favorite:" : "geocoding:") + place.placeId();
            Place home = places.homeAt(place.lastStart());
            if ((home != null && home.key().equals(key)) || places.isRoutineAt(key, place.lastStart())) {
                continue;
            }
            MemoryCandidate candidate = new MemoryCandidate(Kind.REDISCOVER, place.placeId(), place.lastStart(),
                    place.lastEnd());
            candidate.headline = place.name();
            candidate.memoryKey = rediscoverKey(place);
            String placeKey = place.historyId() != null ? "favhist:" + place.historyId()
                    : (place.favorite() ? "favorite:" : "geo:") + place.placeId();
            candidate.setLocation(placeKey, place.name(), place.city(), place.country());
            candidate.visitDays = place.visitDays();
            candidate.durationSeconds = place.totalSeconds();
            candidate.firstVisit = place.firstStart().atZone(profileZone).toLocalDate();
            candidate.lastVisit = place.lastStart().atZone(profileZone).toLocalDate();
            candidate.placeType = place.favorite() ? "favorite" : "geocoding";
            candidate.placeId = place.placeId();
            candidate.zone = profileZone;
            candidate.localStart = candidate.lastVisit;
            candidate.localEnd = candidate.lastVisit;
            candidate.qualifies = true;
            candidate.yearsAgo = Period.between(candidate.lastVisit, edition.date()).getYears();
            candidate.startsInWeek = true;
            return java.util.Optional.of(candidate);
        }
        return java.util.Optional.empty();
    }

    /** Local timezones of the candidates' anchors, in one lookup; the profile timezone where unknown. */
    private void resolveZones(List<MemoryCandidate> candidates, ZoneId profileZone) {
        List<MemoryCandidate> located = candidates.stream()
                .filter(candidate -> candidate.anchorLatitude != null && candidate.anchorLongitude != null).toList();
        List<LocationTimezoneDTO> zones = located.isEmpty() ? List.of() : timezones.resolve(
                located.stream().mapToDouble(candidate -> candidate.anchorLatitude).toArray(),
                located.stream().mapToDouble(candidate -> candidate.anchorLongitude).toArray(), "memories");
        for (MemoryCandidate candidate : candidates) {
            candidate.zone = profileZone;
            candidate.zoneFallback = true;
        }
        for (int i = 0; i < located.size(); i++) {
            LocationTimezoneDTO zone = zones.get(i);
            if (zone != null && zone.getTimezone() != null) {
                try {
                    located.get(i).zone = ZoneId.of(zone.getTimezone());
                    located.get(i).zoneFallback = false;
                } catch (DateTimeException ignored) {
                    // An unknown zone id keeps the profile timezone.
                }
            }
        }
    }

    /** Whether the candidate's local dates match the edition: any date for events, the start for the rest. */
    private static void match(MemoryCandidate candidate, MemoryEdition edition) {
        candidate.localStart = candidate.start.atZone(candidate.zone).toLocalDate();
        candidate.localEnd = candidate.lastInstant().atZone(candidate.zone).toLocalDate();
        if (candidate.kind == Kind.JOURNEY || candidate.kind == Kind.CITY_VISIT) {
            edition.overlap(candidate.localStart, candidate.localEnd).ifPresent(match -> {
                candidate.qualifies = true;
                candidate.yearsAgo = match.yearsAgo();
                candidate.startsInWeek = match.startsInWeek();
            });
        } else {
            OptionalInt years = edition.offsetOf(candidate.localStart);
            if (years.isPresent()) {
                candidate.qualifies = true;
                candidate.yearsAgo = years.getAsInt();
                candidate.startsInWeek = true;
            }
        }
    }

    private static boolean hidesPlace(HiddenMemoryEntity rule, Visited place) {
        String placeKey = place.historyId() != null ? "favhist:" + place.historyId()
                : (place.favorite() ? "favorite:" : "geo:") + place.placeId();
        return switch (rule.getKind()) {
            case MEMORY -> rule.getSubjectKey().equals(rediscoverKey(place));
            case PLACE -> rule.getSubjectKey().equals(placeKey);
            case CITY -> place.city() != null && place.country() != null
                    && rule.getSubjectKey().equals(MemoryCandidate.cityKey(place.country(), place.city()));
            case COUNTRY -> place.country() != null
                    && rule.getSubjectKey().equals(MemoryCandidate.countryKey(place.country()));
            default -> false;
        };
    }

    private static String rediscoverKey(Visited place) {
        return (place.favorite() ? "rediscover-fav:" : "rediscover-geo:") + place.placeId();
    }

    private static int phase(UUID userId, Visited place) {
        return Math.floorMod(hash(userId + "|phase|" + rediscoverKey(place)).hashCode(), REDISCOVER_EVERY_WEEKS);
    }

    private static String hash(String value) {
        try {
            return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256")
                    .digest(value.getBytes(StandardCharsets.UTF_8)));
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException(e);
        }
    }
}
