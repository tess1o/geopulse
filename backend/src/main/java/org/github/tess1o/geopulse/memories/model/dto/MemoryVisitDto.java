package org.github.tess1o.geopulse.memories.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.LocalDate;

@Schema(description = "One visit that stands out in a week.")
@JsonInclude(JsonInclude.Include.NON_NULL)
public record MemoryVisitDto(
        @Schema(examples = "City Theatre") String name,
        @Schema(examples = "104") long durationMinutes,
        @Schema(description = "Local date it started on, in the profile timezone.", examples = "2023-12-16")
        LocalDate date) {
}
