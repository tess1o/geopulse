package org.github.tess1o.geopulse.memories.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.LocalDate;
import java.util.List;

/** One memory. The backend returns facts; the client words them. */
@Schema(description = "One memory of an edition.")
@JsonInclude(JsonInclude.Include.NON_NULL)
public record MemoryCardDto(
        @Schema(description = "Stable key of the memory within the edition.") String key,
        MemoryType type,
        @Schema(description = "What the headline names.") MemorySubject subject,
        @Schema(description = "Years between the memory and this edition.", examples = "3") int yearsAgo,
        @Schema(description = "Whether the memory starts in the edition's week, rather than only continuing into it.")
        boolean startsInWeek,
        @Schema(description = "First local date where the user was.", examples = "2023-12-14") LocalDate localStart,
        @Schema(description = "Last local date (inclusive).", examples = "2023-12-17") LocalDate localEnd,
        @Schema(description = "IANA timezone of the local dates.", examples = "Europe/Lisbon") String timezone,
        @Schema(description = "Whether the profile timezone was used because the location's was unknown.")
        boolean timezoneFallback,
        @Schema(description = "What the memory is called; absent for a WEEK, which has no name.", examples = "Lisbon")
        String headline,
        @Schema(description = "The address of a geocoded place, when its name came as \"Name (address)\".",
                examples = "Rua Augusta 24") String addressLine,
        @Schema(description = "Whether the memory has enough of a story to be shown large when it comes first: a "
                + "named trip or label, a note, a first visit, a journey with a night away, a week, or a long visit.")
        boolean lead,
        MemoryFactsDto facts,
        MemoryNoteDto note,
        List<MemoryBadgeDto> badges,
        @Schema(description = "When the photos of this memory were taken; absent for a rediscovered place.")
        MemoryPhotoWindowDto photoWindow,
        MemoryActionDto action,
        @Schema(description = "What the user can hide from this card.") List<MemoryHideTargetDto> hideTargets) {

    public enum MemoryType {
        PAST_WEEK, FIRST_VISIT, ANNIVERSARY, REDISCOVER
    }

    public enum MemorySubject {
        JOURNEY, CITY_VISIT, PLACE_VISIT, LONG_TRIP, NOTE, NAMED_TRIP, LABEL, FIRST_COUNTRY, FIRST_CITY, PLACE, WEEK
    }
}
