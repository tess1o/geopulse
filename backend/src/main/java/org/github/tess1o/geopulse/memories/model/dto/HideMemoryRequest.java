package org.github.tess1o.geopulse.memories.model.dto;

import jakarta.validation.constraints.NotNull;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;

import java.time.LocalDate;

@Schema(description = "Hide memories: one of the hide targets of a memory card.")
public record HideMemoryRequest(
        @NotNull HiddenMemoryKind kind,
        @Schema(examples = "city:Portugal:Lisbon@2023-12-14/2023-12-17") String subjectKey,
        @Schema(examples = "Lisbon, Dec 2023") String label,
        @Schema(description = "Required for EVENT and DATES, absent otherwise.", examples = "2023-12-14")
        LocalDate dateFrom,
        @Schema(description = "Required for EVENT and DATES, absent otherwise; inclusive.", examples = "2023-12-17")
        LocalDate dateTo) {
}
