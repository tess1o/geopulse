package org.github.tess1o.geopulse.memories.model.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.time.LocalDate;
import java.util.List;

@Schema(description = "A weekly edition of memories: moments of the seven days from its Sunday in earlier years.")
public record MemoryEditionDto(
        @Schema(description = "The Sunday the edition starts on, in the profile timezone.", examples = "2026-12-13")
        LocalDate editionDate,
        @Schema(description = "Whether this is the edition of the current week.") boolean current,
        @Schema(examples = "2026-12-20") LocalDate nextEditionDate,
        @Schema(description = "First recorded date in the profile timezone; absent without any history.",
                examples = "2019-03-02") LocalDate historyStart,
        Instant generatedAt,
        @Schema(description = "How many memories of this edition the user's hide rules filtered out.") int hiddenCount,
        @Schema(description = "At most five memories, best first.") List<MemoryCardDto> cards) {
}
