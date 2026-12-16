package org.github.tess1o.geopulse.favorites.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.locationtech.jts.geom.Envelope;
import org.locationtech.jts.geom.prep.PreparedGeometry;
import org.locationtech.jts.geom.prep.PreparedGeometryFactory;

import java.time.Instant;
import java.util.UUID;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class FavoriteAreaDto {
    private long id;
    private String name;
    private UUID userId;
    private String type;
    private double northEastLat;
    private double northEastLon;
    private double southWestLat;
    private double southWestLon;
    private String city;
    private String country;
    private AreaGeometry geometry;
    private Double latitude;
    private Double longitude;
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

    @com.fasterxml.jackson.annotation.JsonIgnore
    @lombok.Getter(lombok.AccessLevel.NONE)
    @lombok.Setter(lombok.AccessLevel.NONE)
    @lombok.ToString.Exclude
    @lombok.EqualsAndHashCode.Exclude
    private transient PreparedGeometry preparedGeometry;

    /**
     * The polygon's envelope, kept because JTS's getEnvelopeInternal() returns a fresh copy per call.
     */
    @com.fasterxml.jackson.annotation.JsonIgnore
    @lombok.Getter(lombok.AccessLevel.NONE)
    @lombok.Setter(lombok.AccessLevel.NONE)
    @lombok.ToString.Exclude
    @lombok.EqualsAndHashCode.Exclude
    private transient Envelope bounds;

    /** Whether the area applies at {@code instant}; always when {@code instant} is null. */
    public boolean appliesAt(Instant instant) {
        return instant == null || ((validFrom == null || !instant.isBefore(validFrom))
                && (validUntil == null || instant.isBefore(validUntil)));
    }

    @com.fasterxml.jackson.annotation.JsonIgnore
    public PreparedGeometry preparedGeometry() {
        if (preparedGeometry == null) {
            preparedGeometry = PreparedGeometryFactory.prepare(
                    AreaGeometry.resolve(geometry, geometry == null ? northEastLat : null,
                            geometry == null ? northEastLon : null, geometry == null ? southWestLat : null,
                            geometry == null ? southWestLon : null));
        }
        return preparedGeometry;
    }

    /**
     * Whether (lon, lat) lies in the polygon's bounding box, edges included. A point the polygon
     * covers always does, so this is an allocation-free pre-check before {@code covers}.
     */
    public boolean boundsCover(double lon, double lat) {
        if (bounds == null) {
            bounds = preparedGeometry().getGeometry().getEnvelopeInternal();
        }
        return bounds.covers(lon, lat);
    }
}
