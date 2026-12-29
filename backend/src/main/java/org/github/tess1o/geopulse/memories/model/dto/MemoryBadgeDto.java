package org.github.tess1o.geopulse.memories.model.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

@Schema(description = "Something else this memory was, such as a first recorded visit.")
public record MemoryBadgeDto(Type type, @Schema(examples = "Portugal") String name) {
    public enum Type {
        FIRST_COUNTRY, FIRST_CITY
    }
}
