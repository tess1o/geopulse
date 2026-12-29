package org.github.tess1o.geopulse.memories.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.time.LocalDate;

@Schema(description = "Where the card's main button leads.")
@JsonInclude(JsonInclude.Include.NON_NULL)
public record MemoryActionDto(
        Type type,
        @Schema(description = "TIMELINE: first date in the profile timezone.", examples = "2023-12-14") LocalDate start,
        @Schema(description = "TIMELINE: last date in the profile timezone (inclusive).", examples = "2023-12-17")
        LocalDate end,
        @Schema(description = "TIMELINE: the start of a stay to focus.") Instant focusTime,
        @Schema(description = "TRIP: the named trip.") Long tripId,
        @Schema(description = "PLACE: favorite or geocoding.", examples = "favorite") String placeType,
        @Schema(description = "PLACE: the place id.") Long placeId) {

    public enum Type {
        TIMELINE, TRIP, PLACE
    }

    public static MemoryActionDto timeline(LocalDate start, LocalDate end, Instant focusTime) {
        return new MemoryActionDto(Type.TIMELINE, start, end, focusTime, null, null, null);
    }

    public static MemoryActionDto trip(long tripId) {
        return new MemoryActionDto(Type.TRIP, null, null, null, tripId, null, null);
    }

    public static MemoryActionDto place(String placeType, long placeId) {
        return new MemoryActionDto(Type.PLACE, null, null, null, null, placeType, placeId);
    }
}
