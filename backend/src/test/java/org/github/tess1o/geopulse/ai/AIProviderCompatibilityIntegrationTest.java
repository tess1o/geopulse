package org.github.tess1o.geopulse.ai;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.ai.service.AIEncryptionService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.util.List;
import java.util.Map;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

/**
 * Chat against a local OpenAI-compatible server: settings saved by earlier GeoPulse versions must keep producing the
 * same provider requests, and provider rejections must reach the user as errors they can act on (#721).
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class AIProviderCompatibilityIntegrationTest {

    private static final String SETTINGS_PATH = "/api/v1/integrations/ai";
    private static final String CHAT_PATH = "/api/v1/ai/chat-completions";

    private static FakeOpenAIServer provider;

    private final ObjectMapper objectMapper = new ObjectMapper();

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    AIEncryptionService encryptionService;

    @Inject
    EntityManager em;

    private TestActor actor;

    @BeforeAll
    static void startProvider() throws IOException {
        provider = new FakeOpenAIServer();
    }

    @AfterAll
    static void stopProvider() {
        provider.close();
    }

    @BeforeEach
    void setUp() {
        provider.reset();
        actor = testUserFactory.createAuthenticatedUser("ai-provider");
    }

    @Test
    void userWithoutSavedSettingsGetsNoModel() {
        Response response = authenticated().get(SETTINGS_PATH);

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getBoolean("enabled")).isFalse();
        assertThat(response.jsonPath().getString("openaiApiUrl")).isEqualTo("https://api.openai.com/v1");
        assertThat(response.jsonPath().getString("openaiModel")).isNull();
    }

    @Test
    void savedModelFromEarlierVersionIsSentUnchanged() throws Exception {
        storeSettingsAsEarlierVersionsDid(Map.of(
                "enabled", true,
                "openaiApiUrl", provider.baseUrl(),
                "openaiModel", "gpt-4o",
                "apiKeyRequired", true), "sk-saved-key");

        assertThat(authenticated().get(SETTINGS_PATH).jsonPath().getString("openaiModel")).isEqualTo("gpt-4o");
        Response chat = chat("How far did I walk?");

        assertThat(chat.statusCode()).isEqualTo(200);
        assertThat(chat.jsonPath().getString("response")).isEqualTo(FakeOpenAIServer.FINAL_ANSWER);
        JsonNode request = onlyRequest();
        assertThat(request.path("model").asText()).isEqualTo("gpt-4o");
        assertThat(request.has("reasoning_effort")).isFalse();
        assertThat(request.path("tools").size()).isPositive();
    }

    @Test
    void savedSettingsWithoutModelStillChatWithServersThatIgnoreIt() throws Exception {
        storeSettingsAsEarlierVersionsDid(Map.of(
                "enabled", true,
                "openaiApiUrl", provider.baseUrl(),
                "apiKeyRequired", false), null);

        assertThat(authenticated().get(SETTINGS_PATH).jsonPath().getString("openaiModel")).isNull();
        Response chat = chat("How far did I walk?");

        assertThat(chat.statusCode()).isEqualTo(200);
        JsonNode request = onlyRequest();
        assertThat(request.has("model")).isFalse();
        assertThat(request.has("reasoning_effort")).isFalse();
    }

    @Test
    void savingWithoutModelIsAccepted() {
        Response save = authenticated().body(Map.of(
                "enabled", true,
                "openaiApiUrl", provider.baseUrl(),
                "apiKeyRequired", false)).put(SETTINGS_PATH);

        assertThat(save.statusCode()).isEqualTo(204);
        assertThat(authenticated().get(SETTINGS_PATH).jsonPath().getString("openaiModel")).isNull();
    }

    @Test
    void reasoningEffortIsSavedAndSentOnEveryToolRound() throws Exception {
        saveSettings("gpt-6-luna", "none");
        provider.enqueueToolCall();

        Response settings = authenticated().get(SETTINGS_PATH);
        assertThat(settings.jsonPath().getString("reasoningEffort")).isEqualTo("none");
        Response chat = chat("What is the date today?");

        assertThat(chat.statusCode()).isEqualTo(200);
        assertThat(chat.jsonPath().getString("response")).isEqualTo(FakeOpenAIServer.FINAL_ANSWER);
        List<String> bodies = provider.requestBodies();
        assertThat(bodies).hasSize(2);
        for (String body : bodies) {
            JsonNode request = objectMapper.readTree(body);
            assertThat(request.path("model").asText()).isEqualTo("gpt-6-luna");
            assertThat(request.path("reasoning_effort").asText()).isEqualTo("none");
        }
    }

    @Test
    void blankReasoningEffortIsLeftOutOfTheRequest() throws Exception {
        saveSettings("gpt-4o", " ");

        assertThat(authenticated().get(SETTINGS_PATH).jsonPath().getString("reasoningEffort")).isNull();
        assertThat(chat("Hi").statusCode()).isEqualTo(200);
        assertThat(onlyRequest().has("reasoning_effort")).isFalse();
    }

    @Test
    void retiredModelIsReportedWithItsName() {
        saveSettings("gpt-3.5-turbo", null);
        provider.enqueue(404, """
                {"error":{"message":"The model `gpt-3.5-turbo` does not exist or you do not have access to it.",
                 "type":"invalid_request_error","param":null,"code":"model_not_found"}}""");

        Response chat = chat("Hi");

        assertProblemEnvelope(chat, 400, "AI_MODEL_UNAVAILABLE");
        assertThat(chat.jsonPath().getString("parameters.model")).isEqualTo("gpt-3.5-turbo");
        assertThat(chat.jsonPath().getString("detail")).contains("gpt-3.5-turbo");
    }

    @Test
    void missingModelRejectedByProviderIsReportedAsNotSelected() throws Exception {
        storeSettingsAsEarlierVersionsDid(Map.of(
                "enabled", true,
                "openaiApiUrl", provider.baseUrl(),
                "apiKeyRequired", true), "sk-saved-key");
        provider.enqueue(400, """
                {"error":{"message":"you must provide a model parameter","type":"invalid_request_error",
                 "param":null,"code":null}}""");

        Response chat = chat("Hi");

        assertProblemEnvelope(chat, 400, "AI_MODEL_NOT_SELECTED");
    }

    @Test
    void otherRejectionsKeepTheirExistingCodes() {
        saveSettings("gpt-4o", null);

        provider.enqueue(400, "text/plain", "Bad Request");
        assertProblemEnvelope(chat("Hi"), 400, "INVALID_AI_REQUEST");

        provider.enqueue(400, """
                {"error":{"message":"Function tools are not supported with this reasoning effort.",
                 "type":"invalid_request_error","param":"reasoning_effort","code":null}}""");
        assertProblemEnvelope(chat("Hi"), 400, "INVALID_AI_REQUEST");

        provider.enqueue(401, """
                {"error":{"message":"Incorrect API key provided","type":"invalid_request_error",
                 "param":null,"code":"invalid_api_key"}}""");
        assertProblemEnvelope(chat("Hi"), 422, "AI_PROVIDER_AUTHENTICATION_FAILED");

        provider.enqueue(400, """
                {"error":{"message":"This model's maximum context length is 128000 tokens.",
                 "type":"invalid_request_error","param":"messages","code":"context_length_exceeded"}}""");
        assertProblemEnvelope(chat("Hi"), 413, "AI_CONTEXT_TOO_LARGE");

        provider.enqueue(429, """
                {"error":{"message":"Rate limit reached","type":"requests","param":null,
                 "code":"rate_limit_exceeded"}}""");
        assertProblemEnvelope(chat("Hi"), 429, "AI_RATE_LIMITED");
    }

    private void saveSettings(String model, String reasoningEffort) {
        Map<String, Object> body = new java.util.HashMap<>();
        body.put("enabled", true);
        body.put("openaiApiUrl", provider.baseUrl());
        body.put("openaiApiKey", "sk-test-key");
        body.put("apiKeyRequired", true);
        body.put("openaiModel", model);
        body.put("reasoningEffort", reasoningEffort);
        Response save = authenticated().body(body).put(SETTINGS_PATH);
        assertThat(save.statusCode()).isEqualTo(204);
    }

    /**
     * Writes the encrypted settings document the way GeoPulse stored it before #721, without going through the
     * current save path, so the test reads exactly what is already in users' databases.
     */
    private void storeSettingsAsEarlierVersionsDid(Map<String, Object> fields, String apiKey) throws Exception {
        Map<String, Object> document = new java.util.LinkedHashMap<>(fields);
        document.put("openaiApiKey", apiKey == null ? "" : encryptionService.encrypt(apiKey));
        document.put("openaiApiKeyConfigured", false);
        String encrypted = encryptionService.encrypt(objectMapper.writeValueAsString(document));
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = em.find(UserEntity.class, actor.userId());
            user.setAiSettingsEncrypted(encrypted);
            user.setAiSettingsKeyId(encryptionService.getCurrentKeyId());
        });
    }

    private Response chat(String message) {
        return authenticated().body(Map.of("message", message)).post(CHAT_PATH);
    }

    private JsonNode onlyRequest() throws Exception {
        List<String> bodies = provider.requestBodies();
        assertThat(bodies).hasSize(1);
        return objectMapper.readTree(bodies.get(0));
    }

    private RequestSpecification authenticated() {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + actor.accessToken());
    }
}
