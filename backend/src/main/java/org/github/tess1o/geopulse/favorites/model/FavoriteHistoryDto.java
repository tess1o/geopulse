package org.github.tess1o.geopulse.favorites.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

/**
 * The versions of one place over time, oldest first. Their periods never overlap; between them there may be gaps,
 * when no version applies.
 */
public record FavoriteHistoryDto(
        UUID id,
        @Schema(description = "Changes with every edit of the history; pass it as expectedRevision.")
        long revision,
        List<FavoriteVersionDto> versions,
        @Schema(description = "Periods between two versions when neither applies.")
        List<Gap> gaps) {

    public record Gap(Instant from, Instant until) {
    }
}
