package org.github.tess1o.geopulse.gps.integrations.overland.model;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import static org.assertj.core.api.Assertions.assertThat;

@Tag("unit")
class PropertiesTest {

    /** Phones report the altitude with a fraction, which an {@code int} would cut off without an error. */
    @Test
    void theAltitudeKeepsItsFraction() throws Exception {
        Properties properties = new ObjectMapper().readValue("{\"altitude\": 120.5}", Properties.class);

        assertThat(((Number) properties.getAltitude()).doubleValue()).isEqualTo(120.5);
    }
}
