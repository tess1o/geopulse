package org.github.tess1o.geopulse.streaming.edits.payload;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import lombok.Builder;

/**
 * The place of an existing stay. With {@code locationNameCustom}, the stay keeps {@code locationName} as its name while
 * still belonging to the chosen favorite or geocoded place: a name for this one visit, which a rename of the place does
 * not change.
 */
@Builder(toBuilder = true)
@JsonIgnoreProperties(ignoreUnknown = true)
public record SetPlacePayload(
        String locationName,
        Double latitude,
        Double longitude,
        Long favoriteId,
        Long geocodingId,
        Boolean locationNameCustom
) implements CorrectionPayload {
}
