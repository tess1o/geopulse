package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.constraints.*;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

/**
 * Changes a favorite from a date on: the version keeps applying before {@code effectiveFrom}, and a new version with
 * these details applies from then until the end of the version's period.
 */
@Data
@NoArgsConstructor
@AllArgsConstructor
public class SplitFavoriteDto {

    @NotNull(message = "The date the change applies from is required")
    @Schema(description = "When the new version starts to apply; must fall inside the version's period.",
            examples = "2026-11-06T00:00:00Z")
    private Instant effectiveFrom;

    @NotBlank(message = "Favorite name cannot be empty")
    @Size(max = 100, message = "Favorite name cannot exceed 100 characters")
    @Schema(examples = "Vanilla Hair & Beauty")
    private String name;

    @Size(max = 200, message = "City name cannot exceed 200 characters")
    @Schema(description = "City of the new version; the current one's when absent.")
    private String city;

    @Size(max = 100, message = "Country name cannot exceed 100 characters")
    @Schema(description = "Country of the new version; the current one's when absent.")
    private String country;

    @DecimalMin(value = "-90.0", message = "Latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "Latitude must be between -90 and 90")
    @Schema(description = "Position of a point's new version, with longitude; the current one when absent.")
    private Double latitude;

    @DecimalMin(value = "-180.0", message = "Longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "Longitude must be between -180 and 180")
    private Double longitude;

    @Schema(description = "Shape of an area's new version; the current one when absent.")
    private AreaGeometry geometry;

    @NotNull(message = "expectedRevision is required")
    @Schema(description = "Revision of the favorite's history the change is based on.")
    private Long expectedRevision;
}
