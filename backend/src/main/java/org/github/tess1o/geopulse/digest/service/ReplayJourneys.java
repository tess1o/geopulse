package org.github.tess1o.geopulse.digest.service;

import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalTime;
import java.time.ZoneId;
import java.time.ZonedDateTime;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Time away from home, found in a user's stays. Home is the place with the most nights within {@link #HOME_WINDOW}
 * either side of a departure, frozen for that journey; nights of earlier journeys do not count. Looking both ways
 * means neither a long holiday nor the first trip after a gap in tracking (whose own nights may be the only ones just
 * before it) becomes home.
 * A journey is a run of consecutive stays further than {@link #AWAY_METERS} from that home that either comes back
 * home (a day out counts) or has at least one night among them. It runs from leaving the home stay before (at most
 * {@link #MAX_DEPARTURE_LEAD} before its first stay away) to arriving at the home stay after. A run that is never seen
 * coming home, because the stays end or stop for longer than {@link #MAX_TRACKING_GAP}, is open: it ends with its last
 * stay, never later than {@code observedUntil}.
 */
final class ReplayJourneys {
    static final double AWAY_METERS = 50_000;
    static final Duration HOME_WINDOW = Duration.ofDays(90);
    /** Stays further apart than this have a gap in tracking between them, so they are not one trip. */
    static final Duration MAX_TRACKING_GAP = Duration.ofDays(3);
    /** A journey leaves home at most this long before its first stay away: the travel there, not a gap in tracking. */
    static final Duration MAX_DEPARTURE_LEAD = Duration.ofHours(24);
    /** Stays this close to the destination are in its area: the journey arrives with the first and leaves after the last. */
    static final double DESTINATION_AREA_METERS = 25_000;
    /** A stay counts a night when it covers this local time. */
    static final LocalTime NIGHT_TIME = LocalTime.of(3, 0);

    private ReplayJourneys() {
    }

    record Place(String key, String name, double latitude, double longitude) {
    }

    record Destination(String name, String city, double latitude, double longitude, int nights, Instant arrival,
                       Instant departure) {
    }

    record Journey(Instant start, Instant end, boolean open, Place home, int nightsAway, Destination destination,
                   double farthestMeters) {
        boolean contains(Instant instant) {
            return !instant.isBefore(start) && instant.isBefore(end);
        }

        boolean overlaps(Instant otherStart, Instant otherEnd) {
            return start.isBefore(otherEnd) && otherStart.isBefore(end);
        }
    }

    /** What the stays of a named trip's window say about it: home before it, nights away and the destination. */
    record Summary(Place home, int nightsAway, Destination destination) {
    }

    /** Journeys in {@code stays} (oldest first), in departure order. */
    static List<Journey> find(List<StayPlace> stays, ZoneId zone, Instant observedUntil) {
        int[] nights = stays.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).toArray();
        boolean[] awayStays = new boolean[stays.size()];
        List<Journey> journeys = new ArrayList<>();
        int index = 0;
        while (index < stays.size()) {
            StayPlace first = stays.get(index);
            Place home = homeAround(stays, nights, awayStays, first.start(), zone);
            if (home == null || !isAway(first, home)) {
                index++;
                continue;
            }
            int end = index + 1;
            while (end < stays.size() && isAway(stays.get(end), home) && !gapBetween(stays.get(end - 1), stays.get(end))) {
                end++;
            }
            boolean open = end == stays.size() || gapBetween(stays.get(end - 1), stays.get(end));
            // An open journey's last stay may run past what has been observed; only the observed part counts.
            List<StayPlace> away = open
                    ? clip(stays.subList(index, end), first.start(), observedUntil)
                    : stays.subList(index, end);
            int nightsAway = away.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).sum();
            // A day out and back is a journey; an open run needs a night away, or it is only where the data ends.
            if (nightsAway > 0 || !open) {
                Arrays.fill(awayStays, index, end, true);
                Instant earliest = first.start().minus(MAX_DEPARTURE_LEAD);
                Instant start = index > 0 ? max(min(stays.get(index - 1).end(), first.start()), earliest) : first.start();
                Instant finish = open ? away.getLast().end() : stays.get(end).start();
                journeys.add(new Journey(start, finish, open, home, nightsAway, destination(away, zone),
                        away.stream().mapToDouble(stay -> distance(stay, home)).max().orElse(0)));
            }
            index = end;
        }
        return journeys;
    }

    /**
     * Home before {@code start}, and the nights away and destination among the stays of {@code [start, end)}, each
     * cut to those dates: a hotel booked before a named trip began counts only from its first day.
     */
    static Summary summarize(List<StayPlace> stays, Instant start, Instant end, ZoneId zone) {
        int[] nights = stays.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).toArray();
        Place home = homeAround(stays, nights, new boolean[stays.size()], start, zone);
        List<StayPlace> away = clip(stays, start, end).stream()
                .filter(stay -> home == null || isAway(stay, home))
                .toList();
        int nightsAway = away.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).sum();
        return new Summary(home, nightsAway, destination(away, zone));
    }

    /** The parts of {@code stays} within {@code [from, to)}; stays outside it are dropped. */
    private static List<StayPlace> clip(List<StayPlace> stays, Instant from, Instant to) {
        return stays.stream()
                .filter(stay -> stay.start().isBefore(to) && stay.end().isAfter(from))
                .map(stay -> {
                    Instant start = max(stay.start(), from);
                    return new StayPlace(start, Duration.between(start, min(stay.end(), to)).toSeconds(),
                            stay.latitude(), stay.longitude(), stay.name(), stay.favoriteId(), stay.geocodingId(),
                            stay.city());
                })
                .toList();
    }

    /** Local {@link #NIGHT_TIME}s within {@code [start, end)}: each night belongs to the one stay covering it. */
    static int nights(Instant start, Instant end, ZoneId zone) {
        if (!start.isBefore(end)) {
            return 0;
        }
        ZonedDateTime local = start.atZone(zone);
        LocalDate day = local.toLocalTime().isAfter(NIGHT_TIME) ? local.toLocalDate().plusDays(1) : local.toLocalDate();
        int count = 0;
        while (day.atTime(NIGHT_TIME).atZone(zone).toInstant().isBefore(end)) {
            count++;
            day = day.plusDays(1);
        }
        return count;
    }

    static String placeKey(StayPlace stay) {
        if (stay.favoriteId() != null) {
            return "favorite:" + stay.favoriteId();
        }
        if (stay.geocodingId() != null) {
            return "geocoding:" + stay.geocodingId();
        }
        // About a kilometre: stays at the same unnamed spot land in the same place.
        return "point:" + Math.round(stay.latitude() * 100) + "," + Math.round(stay.longitude() * 100);
    }

    /**
     * The place with the most nights among the stays within {@link #HOME_WINDOW} either side of {@code at}, leaving
     * out {@code awayStays}; null without any night.
     */
    private static Place homeAround(List<StayPlace> stays, int[] nights, boolean[] awayStays, Instant at, ZoneId zone) {
        Instant from = at.minus(HOME_WINDOW);
        Instant to = at.plus(HOME_WINDOW);
        Map<String, Integer> nightsByPlace = new LinkedHashMap<>();
        Map<String, StayPlace> latestByPlace = new LinkedHashMap<>();
        for (int i = 0; i < stays.size(); i++) {
            StayPlace stay = stays.get(i);
            if (!stay.start().isBefore(to)) {
                break;
            }
            if (awayStays[i] || stay.end().isBefore(from)) {
                continue;
            }
            int stayNights = stay.end().isAfter(to) || stay.start().isBefore(from)
                    ? nights(max(stay.start(), from), min(stay.end(), to), zone)
                    : nights[i];
            String key = placeKey(stay);
            nightsByPlace.merge(key, stayNights, Integer::sum);
            latestByPlace.put(key, stay);
        }
        return nightsByPlace.entrySet().stream()
                .filter(entry -> entry.getValue() > 0)
                .max(Map.Entry.comparingByValue())
                .map(entry -> place(entry.getKey(), latestByPlace.get(entry.getKey())))
                .orElse(null);
    }

    /**
     * The place of {@code away} with the most nights, then the longest time; null without stays. Its arrival and
     * departure are those of its area, so a walk from the first café in town to the hotel is part of the visit, not
     * of the way there.
     */
    private static Destination destination(List<StayPlace> away, ZoneId zone) {
        Map<String, List<StayPlace>> byPlace = new LinkedHashMap<>();
        away.forEach(stay -> byPlace.computeIfAbsent(placeKey(stay), key -> new ArrayList<>()).add(stay));
        Comparator<List<StayPlace>> mostNights = Comparator
                .<List<StayPlace>>comparingInt(placeStays -> placeStays.stream()
                        .mapToInt(stay -> nights(stay.start(), stay.end(), zone)).sum())
                .thenComparingLong(placeStays -> placeStays.stream().mapToLong(StayPlace::durationSeconds).sum());
        return byPlace.values().stream()
                .max(mostNights)
                .map(placeStays -> {
                    StayPlace first = placeStays.getFirst();
                    String name = latestNonBlank(placeStays, StayPlace::name);
                    String city = latestNonBlank(placeStays, StayPlace::city);
                    List<StayPlace> area = away.stream()
                            .filter(stay -> GeoUtils.haversine(stay.latitude(), stay.longitude(), first.latitude(),
                                    first.longitude()) <= DESTINATION_AREA_METERS)
                            .toList();
                    return new Destination(name, city, first.latitude(), first.longitude(),
                            placeStays.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).sum(),
                            area.getFirst().start(), area.getLast().end());
                })
                .orElse(null);
    }

    private static String latestNonBlank(List<StayPlace> stays, java.util.function.Function<StayPlace, String> value) {
        return stays.reversed().stream().map(value)
                .filter(candidate -> candidate != null && !candidate.isBlank())
                .findFirst().orElse(null);
    }

    private static boolean gapBetween(StayPlace earlier, StayPlace later) {
        return Duration.between(earlier.end(), later.start()).compareTo(MAX_TRACKING_GAP) > 0;
    }

    private static Place place(String key, StayPlace stay) {
        return new Place(key, stay.name(), stay.latitude(), stay.longitude());
    }

    private static boolean isAway(StayPlace stay, Place home) {
        return !placeKey(stay).equals(home.key()) && distance(stay, home) > AWAY_METERS;
    }

    private static double distance(StayPlace stay, Place home) {
        return GeoUtils.haversine(stay.latitude(), stay.longitude(), home.latitude(), home.longitude());
    }

    private static Instant min(Instant first, Instant second) {
        return first.isBefore(second) ? first : second;
    }

    private static Instant max(Instant first, Instant second) {
        return first.isAfter(second) ? first : second;
    }
}
