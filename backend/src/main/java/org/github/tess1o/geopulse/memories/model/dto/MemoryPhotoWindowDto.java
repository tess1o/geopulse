package org.github.tess1o.geopulse.memories.model.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

@Schema(description = "The time range to look for photos in, half-open.")
public record MemoryPhotoWindowDto(Instant start, Instant end) {
}
