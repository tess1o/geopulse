package org.github.tess1o.geopulse.immich.client;

import com.fasterxml.jackson.databind.DeserializationFeature;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.vertx.core.Vertx;
import io.vertx.core.http.HttpServerRequest;
import io.vertx.core.json.JsonObject;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSmartSearchRequest;
import org.github.tess1o.geopulse.shared.http.OutboundUrlRejectedException;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.util.List;
import java.util.concurrent.CompletionException;
import java.util.concurrent.TimeUnit;
import java.util.function.Consumer;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

class ImmichClientContractTest {
    private final ImmichClient client = new ImmichClient();
    private Vertx vertx;

    @BeforeEach
    void setUp() {
        vertx = Vertx.vertx();
        client.vertx = vertx;
        client.objectMapper = new ObjectMapper().findAndRegisterModules()
                .disable(DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES);
        client.searchTimeoutSeconds = 1;
        client.assetTimeoutSeconds = 1;
    }

    @AfterEach
    void tearDown() throws Exception {
        vertx.close().toCompletionStage().toCompletableFuture().get(10, TimeUnit.SECONDS);
    }

    @Test
    void sendsSmartSearchFieldsAndReadsRankedPages() throws Exception {
        String url = listen(request -> request.bodyHandler(body -> {
            var json = body.toJsonObject();
            int page = json.getInteger("page", 0);
            var expected = new JsonObject().put("query", "mountains").put("takenAfter", "2025-01-01T00:00:00Z")
                    .put("takenBefore", "2025-02-01T00:00:00Z").put("type", "IMAGE")
                    .put("withExif", true).put("size", 200).put("page", page);
            if (!request.method().name().equals("POST") || !request.path().equals("/api/search/smart")
                    || !"key".equals(request.getHeader("x-api-key")) || !expected.equals(json) || page < 1 || page > 2) {
                request.response().setStatusCode(400).end();
                return;
            }
            request.response().end("""
                    {"albums":{"items":[]},"assets":{"count":1,"nextPage":%s,"items":[
                    {"id":"asset-%d","ownerId":"owner","fileCreatedAt":"2025-01-01T12:00:00Z"}]}}
                    """.formatted(page == 1 ? "\"2\"" : "null", page));
        }));

        var first = client.smartSearch(url, "key", smart(1)).join().assets();
        assertThat(first.nextPage()).isEqualTo("2");
        assertThat(first.items()).singleElement().satisfies(asset -> {
            assertThat(asset.getId()).isEqualTo("asset-1");
            assertThat(asset.getOwnerId()).isEqualTo("owner");
            assertThat(asset.getTakenAt()).isNotNull();
        });
        var second = client.smartSearch(url, "key", smart(Integer.parseInt(first.nextPage()))).join().assets();
        assertThat(second.nextPage()).isNull();
        assertThat(second.items().getFirst().getId()).isEqualTo("asset-2");
    }

    @Test
    void getsCurrentOwnerWithTheApiKey() throws Exception {
        String url = listen(request -> {
            if (request.method().name().equals("GET") && request.path().equals("/api/users/me")
                    && "key".equals(request.getHeader("x-api-key"))) {
                request.response().end("{\"id\":\"owner\",\"name\":\"GeoPulse\"}");
            } else {
                request.response().setStatusCode(400).end();
            }
        });
        assertThat(client.getCurrentUserId(url, "key").join()).isEqualTo("owner");
    }

    @ParameterizedTest
    @ValueSource(ints = {401, 403, 503})
    void retainsHttpStatusForBothEndpoints(int status) throws Exception {
        String url = listen(request -> request.response().setStatusCode(status).end("{\"message\":\"upstream error\"}"));
        for (var result : List.of(client.smartSearch(url, "key", smart(1)), client.getCurrentUserId(url, "key"))) {
            assertThatThrownBy(result::join).isInstanceOf(CompletionException.class)
                    .cause().isInstanceOfSatisfying(ImmichApiException.class,
                            error -> assertThat(error.statusCode()).isEqualTo(status));
        }
    }

    @Test
    void retainsTheMetadataUnauthorizedStatusWithoutTheUpstreamBody() throws Exception {
        String url = listen(request -> {
            if (request.path().equals("/api/search/metadata")) {
                request.response().setStatusCode(401).end("Unauthorized");
            } else {
                request.response().setStatusCode(404).end();
            }
        });
        var response = client.searchAssetsAllPages(url, "key", ImmichSearchRequest.builder().type("IMAGE").build());
        assertThatThrownBy(response::join).isInstanceOf(CompletionException.class)
                .cause().isInstanceOfSatisfying(ImmichApiException.class, error -> {
                    assertThat(error.statusCode()).isEqualTo(401);
                    assertThat(error).hasMessage("Immich API error: 401");
                });
    }

    @Test
    void rejectsAMetadataPageWithoutItemsButAcceptsAnEmptyList() throws Exception {
        String asset = "{\"id\":\"a1\",\"ownerId\":\"me\",\"type\":\"IMAGE\"}";
        String broken = listen(request -> request.bodyHandler(body -> {
            int page = body.toJsonObject().getInteger("page", 1);
            request.response().putHeader("Content-Type", "application/json").end(page == 1
                    ? "{\"assets\":{\"total\":2,\"count\":1,\"items\":[" + asset + "],\"nextPage\":2}}"
                    : "{\"assets\":{\"total\":2,\"count\":1}}");
        }));
        var request = ImmichSearchRequest.builder().type("IMAGE").page(1).build();
        assertThatThrownBy(() -> client.searchAssetsAllPages(broken, "key", request).join())
                .isInstanceOf(CompletionException.class).cause().isInstanceOf(IllegalStateException.class);

        String empty = listen(request2 -> request2.bodyHandler(body -> request2.response()
                .putHeader("Content-Type", "application/json").end("{\"assets\":{\"total\":0,\"count\":0,\"items\":[]}}")));
        var none = client.searchAssetsAllPages(empty, "key", request).join();
        assertThat(none.getAssets().getItems()).isEmpty();
        assertThat(none.isTruncated()).isFalse();
    }

    @Test
    void startsNoFurtherMetadataPageAfterTheCallersDeadline() throws Exception {
        var requests = new java.util.concurrent.atomic.AtomicInteger();
        String url = listen(request -> request.bodyHandler(body -> {
            requests.incrementAndGet();
            vertx.setTimer(300, ignored -> request.response().putHeader("Content-Type", "application/json")
                    .end("{\"assets\":{\"total\":5,\"count\":1,\"items\":[],\"nextPage\":2}}"));
        }));
        var request = ImmichSearchRequest.builder().type("IMAGE").page(1).build();
        var result = client.searchAssetsAllPages(url, "key", request, System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(100));
        assertThatThrownBy(() -> result.get(5, TimeUnit.SECONDS)).isInstanceOf(java.util.concurrent.ExecutionException.class)
                .cause().isInstanceOf(java.util.concurrent.TimeoutException.class);
        Thread.sleep(400);
        assertThat(requests).hasValue(1);
    }

    @Test
    void retainsTheStatusOfAlbumAndAssetErrorsWithoutTheUpstreamBody() throws Exception {
        String url = listen(request -> request.response().setStatusCode(403).end("Forbidden"));
        for (var result : List.of(client.listAlbums(url, "key"),
                client.getThumbnail(url, "key", "0b0e1c4e-6d3c-4a55-9c0e-1f2a3b4c5d6e"))) {
            assertThatThrownBy(result::join).isInstanceOf(CompletionException.class)
                    .cause().isInstanceOfSatisfying(ImmichApiException.class, error -> {
                        assertThat(error.statusCode()).isEqualTo(403);
                        assertThat(error).hasMessage("Immich API error: 403");
                    });
        }
    }

    @Test
    void refusesToSendSmartSearchToACloudMetadataEndpoint() {
        assertThatThrownBy(() -> client.smartSearch("http://169.254.169.254", "key", smart(1)).join())
                .isInstanceOf(CompletionException.class).cause().isInstanceOf(OutboundUrlRejectedException.class);
    }

    @Test
    void bothEndpointsTimeOutWithATransportFailure() throws Exception {
        String url = listen(request -> request.resume());
        for (var result : List.of(client.smartSearch(url, "key", smart(1)), client.getCurrentUserId(url, "key"))) {
            assertThatThrownBy(() -> result.get(5, TimeUnit.SECONDS))
                    .isInstanceOf(java.util.concurrent.ExecutionException.class)
                    .cause().isInstanceOf(java.util.concurrent.TimeoutException.class);
        }
    }

    private String listen(Consumer<HttpServerRequest> handler) throws Exception {
        var server = vertx.createHttpServer().requestHandler(handler::accept).listen(0, "127.0.0.1")
                .toCompletionStage().toCompletableFuture().get(10, TimeUnit.SECONDS);
        return "http://127.0.0.1:" + server.actualPort();
    }

    private static ImmichSmartSearchRequest smart(int page) {
        return new ImmichSmartSearchRequest("mountains", "2025-01-01T00:00:00Z", "2025-02-01T00:00:00Z",
                "IMAGE", true, 200, page);
    }
}
