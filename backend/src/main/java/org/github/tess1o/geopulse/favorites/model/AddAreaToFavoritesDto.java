package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.constraints.*;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.github.tess1o.geopulse.favorites.validation.ValidAreaBounds;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

@Data
@AllArgsConstructor
@NoArgsConstructor
@ValidAreaBounds
public class AddAreaToFavoritesDto {
    
    @NotBlank(message = "Favorite name cannot be empty")
    @Size(max = 100, message = "Favorite name cannot exceed 100 characters")
    @Schema(examples = "Office campus")
    private String name;
    
    @DecimalMin(value = "-90.0", message = "North-East latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "North-East latitude must be between -90 and 90")
    @Schema(examples = "50.452")
    private Double northEastLat;
    
    @DecimalMin(value = "-180.0", message = "North-East longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "North-East longitude must be between -180 and 180")
    @Schema(examples = "30.526")
    private Double northEastLon;
    
    @DecimalMin(value = "-90.0", message = "South-West latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "South-West latitude must be between -90 and 90")
    @Schema(examples = "50.449")
    private Double southWestLat;
    
    @DecimalMin(value = "-180.0", message = "South-West longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "South-West longitude must be between -180 and 180")
    @Schema(examples = "30.521")
    private Double southWestLon;
    private AreaGeometry geometry;

    @Schema(description = "When the favorite starts to apply, inclusive. Absent for a favorite that has always applied.",
            examples = "2026-11-06T00:00:00Z")
    private Instant validFrom;

    @Schema(description = "When the favorite stops applying, exclusive. Absent for a favorite that still applies.")
    private Instant validUntil;

    public AddAreaToFavoritesDto(String name, Double north, Double east, Double south, Double west,
                                 AreaGeometry geometry) {
        this(name, north, east, south, west, geometry, null, null);
    }

    public AddAreaToFavoritesDto(String name, double north, double east, double south, double west) {
        this(name, north, east, south, west, null);
    }
}
