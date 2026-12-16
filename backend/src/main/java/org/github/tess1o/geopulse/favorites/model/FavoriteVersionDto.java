package org.github.tess1o.geopulse.favorites.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

/** One version of a place in its history. */
public record FavoriteVersionDto(
        long id,
        @Schema(description = "POINT or AREA.")
        String type,
        String name,
        String city,
        String country,
        @Schema(description = "Start of the period, inclusive; absent when unbounded.")
        Instant validFrom,
        @Schema(description = "End of the period, exclusive; absent when unbounded.")
        Instant validUntil,
        FavoriteVersionStatus status,
        @Schema(description = "The point's position, or a point inside the area.")
        Double latitude,
        Double longitude,
        @Schema(description = "The area's shape; absent for a point.")
        AreaGeometry geometry,
        @Schema(description = "The version that ends where this one starts, if any.")
        Long predecessorId,
        @Schema(description = "The version that starts where this one ends, if any.")
        Long successorId) {
}
