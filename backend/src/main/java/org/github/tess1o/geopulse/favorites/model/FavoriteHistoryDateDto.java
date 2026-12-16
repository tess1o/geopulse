package org.github.tess1o.geopulse.favorites.model;

import jakarta.validation.constraints.NotNull;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

/** The exact date an ended favorite applies again, in unoccupied time. */
@Data
@NoArgsConstructor
@AllArgsConstructor
public class FavoriteHistoryDateDto {

    @NotNull(message = "The date is required")
    @Schema(examples = "2026-11-06T00:00:00Z")
    private Instant at;

    @NotNull(message = "expectedRevision is required")
    @Schema(description = "Revision of the favorite's history the change is based on.")
    private Long expectedRevision;
}
