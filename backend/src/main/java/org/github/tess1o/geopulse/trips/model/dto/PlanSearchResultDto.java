package org.github.tess1o.geopulse.trips.model.dto;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

@Data
@NoArgsConstructor
@AllArgsConstructor
@Builder
public class PlanSearchResultDto {
    private String sourceType;
    private String title;
    private String subtitle;
    private Double latitude;
    private Double longitude;
    private Long favoriteId;
    private String favoriteType;
    private Long geocodingId;
    private String providerName;
    /** For a favorite: start of the period it applies to, inclusive; absent when unbounded. */
    private java.time.Instant validFrom;
    /** For a favorite: end of the period it applies to, exclusive; absent when unbounded. */
    private java.time.Instant validUntil;
    /** For a favorite: whether it applies at the searched time (ACTIVE), applied before (PAST) or applies later. */
    private String favoriteStatus;
}
