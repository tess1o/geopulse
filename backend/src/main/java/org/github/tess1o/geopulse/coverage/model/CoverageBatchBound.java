package org.github.tess1o.geopulse.coverage.model;

/** The last point of a batch and the number of usable points in it. */
public record CoverageBatchBound(
        CoverageProcessingCursor upperBound,
        long points
) {
}
