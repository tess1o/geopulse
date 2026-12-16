package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.constraints.*;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

/**
 * Changes one version of a favorite: its name, city and country, the position of a point or the shape of an area. The
 * period the version applies to is never changed here (see {@link FavoritePeriodDto}).
 */
@NoArgsConstructor
@Data
public class EditFavoriteDto {

    @NotBlank(message = "Favorite name cannot be empty")
    @Size(max = 100, message = "Favorite name cannot exceed 100 characters")
    @Schema(examples = "Home")
    private String name;

    @Size(max = 200, message = "City name cannot exceed 200 characters")
    @Schema(examples = "Kyiv")
    private String city;

    @Size(max = 100, message = "Country name cannot exceed 100 characters")
    @Schema(examples = "Ukraine")
    private String country;

    // Optional bounds for area favorites
    @DecimalMin(value = "-90.0", message = "Latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "Latitude must be between -90 and 90")
    @Schema(examples = "50.452")
    private Double northEastLat;

    @DecimalMin(value = "-180.0", message = "Longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "Longitude must be between -180 and 180")
    @Schema(examples = "30.526")
    private Double northEastLon;

    @DecimalMin(value = "-90.0", message = "Latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "Latitude must be between -90 and 90")
    @Schema(examples = "50.449")
    private Double southWestLat;

    @DecimalMin(value = "-180.0", message = "Longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "Longitude must be between -180 and 180")
    @Schema(examples = "30.521")
    private Double southWestLon;
    private AreaGeometry geometry;

    @DecimalMin(value = "-90.0", message = "Latitude must be between -90 and 90")
    @DecimalMax(value = "90.0", message = "Latitude must be between -90 and 90")
    @Schema(description = "New position of a point favorite, with longitude; absent to keep it.", examples = "50.4501")
    private Double latitude;

    @DecimalMin(value = "-180.0", message = "Longitude must be between -180 and 180")
    @DecimalMax(value = "180.0", message = "Longitude must be between -180 and 180")
    @Schema(description = "New position of a point favorite, with latitude; absent to keep it.", examples = "30.5234")
    private Double longitude;

    @Schema(description = "Revision of the favorite's history the change is based on. When given, the change is refused "
            + "if the history was changed since.")
    private Long expectedRevision;

    public EditFavoriteDto(String name, String city, String country, Double north, Double east, Double south, Double west) {
        this(name, city, country, north, east, south, west, null);
    }

    public EditFavoriteDto(String name, String city, String country, Double north, Double east, Double south, Double west,
                           AreaGeometry geometry) {
        this.name = name;
        this.city = city;
        this.country = country;
        this.northEastLat = north;
        this.northEastLon = east;
        this.southWestLat = south;
        this.southWestLon = west;
        this.geometry = geometry;
    }
}
