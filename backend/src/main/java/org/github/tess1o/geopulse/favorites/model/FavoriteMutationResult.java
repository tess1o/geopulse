package org.github.tess1o.geopulse.favorites.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

/** The outcome of a favorite change. */
public record FavoriteMutationResult(
        @Schema(description = "Timeline job applying the change, to poll with GET /api/v1/timeline/jobs/{jobId}. "
                + "Absent when the timeline needs no rebuild, or when no job could start now (see queued).")
        UUID jobId,
        @Schema(description = "Start of the timeline period being regenerated; absent when the change needs no "
                + "regeneration, such as a new name.")
        Instant rebuildFrom,
        @Schema(description = "Whether the regeneration waits for another job or the background job.")
        boolean queued,
        @Schema(description = "The favorite the change created or changed, if a single one.")
        Long favoriteId,
        @Schema(description = "The histories the change affected, as they are now.")
        List<FavoriteHistoryDto> histories) {
}
