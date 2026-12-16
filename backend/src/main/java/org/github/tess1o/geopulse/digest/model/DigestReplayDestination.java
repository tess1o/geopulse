package org.github.tess1o.geopulse.digest.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

import java.time.Instant;

/** Where a journey spent most of its nights away from home. */
@Data
@Builder
@NoArgsConstructor
@AllArgsConstructor
public class DigestReplayDestination {
    private String name;
    /** The city it is in, when known: a film names a stay by its city rather than by a café or hotel. */
    private String city;
    private double latitude;
    private double longitude;
    private int nights;
    /** When the user first arrived there. */
    private Instant arrivalTime;
    /** When the user last left there. */
    private Instant departureTime;
}
