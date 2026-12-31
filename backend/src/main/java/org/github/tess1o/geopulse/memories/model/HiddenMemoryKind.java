package org.github.tess1o.geopulse.memories.model;

/** What a hidden-memory rule hides. */
public enum HiddenMemoryKind {
    /** One memory with its own id: a note, a named trip, a label, a first visit, a rediscovered place or a week. */
    MEMORY,
    /** An inferred event (journey, city visit, long trip): every event at its place overlapping its dates. */
    EVENT,
    /** A saved place (all versions of a favorite) or a geocoded place. */
    PLACE,
    CITY,
    COUNTRY,
    /** Every event overlapping a range of local dates. */
    DATES;

    public boolean hasDates() {
        return this == EVENT || this == DATES;
    }
}
