package org.github.tess1o.geopulse.coverage.model;

import java.time.Instant;

public record CoverageProcessingCursor(
        Instant timestamp,
        Long pointId
) {

    /** Whether this cursor is past {@code other} in (timestamp, id) order; any cursor is past a null one. */
    public boolean isAfter(CoverageProcessingCursor other) {
        if (other == null || other.timestamp() == null) {
            return timestamp != null;
        }
        if (timestamp == null) {
            return false;
        }
        int byTime = timestamp.compareTo(other.timestamp());
        if (byTime != 0) {
            return byTime > 0;
        }
        return Long.compare(pointId == null ? Long.MAX_VALUE : pointId,
                other.pointId() == null ? Long.MAX_VALUE : other.pointId()) > 0;
    }
}
