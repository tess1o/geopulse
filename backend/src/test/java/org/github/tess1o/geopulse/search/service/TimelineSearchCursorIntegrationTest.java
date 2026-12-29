package org.github.tess1o.geopulse.search.service;

import com.fasterxml.jackson.databind.ObjectMapper;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.search.model.TimelineSearchCursor;
import org.github.tess1o.geopulse.search.model.TimelineSearchQuery;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse.Day;
import org.github.tess1o.geopulse.search.repository.TimelineSearchRepository;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.weather.service.WeatherConfigurationService;
import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.time.Clock;
import java.time.Instant;
import java.time.LocalDate;
import java.time.ZoneOffset;
import java.util.Base64;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
class TimelineSearchCursorIntegrationTest {

    @Inject TimelineSeeder seed;
    @Inject TimelineSearchRepository repository;
    @Inject WeatherConfigurationService weatherConfiguration;
    @Inject ObjectMapper objectMapper;
    @Inject TimelineSearchPhotoService photos;

    @Test
    @Transactional
    void cursorKeepsResolvedTodayWhenTheNextPageRunsAfterMidnight() throws IOException {
        var user = seed.user("search-cursor", "Europe/Berlin");
        for (int day = 1; day <= 4; day++) {
            seed.note(user, "Note " + day, Instant.parse("2025-09-0" + day + "T12:00:00Z"), null, null);
        }
        var query = new TimelineSearchQuery(1, null, null, null, null, null, null, null, null, null, null);

        var first = searchAt("2025-09-03T21:59:00Z").search(user, new TimelineSearchRequest(query, null, 1));
        assertThat(first.days()).extracting(Day::date).containsExactly(LocalDate.parse("2025-09-03"));
        assertThat(cursor(first.nextCursor()).toDate()).isEqualTo(LocalDate.parse("2025-09-03"));

        var second = searchAt("2025-09-03T22:01:00Z").search(user, new TimelineSearchRequest(query, first.nextCursor(), 1));
        assertThat(second.days()).extracting(Day::date).containsExactly(LocalDate.parse("2025-09-02"));
        var continued = cursor(second.nextCursor());
        assertThat(continued.toDate()).isEqualTo(LocalDate.parse("2025-09-03"));
        assertThat(continued.fromDate()).isEqualTo(LocalDate.parse("2025-09-01"));
        assertThat(continued.beforeDay()).isEqualTo(LocalDate.parse("2025-09-02"));
    }

    @Test
    @Transactional
    void anotherUsersCursorIsRejectedEvenWithTheSameQueryAndTimezone() {
        var owner = seed.user("search-cursor-owner", "Europe/Berlin");
        var other = seed.user("search-cursor-other", "Europe/Berlin");
        for (var user : java.util.List.of(owner, other)) {
            seed.note(user, "One", Instant.parse("2025-09-01T12:00:00Z"), null, null);
            seed.note(user, "Two", Instant.parse("2025-09-02T12:00:00Z"), null, null);
        }
        var query = new TimelineSearchQuery(1, null, null, null, null, null, null, null, null, null, null);
        var service = searchAt("2025-09-03T12:00:00Z");
        String ownersCursor = service.search(owner, new TimelineSearchRequest(query, null, 1)).nextCursor();
        assertThat(ownersCursor).isNotBlank();

        assertThatThrownBy(() -> service.search(other, new TimelineSearchRequest(query, ownersCursor, 1)))
                .isInstanceOf(GeoPulseException.class)
                .satisfies(error -> assertThat(((GeoPulseException) error).parameters()).containsEntry("field", "cursor"));
    }

    private TimelineSearchService searchAt(String instant) {
        return new TimelineSearchService(repository, weatherConfiguration, objectMapper, photos,
                Clock.fixed(Instant.parse(instant), ZoneOffset.UTC));
    }

    private TimelineSearchCursor cursor(String encoded) throws IOException {
        return objectMapper.readValue(Base64.getUrlDecoder().decode(encoded), TimelineSearchCursor.class);
    }
}
