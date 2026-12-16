package org.github.tess1o.geopulse.shared.gps;

import java.time.Duration;

/**
 * GPS points an Immich import places where photos were taken ({@link GpsSourceType#IMMICH}).
 * <p>
 * The import spreads them over each photo stay at most {@link #SPACING} apart. A longer interval between two of them
 * is time no photo covers, so the timeline treats it as a data gap rather than as movement.
 */
public final class PhotoObservationPoints {

    /** Largest interval between consecutive points of one photo stay. */
    public static final Duration SPACING = Duration.ofMinutes(5);

    private PhotoObservationPoints() {
    }
}
