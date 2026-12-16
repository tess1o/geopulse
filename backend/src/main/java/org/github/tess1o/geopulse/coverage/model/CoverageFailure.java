package org.github.tess1o.geopulse.coverage.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.time.LocalDate;

/** How the last coverage run ended with an error. What it left is kept and the next run continues from there. */
public record CoverageFailure(
        @Schema(description = "When the run failed.")
        Instant failedAt,
        @Schema(description = "What the run was doing when it failed.")
        CoverageProgressPhase phase,
        @Schema(description = "First day of the UTC month it was rebuilding; null outside the REBUILDING phase.",
                examples = "2016-03-01")
        LocalDate month
) {
}
