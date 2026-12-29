package org.github.tess1o.geopulse.search.model;

import com.fasterxml.jackson.annotation.JsonInclude;

import java.time.Instant;
import java.time.LocalDate;
import java.util.List;
import java.util.Map;

@JsonInclude(JsonInclude.Include.NON_NULL)
public record TimelineSearchResponse(TimelineSearchQuery query, String timezone, List<Day> days,
                                     String nextCursor, SourceStatus sourceStatus, boolean complete,
                                     boolean approximate, String retryCursor, LocalDate sourceLimitDay) {

    public record Day(LocalDate date, Instant startUtc, Instant endUtc, Counts counts,
                      List<Evidence> evidence, Map<EvidenceKind, Boolean> hasMore) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Counts(long stays, long trips, long notes, Integer photos) {
    }

    @JsonInclude(JsonInclude.Include.NON_NULL)
    public record Evidence(EvidenceKind kind, Long id, String assetId, List<String> matched, Instant startUtc, Instant endUtc,
                           String title, String snippet, Double latitude, Double longitude,
                           Map<String, Number> metrics) {
    }

    public enum EvidenceKind {
        STAY, TRIP, NOTE, LABEL, WEATHER, PHOTO
    }

    public record SourceStatus(WeatherStatus weather, PhotoStatus photos) {
    }

    public enum WeatherStatus {
        OK, DISABLED
    }

    public enum PhotoStatus {
        OK, NOT_CONFIGURED, UNAVAILABLE, AUTH_FAILED, SMART_SEARCH_UNAVAILABLE, SOURCE_LIMIT
    }
}
