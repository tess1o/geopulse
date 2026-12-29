package org.github.tess1o.geopulse.memories.model.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoDto;

import java.util.List;

@Schema(description = "A few photos of a memory, spread over its time; empty without Immich.")
public record MemoryPhotosDto(
        List<ImmichPhotoDto> photos,
        @Schema(description = "Photos found by the one search page the preview reads.", examples = "42") int found,
        @Schema(description = "Whether `found` is all the photos of that time; false when Immich has more.")
        boolean complete) {
}
