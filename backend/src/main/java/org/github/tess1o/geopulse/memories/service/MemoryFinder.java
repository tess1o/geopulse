package org.github.tess1o.geopulse.memories.service;

import org.github.tess1o.geopulse.digest.service.PlaceContext;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Destination;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Journey;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Place;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.First;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Named;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Note;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Range;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Stay;
import org.github.tess1o.geopulse.memories.repository.MemorySourceRepository.Trip;
import org.github.tess1o.geopulse.memories.service.MemoryCandidate.Kind;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;

import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;

/**
 * Turns the sources of one edition into candidate memories (section 5 of docs/design/memory-inbox.md): journeys and
 * city visits from stays, long trips, notes, named trips and labels, first recorded visits. Candidates are kept when
 * they may match the edition's windows; whether they do is decided later, in the local time where the user was.
 */
final class MemoryFinder {

    static final double AWAY_METERS = 50_000;
    static final Duration CITY_VISIT_MIN = Duration.ofHours(2);
    /**
     * This close to home is not another place to visit, whatever its city is called: providers and languages spell
     * the same city differently.
     */
    static final double NEAR_HOME_METERS = 5_000;
    static final long LONG_TRIP_METERS = 100_000;
    static final int NAMED_PLACES = 3;

    private final List<Range> windows;
    private final List<Stay> stays;
    private final PlaceContext places;
    private final Map<String, Stay> latestStayByKey = new HashMap<>();
    private final List<MemoryCandidate> journeys = new ArrayList<>();
    private final Map<MemoryCandidate, List<Stay>> awayStays = new HashMap<>();
    private final List<MemoryCandidate> candidates = new ArrayList<>();

    MemoryFinder(List<Range> windows, List<Stay> stays, PlaceContext places) {
        this.windows = windows;
        this.stays = stays;
        this.places = places;
        stays.forEach(stay -> latestStayByKey.put(PlaceContext.placeKey(stay.place()), stay));
    }

    List<MemoryCandidate> candidates() {
        return candidates;
    }

    /** Journeys and city visits near the windows; their intervals decide which trips and notes are read next. */
    void inferFromStays() {
        for (Journey journey : places.rawJourneys()) {
            if (journey.destination() != null && nearWindows(journey.start(), journey.end())) {
                addJourney(journey);
            }
        }
        addCityVisits();
    }

    /** The intervals of the events inferred so far. */
    List<Range> eventRanges() {
        return candidates.stream().map(candidate -> new Range(candidate.start, candidate.end)).toList();
    }

    /**
     * Journey facts from the trips within them, long trips of their own, and the journeys that turn out routine
     * dropped unless a note, label or named trip marks them.
     */
    void addTrips(List<Trip> trips, List<Note> notes, List<Named> labels, List<Named> namedTrips) {
        for (MemoryCandidate journey : journeys) {
            List<Trip> within = trips.stream()
                    .filter(trip -> !trip.start().isBefore(journey.start) && trip.start().isBefore(journey.end))
                    .toList();
            describeMovement(journey, within);
            boolean marked = notes.stream().anyMatch(note -> journey.contains(note.time()))
                    || labels.stream().anyMatch(label -> overlaps(journey, label))
                    || namedTrips.stream().anyMatch(named -> overlaps(journey, named));
            boolean routine = awayStays.get(journey).stream()
                    .allMatch(stay -> places.isRoutineAt(PlaceContext.placeKey(stay.place()), stay.start()));
            if (routine && !marked) {
                candidates.remove(journey);
            }
        }
        for (Trip trip : trips) {
            if (trip.distanceMeters() >= LONG_TRIP_METERS && inWindows(trip.start()) && !isCommute(trip)) {
                addLongTrip(trip);
            }
        }
    }

    void addNotes(List<Note> notes) {
        for (Note note : notes) {
            MemoryCandidate candidate = new MemoryCandidate(Kind.NOTE, note.id(), note.time(), note.time());
            candidate.headline = firstNonBlank(note.title(), note.snippet());
            candidate.noteTitle = note.title();
            candidate.noteSnippet = firstNonBlank(note.snippet(), note.title());
            candidate.memoryKey = "note:" + note.id();
            candidate.anchorLatitude = note.latitude();
            candidate.anchorLongitude = note.longitude();
            Stay at = stayCovering(note.time());
            if (at != null && note.latitude() != null) {
                locate(candidate, at);
            }
            candidates.add(candidate);
        }
    }

    void addNamed(List<Named> labels, List<Named> namedTrips) {
        for (Named trip : namedTrips) {
            MemoryCandidate candidate = named(Kind.NAMED_TRIP, trip);
            candidate.memoryKey = "trip:" + trip.id();
            candidate.labelId = trip.labelId();
            candidates.add(candidate);
        }
        for (Named label : labels) {
            MemoryCandidate candidate = named(Kind.LABEL, label);
            candidate.memoryKey = "label:" + label.id();
            candidates.add(candidate);
        }
    }

    /** First recorded visits near the windows, unless they are of the home's city or country at the time. */
    void addFirstVisits(List<First> countries, List<First> cities) {
        for (First first : countries) {
            if (inWindows(first.start()) && !Objects.equals(first.country(), homeStay(first.start(), Stay::country))
                    && !nearHome(first)) {
                MemoryCandidate candidate = first(Kind.FIRST_COUNTRY, first);
                candidate.headline = first.country();
                candidate.memoryKey = "first-country:" + MemoryCandidate.encode(first.country());
                candidate.setLocation(null, null, null, first.country());
                candidates.add(candidate);
            }
        }
        for (First first : cities) {
            boolean homeCity = Objects.equals(first.country(), homeStay(first.start(), Stay::country))
                    && Objects.equals(first.city(), homeStay(first.start(), Stay::city));
            if (inWindows(first.start()) && !homeCity && !nearHome(first)) {
                MemoryCandidate candidate = first(Kind.FIRST_CITY, first);
                candidate.headline = first.city();
                candidate.memoryKey = "first-city:" + MemoryCandidate.encode(first.country()) + ":"
                        + MemoryCandidate.encode(first.city());
                candidate.setLocation(null, null, first.city(), first.country());
                candidates.add(candidate);
            }
        }
    }

    private void addJourney(Journey journey) {
        Destination destination = journey.destination();
        MemoryCandidate candidate = new MemoryCandidate(Kind.JOURNEY, journey.start().getEpochSecond(),
                journey.start(), journey.end());
        Stay destinationStay = latestStayByKey.get(destination.key());
        boolean personal = destinationStay != null && destinationStay.personalName();
        String[] name = MemoryCandidate.splitName(destination.name(), personal);
        candidate.headline = firstNonBlank(destination.city(), name[0]);
        candidate.addressLine = destination.city() == null ? name[1] : null;
        candidate.anchorLatitude = destination.latitude();
        candidate.anchorLongitude = destination.longitude();
        candidate.nights = journey.nightsAway();
        candidate.nightsAtLeast = journey.open();
        candidate.focusTime = destination.arrival();
        candidate.weight = journey.nightsAway();
        candidate.secondaryWeight = Math.round(journey.farthestMeters());
        if (destinationStay != null) {
            locate(candidate, destinationStay);
        }
        candidate.eventTarget = eventTarget(candidate, destination.key());
        Place home = journey.home();
        candidate.distanceFromHomeMeters = Math.round(GeoUtils.haversine(home.latitude(), home.longitude(),
                destination.latitude(), destination.longitude()));
        List<Stay> away = stays.stream()
                .filter(stay -> stay.start().isBefore(journey.end()) && stay.end().isAfter(journey.start()))
                .filter(stay -> !PlaceContext.placeKey(stay.place()).equals(home.key())
                        && GeoUtils.haversine(stay.latitude(), stay.longitude(), home.latitude(), home.longitude())
                        > AWAY_METERS)
                .toList();
        awayStays.put(candidate, away);
        candidate.places = namedPlaces(away, candidate.headline);
        journeys.add(candidate);
        candidates.add(candidate);
    }

    /**
     * Runs of stays in one city that is not home, or at one place without a known city, outside journeys, with two
     * hours there that are neither routine nor near home. A gap in tracking as long as one that splits journeys also
     * splits a run: those were separate visits.
     */
    private void addCityVisits() {
        List<Stay> run = new ArrayList<>();
        for (Stay stay : stays) {
            boolean inJourney = journeys.stream().anyMatch(journey -> journey.contains(stay.start()));
            if (inJourney) {
                closeCityVisit(run);
                continue;
            }
            boolean gap = !run.isEmpty()
                    && Duration.between(run.getLast().end(), stay.start()).compareTo(ReplayJourneys.MAX_TRACKING_GAP) > 0;
            if (!run.isEmpty() && (gap || !sameVisit(run.getFirst(), stay))) {
                closeCityVisit(run);
            }
            run.add(stay);
        }
        closeCityVisit(run);
    }

    private static boolean hasCity(Stay stay) {
        return stay.city() != null && stay.country() != null;
    }

    private static boolean sameVisit(Stay first, Stay next) {
        if (hasCity(first) && hasCity(next)) {
            return first.city().equals(next.city()) && first.country().equals(next.country());
        }
        return !hasCity(first) && !hasCity(next)
                && PlaceContext.placeKey(first.place()).equals(PlaceContext.placeKey(next.place()));
    }

    private void closeCityVisit(List<Stay> run) {
        if (run.isEmpty()) {
            return;
        }
        Stay first = run.getFirst();
        Instant end = run.stream().map(Stay::end).max(Comparator.naturalOrder()).orElseThrow();
        if (!nearWindows(first.start(), end)) {
            run.clear();
            return;
        }
        Place home = places.homeAt(first.start());
        // Without a city only the distance from home tells that the user was out.
        boolean elsewhere = hasCity(first)
                ? !(Objects.equals(first.city(), homeStay(first.start(), Stay::city))
                        && Objects.equals(first.country(), homeStay(first.start(), Stay::country)))
                : home != null && first.name() != null && !first.name().isBlank();
        long notRoutine = run.stream()
                .filter(stay -> !near(home, stay.latitude(), stay.longitude()))
                .filter(stay -> !places.isRoutineAt(PlaceContext.placeKey(stay.place()), stay.start()))
                .mapToLong(Stay::durationSeconds).sum();
        if (elsewhere && notRoutine >= CITY_VISIT_MIN.toSeconds()) {
            MemoryCandidate candidate = new MemoryCandidate(Kind.CITY_VISIT, first.id(), first.start(), end);
            candidate.anchorLatitude = first.latitude();
            candidate.anchorLongitude = first.longitude();
            if (hasCity(first)) {
                candidate.headline = first.city();
                candidate.setLocation(null, null, first.city(), first.country());
            } else {
                String[] name = MemoryCandidate.splitName(first.name(), first.personalName());
                candidate.headline = name[0];
                candidate.addressLine = name[1];
                candidate.setLocation(placeKey(first), first.name(), null, first.country());
            }
            candidate.eventTarget = eventTarget(candidate, PlaceContext.placeKey(first.place()));
            candidate.durationSeconds = run.stream().mapToLong(Stay::durationSeconds).sum();
            candidate.focusTime = first.start();
            candidate.weight = candidate.durationSeconds;
            candidate.notRoutineSeconds = notRoutine;
            candidate.places = namedPlaces(run, candidate.headline);
            if (home != null) {
                candidate.distanceFromHomeMeters = Math.round(GeoUtils.haversine(home.latitude(), home.longitude(),
                        first.latitude(), first.longitude()));
            }
            candidates.add(candidate);
        }
        run.clear();
    }

    private void addLongTrip(Trip trip) {
        MemoryCandidate candidate = new MemoryCandidate(Kind.LONG_TRIP, trip.id(), trip.start(), trip.end());
        Stay arrival = stayStartingFrom(trip.start());
        Stay departure = stayBefore(trip.start());
        candidate.anchorLatitude = trip.startLatitude();
        candidate.anchorLongitude = trip.startLongitude();
        candidate.distanceMeters = trip.distanceMeters();
        candidate.movementType = trip.movementType();
        candidate.weight = trip.distanceMeters();
        if (arrival != null) {
            String[] name = MemoryCandidate.splitName(arrival.name(), arrival.personalName());
            candidate.headline = firstNonBlank(arrival.city(), name[0]);
            candidate.addressLine = arrival.city() == null ? name[1] : null;
            locate(candidate, arrival);
        }
        String bucket = "point:" + Math.round(trip.startLatitude() * 100) + "," + Math.round(trip.startLongitude() * 100);
        candidate.eventTarget = candidate.city != null && candidate.country != null
                ? MemoryCandidate.cityKey(candidate.country, candidate.city)
                : "place:" + MemoryCandidate.encode(departure != null ? PlaceContext.placeKey(departure.place()) : bucket);
        candidates.add(candidate);
    }

    /** A long trip between two different routine places, such as a long commute, is not a memory. */
    private boolean isCommute(Trip trip) {
        Stay from = stayBefore(trip.start());
        Stay to = stayStartingFrom(trip.start());
        if (from == null || to == null) {
            return false;
        }
        String fromKey = PlaceContext.placeKey(from.place());
        String toKey = PlaceContext.placeKey(to.place());
        return !fromKey.equals(toKey) && places.isRoutineAt(fromKey, from.start()) && places.isRoutineAt(toKey, to.start());
    }

    /**
     * Up to {@link #NAMED_PLACES} places of {@code stays} with a name of their own (a name the user chose, or a
     * provider name that is more than an address), by time spent there, leaving out the headline itself.
     */
    static List<String> namedPlaces(List<Stay> stays, String headline) {
        Map<String, Long> seconds = new LinkedHashMap<>();
        for (Stay stay : stays) {
            if (MemoryCandidate.namesAPlace(stay.name(), stay.personalName())) {
                String name = MemoryCandidate.splitName(stay.name(), stay.personalName())[0];
                if (!name.equalsIgnoreCase(headline == null ? "" : headline)) {
                    seconds.merge(name, stay.durationSeconds(), Long::sum);
                }
            }
        }
        return seconds.entrySet().stream()
                .sorted(Map.Entry.<String, Long>comparingByValue().reversed().thenComparing(Map.Entry.comparingByKey()))
                .limit(NAMED_PLACES)
                .map(Map.Entry::getKey)
                .toList();
    }

    static void describeMovement(MemoryCandidate journey, List<Trip> trips) {
        journey.distanceMeters = trips.stream().mapToLong(Trip::distanceMeters).sum();
        Map<String, Long> byType = new HashMap<>();
        trips.stream().filter(trip -> trip.movementType() != null)
                .forEach(trip -> byType.merge(trip.movementType(), trip.distanceMeters(), Long::sum));
        journey.movementType = byType.entrySet().stream()
                .max(Map.Entry.<String, Long>comparingByValue().thenComparing(Map.Entry.comparingByKey()))
                .map(Map.Entry::getKey).orElse(null);
    }

    private MemoryCandidate named(Kind kind, Named named) {
        MemoryCandidate candidate = new MemoryCandidate(kind, named.id(), named.start(),
                named.end() == null ? named.start() : named.end());
        candidate.headline = named.name();
        Stay departure = stayCovering(named.start());
        if (departure == null) {
            departure = stayBefore(named.start());
        }
        if (departure != null) {
            candidate.anchorLatitude = departure.latitude();
            candidate.anchorLongitude = departure.longitude();
        }
        return candidate;
    }

    private MemoryCandidate first(Kind kind, First first) {
        MemoryCandidate candidate = new MemoryCandidate(kind, first.stayId(), first.start(), first.start());
        candidate.anchorLatitude = first.latitude();
        candidate.anchorLongitude = first.longitude();
        candidate.focusTime = first.start();
        return candidate;
    }

    /** Sets where a candidate was, from one of its stays. */
    private static void locate(MemoryCandidate candidate, Stay stay) {
        candidate.setLocation(placeKey(stay), stay.name(), stay.city(), stay.country());
    }

    /** The PLACE hide subject of a stay; null when its place is unknown. */
    static String placeKey(Stay stay) {
        return stay.historyId() != null ? "favhist:" + stay.historyId()
                : stay.favoriteId() != null ? "favorite:" + stay.favoriteId()
                : stay.geocodingId() != null ? "geo:" + stay.geocodingId() : null;
    }

    private static boolean near(Place home, double latitude, double longitude) {
        return home != null && GeoUtils.haversine(home.latitude(), home.longitude(), latitude, longitude)
                <= NEAR_HOME_METERS;
    }

    private boolean nearHome(First first) {
        return near(places.homeAt(first.start()), first.latitude(), first.longitude());
    }

    private static String eventTarget(MemoryCandidate candidate, String destinationKey) {
        return candidate.city != null && candidate.country != null
                ? MemoryCandidate.cityKey(candidate.country, candidate.city)
                : "place:" + MemoryCandidate.encode(destinationKey);
    }

    private <T> T homeStay(Instant at, java.util.function.Function<Stay, T> value) {
        Place home = places.homeAt(at);
        Stay stay = home == null ? null : latestStayByKey.get(home.key());
        return stay == null ? null : value.apply(stay);
    }

    private Stay stayCovering(Instant at) {
        return stays.stream().filter(stay -> !stay.start().isAfter(at) && stay.end().isAfter(at))
                .reduce((first, second) -> second).orElse(null);
    }

    private Stay stayBefore(Instant at) {
        return stays.stream().filter(stay -> !stay.start().isAfter(at)).reduce((first, second) -> second).orElse(null);
    }

    private Stay stayStartingFrom(Instant at) {
        return stays.stream().filter(stay -> !stay.start().isBefore(at)).findFirst().orElse(null);
    }

    private boolean inWindows(Instant at) {
        return windows.stream().anyMatch(range -> !at.isBefore(range.from()) && at.isBefore(range.to()));
    }

    private boolean nearWindows(Instant start, Instant end) {
        Instant last = end.isAfter(start) ? end : start.plusNanos(1);
        return windows.stream().anyMatch(range -> start.isBefore(range.to()) && last.isAfter(range.from()));
    }

    private static boolean overlaps(MemoryCandidate candidate, Named named) {
        Instant end = named.end() == null ? Instant.MAX : named.end();
        return candidate.overlaps(named.start(), end);
    }

    private static String firstNonBlank(String first, String second) {
        return first != null && !first.isBlank() ? first : second;
    }
}
