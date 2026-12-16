package org.github.tess1o.geopulse.geocoding.proxy;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;

/**
 * One local HTTP server that answers like every geocoding provider GeoPulse talks to, dispatching on the request
 * path. It records the Host header and the headers providers care about, so tests can tell which hostname the
 * client asked for and that credentials still arrive after going through a proxy.
 */
public final class FakeGeocodingProviderServer implements AutoCloseable {

    public record Request(String host, String path, String query, String apiKeyHeader, String userAgent,
                          String customHeader) {
    }

    private static final String NOMINATIM_PLACE = """
            {"place_id":1,"lat":"49.0","lon":"24.0","display_name":"Proxy Test Place",
             "name":"Proxy Test Place","address":{"city":"Lviv","country":"Ukraine","country_code":"ua"}}""";
    private static final String PHOTON = """
            {"type":"FeatureCollection","features":[{"type":"Feature",
             "geometry":{"type":"Point","coordinates":[24.0,49.0]},
             "properties":{"name":"Proxy Test Place","city":"Lviv","country":"Ukraine","countrycode":"UA"}}]}""";
    private static final String GOOGLE = """
            {"status":"OK","results":[{"formatted_address":"Proxy Test Place",
             "geometry":{"location":{"lat":49.0,"lng":24.0}},"types":["establishment"],
             "address_components":[{"long_name":"Lviv","short_name":"Lviv","types":["locality"]},
                                   {"long_name":"Ukraine","short_name":"UA","types":["country"]}]}]}""";
    private static final String MAPBOX = """
            {"type":"FeatureCollection","features":[{"id":"poi.1","type":"Feature","place_type":["poi"],
             "text":"Proxy Test Place","place_name":"Proxy Test Place, Lviv, Ukraine","center":[24.0,49.0],
             "geometry":{"type":"Point","coordinates":[24.0,49.0]},
             "context":[{"id":"place.1","text":"Lviv"},{"id":"country.1","text":"Ukraine","short_code":"ua"}]}]}""";
    private static final String GEOAPIFY = """
            {"type":"FeatureCollection","features":[{"type":"Feature","properties":{"result_type":"amenity",
             "formatted":"Proxy Test Place","name":"Proxy Test Place","city":"Lviv","country":"Ukraine",
             "country_code":"ua","lat":49.0,"lon":24.0}}]}""";

    private final HttpServer server;
    private final List<Request> requests = new CopyOnWriteArrayList<>();
    private volatile int forcedStatus;

    public FakeGeocodingProviderServer() throws IOException {
        server = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
        server.createContext("/", this::handle);
        server.start();
    }

    public int port() {
        return server.getAddress().getPort();
    }

    public List<Request> requests() {
        return List.copyOf(requests);
    }

    /** Answer every request with this HTTP status and an error body; 0 restores normal answers. */
    public void forceStatus(int status) {
        this.forcedStatus = status;
    }

    public void reset() {
        requests.clear();
        forcedStatus = 0;
    }

    private void handle(HttpExchange exchange) throws IOException {
        String path = exchange.getRequestURI().getPath();
        String query = exchange.getRequestURI().getRawQuery() == null ? "" : exchange.getRequestURI().getRawQuery();
        var headers = exchange.getRequestHeaders();
        requests.add(new Request(headers.getFirst("Host"), path, query, headers.getFirst("X-Api-Key"),
                headers.getFirst("User-Agent"), headers.getFirst("X-Proxy-Test")));

        int status = forcedStatus == 0 ? 200 : forcedStatus;
        String body = status == 200 ? bodyFor(path, query) : "{\"error\":\"forced failure\"}";
        byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
        exchange.getResponseHeaders().set("Content-Type", "application/json");
        exchange.sendResponseHeaders(status, bytes.length);
        exchange.getResponseBody().write(bytes);
        exchange.close();
    }

    private static String bodyFor(String path, String query) {
        if (path.contains("/v1/geocode/")) {
            return GEOAPIFY;
        }
        if (path.contains("/geocode/json")) {
            return GOOGLE;
        }
        if (path.contains("/geocoding/v5/mapbox.places/")) {
            return MAPBOX;
        }
        if (path.endsWith("/search") && query.contains("format=jsonv2")) {
            return "[" + NOMINATIM_PLACE + "]";
        }
        if (path.endsWith("/reverse") && query.contains("format=json")) {
            return NOMINATIM_PLACE;
        }
        return PHOTON;
    }

    @Override
    public void close() {
        server.stop(0);
    }
}
