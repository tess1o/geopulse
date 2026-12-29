package org.github.tess1o.geopulse.memories.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

@Schema(description = "A note written during the memory.")
@JsonInclude(JsonInclude.Include.NON_NULL)
public record MemoryNoteDto(@Schema(examples = "55") long id, String title,
                            @Schema(examples = "best pastel de nata") String snippet) {
}
