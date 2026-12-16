package org.github.tess1o.geopulse.favorites.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;

import java.time.Instant;
import java.util.UUID;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class FavoritePointDto {
    private long id;
    private double longitude;
    private double latitude;
    private String name;
    private UUID userId;
    private String type;
    private String city;
    private String country;
    /** Start of the period the favorite applies to, inclusive; null when unbounded. */
    private Instant validFrom;
    /** End of the period the favorite applies to, exclusive; null while it still applies. */
    private Instant validUntil;
    /** The history this favorite is a version of: the versions of one place over time. */
    private UUID historyId;
    /** Changes with every edit of the history; pass it as expectedRevision. */
    private Long historyRevision;
    /** Whether the favorite applies now, applied before or applies later. */
    private FavoriteVersionStatus status;
    /** The version of the same place that ends where this one starts, if any. */
    private Long predecessorId;
    /** The version of the same place that starts where this one ends, if any. */
    private Long successorId;
}
