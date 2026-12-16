package org.github.tess1o.geopulse.immich.timelineimport;

import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichExifInfo;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.shared.gps.PhotoObservationPoints;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.EnumMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.TreeSet;
import java.util.function.Function;

/**
 * Turns photo locations into the stays an Immich import adds to the timeline.
 * <p>
 * Photos taken close together in space and time form one stay at their mean position. A stay lasts from its first to
 * its last photo, and at least {@code minStayDuration}, so that a single photo still becomes a stay; it never runs into
 * the next stay. Stays on days that already have tracked GPS data are dropped: photos only fill days without tracking.
 */
public final class ImmichPhotoStayPlanner {

    /** Photos further than this from a stay's mean position start a new stay. */
    static final double STAY_RADIUS_METERS = 150;

    /** A longer time between two photos at the same place splits them into two stays. */
    static final Duration MAX_TIME_BETWEEN_PHOTOS = Duration.ofHours(2);

    /** Shortest stay a photo produces, unless the user's own minimum stay duration is longer. */
    static final Duration MIN_PHOTO_STAY = Duration.ofMinutes(15);

    private ImmichPhotoStayPlanner() {
    }

    public enum SkipReason {
        NOT_AN_IMAGE,
        NOT_OWNED,
        ARCHIVED_OR_HIDDEN,
        NO_TIME,
        NO_LOCATION,
        DAY_HAS_TRACKING
    }

    public record Photo(String assetId, Instant takenAt, double latitude, double longitude) {
    }

    /** One stay: {@code end} includes the padding up to the minimum stay duration. */
    public record PhotoStay(Instant start, Instant end, double latitude, double longitude, List<String> assetIds) {
        public int photoCount() {
            return assetIds.size();
        }
    }

    public record Plan(int photosFound, List<PhotoStay> stays, Map<SkipReason, Integer> skipped,
                       List<LocalDate> daysFilled) {
        public int photosUsed() {
            return stays.stream().mapToInt(PhotoStay::photoCount).sum();
        }
    }

    /**
     * Plans the stays for the photos Immich returned.
     *
     * @param assets          photos from Immich, in any order
     * @param ownerId         the Immich user the import is for; other users' photos (shared by partners) are skipped
     * @param zone            the user's time zone, which decides what a day is
     * @param trackedDays     given the days the stays cover (in {@code zone}), returns those that already have
     *                        GPS data other than from Immich
     * @param minStayDuration the user's minimum stay duration, so that every planned stay is long enough to count
     */
    public static Plan plan(List<ImmichAsset> assets, String ownerId, ZoneId zone,
                            Function<Set<LocalDate>, Set<LocalDate>> trackedDays,
                            Duration minStayDuration) {
        Map<SkipReason, Integer> skipped = new EnumMap<>(SkipReason.class);
        List<Photo> photos = new ArrayList<>();
        for (ImmichAsset asset : assets) {
            Optional<SkipReason> reason = skipReason(asset, ownerId);
            if (reason.isPresent()) {
                skipped.merge(reason.get(), 1, Integer::sum);
            } else {
                ImmichExifInfo exif = asset.getExifInfo();
                photos.add(new Photo(asset.getId(), asset.getTakenAt().toInstant(), exif.getLatitude(), exif.getLongitude()));
            }
        }

        Duration stayDuration = minStayDuration != null && minStayDuration.compareTo(MIN_PHOTO_STAY) > 0
                ? minStayDuration
                : MIN_PHOTO_STAY;
        List<PhotoStay> grouped = groupIntoStays(photos, stayDuration);
        Set<LocalDate> candidateDays = new TreeSet<>();
        grouped.forEach(stay -> candidateDays.addAll(daysCovered(stay, zone)));
        Set<LocalDate> tracked = candidateDays.isEmpty() ? Set.of() : trackedDays.apply(candidateDays);

        List<PhotoStay> stays = new ArrayList<>();
        Set<LocalDate> daysFilled = new TreeSet<>();
        for (PhotoStay stay : grouped) {
            List<LocalDate> days = daysCovered(stay, zone);
            if (days.stream().anyMatch(tracked::contains)) {
                skipped.merge(SkipReason.DAY_HAS_TRACKING, stay.photoCount(), Integer::sum);
            } else {
                stays.add(stay);
                daysFilled.addAll(days);
            }
        }
        return new Plan(assets.size(), List.copyOf(stays), skipped, List.copyOf(daysFilled));
    }

    static Optional<SkipReason> skipReason(ImmichAsset asset, String ownerId) {
        if (asset.getType() != null && !"IMAGE".equalsIgnoreCase(asset.getType())) {
            return Optional.of(SkipReason.NOT_AN_IMAGE);
        }
        if (ownerId != null && asset.getOwnerId() != null && !ownerId.equals(asset.getOwnerId())) {
            return Optional.of(SkipReason.NOT_OWNED);
        }
        if (Boolean.TRUE.equals(asset.getIsArchived()) || Boolean.TRUE.equals(asset.getIsTrashed())
                || (asset.getVisibility() != null && !"timeline".equalsIgnoreCase(asset.getVisibility()))) {
            return Optional.of(SkipReason.ARCHIVED_OR_HIDDEN);
        }
        if (asset.getTakenAt() == null) {
            return Optional.of(SkipReason.NO_TIME);
        }
        ImmichExifInfo exif = asset.getExifInfo();
        if (exif == null || !isValidLocation(exif.getLatitude(), exif.getLongitude())) {
            return Optional.of(SkipReason.NO_LOCATION);
        }
        return Optional.empty();
    }

    private static boolean isValidLocation(Double latitude, Double longitude) {
        if (latitude == null || longitude == null || latitude.isNaN() || longitude.isNaN()) {
            return false;
        }
        // 0,0 is what some apps write when they have no fix
        boolean nullIsland = latitude == 0.0 && longitude == 0.0;
        return !nullIsland && Math.abs(latitude) <= 90 && Math.abs(longitude) <= 180;
    }

    static List<PhotoStay> groupIntoStays(List<Photo> photos, Duration stayDuration) {
        List<Photo> sorted = photos.stream()
                .sorted(Comparator.comparing(Photo::takenAt).thenComparing(Photo::assetId))
                .toList();

        List<Group> groups = new ArrayList<>();
        Group current = null;
        for (Photo photo : sorted) {
            if (current == null || !current.accepts(photo)) {
                current = new Group();
                groups.add(current);
            }
            current.add(photo);
        }

        List<PhotoStay> stays = new ArrayList<>(groups.size());
        for (int i = 0; i < groups.size(); i++) {
            Group group = groups.get(i);
            Instant start = group.photos.getFirst().takenAt();
            Instant lastPhoto = group.photos.getLast().takenAt();
            Instant end = latest(lastPhoto, start.plus(stayDuration));
            if (i + 1 < groups.size()) {
                // Leave more than the point spacing before the next stay, so the time between them reads as a gap
                Instant nextStart = groups.get(i + 1).photos.getFirst().takenAt();
                Instant latestEnd = nextStart.minus(PhotoObservationPoints.SPACING).minusSeconds(60);
                end = latest(lastPhoto, earliest(end, latestEnd));
            }
            stays.add(new PhotoStay(start, end, group.meanLatitude(), group.meanLongitude(),
                    group.photos.stream().map(Photo::assetId).toList()));
        }
        return stays;
    }

    /** Photos of one stay, with the running sums of their coordinates. */
    private static final class Group {
        private final List<Photo> photos = new ArrayList<>();
        private double latitudeSum;
        private double longitudeSum;

        boolean accepts(Photo photo) {
            Photo previous = photos.getLast();
            if (Duration.between(previous.takenAt(), photo.takenAt()).compareTo(MAX_TIME_BETWEEN_PHOTOS) > 0) {
                return false;
            }
            double distance = GeoUtils.haversine(meanLatitude(), meanLongitude(), photo.latitude(), photo.longitude());
            return distance <= STAY_RADIUS_METERS;
        }

        void add(Photo photo) {
            photos.add(photo);
            latitudeSum += photo.latitude();
            longitudeSum += photo.longitude();
        }

        double meanLatitude() {
            return latitudeSum / photos.size();
        }

        double meanLongitude() {
            return longitudeSum / photos.size();
        }
    }

    /** Point times for a stay: from its start, at most the point spacing apart, ending exactly at its end. */
    public static List<Instant> pointTimes(PhotoStay stay) {
        List<Instant> times = new ArrayList<>();
        for (Instant time = stay.start(); time.isBefore(stay.end()); time = time.plus(PhotoObservationPoints.SPACING)) {
            times.add(time);
        }
        times.add(stay.end());
        return times;
    }

    private static List<LocalDate> daysCovered(PhotoStay stay, ZoneId zone) {
        LocalDate first = stay.start().atZone(zone).toLocalDate();
        LocalDate last = stay.end().atZone(zone).toLocalDate();
        return first.datesUntil(last.plusDays(1)).toList();
    }

    private static Instant latest(Instant a, Instant b) {
        return a.isAfter(b) ? a : b;
    }

    private static Instant earliest(Instant a, Instant b) {
        return a.isBefore(b) ? a : b;
    }
}
