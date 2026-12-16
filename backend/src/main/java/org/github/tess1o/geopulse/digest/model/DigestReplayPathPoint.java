package org.github.tess1o.geopulse.digest.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

import java.time.Instant;

@Data
@Builder
@NoArgsConstructor
@AllArgsConstructor
public class DigestReplayPathPoint {
    private double latitude;
    private double longitude;
    private Double altitude;
    private Instant timestamp;
    /** True when no line joins this point to the previous one: they belong to different legs. */
    private boolean breakBefore;
}
