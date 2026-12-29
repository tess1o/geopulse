package org.github.tess1o.geopulse.ai.model;

import com.fasterxml.jackson.annotation.JsonInclude;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Counts;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.EvidenceKind;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.SourceStatus;

import java.time.Instant;
import java.time.LocalDate;
import java.util.ArrayList;
import java.util.EnumMap;
import java.util.List;
import java.util.Map;

@JsonInclude(JsonInclude.Include.NON_NULL)
public record AITimelineSearchResult(List<Day> days, String nextCursor, SourceStatus sourceStatus,
                                     boolean approximate, boolean complete, String retryCursor, LocalDate sourceLimitDay) {
    private static final int EVIDENCE_PER_KIND = 3;
    private static final int TEXT_LIMIT = 200;

    public record Day(LocalDate date, Counts counts, List<Evidence> evidence) {
    }

    @JsonInclude(JsonInclude.Include.NON_EMPTY)
    public record Evidence(EvidenceKind kind, Object id, List<String> matched, Instant startUtc, Instant endUtc,
                           String title, String snippet, Map<String, Number> metrics) {
    }

    public static AITimelineSearchResult from(TimelineSearchResponse response) {
        return new AITimelineSearchResult(response.days().stream().map(AITimelineSearchResult::compactDay).toList(),
                response.nextCursor(), response.sourceStatus(), response.approximate(), response.complete(),
                response.retryCursor(), response.sourceLimitDay());
    }

    private static Day compactDay(TimelineSearchResponse.Day day) {
        var evidence = new ArrayList<Evidence>();
        var seen = new EnumMap<EvidenceKind, Integer>(EvidenceKind.class);
        for (var item : day.evidence()) {
            if (seen.merge(item.kind(), 1, Integer::sum) <= EVIDENCE_PER_KIND) {
                boolean photo = item.kind() == EvidenceKind.PHOTO;
                Object id = photo ? item.assetId() : item.id();
                String title = photo ? item.title() : shorten(item.title());
                evidence.add(new Evidence(item.kind(), id, item.matched(), item.startUtc(), item.endUtc(),
                        title, shorten(item.snippet()), item.metrics()));
            }
        }
        return new Day(day.date(), day.counts(), List.copyOf(evidence));
    }

    private static String shorten(String text) {
        if (text == null || text.codePointCount(0, text.length()) <= TEXT_LIMIT) {
            return text;
        }
        return text.substring(0, text.offsetByCodePoints(0, TEXT_LIMIT));
    }
}
