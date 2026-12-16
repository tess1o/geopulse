package org.github.tess1o.geopulse.streaming.model.dto;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

/** A saved favorite that contains or is close to the queried map point. */
@Data
@NoArgsConstructor
@AllArgsConstructor
@Builder
public class LocationLookupFavoriteDTO {
    private Long id;
    private String name;
    private Double latitude;
    private Double longitude;
    private String type;
    private String relation;
    private Double distanceMeters;
    /** Start of the period the favorite applies to, inclusive; absent when unbounded. */
    private java.time.Instant validFrom;
    /** End of the period the favorite applies to, exclusive; absent when unbounded. */
    private java.time.Instant validUntil;
    /** The history the favorite is a version of. */
    private java.util.UUID historyId;
}
