package org.github.tess1o.geopulse.favorites.model;

/** Where a favorite's period is relative to now. */
public enum FavoriteVersionStatus {
    /** It applies now. */
    ACTIVE,
    /** Its period has ended. */
    PAST,
    /** Its period has not started yet. */
    SCHEDULED
}
