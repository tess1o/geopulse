package org.github.tess1o.geopulse.auth.config;

import io.smallrye.config.PropertiesConfigSource;
import io.smallrye.config.SmallRyeConfigBuilder;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.nio.file.Path;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/** Installations from before the password registration had a name of its own must stay closed. */
@Tag("unit")
class DeprecatedSignUpVariableTest {

    @Test
    void theOldVariableStillClosesPasswordRegistration() throws Exception {
        assertThat(registration(Map.of())).isTrue();
        assertThat(registration(Map.of("GEOPULSE_AUTH_SIGN_UP_ENABLED", "false"))).isFalse();
        assertThat(registration(Map.of("GEOPULSE_AUTH_SIGN_UP_ENABLED", "false",
                "GEOPULSE_AUTH_PASSWORD_REGISTRATION_ENABLED", "true"))).as("the new name wins").isTrue();
    }

    private boolean registration(Map<String, String> environment) throws Exception {
        return new SmallRyeConfigBuilder().addDefaultInterceptors()
                .withSources(new PropertiesConfigSource(Path.of("src/main/resources/application.properties").toUri().toURL(), 100))
                .withSources(new PropertiesConfigSource(environment, "environment", 300))
                .build().getValue("geopulse.auth.password-registration.enabled", Boolean.class);
    }
}
