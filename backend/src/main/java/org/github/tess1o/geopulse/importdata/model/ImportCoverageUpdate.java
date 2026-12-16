package org.github.tess1o.geopulse.importdata.model;

import com.fasterxml.jackson.annotation.JsonValue;

import java.util.Locale;

/** What happens to coverage after an import that added or replaced GPS points. */
public enum ImportCoverageUpdate {
    /** Coverage is on and is being updated in the background. */
    UPDATING,
    /** Coverage is off; it catches up when it is turned on. */
    OFF;

    @JsonValue
    public String value() {
        return name().toLowerCase(Locale.ROOT);
    }
}
