package org.github.tess1o.geopulse.memories.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.LocalDate;

@Schema(description = "Facts of a memory; only those that apply are present.")
@JsonInclude(JsonInclude.Include.NON_NULL)
public record MemoryFactsDto(
        @Schema(description = "Nights away.", examples = "4") Integer nights,
        @Schema(description = "Whether the journey may have lasted longer than the nights counted.") Boolean nightsAtLeast,
        @Schema(description = "Distance of all recorded trips of the memory.", examples = "212") Integer distanceKm,
        @Schema(description = "Straight-line distance from the home at the time; of a WEEK, the farthest.", examples = "1650")
        Integer distanceFromHomeKm,
        @Schema(description = "A few named places of the memory, by time spent there.") java.util.List<String> places,
        @Schema(description = "The movement type that covered most of the distance.", examples = "TRAIN") String movementType,
        @Schema(description = "Time spent there.", examples = "180") Long durationMinutes,
        @Schema(description = "Local dates with a visit.", examples = "23") Integer visitDays,
        @Schema(examples = "2021-04-03") LocalDate firstVisit,
        @Schema(examples = "2025-03-15") LocalDate lastVisit,
        @Schema(examples = "Lisbon") String city,
        @Schema(examples = "Portugal") String country,
        @Schema(description = "WEEK: how many places other than home were visited.", examples = "9") Integer placeCount,
        @Schema(description = "WEEK: the longest visit to a place that is not routine.") MemoryVisitDto longestVisit) {
}
