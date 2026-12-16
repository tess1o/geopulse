package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.constraints.*;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

@Data
@AllArgsConstructor
@NoArgsConstructor
public class AddPointToFavoritesDto {
    
    @NotBlank(message = "Favorite name cannot be empty")
    @Size(max = 100, message = "Favorite name cannot exceed 100 characters")
    @Schema(examples = "Home")
    private String name;
    
    @DecimalMin(value = "-90.0", message = "Latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "Latitude must be between -90 and 90")
    @Schema(examples = "50.4501")
    private double lat;
    
    @DecimalMin(value = "-180.0", message = "Longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "Longitude must be between -180 and 180")
    @Schema(examples = "30.5234")
    private double lon;

    @Schema(description = "When the favorite starts to apply, inclusive. Absent for a favorite that has always applied.",
            examples = "2026-11-06T00:00:00Z")
    private Instant validFrom;

    @Schema(description = "When the favorite stops applying, exclusive. Absent for a favorite that still applies.")
    private Instant validUntil;

    public AddPointToFavoritesDto(String name, double lat, double lon) {
        this(name, lat, lon, null, null);
    }
}
