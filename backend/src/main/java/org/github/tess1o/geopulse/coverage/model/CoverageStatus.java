package org.github.tess1o.geopulse.coverage.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

public record CoverageStatus(
        boolean userEnabled,
        boolean processing,
        boolean hasCells,
        Instant lastProcessed,
        Instant processingStartedAt,
        @Schema(description = "Progress while months are being rebuilt, the map is being updated or new points are "
                + "being added, also while processing is stopped; null when there is nothing to do.")
        CoverageProgress progress,
        @Schema(description = "Changes whenever the coverage map or the area total changes.", examples = "42")
        long revision,
        @Schema(description = "Whether the lifetime coverage is being rebuilt as a whole, as after enabling coverage "
                + "or an update. The map shows the previous coverage meanwhile and the summary is unavailable.")
        boolean rebuilding,
        @Schema(description = "How the last run ended with an error; null when it did not. The work left stays "
                + "marked, and the next run, started by the scheduler or by turning coverage on, continues it.")
        CoverageFailure lastFailure
) {
}
