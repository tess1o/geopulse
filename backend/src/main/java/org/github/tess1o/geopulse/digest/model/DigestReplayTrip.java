package org.github.tess1o.geopulse.digest.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

import java.time.Instant;
import java.util.List;

@Data
@Builder
@NoArgsConstructor
@AllArgsConstructor
public class DigestReplayTrip {
    /** A single timeline trip. */
    public static final String KIND_TRIP = "TRIP";
    /** Time away: a named trip, or a stay away from home with the travel there and back. */
    public static final String KIND_JOURNEY = "JOURNEY";

    private String kind;
    private Long id;
    private Instant startTime;
    private Instant endTime;
    private long tripDuration;
    private long distanceMeters;
    private String movementType;
    private double startLatitude;
    private double startLongitude;
    private double endLatitude;
    private double endLongitude;
    private List<DigestReplayPathPoint> path;
    /** Name of the user's trip this chapter replays; null for a single timeline trip. */
    private String name;
    /** Timeline trips joined into this chapter: 1 for a single trip, more for a named trip. */
    private int legCount;
    /** Where the user stayed just before a single trip, or home for a journey; null when unknown. */
    private String originName;
    /** Where the user stayed just after a single trip, or a journey's destination; null when unknown. */
    private String destinationName;
    /** Nights a journey spent away from home; 0 for a single trip or a day out. */
    private int nightsAway;
    /** Where a journey spent most of its nights; null for a single trip or when unknown. */
    private DigestReplayDestination destination;
    /** Index in {@link #path} of the last point of the travel to the destination; null when there is none. */
    private Integer arrivalPathIndex;
    /** Index in {@link #path} of the first point of the travel back from the destination; null when there is none. */
    private Integer departurePathIndex;
}
