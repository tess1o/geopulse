package org.github.tess1o.geopulse.coverage.model;

/** What a coverage run is doing. While no run is in progress, what is left, derived from the coverage state. */
public enum CoverageProgressPhase {
    /** A run is about to start and waits for other users' runs to free a slot. */
    WAITING,
    /** A full build is requested and its months have not been marked yet. */
    PLANNING,
    /** Rebuilding the months marked for rebuilding. */
    REBUILDING,
    /** Adding points newer than the cursor. */
    APPENDING,
    /** Rebuilding the lifetime tiles the map and the area total read. */
    UPDATING_MAP
}
