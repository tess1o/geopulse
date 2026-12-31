package org.github.tess1o.geopulse.weather.client;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.Test;
import com.sun.net.httpserver.HttpServer;
import org.github.tess1o.geopulse.admin.service.SystemSettingsService;
import org.github.tess1o.geopulse.weather.service.WeatherConfigurationService;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;

import java.net.InetSocketAddress;
import java.time.Instant;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.catchThrowableOfType;

/** What a weather provider answers decides whether it is asked again soon, later or never. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class WeatherProviderErrorsIntegrationTest {

    private static final List<String> SETTINGS = List.of(WeatherConfigurationService.FORECAST_URL,
            WeatherConfigurationService.PIRATE_BASE_URL, WeatherConfigurationService.PIRATE_API_KEY);

    @Inject OpenMeteoWeatherClient openMeteo;
    @Inject PirateWeatherClient pirate;
    @Inject SystemSettingsService settings;

    private HttpServer server;
    private volatile int status;

    @BeforeEach
    void setUp() throws Exception {
        server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.createContext("/", exchange -> {
            exchange.getResponseHeaders().add("Retry-After", "7200");
            exchange.sendResponseHeaders(status, 2);
            exchange.getResponseBody().write("{}".getBytes());
            exchange.close();
        });
        server.start();
        String url = "http://127.0.0.1:" + server.getAddress().getPort();
        settings.setValue(WeatherConfigurationService.FORECAST_URL, url, null);
        settings.setValue(WeatherConfigurationService.PIRATE_BASE_URL, url, null);
        settings.setValue(WeatherConfigurationService.PIRATE_API_KEY, "key", null);
    }

    @AfterEach
    void tearDown() {
        server.stop(0);
        SETTINGS.forEach(settings::resetToDefault);
    }

    @Test
    void aUsedUpQuotaWaitsAsLongAsTheProviderSays() {
        status = 429;
        for (WeatherProviderClient client : List.of(openMeteo, pirate)) {
            WeatherProviderException error = failure(client);
            assertThat(error.getKind()).as(client.providerKey()).isEqualTo(WeatherProviderErrorKind.QUOTA_EXCEEDED);
            assertThat(error.getRetryAfter()).as(client.providerKey()).isAfter(Instant.now().plusSeconds(6000));
        }
    }

    @Test
    void aWrongKeyIsAMistakeInTheSettings() {
        status = 401;
        for (WeatherProviderClient client : List.of(openMeteo, pirate)) {
            assertThat(failure(client).getKind()).as(client.providerKey()).isEqualTo(WeatherProviderErrorKind.CONFIG_ERROR);
        }
    }

    private WeatherProviderException failure(WeatherProviderClient client) {
        return catchThrowableOfType(WeatherProviderException.class, () -> client.fetchCurrent(50.45, 30.52));
    }
}
