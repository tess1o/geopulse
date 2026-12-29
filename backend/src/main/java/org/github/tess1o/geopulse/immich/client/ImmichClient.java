package org.github.tess1o.geopulse.immich.client;

import com.fasterxml.jackson.databind.ObjectMapper;
import io.vertx.core.Future;
import io.vertx.core.Vertx;
import io.vertx.core.buffer.Buffer;
import io.vertx.core.http.HttpClient;
import io.vertx.core.http.HttpClientResponse;
import io.vertx.core.http.HttpMethod;
import io.vertx.core.http.RequestOptions;
import io.vertx.ext.web.client.HttpRequest;
import io.vertx.ext.web.client.HttpResponse;
import io.vertx.ext.web.client.WebClient;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.immich.model.ImmichAlbum;
import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSearchResponse;
import org.github.tess1o.geopulse.immich.model.ImmichSmartSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSmartSearchResponse;
import org.github.tess1o.geopulse.immich.model.ImmichUser;
import org.github.tess1o.geopulse.shared.http.OutboundUrlPolicy;

import java.net.URI;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeoutException;
import java.util.function.Function;
import java.util.regex.Pattern;

@ApplicationScoped
@Slf4j
public class ImmichClient {
    private static final int DEFAULT_PAGE_SIZE = 500;
    private static final int MAX_PAGES = 1000;
    private static final Pattern IMMICH_ID =
            Pattern.compile("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}");

    @Inject
    Vertx vertx;

    @Inject
    ObjectMapper objectMapper;

    @ConfigProperty(name = "immich.photos.search-timeout-seconds", defaultValue = "15")
    int searchTimeoutSeconds;

    @ConfigProperty(name = "immich.assets.timeout-seconds", defaultValue = "30")
    int assetTimeoutSeconds;

    public CompletableFuture<ImmichSearchResponse> searchAssetsAllPages(String baseUrl, String apiKey, ImmichSearchRequest request) {
        return searchAssetsAllPages(baseUrl, apiKey, request, Long.MAX_VALUE);
    }

    /**
     * Like {@link #searchAssetsAllPages(String, String, ImmichSearchRequest)}, but starts no further page once
     * {@link System#nanoTime()} passes deadlineNanos and then fails with a {@link TimeoutException}, so a caller with a
     * time budget does not leave a long page chain running for an answer it no longer waits for.
     */
    public CompletableFuture<ImmichSearchResponse> searchAssetsAllPages(String baseUrl, String apiKey, ImmichSearchRequest request,
                                                                        long deadlineNanos) {
        return searchAssets(baseUrl, apiKey, request)
                .thenCompose(firstPage -> {
                    List<ImmichAsset> allItems = new ArrayList<>(safeItems(firstPage));
                    return fetchRemainingPages(baseUrl, apiKey, request, firstPage, allItems, 0, deadlineNanos)
                            .thenApply(complete -> buildMergedResponse(firstPage, allItems, !complete));
                });
    }

    public CompletableFuture<ImmichSearchResponse> searchAssets(String baseUrl, String apiKey, ImmichSearchRequest request) {
        if (request.getAlbumIds() != null && !request.getAlbumIds().stream().allMatch(ImmichClient::isImmichId)) {
            return CompletableFuture.failedFuture(new IllegalArgumentException("Invalid Immich album ID"));
        }
        Buffer body;
        try {
            body = Buffer.buffer(objectMapper.writeValueAsString(request));
        } catch (Exception e) {
            return CompletableFuture.failedFuture(e);
        }

        return send(HttpMethod.POST, baseUrl, apiKey, "/api/search/metadata", Math.max(searchTimeoutSeconds, 1) * 1000L, body)
                .thenApply(response -> {
                    ImmichSearchResponse result = read(response, "Failed to parse Immich response",
                            json -> objectMapper.readValue(json, ImmichSearchResponse.class));
                    // A page without an items list is a broken reply, not "no photos": callers would
                    // otherwise skip days and cache the absence. An empty list is a real answer.
                    if (result == null || result.getAssets() == null || result.getAssets().getItems() == null) {
                        throw new IllegalStateException("Immich metadata search response has no assets");
                    }
                    return result;
                })
                .whenComplete((ignored, throwable) -> {
                    if (throwable != null) {
                        log.error("Failed to search assets from Immich server {}: {}", baseUrl, throwable.getMessage());
                    }
                });
    }

    public CompletableFuture<ImmichSmartSearchResponse> smartSearch(String baseUrl, String apiKey,
                                                                  ImmichSmartSearchRequest request) {
        Buffer body;
        try {
            body = Buffer.buffer(objectMapper.writeValueAsString(request));
        } catch (Exception e) {
            return CompletableFuture.failedFuture(e);
        }

        return send(HttpMethod.POST, baseUrl, apiKey, "/api/search/smart", Math.max(searchTimeoutSeconds, 1) * 1000L, body)
                .thenApply(response -> {
                    ImmichSmartSearchResponse result = read(response, "Failed to parse Immich smart search response",
                            json -> objectMapper.readValue(json, ImmichSmartSearchResponse.class));
                    if (result == null || result.assets() == null || result.assets().items() == null) {
                        throw new IllegalStateException("Immich smart search response has no assets");
                    }
                    return result;
                });
    }

    /** Completes with false when the page limit stopped the fetch before the last page. */
    private CompletableFuture<Boolean> fetchRemainingPages(
            String baseUrl,
            String apiKey,
            ImmichSearchRequest originalRequest,
            ImmichSearchResponse currentResponse,
            List<ImmichAsset> allItems,
            int depth,
            long deadlineNanos
    ) {
        if (depth >= MAX_PAGES) {
            log.warn("Reached max Immich pagination depth ({})", MAX_PAGES);
            return CompletableFuture.completedFuture(resolveNextPage(currentResponse, originalRequest, allItems.size()) == null);
        }

        Integer nextPage = resolveNextPage(currentResponse, originalRequest, allItems.size());
        if (nextPage == null) {
            return CompletableFuture.completedFuture(true);
        }
        if (deadlineNanos != Long.MAX_VALUE && System.nanoTime() - deadlineNanos >= 0) {
            return CompletableFuture.failedFuture(new TimeoutException("Immich search deadline passed before page " + nextPage));
        }

        ImmichSearchRequest nextRequest = copyRequestForNextPage(originalRequest, nextPage, resolvePageSize(currentResponse, originalRequest));
        return searchAssets(baseUrl, apiKey, nextRequest)
                .thenCompose(nextResponse -> {
                    List<ImmichAsset> nextItems = safeItems(nextResponse);
                    if (nextItems.isEmpty()) {
                        return CompletableFuture.completedFuture(true);
                    }
                    allItems.addAll(nextItems);
                    return fetchRemainingPages(baseUrl, apiKey, originalRequest, nextResponse, allItems, depth + 1, deadlineNanos);
                });
    }

    private ImmichSearchResponse buildMergedResponse(
            ImmichSearchResponse firstPage,
            List<ImmichAsset> allItems,
            boolean truncated
    ) {
        ImmichSearchResponse merged = new ImmichSearchResponse();
        ImmichSearchResponse.ImmichSearchAssets mergedAssets = new ImmichSearchResponse.ImmichSearchAssets();

        ImmichSearchResponse.ImmichSearchAssets firstAssets = firstPage != null ? firstPage.getAssets() : null;
        int total = firstAssets != null && firstAssets.getTotal() != null
                ? firstAssets.getTotal()
                : allItems.size();

        mergedAssets.setTotal(total);
        mergedAssets.setCount(allItems.size());
        mergedAssets.setItems(allItems);
        merged.setAssets(mergedAssets);
        merged.setTruncated(truncated);
        return merged;
    }

    private List<ImmichAsset> safeItems(ImmichSearchResponse response) {
        if (response == null || response.getAssets() == null || response.getAssets().getItems() == null) {
            return List.of();
        }
        return response.getAssets().getItems();
    }

    private Integer resolveNextPage(
            ImmichSearchResponse response,
            ImmichSearchRequest originalRequest,
            int fetchedCount
    ) {
        if (response == null || response.getAssets() == null) {
            return null;
        }

        ImmichSearchResponse.ImmichSearchAssets assets = response.getAssets();
        if (assets.getNextPage() != null) {
            return assets.getNextPage();
        }

        Integer total = assets.getTotal();
        if (total == null || fetchedCount >= total) {
            return null;
        }

        int currentPage = assets.getPage() != null
                ? assets.getPage()
                : (originalRequest.getPage() != null ? originalRequest.getPage() : 1);

        return currentPage + 1;
    }

    private int resolvePageSize(ImmichSearchResponse response, ImmichSearchRequest originalRequest) {
        if (originalRequest.getSize() != null && originalRequest.getSize() > 0) {
            return originalRequest.getSize();
        }
        if (response != null
                && response.getAssets() != null
                && response.getAssets().getCount() != null
                && response.getAssets().getCount() > 0) {
            return response.getAssets().getCount();
        }
        return DEFAULT_PAGE_SIZE;
    }

    private ImmichSearchRequest copyRequestForNextPage(ImmichSearchRequest request, int nextPage, int pageSize) {
        return request.toBuilder().page(nextPage).size(pageSize).build();
    }

    public CompletableFuture<List<ImmichAlbum>> listAlbums(String baseUrl, String apiKey) {
        return send(HttpMethod.GET, baseUrl, apiKey, "/api/albums", 0, null)
                .thenApply(response -> read(response, "Failed to parse Immich albums response",
                        json -> objectMapper.readValue(json,
                                objectMapper.getTypeFactory().constructCollectionType(List.class, ImmichAlbum.class))));
    }

    /** The ID of the Immich user the API key belongs to. */
    public CompletableFuture<String> getCurrentUserId(String baseUrl, String apiKey) {
        return send(HttpMethod.GET, baseUrl, apiKey, "/api/users/me", Math.max(searchTimeoutSeconds, 1) * 1000L, null)
                .thenApply(response -> {
                    ImmichUser user = read(response, "Failed to parse Immich user response",
                            json -> objectMapper.readValue(json, ImmichUser.class));
                    if (user.getId() == null || user.getId().isBlank()) {
                        throw new IllegalStateException("Immich user response has no id");
                    }
                    return user.getId();
                });
    }

    public CompletableFuture<byte[]> getThumbnail(String baseUrl, String apiKey, String assetId) {
        return getAssetBytes(baseUrl, apiKey, assetId, "/thumbnail?size=thumbnail");
    }

    public CompletableFuture<byte[]> getPreview(String baseUrl, String apiKey, String assetId) {
        return getAssetBytes(baseUrl, apiKey, assetId, "/thumbnail?size=preview");
    }

    public CompletableFuture<byte[]> getOriginal(String baseUrl, String apiKey, String assetId) {
        return getAssetBytes(baseUrl, apiKey, assetId, "/original");
    }

    /** Immich asset and album IDs are UUIDs; anything else could rewrite the path or query of the upstream request. */
    public static boolean isImmichId(String id) {
        return id != null && IMMICH_ID.matcher(id).matches();
    }

    private CompletableFuture<byte[]> getAssetBytes(String baseUrl, String apiKey, String assetId, String variant) {
        if (!isImmichId(assetId)) {
            return CompletableFuture.failedFuture(new IllegalArgumentException("Invalid Immich asset ID"));
        }
        return send(HttpMethod.GET, baseUrl, apiKey, "/api/assets/" + assetId + variant,
                Math.max(assetTimeoutSeconds, 1) * 1000L, null)
                .thenApply(response -> {
                    if (response.statusCode() != 200) {
                        throw new ImmichApiException(response.statusCode());
                    }
                    return response.bodyAsBuffer().getBytes();
                })
                .whenComplete((ignored, throwable) -> {
                    if (throwable != null) {
                        log.error("Failed to get asset {} from Immich server {}: {}", assetId, baseUrl, throwable.getMessage());
                    }
                });
    }

    /**
     * Sends one request to the user's Immich server. The server URL and every redirect target are checked against
     * {@link OutboundUrlPolicy}, and a non-200 response is left to the caller, whose errors carry only the status.
     */
    private CompletableFuture<HttpResponse<Buffer>> send(
            HttpMethod method, String baseUrl, String apiKey, String path, long timeoutMs, Buffer body) {
        CompletableFuture<HttpResponse<Buffer>> future = new CompletableFuture<>();
        try {
            URI uri = URI.create(baseUrl);
            boolean https = "https".equals(uri.getScheme());
            int port = uri.getPort() == -1 ? (https ? 443 : 80) : uri.getPort();

            vertx.executeBlocking(() -> {
                        OutboundUrlPolicy.requireAllowedUrl(baseUrl);
                        return null;
                    }, false)
                    .compose(ignored -> {
                        WebClient client = redirectCheckingClient();
                        try {
                            HttpRequest<Buffer> request = client.request(method, port, uri.getHost(), path)
                                    .ssl(https)
                                    .putHeader("x-api-key", apiKey);
                            if (timeoutMs > 0) {
                                request.timeout(timeoutMs);
                            }
                            Future<HttpResponse<Buffer>> response = body == null
                                    ? request.send()
                                    : request.putHeader("Content-Type", "application/json").sendBuffer(body);
                            return response.onComplete(done -> client.close());
                        } catch (RuntimeException e) {
                            client.close();
                            throw e;
                        }
                    })
                    .onComplete(ar -> {
                        if (ar.succeeded()) {
                            future.complete(ar.result());
                        } else {
                            future.completeExceptionally(ar.cause());
                        }
                    });
        } catch (Exception e) {
            future.completeExceptionally(e);
        }
        return future;
    }

    /** Follows redirects as Vert.x does by default, but refuses any redirect target the policy does not allow. */
    private WebClient redirectCheckingClient() {
        HttpClient httpClient = vertx.createHttpClient();
        Function<HttpClientResponse, Future<RequestOptions>> followRedirect = httpClient.redirectHandler();
        httpClient.redirectHandler(response -> {
            Future<RequestOptions> next = followRedirect.apply(response);
            return next == null ? null : next.compose(options -> vertx.executeBlocking(() -> {
                OutboundUrlPolicy.requireAllowedHost(options.getHost());
                return options;
            }, false));
        });
        return WebClient.wrap(httpClient);
    }

    @FunctionalInterface
    private interface BodyReader<T> {
        T read(String body) throws Exception;
    }

    private static <T> T read(HttpResponse<Buffer> response, String parseError, BodyReader<T> reader) {
        if (response.statusCode() != 200) {
            throw new ImmichApiException(response.statusCode());
        }
        try {
            return reader.read(response.bodyAsString());
        } catch (Exception e) {
            throw new IllegalStateException(parseError, e);
        }
    }
}
