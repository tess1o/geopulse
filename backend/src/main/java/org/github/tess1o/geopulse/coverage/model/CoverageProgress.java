package org.github.tess1o.geopulse.coverage.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.LocalDate;

/**
 * Progress of coverage processing, kept while it is stopped so the next run continues from the same months.
 */
public record CoverageProgress(
        @Schema(description = "What processing is doing. While processing is false, the phase it stopped in.")
        CoverageProgressPhase phase,
        @Schema(description = "Months of history still to rebuild. New GPS changes can raise it.", examples = "122")
        long monthsRemaining,
        @Schema(description = "First day of the UTC month being rebuilt; null outside the REBUILDING phase.",
                examples = "2016-03-01")
        LocalDate month
) {
}
