package org.github.tess1o.geopulse.immich.timelineimport;

import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichExifInfo;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.Plan;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.PhotoStay;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.SkipReason;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneId;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Set;

import static org.assertj.core.api.Assertions.assertThat;

@Tag("unit")
class ImmichPhotoStayPlannerTest {

    private static final String OWNER = "owner-1";
    private static final ZoneId UTC = ZoneOffset.UTC;
    private static final Duration DEFAULT_MIN_STAY = Duration.ofMinutes(7);

    // Two places about 3 km apart in Kyiv
    private static final double PLACE_A_LAT = 50.4501;
    private static final double PLACE_A_LON = 30.5234;
    private static final double PLACE_B_LAT = 50.4700;
    private static final double PLACE_B_LON = 30.5600;

    @Test
    void singlePhotoBecomesAStayOfTheMinimumPhotoStayLength() {
        Plan plan = plan(List.of(photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON)));

        assertThat(plan.stays()).singleElement().satisfies(stay -> {
            assertThat(stay.start()).isEqualTo(Instant.parse("2015-06-01T10:00:00Z"));
            assertThat(stay.end()).isEqualTo(Instant.parse("2015-06-01T10:15:00Z"));
            assertThat(stay.latitude()).isEqualTo(PLACE_A_LAT);
            assertThat(stay.assetIds()).containsExactly("a");
        });
        assertThat(ImmichPhotoStayPlanner.pointTimes(plan.stays().getFirst())).containsExactly(
                Instant.parse("2015-06-01T10:00:00Z"),
                Instant.parse("2015-06-01T10:05:00Z"),
                Instant.parse("2015-06-01T10:10:00Z"),
                Instant.parse("2015-06-01T10:15:00Z"));
        assertThat(plan.daysFilled()).containsExactly(LocalDate.parse("2015-06-01"));
    }

    @Test
    void longerUserMinimumStayDurationWins() {
        Plan plan = ImmichPhotoStayPlanner.plan(
                List.of(photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON)),
                OWNER, UTC, days -> Set.of(), Duration.ofMinutes(30));

        assertThat(plan.stays().getFirst().end()).isEqualTo(Instant.parse("2015-06-01T10:30:00Z"));
    }

    @Test
    void nearbyPhotosWithinTwoHoursFormOneStayAtTheirMeanPosition() {
        Plan plan = plan(List.of(
                photo("b", "2015-06-01T11:30:00Z", PLACE_A_LAT + 0.0004, PLACE_A_LON),
                photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("c", "2015-06-01T12:10:00Z", PLACE_A_LAT + 0.0008, PLACE_A_LON)));

        assertThat(plan.stays()).singleElement().satisfies(stay -> {
            assertThat(stay.start()).isEqualTo(Instant.parse("2015-06-01T10:00:00Z"));
            assertThat(stay.end()).isEqualTo(Instant.parse("2015-06-01T12:10:00Z"));
            assertThat(stay.latitude()).isCloseTo(PLACE_A_LAT + 0.0004, org.assertj.core.data.Offset.offset(1e-9));
            assertThat(stay.assetIds()).containsExactly("a", "b", "c");
        });
        assertThat(plan.photosUsed()).isEqualTo(3);
    }

    @Test
    void morePhotoFreeTimeThanTwoHoursSplitsAPlaceIntoTwoStays() {
        Plan plan = plan(List.of(
                photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("b", "2015-06-01T12:30:00Z", PLACE_A_LAT, PLACE_A_LON)));

        assertThat(plan.stays()).extracting(PhotoStay::start).containsExactly(
                Instant.parse("2015-06-01T10:00:00Z"), Instant.parse("2015-06-01T12:30:00Z"));
    }

    @Test
    void stayIsCutShortSoTheTimeBeforeTheNextOneStaysAGap() {
        Plan plan = plan(List.of(
                photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("b", "2015-06-01T10:12:00Z", PLACE_B_LAT, PLACE_B_LON)));

        assertThat(plan.stays()).hasSize(2);
        // 10:12 minus the 5 minute point spacing minus one minute
        assertThat(plan.stays().getFirst().end()).isEqualTo(Instant.parse("2015-06-01T10:06:00Z"));
        assertThat(plan.stays().get(1).end()).isEqualTo(Instant.parse("2015-06-01T10:27:00Z"));
    }

    @Test
    void stayNeverEndsBeforeItsLastPhoto() {
        Plan plan = plan(List.of(
                photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("b", "2015-06-01T10:02:00Z", PLACE_B_LAT, PLACE_B_LON)));

        assertThat(plan.stays().getFirst().end()).isEqualTo(Instant.parse("2015-06-01T10:00:00Z"));
        assertThat(ImmichPhotoStayPlanner.pointTimes(plan.stays().getFirst()))
                .containsExactly(Instant.parse("2015-06-01T10:00:00Z"));
    }

    @Test
    void photosOnTrackedDaysAreLeftOut() {
        List<ImmichAsset> assets = List.of(
                photo("a", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("b", "2015-06-02T10:00:00Z", PLACE_A_LAT, PLACE_A_LON),
                photo("c", "2015-06-02T10:30:00Z", PLACE_A_LAT, PLACE_A_LON));

        Plan plan = ImmichPhotoStayPlanner.plan(assets, OWNER, UTC,
                days -> {
                    assertThat(days).containsExactly(LocalDate.parse("2015-06-01"), LocalDate.parse("2015-06-02"));
                    return Set.of(LocalDate.parse("2015-06-02"));
                },
                DEFAULT_MIN_STAY);

        assertThat(plan.stays()).extracting(PhotoStay::assetIds).containsExactly(List.of("a"));
        assertThat(plan.skipped()).containsEntry(SkipReason.DAY_HAS_TRACKING, 2);
        assertThat(plan.daysFilled()).containsExactly(LocalDate.parse("2015-06-01"));
    }

    @Test
    void daysFollowTheUsersTimeZone() {
        // 23:30 UTC is already the next day in Kyiv
        Plan plan = ImmichPhotoStayPlanner.plan(
                List.of(photo("a", "2015-06-01T23:30:00Z", PLACE_A_LAT, PLACE_A_LON)),
                OWNER, ZoneId.of("Europe/Kyiv"), days -> Set.of(), DEFAULT_MIN_STAY);

        assertThat(plan.daysFilled()).containsExactly(LocalDate.parse("2015-06-02"));
    }

    @Test
    void photosThatCannotBePlacedAreCountedByReason() {
        ImmichAsset video = photo("video", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        video.setType("VIDEO");
        ImmichAsset partners = photo("partner", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        partners.setOwnerId("someone-else");
        ImmichAsset archived = photo("archived", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        archived.setIsArchived(true);
        ImmichAsset locked = photo("locked", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        locked.setVisibility("locked");
        ImmichAsset noTime = photo("no-time", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        noTime.setTakenAt(null);
        ImmichAsset noExif = photo("no-exif", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        noExif.setExifInfo(null);
        ImmichAsset nullIsland = photo("null-island", "2015-06-01T10:00:00Z", 0.0, 0.0);
        ImmichAsset visible = photo("visible", "2015-06-01T10:00:00Z", PLACE_A_LAT, PLACE_A_LON);
        visible.setVisibility("timeline");

        Plan plan = plan(List.of(video, partners, archived, locked, noTime, noExif, nullIsland, visible));

        assertThat(plan.photosFound()).isEqualTo(8);
        assertThat(plan.stays()).extracting(PhotoStay::assetIds).containsExactly(List.of("visible"));
        assertThat(plan.skipped())
                .containsEntry(SkipReason.NOT_AN_IMAGE, 1)
                .containsEntry(SkipReason.NOT_OWNED, 1)
                .containsEntry(SkipReason.ARCHIVED_OR_HIDDEN, 2)
                .containsEntry(SkipReason.NO_TIME, 1)
                .containsEntry(SkipReason.NO_LOCATION, 2);
    }

    private static Plan plan(List<ImmichAsset> assets) {
        return ImmichPhotoStayPlanner.plan(assets, OWNER, UTC, days -> Set.of(), DEFAULT_MIN_STAY);
    }

    static ImmichAsset photo(String id, String takenAt, double latitude, double longitude) {
        ImmichExifInfo exif = new ImmichExifInfo();
        exif.setLatitude(latitude);
        exif.setLongitude(longitude);
        ImmichAsset asset = new ImmichAsset();
        asset.setId(id);
        asset.setType("IMAGE");
        asset.setOwnerId(OWNER);
        asset.setTakenAt(Instant.parse(takenAt).atOffset(ZoneOffset.UTC));
        asset.setExifInfo(exif);
        return asset;
    }
}
