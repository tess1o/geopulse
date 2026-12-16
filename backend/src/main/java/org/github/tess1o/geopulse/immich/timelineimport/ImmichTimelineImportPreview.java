package org.github.tess1o.geopulse.immich.timelineimport;

import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.Plan;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.SkipReason;

import java.time.Instant;
import java.time.LocalDate;
import java.util.List;

/**
 * What an Immich import would add, without saving anything: the stays it plans and the photos it leaves out.
 */
public record ImmichTimelineImportPreview(
        @Schema(description = "Photos Immich returned for the request.")
        int photosFound,
        @Schema(description = "Photos that become stays.")
        int photosUsed,
        @Schema(description = "Photos left out, by reason.")
        Skipped skipped,
        @Schema(description = "Number of planned stays.")
        int stayCount,
        @Schema(description = "Days, in the user's time zone, that the stays fill.")
        int daysFilled,
        LocalDate firstDay,
        LocalDate lastDay,
        @Schema(description = "The planned stays in time order, at most " + ImmichTimelineImportPreview.MAX_LISTED_STAYS
                + "; stayCount has the total.")
        List<Stay> stays
) {
    public static final int MAX_LISTED_STAYS = 500;

    public record Skipped(
            @Schema(description = "Videos and other assets that are not images.")
            int notAnImage,
            @Schema(description = "Photos of another Immich user, for example shared by a partner.")
            int notOwned,
            @Schema(description = "Archived, hidden, locked or trashed photos.")
            int archivedOrHidden,
            @Schema(description = "Photos without a capture time.")
            int noTime,
            @Schema(description = "Photos without a usable location.")
            int noLocation,
            @Schema(description = "Photos on days that already have tracked GPS data.")
            int dayHasTracking
    ) {
    }

    public record Stay(
            Instant startTime,
            @Schema(description = "End of the stay; a short stay is extended to the minimum stay duration.")
            Instant endTime,
            double latitude,
            double longitude,
            int photoCount,
            @Schema(description = "One of the stay's photos, for a thumbnail.")
            String photoId
    ) {
    }

    public static ImmichTimelineImportPreview from(Plan plan) {
        List<Stay> stays = plan.stays().stream()
                .limit(MAX_LISTED_STAYS)
                .map(stay -> new Stay(stay.start(), stay.end(), stay.latitude(), stay.longitude(),
                        stay.photoCount(), stay.assetIds().getFirst()))
                .toList();
        Skipped skipped = new Skipped(
                count(plan, SkipReason.NOT_AN_IMAGE),
                count(plan, SkipReason.NOT_OWNED),
                count(plan, SkipReason.ARCHIVED_OR_HIDDEN),
                count(plan, SkipReason.NO_TIME),
                count(plan, SkipReason.NO_LOCATION),
                count(plan, SkipReason.DAY_HAS_TRACKING));
        List<LocalDate> days = plan.daysFilled();
        return new ImmichTimelineImportPreview(
                plan.photosFound(),
                plan.photosUsed(),
                skipped,
                plan.stays().size(),
                days.size(),
                days.isEmpty() ? null : days.getFirst(),
                days.isEmpty() ? null : days.getLast(),
                stays);
    }

    private static int count(Plan plan, SkipReason reason) {
        return plan.skipped().getOrDefault(reason, 0);
    }
}
