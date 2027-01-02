package org.github.tess1o.geopulse.geocoding.dto;

import com.fasterxml.jackson.annotation.JsonIgnore;
import jakarta.validation.constraints.*;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;

import java.util.List;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

@AllArgsConstructor
@NoArgsConstructor
@Data
public class BulkUpdateGeocodingDto {

    @NotNull(message = "Geocoding IDs cannot be null")
    @NotEmpty(message = "Geocoding IDs cannot be empty")
    @Schema(examples = "[301, 302]")
    private List<Long> geocodingIds;

    @Schema(examples = "true")
    private Boolean updateCity;

    @Size(max = 200, message = "City must be less than 200 characters")
    @Schema(examples = "Kyiv")
    private String city;

    @Schema(examples = "false")
    private Boolean updateCountry;

    @Size(max = 100, message = "Country must be less than 100 characters")
    @Schema(examples = "Ukraine")
    private String country;

    /**
     * Validates that if a field is marked for update, it must have a non-blank value.
     */
    @JsonIgnore
    @AssertTrue(message = "City value is required when updateCity is true")
    public boolean isCityValid() {
        if (Boolean.TRUE.equals(updateCity)) {
            return city != null && !city.trim().isEmpty();
        }
        return true;
    }

    @JsonIgnore
    @AssertTrue(message = "Country value is required when updateCountry is true")
    public boolean isCountryValid() {
        if (Boolean.TRUE.equals(updateCountry)) {
            return country != null && !country.trim().isEmpty();
        }
        return true;
    }

    @JsonIgnore
    @AssertTrue(message = "At least one field must be selected for update")
    public boolean isAtLeastOneFieldSelected() {
        return Boolean.TRUE.equals(updateCity) || Boolean.TRUE.equals(updateCountry);
    }
}
