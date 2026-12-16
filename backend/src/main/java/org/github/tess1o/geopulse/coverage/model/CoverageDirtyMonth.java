package org.github.tess1o.geopulse.coverage.model;

import java.time.LocalDate;

/** A UTC month marked for rebuilding, and the version of its latest mark. */
public record CoverageDirtyMonth(LocalDate month, long version) {
}
