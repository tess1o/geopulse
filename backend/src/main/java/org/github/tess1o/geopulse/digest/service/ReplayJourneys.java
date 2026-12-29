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
import java.util.Comparator;
import java.util.HashMap;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeSet;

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
 * A run whose later stay is near the home found around that stay is a move, not a journey: once the nights at the
 * new place outweigh the old home's within the window, the stays there were the start of living there.
 */
public final class ReplayJourneys {
    static final double AWAY_METERS = 50_000;
    static final Duration HOME_WINDOW = Duration.ofDays(90);
    /** Stays further apart than this have a gap in tracking between them, so they are not one trip. */
    public static final Duration MAX_TRACKING_GAP = Duration.ofDays(3);
    /** A journey leaves home at most this long before its first stay away: the travel there, not a gap in tracking. */
    static final Duration MAX_DEPARTURE_LEAD = Duration.ofHours(24);
    /** Stays this close to the destination are in its area: the journey arrives with the first and leaves after the last. */
    static final double DESTINATION_AREA_METERS = 25_000;
    /** A stay counts a night when it covers this local time. */
    static final LocalTime NIGHT_TIME = LocalTime.of(3, 0);

    private ReplayJourneys() {
    }

    public record Place(String key, String name, double latitude, double longitude) {
    }

    /** @param key the destination's place, as {@link #placeKey} */
    public record Destination(String name, String city, double latitude, double longitude, int nights, Instant arrival,
                              Instant departure, String key) {
    }

    public record Journey(Instant start, Instant end, boolean open, Place home, int nightsAway, Destination destination,
                   double farthestMeters) {
        public boolean contains(Instant instant) {
            return !instant.isBefore(start) && instant.isBefore(end);
        }

        public boolean overlaps(Instant otherStart, Instant otherEnd) {
            return start.isBefore(otherEnd) && otherStart.isBefore(end);
        }
    }

    /** What the stays of a named trip's window say about it: home before it, nights away and the destination. */
    record Summary(Place home, int nightsAway, Destination destination) {
    }

    /** Journeys in {@code stays} (oldest first), in departure order. */
    static List<Journey> find(List<StayPlace> stays, ZoneId zone, Instant observedUntil) {
        return analyze(stays, zone, observedUntil).journeys();
    }

    /** The journeys of {@link #find}, and which stays they took away from home (by index in {@code stays}). */
    record Analysis(List<Journey> journeys, boolean[] awayStays) {
    }

    static Analysis analyze(List<StayPlace> stays, ZoneId zone, Instant observedUntil) {
        int[] nights = stays.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).toArray();
        boolean[] awayStays = new boolean[stays.size()];
        HomeWindow homes = new HomeWindow(stays, nights, awayStays, zone);
        List<Journey> journeys = new ArrayList<>();
        int index = 0;
        while (index < stays.size()) {
            StayPlace first = stays.get(index);
            Place home = homes.at(first.start());
            if (home == null || !isAway(first, home)) {
                index++;
                continue;
            }
            int end = index + 1;
            boolean moved = false;
            while (end < stays.size() && isAway(stays.get(end), home) && !gapBetween(stays.get(end - 1), stays.get(end))) {
                // Home looked at from a later stay of the run is near that stay: the user moved there.
                Place homeThen = homes.at(stays.get(end).start());
                if (homeThen != null && !isAway(stays.get(end), homeThen)) {
                    moved = true;
                    break;
                }
                end++;
            }
            if (moved) {
                index = end;
                continue;
            }
            boolean open = end == stays.size() || gapBetween(stays.get(end - 1), stays.get(end));
            // An open journey's last stay may run past what has been observed; only the observed part counts.
            List<StayPlace> away = open
                    ? clip(stays.subList(index, end), first.start(), observedUntil)
                    : stays.subList(index, end);
            int nightsAway = away.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).sum();
            // A day out and back is a journey; an open run needs a night away, or it is only where the data ends.
            if (nightsAway > 0 || !open) {
                for (int awayIndex = index; awayIndex < end; awayIndex++) {
                    awayStays[awayIndex] = true;
                    homes.markAway(awayIndex);
                }
                Instant earliest = first.start().minus(MAX_DEPARTURE_LEAD);
                Instant start = index > 0 ? max(min(stays.get(index - 1).end(), first.start()), earliest) : first.start();
                Instant finish = open ? away.getLast().end() : stays.get(end).start();
                journeys.add(new Journey(start, finish, open, home, nightsAway, destination(away, zone),
                        away.stream().mapToDouble(stay -> distance(stay, home)).max().orElse(0)));
            }
            index = end;
        }
        return new Analysis(journeys, awayStays);
    }

    /**
     * Home before {@code start}, and the nights away and destination among the stays of {@code [start, end)}, each
     * cut to those dates: a hotel booked before a named trip began counts only from its first day.
     */
    static Summary summarize(List<StayPlace> stays, Instant start, Instant end, ZoneId zone) {
        int[] nights = stays.stream().mapToInt(stay -> nights(stay.start(), stay.end(), zone)).toArray();
        Place home = new HomeWindow(stays, nights, new boolean[stays.size()], zone).at(start);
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
     * Home around a moment: the place with the most nights among the stays within {@link #HOME_WINDOW} either side
     * of it, leaving out stays marked away; null without any night. On a tie the place seen first in the window wins,
     * and home is where its latest stay in the window was.
     * <p>
     * The moments asked for must not go back in time. The window then only moves forward, so each stay enters and
     * leaves it once: nights of stays wholly inside are kept as running totals per place, and only the few stays
     * crossing an edge of the window are cut to it again on each call.
     */
    static final class HomeWindow {
        private final List<StayPlace> stays;
        private final int[] nights;
        private final boolean[] awayStays;
        private final ZoneId zone;
        private final String[] keys;
        /** Stays before this index have started before the window's end. */
        private int entered;
        /** Stays before this index started before the window's start, so none of them is wholly inside. */
        private int startedBefore;
        private final boolean[] inWindow;
        private final boolean[] inside;
        private final Map<String, Integer> insideNights = new HashMap<>();
        /** Indexes of the stays in the window, per place: the first and latest decide ties and where home is. */
        private final Map<String, TreeSet<Integer>> members = new HashMap<>();
        /** Stays in the window that cross one of its edges. */
        private final TreeSet<Integer> crossing = new TreeSet<>();
        private Instant last;

        HomeWindow(List<StayPlace> stays, int[] nights, boolean[] awayStays, ZoneId zone) {
            this.stays = stays;
            this.nights = nights;
            this.awayStays = awayStays;
            this.zone = zone;
            this.keys = stays.stream().map(ReplayJourneys::placeKey).toArray(String[]::new);
            this.inWindow = new boolean[stays.size()];
            this.inside = new boolean[stays.size()];
        }

        Place at(Instant at) {
            if (last != null && at.isBefore(last)) {
                throw new IllegalArgumentException("Home window moved back from " + last + " to " + at);
            }
            last = at;
            Instant from = at.minus(HOME_WINDOW);
            Instant to = at.plus(HOME_WINDOW);
            while (entered < stays.size() && stays.get(entered).start().isBefore(to)) {
                int index = entered++;
                StayPlace stay = stays.get(index);
                if (!awayStays[index] && !stay.end().isBefore(from)) {
                    inWindow[index] = true;
                    members.computeIfAbsent(keys[index], key -> new TreeSet<>()).add(index);
                    crossing.add(index);
                }
            }
            while (startedBefore < entered && stays.get(startedBefore).start().isBefore(from)) {
                int index = startedBefore++;
                if (inside[index]) {
                    inside[index] = false;
                    insideNights.merge(keys[index], -nights[index], Integer::sum);
                    crossing.add(index);
                }
            }
            Map<String, Integer> crossingNights = new HashMap<>();
            for (Iterator<Integer> iterator = crossing.iterator(); iterator.hasNext(); ) {
                int index = iterator.next();
                StayPlace stay = stays.get(index);
                if (stay.end().isBefore(from)) {
                    iterator.remove();
                    leave(index);
                } else if (!stay.start().isBefore(from) && !stay.end().isAfter(to)) {
                    iterator.remove();
                    inside[index] = true;
                    insideNights.merge(keys[index], nights[index], Integer::sum);
                } else {
                    crossingNights.merge(keys[index],
                            nights(max(stay.start(), from), min(stay.end(), to), zone), Integer::sum);
                }
            }
            String home = null;
            int homeNights = 0;
            int homeFirst = Integer.MAX_VALUE;
            for (Map.Entry<String, TreeSet<Integer>> entry : members.entrySet()) {
                String key = entry.getKey();
                int placeNights = insideNights.getOrDefault(key, 0) + crossingNights.getOrDefault(key, 0);
                int first = entry.getValue().first();
                if (placeNights > 0 && (placeNights > homeNights || placeNights == homeNights && first < homeFirst)) {
                    home = key;
                    homeNights = placeNights;
                    homeFirst = first;
                }
            }
            return home == null ? null : place(home, stays.get(members.get(home).last()));
        }

        /** Leaves out a stay that turned out to be away, from now on. */
        void markAway(int index) {
            if (!inWindow[index]) {
                return;
            }
            if (inside[index]) {
                inside[index] = false;
                insideNights.merge(keys[index], -nights[index], Integer::sum);
            }
            crossing.remove(index);
            leave(index);
        }

        private void leave(int index) {
            inWindow[index] = false;
            TreeSet<Integer> placeMembers = members.get(keys[index]);
            placeMembers.remove(index);
            if (placeMembers.isEmpty()) {
                members.remove(keys[index]);
                insideNights.remove(keys[index]);
            }
        }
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
                            area.getFirst().start(), area.getLast().end(), placeKey(first));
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
