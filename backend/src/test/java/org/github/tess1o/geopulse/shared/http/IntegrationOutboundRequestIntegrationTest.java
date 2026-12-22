package org.github.tess1o.geopulse.shared.http;

import com.sun.net.httpserver.HttpServer;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.ai.client.OpenAIChatClient;
import org.github.tess1o.geopulse.ai.client.dto.ChatRequest;
import org.github.tess1o.geopulse.ai.model.UserAISettings;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.notes.client.MemosClient;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.util.List;
import java.util.Map;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * GHSA-rp3p-mr3f-4rgh for the AI and Memos integrations: cloud metadata addresses are refused before any
 * connection, Memos error bodies are not echoed, and self-hosted servers on the LAN or loopback keep working.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class IntegrationOutboundRequestIntegrationTest {

    private static final String AI = "/api/v1/integrations/ai";
    private static final String MEMOS = "/api/v1/integrations/memos";
    private static final String MARKER = "upstream-secret-marker";

    private static HttpServer upstream;

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    OpenAIChatClient openAIChatClient;

    @Inject
    MemosClient memosClient;

    private TestActor actor;

    @BeforeAll
    static void startUpstream() throws IOException {
        upstream = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
        upstream.createContext("/", exchange -> {
            try (exchange) {
                byte[] body = bodyFor(exchange.getRequestURI().getPath()).getBytes(StandardCharsets.UTF_8);
                int status = exchange.getRequestURI().getPath().endsWith("/models") ? 200 : 500;
                exchange.getResponseHeaders().add("Content-Type", "application/json");
                exchange.sendResponseHeaders(status, body.length);
                exchange.getResponseBody().write(body);
            }
        });
        upstream.start();
    }

    private static String bodyFor(String path) {
        return path.endsWith("/models")
                ? "{\"data\":[{\"id\":\"local-model\"}]}"
                : "{\"message\":\"" + MARKER + "\"}";
    }

    @AfterAll
    static void stopUpstream() {
        upstream.stop(0);
    }

    @BeforeEach
    void setUp() {
        actor = testUserFactory.createAuthenticatedUser("egress");
    }

    @ParameterizedTest
    @ValueSource(strings = {"http://169.254.169.254/v1", "http://[fd00:ec2::254]/v1", "gopher://ai.example.com/v1"})
    void savingAiSettingsWithAForbiddenAddressIsRejected(String url) {
        Response response = authenticated()
                .body(Map.of("enabled", true, "openaiApiUrl", url, "apiKeyRequired", false))
                .put(AI);

        assertThat(response.statusCode()).isEqualTo(400);
    }

    @Test
    void aiConnectionTestToCloudMetadataIsRejectedWithoutConnecting() {
        Response response = authenticated()
                .body(Map.of("openaiApiUrl", "http://169.254.169.254/v1", "isApiKeyNeeded", false))
                .post(AI + "/connection-tests");

        assertThat(response.statusCode()).isEqualTo(400);
        assertThat(response.asString()).contains("not allowed");
    }

    @Test
    void aiConnectionTestToALoopbackServerStillListsModels() {
        Response response = authenticated()
                .body(Map.of("openaiApiUrl", upstreamUrl() + "/v1", "isApiKeyNeeded", false))
                .post(AI + "/connection-tests");

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getList("$", String.class)).containsExactly("local-model");
    }

    @Test
    void savingAiSettingsWithALanServerStillWorks() {
        Response response = authenticated()
                .body(Map.of("enabled", true, "openaiApiUrl", "http://192.168.1.20:11434/v1", "apiKeyRequired", false))
                .put(AI);

        assertThat(response.statusCode()).isEqualTo(204);
    }

    @Test
    void memosConnectionTestDoesNotEchoTheUpstreamErrorBody() {
        Response response = authenticated()
                .body(Map.of("serverUrl", upstreamUrl(), "apiKey", "key"))
                .post(MEMOS + "/connection-tests");

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getBoolean("success")).isFalse();
        assertThat(response.asString()).doesNotContain(MARKER).contains("500");
    }

    @Test
    void memosConnectionTestToCloudMetadataIsRejectedWithoutConnecting() {
        Response response = authenticated()
                .body(Map.of("serverUrl", "http://169.254.169.254", "apiKey", "key"))
                .post(MEMOS + "/connection-tests");

        assertThat(response.jsonPath().getBoolean("success")).isFalse();
        assertThat(response.jsonPath().getString("details")).contains("not allowed");
    }

    @Test
    void savingMemosSettingsWithCloudMetadataIsRejected() {
        Response response = authenticated()
                .body(Map.of("serverUrl", "http://169.254.169.254", "apiKey", "key", "enabled", true))
                .put(MEMOS);

        assertThat(response.statusCode()).isEqualTo(400);
    }

    @Test
    void savingMemosSettingsWithALanServerStillWorks() {
        Response response = authenticated()
                .body(Map.of("serverUrl", "http://192.168.1.30:5230", "apiKey", "key", "enabled", true))
                .put(MEMOS);

        assertThat(response.statusCode()).isEqualTo(204);
    }

    @Test
    void savedAiSettingsWithCloudMetadataAreNotContactedByChat() {
        UserAISettings saved = UserAISettings.builder()
                .openaiApiUrl("http://169.254.169.254/v1")
                .apiKeyRequired(false)
                .build();
        ChatRequest request = new ChatRequest("model", List.of(), null, null, null, null);

        assertThatThrownBy(() -> openAIChatClient.chat(request, saved)).hasStackTraceContaining("not allowed");
    }

    @Test
    void savedMemosSettingsWithCloudMetadataAreNotContacted() {
        assertThatThrownBy(() -> memosClient.listMemosAllPages(
                "http://169.254.169.254", "key", Instant.EPOCH, Instant.now(), 10, List.of()))
                .hasStackTraceContaining("not allowed");
    }

    private static String upstreamUrl() {
        return "http://127.0.0.1:" + upstream.getAddress().getPort();
    }

    private RequestSpecification authenticated() {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + actor.accessToken());
    }
}
