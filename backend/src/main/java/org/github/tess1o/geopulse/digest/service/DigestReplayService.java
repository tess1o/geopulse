package org.github.tess1o.geopulse.digest.service;

import jakarta.enterprise.context.ApplicationScoped;
import lombok.RequiredArgsConstructor;
import org.github.tess1o.geopulse.digest.model.DigestReplay;
import org.github.tess1o.geopulse.digest.model.DigestReplayDestination;
import org.github.tess1o.geopulse.digest.model.DigestReplayPathPoint;
import org.github.tess1o.geopulse.digest.model.DigestReplayTrip;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Destination;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Journey;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Place;
import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Summary;
import org.github.tess1o.geopulse.gps.model.GpsRoutePoint;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.gps.service.simplification.PathSimplificationService;
import org.github.tess1o.geopulse.shared.geo.GpsPoint;
import org.github.tess1o.geopulse.streaming.config.TimelineConfig;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository.TripStartAndDistance;
import org.github.tess1o.geopulse.streaming.util.TimelineGpsAccuracyFilter;
import org.github.tess1o.geopulse.trips.model.dto.TripReconstructionWaypointDto;
import org.github.tess1o.geopulse.trips.model.entity.TripEntity;
import org.github.tess1o.geopulse.trips.repository.TripRepository;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.TreeMap;
import java.util.UUID;
import java.util.function.Function;
import java.util.function.ToIntFunction;

@ApplicationScoped
@RequiredArgsConstructor
public class DigestReplayService {
    static final int MAX_POINTS_PER_TRIP = 1000;
    /** A stay that ended (or began) further than this from a trip is not where the trip started (or ended). */
    static final Duration MAX_STAY_GAP = Duration.ofHours(12);
    /** A monthly replay has one chapter per seven days of the month: 1–7, 8–14, 15–21, 22–28 and 29–31. */
    static final int DAYS_PER_MONTHLY_CHAPTER = 7;
    /** GPS points the database hands over per leg; it samples longer legs evenly before simplification. */
    static final int MAX_RAW_POINTS_PER_LEG = 2 * MAX_POINTS_PER_TRIP;

    private final TimelineTripRepository timelineTripRepository;
    private final TimelineStayRepository timelineStayRepository;
    private final TripRepository tripRepository;
    private final GpsPointRepository gpsPointRepository;
    private final PathSimplificationService pathSimplificationService;
    private final TimelineConfigurationProvider timelineConfigurationProvider;

    public DigestReplay getYearlyReplay(UUID userId, int year, String timezone) {
        LocalDate firstDay = LocalDate.of(year, 1, 1);
        return DigestReplay.builder()
                .year(year)
                .trips(buildChapters(userId, firstDay, firstDay.plusYears(1), ZoneId.of(timezone),
                        LocalDate::getMonthValue))
                .build();
    }

    public DigestReplay getMonthlyReplay(UUID userId, int year, int month, String timezone) {
        LocalDate firstDay = LocalDate.of(year, month, 1);
        return DigestReplay.builder()
                .year(year)
                .month(month)
                .trips(buildChapters(userId, firstDay, firstDay.plusMonths(1), ZoneId.of(timezone),
                        date -> (date.getDayOfMonth() - 1) / DAYS_PER_MONTHLY_CHAPTER))
                .build();
    }

    private List<DigestReplayTrip> buildChapters(UUID userId, LocalDate firstDay, LocalDate endDayExclusive,
                                                 ZoneId zoneId, ToIntFunction<LocalDate> chapterOfDay) {
        Instant start = firstDay.atStartOfDay(zoneId).toInstant();
        Instant endExclusive = endDayExclusive.atStartOfDay(zoneId).toInstant();
        List<StayPlace> stays = timelineStayRepository
                // Home is judged by the nights either side of a departure, and a journey may come home after the period.
                .findStayPlacesOverlapping(userId, start.minus(ReplayJourneys.HOME_WINDOW),
                        endExclusive.plus(ReplayJourneys.HOME_WINDOW))
                .stream()
                .filter(stay -> validCoordinate(stay.latitude(), stay.longitude()))
                .toList();
        List<NamedTrip> namedTrips = tripRepository.findTakenStartingBetween(userId, start, endExclusive).stream()
                .map(NamedTrip::of)
                .toList();
        Map<Integer, List<Candidate>> candidates = rankCandidates(
                timelineTripRepository.findStartsAndDistances(userId, start, endExclusive),
                namedTrips,
                ReplayJourneys.find(stays, zoneId, Instant.now()),
                start, endExclusive,
                instant -> chapterOfDay.applyAsInt(instant.atZone(zoneId).toLocalDate()));

        RouteContext context = new RouteContext(userId, zoneId, stays,
                timelineConfigurationProvider.getConfigurationForUser(userId));
        return candidates.values().stream()
                .map(chapterCandidates -> chapterCandidates.stream()
                        .map(candidate -> replay(context, candidate))
                        .filter(Objects::nonNull)
                        .findFirst()
                        .orElse(null))
                .filter(Objects::nonNull)
                .toList();
    }

    /**
     * Each chapter's candidates, chapters in date order, best candidate first: a named trip that starts in the
     * chapter, then a journey that leaves home in it (most nights, then furthest from home), then its single timeline
     * trips, longest first; the film takes the first one it can draw. A single trip inside a named trip or a journey is never a candidate, so no travel is filmed
     * twice. A named trip qualifies only when timeline trips start within it; a journey that overlaps a named trip is
     * left to the named trip.
     */
    static Map<Integer, List<Candidate>> rankCandidates(List<TripStartAndDistance> trips, List<NamedTrip> namedTrips,
                                                        List<Journey> journeys, Instant start, Instant endExclusive,
                                                        Function<Instant, Integer> chapterOf) {
        Map<Integer, List<Candidate>> byChapter = new TreeMap<>();
        namedTrips.stream()
                .sorted(Comparator.comparing(NamedTrip::start).thenComparing(NamedTrip::id, Comparator.nullsLast(Long::compareTo)))
                .filter(named -> trips.stream().anyMatch(trip -> trip.timestamp() != null && named.contains(trip.timestamp())))
                .forEach(named -> add(byChapter, chapterOf.apply(named.start()), Candidate.named(named)));

        journeys.stream()
                .filter(journey -> !journey.start().isBefore(start) && journey.start().isBefore(endExclusive))
                .filter(journey -> namedTrips.stream().noneMatch(named -> journey.overlaps(named.start(), named.end())))
                .sorted(Comparator.comparingInt(Journey::nightsAway).reversed()
                        .thenComparing(Comparator.comparingDouble(Journey::farthestMeters).reversed())
                        .thenComparing(Journey::start))
                .forEach(journey -> add(byChapter, chapterOf.apply(journey.start()), Candidate.journey(journey)));

        Comparator<TripStartAndDistance> longestFirst = Comparator
                .comparingLong(TripStartAndDistance::distanceMeters).reversed()
                .thenComparing(TripStartAndDistance::timestamp)
                .thenComparing(TripStartAndDistance::id, Comparator.nullsLast(Long::compareTo));
        trips.stream()
                .filter(trip -> trip.timestamp() != null)
                .filter(trip -> namedTrips.stream().noneMatch(named -> named.contains(trip.timestamp())))
                .filter(trip -> journeys.stream().noneMatch(journey -> journey.contains(trip.timestamp())))
                .sorted(longestFirst)
                .forEach(trip -> add(byChapter, chapterOf.apply(trip.timestamp()), Candidate.single(trip)));
        return byChapter;
    }

    private static void add(Map<Integer, List<Candidate>> byChapter, int chapter, Candidate candidate) {
        byChapter.computeIfAbsent(chapter, key -> new ArrayList<>()).add(candidate);
    }

    private DigestReplayTrip replay(RouteContext context, Candidate candidate) {
        if (candidate.namedTrip() != null) {
            NamedTrip named = candidate.namedTrip();
            Summary summary = ReplayJourneys.summarize(context.stays(), named.start(), named.end(), context.zone());
            return journeyReplay(context, named.name(), named.start(), named.end(), false,
                    summary.home(), summary.nightsAway(), summary.destination());
        }
        if (candidate.journey() != null) {
            Journey journey = candidate.journey();
            return journeyReplay(context, null, journey.start(), journey.end(), journey.open(),
                    journey.home(), journey.nightsAway(), journey.destination());
        }
        return timelineTripRepository.findByUserAndIds(context.userId(), List.of(candidate.tripId())).stream()
                .findFirst()
                .map(trip -> singleTripReplay(context, trip))
                .orElse(null);
    }

    private DigestReplayTrip singleTripReplay(RouteContext context, TimelineTripEntity trip) {
        if (!hasValidEndpoints(trip)) {
            return null;
        }
        List<GpsPoint> route = legRoutes(context, List.of(trip)).getFirst();
        if (route == null) {
            return null;
        }
        Instant endTime = trip.getTimestamp().plusSeconds(trip.getTripDuration());
        return DigestReplayTrip.builder()
                .kind(DigestReplayTrip.KIND_TRIP)
                .id(trip.getId())
                .startTime(trip.getTimestamp())
                .endTime(endTime)
                .tripDuration(trip.getTripDuration())
                .distanceMeters(trip.getDistanceMeters())
                .movementType(trip.getMovementType())
                .startLatitude(trip.getStartPoint().getY())
                .startLongitude(trip.getStartPoint().getX())
                .endLatitude(trip.getEndPoint().getY())
                .endLongitude(trip.getEndPoint().getX())
                .path(toPath(capLegs(List.of(route), MAX_POINTS_PER_TRIP), true))
                .legCount(1)
                .originName(stayNameBefore(context.stays(), trip.getTimestamp()))
                .destinationName(stayNameAfter(context.stays(), endTime))
                .build();
    }

    /**
     * Time away as one route: the routes of its timeline trips in order, with a break between legs so no line is
     * invented across the stays between them. The destination splits the route into the travel there (legs starting
     * before the arrival), the movement around it and the travel back (legs starting at or after the last departure
     * from it; an open journey has none).
     */
    private DigestReplayTrip journeyReplay(RouteContext context, String name, Instant start, Instant end, boolean open,
                                           Place home, int nightsAway, Destination destination) {
        List<TimelineTripEntity> candidates = timelineTripRepository.findStartedBetween(context.userId(), start, end).stream()
                .filter(DigestReplayService::hasValidEndpoints)
                .toList();
        List<List<GpsPoint>> candidateRoutes = legRoutes(context, candidates);
        List<TimelineTripEntity> legs = new ArrayList<>();
        List<List<GpsPoint>> routes = new ArrayList<>();
        for (int index = 0; index < candidates.size(); index++) {
            if (candidateRoutes.get(index) != null) {
                legs.add(candidates.get(index));
                routes.add(candidateRoutes.get(index));
            }
        }
        if (legs.isEmpty()) {
            return null;
        }

        List<List<GpsPoint>> capped = capLegs(routes, MAX_POINTS_PER_TRIP);
        Integer arrivalPathIndex = null;
        Integer departurePathIndex = null;
        int offset = 0;
        for (int index = 0; index < legs.size(); index++) {
            Instant legStart = legs.get(index).getTimestamp();
            int size = capped.get(index).size();
            if (destination != null && legStart.isBefore(destination.arrival())) {
                arrivalPathIndex = offset + size - 1;
            }
            if (destination != null && !open && departurePathIndex == null
                    && !legStart.isBefore(destination.departure())) {
                departurePathIndex = offset;
            }
            offset += size;
        }

        // A journey spans days spent at places, so its route carries no timestamps and the film paces it by distance.
        List<DigestReplayPathPoint> path = toPath(capped, false);
        TimelineTripEntity longest = legs.stream()
                .max(Comparator.comparingLong(TimelineTripEntity::getDistanceMeters)
                        .thenComparing(TimelineTripEntity::getTimestamp, Comparator.reverseOrder()))
                .orElseThrow();
        return DigestReplayTrip.builder()
                .kind(DigestReplayTrip.KIND_JOURNEY)
                .id(longest.getId())
                .name(name)
                .legCount(legs.size())
                .startTime(start)
                .endTime(end)
                .tripDuration(Duration.between(start, end).toSeconds())
                .distanceMeters(legs.stream().mapToLong(TimelineTripEntity::getDistanceMeters).sum())
                .movementType(longest.getMovementType())
                .startLatitude(path.getFirst().getLatitude())
                .startLongitude(path.getFirst().getLongitude())
                .endLatitude(path.getLast().getLatitude())
                .endLongitude(path.getLast().getLongitude())
                .path(path)
                .originName(home == null ? null : home.name())
                .destinationName(destination == null ? null : destination.name())
                .nightsAway(nightsAway)
                .destination(destination == null ? null : DigestReplayDestination.builder()
                        .name(destination.name())
                        .city(destination.city())
                        .latitude(destination.latitude())
                        .longitude(destination.longitude())
                        .nights(destination.nights())
                        .arrivalTime(destination.arrival())
                        .departureTime(destination.departure())
                        .build())
                .arrivalPathIndex(arrivalPathIndex)
                .departurePathIndex(departurePathIndex)
                .build();
    }

    /**
     * Each trip's route, or null when it has no two distinct points: its manual route when the user drew one, else
     * its simplified GPS points, else its endpoints. A loop that ends where it started keeps its GPS route. The GPS
     * points of all trips come from one query that samples long legs in the database.
     */
    private List<List<GpsPoint>> legRoutes(RouteContext context, List<TimelineTripEntity> trips) {
        List<List<GpsRoutePoint>> gps = gpsPointRepository.findSampledLegRoutes(context.userId(),
                trips.stream()
                        .map(trip -> new GpsPointRepository.TimeInterval(trip.getTimestamp(),
                                trip.getTimestamp().plusSeconds(trip.getTripDuration())))
                        .toList(),
                TimelineGpsAccuracyFilter.getActiveMaxAccuracyThreshold(context.config()),
                MAX_RAW_POINTS_PER_LEG);
        List<List<GpsPoint>> routes = new ArrayList<>(trips.size());
        for (int index = 0; index < trips.size(); index++) {
            routes.add(legRoute(context, trips.get(index), gps.get(index)));
        }
        return routes;
    }

    private List<GpsPoint> legRoute(RouteContext context, TimelineTripEntity trip, List<GpsRoutePoint> gps) {
        List<TripReconstructionWaypointDto> manualRoute = trip.getManualRoute();
        if (manualRoute != null && manualRoute.size() >= 2) {
            List<GpsPoint> waypoints = validPoints(manualRoute.stream()
                    .filter(waypoint -> waypoint.getLatitude() != null && waypoint.getLongitude() != null)
                    .map(waypoint -> (GpsPoint) new GpsRoutePoint(waypoint.getLongitude(), waypoint.getLatitude(), null, null))
                    .toList());
            if (hasTwoDistinctPoints(waypoints)) {
                return waypoints;
            }
        }

        List<GpsPoint> simplified = validPoints(pathSimplificationService.simplify(gps, context.config()));
        if (hasTwoDistinctPoints(simplified)) {
            return simplified;
        }

        List<GpsPoint> endpoints = List.of(endpoint(trip, true), endpoint(trip, false));
        return hasTwoDistinctPoints(endpoints) ? endpoints : null;
    }

    private static String stayNameBefore(List<StayPlace> stays, Instant tripStart) {
        Instant earliestEnd = tripStart.minus(MAX_STAY_GAP);
        return stays.stream()
                .filter(stay -> !stay.start().isAfter(tripStart))
                .reduce((first, second) -> second)
                .filter(stay -> !stay.end().isBefore(earliestEnd))
                .map(StayPlace::name)
                .orElse(null);
    }

    private static String stayNameAfter(List<StayPlace> stays, Instant tripEnd) {
        Instant latestStart = tripEnd.plus(MAX_STAY_GAP);
        return stays.stream()
                .filter(stay -> !stay.start().isBefore(tripEnd))
                .findFirst()
                .filter(stay -> !stay.start().isAfter(latestStart))
                .map(StayPlace::name)
                .orElse(null);
    }

    private static boolean hasValidEndpoints(TimelineTripEntity trip) {
        return trip.getTimestamp() != null && trip.getTripDuration() >= 0
                && trip.getStartPoint() != null && trip.getEndPoint() != null
                && validCoordinate(trip.getStartPoint().getY(), trip.getStartPoint().getX())
                && validCoordinate(trip.getEndPoint().getY(), trip.getEndPoint().getX());
    }

    private static boolean hasTwoDistinctPoints(List<GpsPoint> points) {
        if (points.size() < 2) {
            return false;
        }
        GpsPoint first = points.getFirst();
        return points.stream().anyMatch(point -> point.getLatitude() != first.getLatitude()
                || point.getLongitude() != first.getLongitude());
    }

    private static boolean validCoordinate(double latitude, double longitude) {
        return Double.isFinite(latitude) && latitude >= -90 && latitude <= 90
                && Double.isFinite(longitude) && longitude >= -180 && longitude <= 180;
    }

    private static List<GpsPoint> validPoints(List<? extends GpsPoint> points) {
        return points == null ? List.of() : points.stream()
                .filter(point -> validCoordinate(point.getLatitude(), point.getLongitude()))
                .map(GpsPoint.class::cast)
                .toList();
    }

    private static GpsPoint endpoint(TimelineTripEntity trip, boolean start) {
        var point = start ? trip.getStartPoint() : trip.getEndPoint();
        Instant timestamp = start ? trip.getTimestamp() : trip.getTimestamp().plusSeconds(trip.getTripDuration());
        return new GpsRoutePoint(point.getX(), point.getY(), timestamp, null);
    }

    /**
     * Caps the legs' points to {@code limit} in total. Every leg keeps its first and last point, so arrival and
     * departure survive; the rest of the limit is shared by the points between, in proportion to each leg's. Only a
     * route of more than {@code limit / 2} legs exceeds the limit, with just the ends of each leg.
     */
    static List<List<GpsPoint>> capLegs(List<List<GpsPoint>> legs, int limit) {
        int total = legs.stream().mapToInt(List::size).sum();
        if (total <= limit) {
            return legs;
        }
        long inner = legs.stream().mapToLong(leg -> Math.max(0, leg.size() - 2)).sum();
        long spare = Math.max(0, limit - legs.stream().mapToLong(leg -> Math.min(2, leg.size())).sum());
        int[] shares = new int[legs.size()];
        long[] remainders = new long[legs.size()];
        long left = spare;
        for (int index = 0; index < legs.size(); index++) {
            long weighted = Math.max(0, legs.get(index).size() - 2) * spare;
            shares[index] = (int) (inner == 0 ? 0 : weighted / inner);
            remainders[index] = inner == 0 ? 0 : weighted % inner;
            left -= shares[index];
        }
        // What rounding down left over goes to the legs it shortchanged most, so the route uses the whole limit.
        java.util.stream.IntStream.range(0, legs.size()).boxed()
                .sorted(Comparator.comparingLong((Integer index) -> remainders[index]).reversed())
                .limit(Math.max(0, left))
                .forEach(index -> shares[index]++);
        return java.util.stream.IntStream.range(0, legs.size())
                .mapToObj(index -> capPoints(legs.get(index), Math.min(legs.get(index).size(), 2 + shares[index])))
                .toList();
    }

    private static List<GpsPoint> capPoints(List<GpsPoint> points, int limit) {
        if (points.size() <= limit || limit < 2) {
            return points;
        }
        // shortcut: replay routes are sampled evenly; add geometry-aware resampling if visible artifacts appear.
        List<GpsPoint> result = new ArrayList<>(limit);
        for (int index = 0; index < limit; index++) {
            int sourceIndex = (int) Math.round(index * (points.size() - 1d) / (limit - 1d));
            result.add(points.get(sourceIndex));
        }
        return result;
    }

    private static List<DigestReplayPathPoint> toPath(List<List<GpsPoint>> legs, boolean withTimestamps) {
        List<DigestReplayPathPoint> path = new ArrayList<>();
        for (int leg = 0; leg < legs.size(); leg++) {
            List<GpsPoint> points = legs.get(leg);
            for (int index = 0; index < points.size(); index++) {
                GpsPoint point = points.get(index);
                path.add(DigestReplayPathPoint.builder()
                        .latitude(point.getLatitude())
                        .longitude(point.getLongitude())
                        .altitude(point instanceof GpsRoutePoint routePoint ? routePoint.altitude() : null)
                        .timestamp(withTimestamps ? point.getTimestamp() : null)
                        .breakBefore(leg > 0 && index == 0)
                        .build());
            }
        }
        return path;
    }

    /** A user's trip from the Trips feature, as far as the replay needs it. */
    record NamedTrip(Long id, String name, Instant start, Instant end) {
        static NamedTrip of(TripEntity trip) {
            return new NamedTrip(trip.getId(), trip.getName(), trip.getStartTime(), trip.getEndTime());
        }

        boolean contains(Instant instant) {
            return !instant.isBefore(start) && instant.isBefore(end);
        }
    }

    /** A possible chapter of the film: a named trip, a journey, or a single timeline trip ({@code tripId}). */
    record Candidate(Long tripId, NamedTrip namedTrip, Journey journey) {
        static Candidate single(TripStartAndDistance trip) {
            return new Candidate(trip.id(), null, null);
        }

        static Candidate named(NamedTrip namedTrip) {
            return new Candidate(null, namedTrip, null);
        }

        static Candidate journey(Journey journey) {
            return new Candidate(null, null, journey);
        }
    }

    private record RouteContext(UUID userId, ZoneId zone, List<StayPlace> stays, TimelineConfig config) {
    }
}
