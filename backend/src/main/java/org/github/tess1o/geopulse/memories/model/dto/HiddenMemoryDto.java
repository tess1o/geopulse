package org.github.tess1o.geopulse.memories.model.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;

import java.time.Instant;
import java.time.LocalDate;

@Schema(description = "A rule that hides memories.")
public record HiddenMemoryDto(
        @Schema(examples = "12") Long id,
        HiddenMemoryKind kind,
        @Schema(description = "What the rule hides, as given by a card's hide targets.",
                examples = "city:Portugal:Lisbon") String subjectKey,
        @Schema(description = "How the rule is shown in the hidden list.", examples = "Lisbon") String label,
        @Schema(description = "First local date, for EVENT and DATES rules.", examples = "2023-12-14") LocalDate dateFrom,
        @Schema(description = "Last local date (inclusive), for EVENT and DATES rules.", examples = "2023-12-17")
        LocalDate dateTo,
        Instant createdAt) {

    public static HiddenMemoryDto from(HiddenMemoryEntity entity) {
        return new HiddenMemoryDto(entity.getId(), entity.getKind(), entity.getSubjectKey(), entity.getLabel(),
                entity.getDateFrom(), entity.getDateTo(), entity.getCreatedAt());
    }
}
