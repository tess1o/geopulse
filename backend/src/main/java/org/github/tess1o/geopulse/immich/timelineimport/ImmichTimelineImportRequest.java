package org.github.tess1o.geopulse.immich.timelineimport;

import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import java.time.Instant;
import java.util.List;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_DATE_RANGE;

/**
 * Which Immich photos an import uses: the user's own images, optionally only those in some albums and taken in a
 * time range.
 */
public record ImmichTimelineImportRequest(
        @Schema(description = "Only use photos in at least one of these Immich albums. All photos when empty.")
        List<String> albumIds,
        @Schema(description = "Only use photos taken at or after this time. Send together with endTime.",
                examples = "2015-01-01T00:00:00Z")
        Instant startTime,
        @Schema(description = "Only use photos taken at or before this time. Send together with startTime.",
                examples = "2015-12-31T23:59:59Z")
        Instant endTime
) {
    public ImmichTimelineImportRequest {
        albumIds = albumIds == null ? List.of() : albumIds.stream()
                .filter(id -> id != null && !id.isBlank())
                .map(String::trim)
                .distinct()
                .toList();
    }

    public boolean hasTimeRange() {
        return startTime != null && endTime != null;
    }

    public void validate() {
        if ((startTime == null) != (endTime == null)) {
            throw new GeoPulseException(INVALID_DATE_RANGE, "startTime and endTime must be sent together");
        }
        if (hasTimeRange() && startTime.isAfter(endTime)) {
            throw new GeoPulseException(INVALID_DATE_RANGE, "Start time must be before end time");
        }
    }
}
