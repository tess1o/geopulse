package org.github.tess1o.geopulse.digest.service;

import org.github.tess1o.geopulse.digest.service.ReplayJourneys.HomeWindow;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Journey;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Place;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.stream.Collectors;

/**
 * Where a user lived and spent their routine time around a moment, from one list of stays (oldest first).
 * <p>
 * Journeys and home are Rewind's ({@link ReplayJourneys}): home is the place with the most nights within
 * {@link ReplayJourneys#HOME_WINDOW} either side of a moment. Routine places add the places the user went to all the
 * time: around a moment, the home plus the {@link #ROUTINE_PLACES} places with the most time among those visited on at
 * least {@link #ROUTINE_MIN_DATES} local dates spanning at least {@link #ROUTINE_MIN_SPAN_DAYS} days. A long hotel
 * stay is not routine, an office, a gym or parents visited every week are.
 * <p>
 * Places are keyed as in Rewind ({@link ReplayJourneys#placeKey}): a favorite version, a geocoded location, or about a
 * square kilometre of coordinates.
 */
public final class PlaceContext {

    /** Routine places are judged over this long either side of a moment. */
    static final Duration ROUTINE_WINDOW = Duration.ofDays(90);
    static final int ROUTINE_PLACES = 3;
    static final int ROUTINE_MIN_DATES = 6;
    static final int ROUTINE_MIN_SPAN_DAYS = 28;

    private final List<StayPlace> stays;
    private final ZoneId zone;
    private final List<Journey> journeys;
    private final int[] nights;
    private final String[] keys;
    /** The latest end among the stays up to each index: stays before the first one reaching a moment all end before it. */
    private final Instant[] latestEnds;
    /** Local days of each stay's first and last instant, as epoch days. */
    private final long[] firstDays;
    private final long[] lastDays;
    private final Map<LocalDate, Set<String>> routineByDay = new HashMap<>();
    private final Map<LocalDate, Place> homeByDay = new HashMap<>();
    private HomeWindow homes;
    private Instant lastHomeAt;

    private PlaceContext(List<StayPlace> stays, ZoneId zone, Instant observedUntil) {
        this.stays = stays;
        this.zone = zone;
        this.journeys = ReplayJourneys.find(stays, zone, observedUntil);
        this.nights = stays.stream().mapToInt(stay -> ReplayJourneys.nights(stay.start(), stay.end(), zone)).toArray();
        this.keys = stays.stream().map(ReplayJourneys::placeKey).toArray(String[]::new);
        this.firstDays = stays.stream().mapToLong(stay -> stay.start().atZone(zone).toLocalDate().toEpochDay()).toArray();
        this.lastDays = stays.stream().mapToLong(stay -> lastDay(stay.start(), stay.end())).toArray();
        this.latestEnds = new Instant[stays.size()];
        for (int i = 0; i < stays.size(); i++) {
            Instant end = stays.get(i).end();
            latestEnds[i] = i > 0 && latestEnds[i - 1].isAfter(end) ? latestEnds[i - 1] : end;
        }
    }

    /**
     * @param stays         the stays of the period asked about and {@link #ROUTINE_WINDOW} either side, oldest first
     * @param observedUntil a journey not seen coming home ends with its last stay, never later than this
     */
    public static PlaceContext of(List<StayPlace> stays, ZoneId zone, Instant observedUntil) {
        return new PlaceContext(stays, zone, observedUntil);
    }

    public static String placeKey(StayPlace stay) {
        return ReplayJourneys.placeKey(stay);
    }

    /** Rewind's journeys, without leaving out routine ones. */
    public List<Journey> rawJourneys() {
        return journeys;
    }

    /**
     * Home on the local day of {@code at}: the place with the most nights within {@link ReplayJourneys#HOME_WINDOW}
     * either side of the start of that day, counting every stay, so a long holiday or a move does not hide where the
     * user lived; null without any night. Computed once per day.
     */
    public Place homeAt(Instant at) {
        LocalDate day = at.atZone(zone).toLocalDate();
        if (homeByDay.containsKey(day)) {
            return homeByDay.get(day);
        }
        Instant dayStart = day.atStartOfDay(zone).toInstant();
        if (homes == null || dayStart.isBefore(lastHomeAt)) {
            homes = new HomeWindow(stays, nights, new boolean[stays.size()], zone);
        }
        lastHomeAt = dayStart;
        Place home = homes.at(dayStart);
        homeByDay.put(day, home);
        return home;
    }

    /** Whether {@code placeKey} was the home or one of the routine places on the local day of {@code at}. */
    public boolean isRoutineAt(String placeKey, Instant at) {
        return routineOn(at.atZone(zone).toLocalDate()).contains(placeKey);
    }

    /** Routine places for the window around the start of {@code day}, computed once per day. */
    private Set<String> routineOn(LocalDate day) {
        Set<String> cached = routineByDay.get(day);
        if (cached != null) {
            return cached;
        }
        Instant at = day.atStartOfDay(zone).toInstant();
        Instant from = at.minus(ROUTINE_WINDOW);
        Instant to = at.plus(ROUTINE_WINDOW);
        Map<String, Visits> visits = new HashMap<>();
        for (int i = firstEndingFrom(from); i < stays.size(); i++) {
            StayPlace stay = stays.get(i);
            if (!stay.start().isBefore(to)) {
                break;
            }
            if (stay.end().isBefore(from)) {
                continue;
            }
            boolean clipped = stay.start().isBefore(from) || stay.end().isAfter(to);
            Instant start = stay.start().isBefore(from) ? from : stay.start();
            Instant end = stay.end().isAfter(to) ? to : stay.end();
            long first = clipped ? start.atZone(zone).toLocalDate().toEpochDay() : firstDays[i];
            long last = clipped ? lastDay(start, end) : lastDays[i];
            visits.computeIfAbsent(keys[i], key -> new Visits())
                    .add(Duration.between(start, end).toSeconds(), first, last);
        }
        Place home = homeAt(day.atStartOfDay(zone).toInstant());
        String homeKey = home == null ? null : home.key();
        Set<String> routine = new HashSet<>();
        if (homeKey != null) {
            routine.add(homeKey);
        }
        routine.addAll(visits.entrySet().stream()
                .filter(entry -> !entry.getKey().equals(homeKey) && entry.getValue().regular())
                .sorted(Comparator.<Map.Entry<String, Visits>>comparingLong(entry -> entry.getValue().seconds)
                        .reversed().thenComparing(Map.Entry.comparingByKey()))
                .limit(ROUTINE_PLACES)
                .map(Map.Entry::getKey)
                .collect(Collectors.toSet()));
        routineByDay.put(day, routine);
        return routine;
    }

    /** Time at one place and the local days it was visited on, as epoch days. */
    private static final class Visits {
        long seconds;
        final Set<Long> days = new HashSet<>();
        long firstDay = Long.MAX_VALUE;
        long lastDay = Long.MIN_VALUE;

        void add(long stayedSeconds, long first, long last) {
            seconds += stayedSeconds;
            for (long day = first; day <= last; day++) {
                days.add(day);
            }
            firstDay = Math.min(firstDay, first);
            lastDay = Math.max(lastDay, last);
        }

        boolean regular() {
            return days.size() >= ROUTINE_MIN_DATES && lastDay - firstDay >= ROUTINE_MIN_SPAN_DAYS;
        }
    }

    /** The local day of the last instant of {@code [start, end)}, as an epoch day. */
    private long lastDay(Instant start, Instant end) {
        return (end.isAfter(start) ? end.minusNanos(1) : end).atZone(zone).toLocalDate().toEpochDay();
    }


    /** The first index whose stay, or an earlier one, ends at or after {@code from}. */
    private int firstEndingFrom(Instant from) {
        int low = 0;
        int high = stays.size();
        while (low < high) {
            int middle = (low + high) >>> 1;
            if (latestEnds[middle].isBefore(from)) {
                low = middle + 1;
            } else {
                high = middle;
            }
        }
        return low;
    }}
