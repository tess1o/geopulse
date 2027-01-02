package org.github.tess1o.geopulse.streaming.model.dto;

import jakarta.validation.constraints.NotBlank;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

public record UpdatePlaceNameRequest(
        @Schema(examples = "Home", maxLength = 100) @NotBlank String name,
        @Schema(description = "Revision of the favorite's history the new name is based on. When given, the rename is "
                + "refused if the history was changed since.")
        Long expectedRevision) {

    public UpdatePlaceNameRequest(String name) {
        this(name, null);
    }
}
