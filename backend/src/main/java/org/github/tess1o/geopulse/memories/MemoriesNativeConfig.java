package org.github.tess1o.geopulse.memories;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryEntity;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;
import org.github.tess1o.geopulse.memories.model.dto.HiddenMemoryDto;
import org.github.tess1o.geopulse.memories.model.dto.HideMemoryRequest;
import org.github.tess1o.geopulse.memories.model.dto.MemoryActionDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryBadgeDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryEditionDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryFactsDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryHideTargetDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryNoteDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryPhotoWindowDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryPhotosDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryVisitDto;

/** Every class of the memories package serialized to or from JSON, for the native image. */
@RegisterForReflection(targets = {
        // Entity
        HiddenMemoryEntity.class,

        // Hidden memories
        HiddenMemoryKind.class,
        HiddenMemoryDto.class,
        HideMemoryRequest.class,

        // Editions
        MemoryEditionDto.class,
        MemoryCardDto.class,
        MemoryCardDto.MemoryType.class,
        MemoryCardDto.MemorySubject.class,
        MemoryFactsDto.class,
        MemoryVisitDto.class,
        MemoryNoteDto.class,
        MemoryBadgeDto.class,
        MemoryBadgeDto.Type.class,
        MemoryPhotoWindowDto.class,
        MemoryActionDto.class,
        MemoryActionDto.Type.class,
        MemoryHideTargetDto.class,
        MemoryPhotosDto.class,
})
public class MemoriesNativeConfig {
}
