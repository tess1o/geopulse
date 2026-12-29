package org.github.tess1o.geopulse.memories.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;

import java.time.LocalDate;

@Schema(description = "One choice of a card's Hide menu, ready to send to POST /api/v1/memories/hidden.")
@JsonInclude(JsonInclude.Include.NON_NULL)
public record MemoryHideTargetDto(HiddenMemoryKind kind,
                                  @Schema(examples = "city:Portugal:Lisbon") String subjectKey,
                                  @Schema(examples = "Lisbon") String label,
                                  LocalDate dateFrom,
                                  LocalDate dateTo) {
}
