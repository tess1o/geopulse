package org.github.tess1o.geopulse.immich;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.CopyOnWriteArrayList;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;

/**
 * GeoPulse against the current Immich API (3.x and 4.x). The fake server here answers like Immich 4.0:
 * <ul>
 *     <li>#749: since 3.0, {@code GET /api/albums/{id}} no longer lists the album's assets, so album filters ask
 *     {@code POST /api/search/metadata} with {@code albumIds}, where an asset must be in every listed album;</li>
 *     <li>since 4.0, search responses have no {@code assets.total} and no {@code albums}, only {@code count} and the
 *     {@code nextPage} of the small pages the server answers in.</li>
 * </ul>
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
class ImmichCurrentApiIntegrationTest {

    private static final ObjectMapper JSON = new ObjectMapper();
    private static final String OWNER_ID = "11111111-1111-4111-8111-111111111111";
    private static final String ALBUM_A = "aaaaaaaa-0000-4000-8000-000000000000";
    private static final String ALBUM_B = "bbbbbbbb-0000-4000-8000-000000000000";
    private static final int PAGE_SIZE = 2;
    private static final Instant PERIOD_START = Instant.parse("2024-05-01T00:00:00Z");
    private static final Instant PERIOD_END = Instant.parse("2024-05-03T23:59:59Z");

    /** Asset ID to the albums it is in; assets in no album are only reachable without an album filter. */
    private static final Map<String, Set<String>> LIBRARY = new LinkedHashMap<>();

    static {
        LIBRARY.put("a0000001-0000-4000-8000-000000000000", Set.of(ALBUM_A));
        LIBRARY.put("a0000002-0000-4000-8000-000000000000", Set.of(ALBUM_A));
        LIBRARY.put("a0000003-0000-4000-8000-000000000000", Set.of(ALBUM_A, ALBUM_B));
        LIBRARY.put("b0000001-0000-4000-8000-000000000000", Set.of(ALBUM_B));
        LIBRARY.put("c0000001-0000-4000-8000-000000000000", Set.of());
        LIBRARY.put("c0000002-0000-4000-8000-000000000000", Set.of());
    }

    private static HttpServer immich;
    private static final List<String> searchBodies = new CopyOnWriteArrayList<>();
    private static final List<String> assetRequests = new CopyOnWriteArrayList<>();

    @Inject
    TestUserFactory testUserFactory;

    private TestActor actor;

    @BeforeAll
    static void startImmich() throws IOException {
        immich = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
        immich.createContext("/", exchange -> {
            try (exchange) {
                String body = new String(exchange.getRequestBody().readAllBytes(), StandardCharsets.UTF_8);
                handle(exchange, body);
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
        searchBodies.clear();
        assetRequests.clear();
        actor = testUserFactory.createAuthenticatedUser("immich-albums");
        Response save = authenticated()
                .body(Map.of("serverUrl", immichUrl(), "apiKey", "key", "enabled", true))
                .put("/api/v1/integrations/immich");
        assertThat(save.statusCode()).isEqualTo(204);
    }

    @Test
    void albumShareLinkShowsTheAlbumsPhotosAndOnlyThose() {
        String linkId = createPhotoShareLink(ALBUM_A);
        String guestToken = given().contentType(ContentType.JSON)
                .body(Map.of("password", ""))
                .post("/api/v1/public/share-links/" + linkId + "/access-tokens")
                .jsonPath().getString("access_token");

        Response photos = given().header("Authorization", "Bearer " + guestToken)
                .get("/api/v1/public/share-links/" + linkId + "/photos");

        assertThat(photos.statusCode()).isEqualTo(200);
        assertThat(photos.jsonPath().getList("photos.id", String.class))
                .containsExactlyInAnyOrderElementsOf(assetsInAlbum(ALBUM_A));
        assertThat(searchBodies).as("every page is asked for the album only")
                .hasSizeGreaterThan(1)
                .allSatisfy(body -> assertThat(JSON.readTree(body).path("albumIds").toString())
                        .isEqualTo("[\"" + ALBUM_A + "\"]"));

        Response albumPhoto = given().header("Authorization", "Bearer " + guestToken)
                .get("/api/v1/public/share-links/" + linkId + "/photos/" + assetsInAlbum(ALBUM_A).getFirst()
                        + "/thumbnail");
        Response otherPhoto = given().header("Authorization", "Bearer " + guestToken)
                .get("/api/v1/public/share-links/" + linkId + "/photos/c0000001-0000-4000-8000-000000000000/thumbnail");
        assertThat(albumPhoto.statusCode()).isEqualTo(200);
        // Photos a link does not share are answered like missing ones, and never fetched from Immich
        assertThat(otherPhoto.statusCode()).isEqualTo(404);
        assertThat(assetRequests).noneMatch(request -> request.contains("c0000001"));
    }

    @Test
    void connectionTestCountsPhotosWithoutTheTotalImmich4NoLongerSends() {
        Response test = authenticated()
                .body(Map.of("serverUrl", immichUrl(), "apiKey", "key"))
                .post("/api/v1/integrations/immich/connection-tests");

        assertThat(test.statusCode()).isEqualTo(200);
        assertThat(test.jsonPath().getBoolean("success")).isTrue();
        assertThat(test.jsonPath().getInt("totalAssets")).as("photos in Immich's first page").isEqualTo(PAGE_SIZE);
    }

    @Test
    void importPreviewFromTwoAlbumsUsesPhotosInEitherAlbum() {
        Response preview = authenticated()
                .queryParam("albumIds", ALBUM_A, ALBUM_B)
                .queryParam("startTime", PERIOD_START.toString())
                .queryParam("endTime", PERIOD_END.toString())
                .get("/api/v1/integrations/immich/timeline-imports/preview");

        assertThat(preview.statusCode()).isEqualTo(200);
        Set<String> eitherAlbum = new HashSet<>(assetsInAlbum(ALBUM_A));
        eitherAlbum.addAll(assetsInAlbum(ALBUM_B));
        assertThat(preview.jsonPath().getInt("photosFound")).isEqualTo(eitherAlbum.size());
        assertThat(preview.jsonPath().getList("stays.photoId", String.class)).isSubsetOf(eitherAlbum);
    }

    private String createPhotoShareLink(String albumId) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("name", "Album trip");
        body.put("expires_at", Instant.now().plusSeconds(7200).toString());
        body.put("share_type", "TIMELINE");
        body.put("start_date", PERIOD_START.toString());
        body.put("end_date", PERIOD_END.toString());
        body.put("show_current_location", false);
        body.put("show_photos", true);
        body.put("immich_album_id", albumId);
        Response link = authenticated().body(body).post("/api/v1/share-links");
        assertThat(link.statusCode()).isEqualTo(201);
        return link.jsonPath().getString("id");
    }

    private static List<String> assetsInAlbum(String albumId) {
        return LIBRARY.entrySet().stream()
                .filter(entry -> entry.getValue().contains(albumId))
                .map(Map.Entry::getKey)
                .toList();
    }

    private static void handle(HttpExchange exchange, String body) throws IOException {
        String path = exchange.getRequestURI().getRawPath();
        if (path.equals("/api/users/me")) {
            reply(exchange, 200, JSON.writeValueAsString(Map.of("id", OWNER_ID)));
        } else if (path.startsWith("/api/albums/")) {
            String albumId = path.substring("/api/albums/".length());
            // Immich 3.x album response: assetCount, but no assets
            reply(exchange, 200, JSON.writeValueAsString(Map.of(
                    "id", albumId, "albumName", "Album", "assetCount", assetsInAlbum(albumId).size())));
        } else if (path.equals("/api/search/metadata") && "POST".equals(exchange.getRequestMethod())) {
            searchBodies.add(body);
            reply(exchange, 200, JSON.writeValueAsString(search(JSON.readTree(body))));
        } else if (path.startsWith("/api/assets/")) {
            assetRequests.add(path);
            reply(exchange, 200, "fake-jpeg-bytes");
        } else {
            reply(exchange, 404, "{}");
        }
    }

    private static ObjectNode search(JsonNode request) {
        Set<String> albumIds = new HashSet<>();
        request.path("albumIds").forEach(id -> albumIds.add(id.asText()));
        List<String> matches = LIBRARY.entrySet().stream()
                .filter(entry -> entry.getValue().containsAll(albumIds))
                .map(Map.Entry::getKey)
                .toList();

        int page = request.path("page").asInt(1);
        int from = Math.min((page - 1) * PAGE_SIZE, matches.size());
        int to = Math.min(from + PAGE_SIZE, matches.size());
        List<String> pageIds = new ArrayList<>(matches.subList(from, to));

        ObjectNode response = JSON.createObjectNode();
        ObjectNode assets = response.putObject("assets");
        assets.put("count", pageIds.size());
        if (to < matches.size()) {
            assets.put("nextPage", String.valueOf(page + 1));
        } else {
            assets.putNull("nextPage");
        }
        ArrayNode items = assets.putArray("items");
        for (int i = 0; i < pageIds.size(); i++) {
            ObjectNode asset = items.addObject();
            asset.put("id", pageIds.get(i));
            asset.put("type", "IMAGE");
            asset.put("ownerId", OWNER_ID);
            asset.put("visibility", "timeline");
            asset.put("originalFileName", pageIds.get(i) + ".jpg");
            asset.put("fileCreatedAt", PERIOD_START.plusSeconds(3600L * (from + i + 1) * 5).toString());
            ObjectNode exif = asset.putObject("exifInfo");
            exif.put("latitude", 50.45 + 0.01 * (from + i));
            exif.put("longitude", 30.52 + 0.01 * (from + i));
        }
        return response;
    }

    private static void reply(HttpExchange exchange, int status, String body) throws IOException {
        byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
        exchange.getResponseHeaders().add("Content-Type", "application/json");
        exchange.sendResponseHeaders(status, bytes.length);
        exchange.getResponseBody().write(bytes);
    }

    private static String immichUrl() {
        return "http://127.0.0.1:" + immich.getAddress().getPort();
    }

    private RequestSpecification authenticated() {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + actor.accessToken());
    }
}
