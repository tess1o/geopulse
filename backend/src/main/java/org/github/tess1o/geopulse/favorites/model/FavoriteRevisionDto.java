package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.constraints.NotNull;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

/** A change of a favorite's history that needs no other input. */
@Data
@NoArgsConstructor
@AllArgsConstructor
public class FavoriteRevisionDto {

    @NotNull(message = "expectedRevision is required")
    @Schema(description = "Revision of the favorite's history the change is based on.")
    private Long expectedRevision;
}
