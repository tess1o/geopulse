package org.github.tess1o.geopulse.streaming.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.github.tess1o.geopulse.geocoding.dto.LocationTimezoneDTO;

/**
 * DTO containing comprehensive information about a specific place.
 * Includes place metadata and aggregated statistics.
 */
@Data
@NoArgsConstructor
@AllArgsConstructor
@Builder
public class PlaceDetailsDTO {
    // Place identification
    private String type;                // "favorite" or "geocoding"
    private Long id;                    // favoriteId or geocodingId
    private String locationName;        // Display name of the place
    private boolean canEdit;            // Whether the user can edit this place name

    // Location details
    private String city;                // City name (if available)
    private String country;             // Country name (if available)
    private String providerName;        // Provider name (for geocoding results)

    // Geometry (point or area)
    private PlaceGeometryDTO geometry;

    // Statistics
    private PlaceStatisticsDTO statistics;

    // Related favorite (for geocoding points with no visits due to favorite priority)
    private FavoriteRelationDTO relatedFavorite;

    /**
     * For a favorite: its history, the versions of the place over time including this one. The statistics are this
     * version's only.
     */
    @JsonInclude(JsonInclude.Include.NON_NULL)
    private org.github.tess1o.geopulse.favorites.model.FavoriteHistoryDto history;

    /** Local timezone of the place. Only set when the client requests location timezones. */
    @JsonInclude(JsonInclude.Include.NON_NULL)
    private LocationTimezoneDTO locationTimezone;
}
