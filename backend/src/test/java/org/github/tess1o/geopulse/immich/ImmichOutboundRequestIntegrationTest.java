package org.github.tess1o.geopulse.immich;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.ImmichPreferences;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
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
import java.util.List;
import java.util.Map;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.function.Consumer;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * GHSA-rp3p-mr3f-4rgh: requests GeoPulse sends to a user's Immich server must not leak the server's error bodies,
 * must not let a photo ID rewrite the upstream path, and must never reach cloud metadata addresses, while LAN,
 * Docker and loopback servers and Immich's own same-server redirects keep working.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class ImmichOutboundRequestIntegrationTest {

    private static final String BASE = "/api/v1/integrations/immich";
    private static final String PHOTO_ID = "0b3f4c1e-7a52-4c8e-9a3b-2f1d6e8c9a10";
    private static final String MARKER = "upstream-secret-marker";
    private static final byte[] PHOTO_BYTES = "fake-jpeg-bytes".getBytes(StandardCharsets.UTF_8);

    private static HttpServer immich;
    private static final List<String> requests = new CopyOnWriteArrayList<>();
    private static volatile Consumer<HttpExchange> handler;

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    UserRepository userRepository;

    @Inject
    ImmichClient immichClient;

    private TestActor actor;

    @BeforeAll
    static void startImmich() throws IOException {
        immich = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
        immich.createContext("/", exchange -> {
            try (exchange) {
                requests.add(exchange.getRequestMethod() + " " + exchange.getRequestURI().getRawPath()
                        + (exchange.getRequestURI().getRawQuery() == null ? "" : "?" + exchange.getRequestURI().getRawQuery()));
                exchange.getRequestBody().readAllBytes();
                handler.accept(exchange);
            }
        });
        immich.start();
    }

    @AfterAll
    static void stopImmich() {
        immich.stop(0);
    }

    @BeforeEach
    void setUp() {
        requests.clear();
        handler = exchange -> reply(exchange, 200, "image/jpeg", PHOTO_BYTES);
        actor = testUserFactory.createAuthenticatedUser("immich-egress");
    }

    @Test
    void connectionTestDoesNotEchoTheUpstreamErrorBody() {
        handler = exchange -> reply(exchange, 418, "text/plain", ("teapot " + MARKER).getBytes(StandardCharsets.UTF_8));

        Response response = connectionTest(immichUrl());

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getBoolean("success")).isFalse();
        assertThat(response.asString()).doesNotContain(MARKER).contains("418");
    }

    @Test
    void connectionTestStillReportsAnInvalidApiKey() {
        handler = exchange -> reply(exchange, 401, "application/json", "{\"message\":\"Invalid API key\"}".getBytes());

        Response response = connectionTest(immichUrl());

        assertThat(response.jsonPath().getString("status")).isEqualTo("AUTHENTICATION_FAILED");
    }

    @ParameterizedTest
    @ValueSource(strings = {"..%2F..%2Fv1%2Fmodels", "x%3Fsize%3Dpreview%26leak%3D1", "normal-asset-id"})
    void photoIdThatIsNotAnImmichIdIsRejectedBeforeAnyUpstreamRequest(String photoId) {
        saveImmichConfig(immichUrl());

        Response response = authenticated().accept("image/jpeg")
                .urlEncodingEnabled(false)
                .get(BASE + "/photos/" + photoId + "/thumbnail");

        assertThat(response.statusCode()).isEqualTo(404);
        assertThat(requests).isEmpty();
    }

    @Test
    void albumIdThatIsNotAnImmichIdIsRejectedBeforeAnyUpstreamRequest() {
        ImmichSearchRequest search = ImmichSearchRequest.builder().albumIds(List.of("../users/me")).build();
        assertThatThrownBy(() -> immichClient.searchAssets(immichUrl(), "key", search).join())
                .hasMessageContaining("Invalid Immich album ID");
        assertThat(requests).isEmpty();
    }

    @Test
    void validPhotoIdIsStillProxied() {
        saveImmichConfig(immichUrl());

        Response response = authenticated().accept("image/jpeg").get(BASE + "/photos/" + PHOTO_ID + "/preview");

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.asByteArray()).isEqualTo(PHOTO_BYTES);
        assertThat(requests).containsExactly("GET /api/assets/" + PHOTO_ID + "/thumbnail?size=preview");
    }

    @Test
    void sameServerRedirectIsStillFollowed() {
        saveImmichConfig(immichUrl());
        handler = exchange -> {
            if (exchange.getRequestURI().getRawQuery().contains("size=thumbnail")) {
                exchange.getResponseHeaders().add("Location", "/api/assets/" + PHOTO_ID + "/thumbnail?size=preview");
                reply(exchange, 302, "text/plain", new byte[0]);
            } else {
                reply(exchange, 200, "image/jpeg", PHOTO_BYTES);
            }
        };

        Response response = authenticated().accept("image/jpeg").get(BASE + "/photos/" + PHOTO_ID + "/thumbnail");

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.asByteArray()).isEqualTo(PHOTO_BYTES);
        assertThat(requests).hasSize(2);
    }

    @Test
    void redirectToCloudMetadataIsNotFollowed() {
        handler = exchange -> {
            exchange.getResponseHeaders().add("Location", "http://169.254.169.254/latest/meta-data/");
            reply(exchange, 303, "text/plain", new byte[0]);
        };

        Response response = connectionTest(immichUrl());

        assertThat(response.jsonPath().getBoolean("success")).isFalse();
        assertThat(response.jsonPath().getString("details")).contains("not allowed");
    }

    @ParameterizedTest
    @ValueSource(strings = {
            "http://169.254.169.254",
            "http://169.254.170.2:80",
            "http://[fd00:ec2::254]",
            "http://[::ffff:169.254.169.254]",
            "http://100.100.100.200",
            "ftp://immich.example.com",
            "immich.example.com:2283"})
    void savingAForbiddenServerAddressIsRejected(String serverUrl) {
        Response response = authenticated()
                .body(Map.of("serverUrl", serverUrl, "apiKey", "key", "enabled", true))
                .put(BASE);

        assertThat(response.statusCode()).isEqualTo(400);
    }

    @Test
    void connectionTestToCloudMetadataIsRejectedWithoutConnecting() {
        Response response = connectionTest("http://169.254.169.254");

        assertThat(response.jsonPath().getBoolean("success")).isFalse();
        assertThat(response.jsonPath().getString("details")).contains("not allowed");
    }

    @Test
    void savedCloudMetadataAddressFromAnEarlierVersionIsNotContacted() {
        storeImmichConfigDirectly("http://169.254.169.254");
        String savedUrl = QuarkusTransaction.requiringNew().call(
                () -> userRepository.findById(actor.userId()).getImmichPreferences().getServerUrl());

        assertThatThrownBy(() -> immichClient.getThumbnail(savedUrl, "key", PHOTO_ID).join())
                .hasMessageContaining("not allowed");
        assertThatThrownBy(() -> immichClient.listAlbums(savedUrl, "key").join())
                .hasMessageContaining("not allowed");
    }

    @ParameterizedTest
    @ValueSource(strings = {
            "http://192.168.1.10:2283",
            "http://10.0.0.5:2283",
            "http://immich:2283",
            "http://localhost:2283",
            "http://127.0.0.1:2283",
            "http://100.64.12.7:2283",
            "https://user:secret@immich.example.com/",
            "http://[fd12:3456::10]:2283"})
    void savingLanDockerLoopbackAndTailscaleAddressesStillWorks(String serverUrl) {
        Response response = authenticated()
                .body(Map.of("serverUrl", serverUrl, "apiKey", "key", "enabled", true))
                .put(BASE);

        assertThat(response.statusCode()).isEqualTo(204);
    }

    private Response connectionTest(String serverUrl) {
        return authenticated()
                .body(Map.of("serverUrl", serverUrl, "apiKey", "key"))
                .post(BASE + "/connection-tests");
    }

    private void saveImmichConfig(String serverUrl) {
        Response save = authenticated()
                .body(Map.of("serverUrl", serverUrl, "apiKey", "key", "enabled", true))
                .put(BASE);
        assertThat(save.statusCode()).isEqualTo(204);
    }

    private void storeImmichConfigDirectly(String serverUrl) {
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = userRepository.findById(actor.userId());
            user.setImmichPreferences(ImmichPreferences.builder()
                    .serverUrl(serverUrl)
                    .apiKey("key")
                    .enabled(true)
                    .build());
        });
    }

    private static String immichUrl() {
        return "http://127.0.0.1:" + immich.getAddress().getPort();
    }

    private static void reply(HttpExchange exchange, int status, String contentType, byte[] body) {
        try {
            exchange.getResponseHeaders().add("Content-Type", contentType);
            exchange.sendResponseHeaders(status, body.length == 0 ? -1 : body.length);
            exchange.getResponseBody().write(body);
        } catch (IOException e) {
            throw new RuntimeException(e);
        }
    }

    private RequestSpecification authenticated() {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + actor.accessToken());
    }
}
