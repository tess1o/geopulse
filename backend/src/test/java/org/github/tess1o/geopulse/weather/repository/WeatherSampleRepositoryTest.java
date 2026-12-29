package org.github.tess1o.geopulse.weather.repository;

import org.github.tess1o.geopulse.weather.dto.WeatherSampleDTO;
import org.github.tess1o.geopulse.weather.model.WeatherSampleEntity;
import org.github.tess1o.geopulse.weather.model.WeatherTargetSource;
import org.github.tess1o.geopulse.weather.service.WeatherMapper;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.Instant;

import static org.assertj.core.api.Assertions.assertThat;

@Tag("unit")
class WeatherSampleRepositoryTest {

    @Test
    void toDtoUsesRequestedCoordinatesInsteadOfDeduplicationBuckets() {
        WeatherSampleEntity sample = WeatherSampleEntity.builder()
                .provider("OPEN_METEO")
                .source(WeatherTargetSource.HISTORICAL_BACKFILL)
                .requestedLatitude(51.50821)
                .requestedLongitude(-0.12369)
                .latitudeBucket(51.51)
                .longitudeBucket(-0.12)
                .observedAt(Instant.parse("2026-07-23T18:00:00Z"))
                .fetchedAt(Instant.parse("2026-07-23T21:10:45Z"))
                .build();

        WeatherSampleDTO dto = new WeatherMapper().toDto(sample);

        assertThat(dto.getLatitude()).isEqualTo(51.50821);
        assertThat(dto.getLongitude()).isEqualTo(-0.12369);
    }
}
