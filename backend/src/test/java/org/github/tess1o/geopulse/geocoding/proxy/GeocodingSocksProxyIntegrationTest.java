package org.github.tess1o.geopulse.geocoding.proxy;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.smallrye.mutiny.Uni;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.admin.dto.UpdateSettingRequest;
import org.github.tess1o.geopulse.admin.service.GeocodingValidationService;
import org.github.tess1o.geopulse.admin.service.SystemSettingsService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.geocoding.dto.CustomGeocodingProviderRequest;
import org.github.tess1o.geopulse.geocoding.proxy.FakeGeocodingProviderServer.Request;
import org.github.tess1o.geopulse.geocoding.proxy.RecordingSocksServer.Connect;
import org.github.tess1o.geopulse.geocoding.service.CustomGeocodingProviderService;
import org.github.tess1o.geopulse.geocoding.service.GeocodingProviderFactory;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.EnumSource;
import org.locationtech.jts.geom.Point;

import java.io.IOException;
import java.net.ServerSocket;
import java.time.Duration;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.github.tess1o.geopulse.geocoding.proxy.GeocodingProxyTestResource.TEST_DOMAIN;
import static org.github.tess1o.geopulse.geocoding.proxy.GeocodingProxyTestResource.providerUrl;

/**
 * Issue #713: every outbound geocoding request goes through the configured SOCKS proxy, hostnames are resolved
 * by the proxy, and nothing falls back to a direct connection.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@QuarkusTestResource(value = GeocodingProxyTestResource.class, restrictToAnnotatedClass = true)
@SerializedDatabaseTest
class GeocodingSocksProxyIntegrationTest {

    private static final Duration TIMEOUT = Duration.ofSeconds(30);
    private static final Point POINT = GeoUtils.createPoint(24.0, 49.0);
    private static final String CUSTOM_PHOTON = "proxy-test-photon";
    private static final String CUSTOM_NOMINATIM = "proxy-test-nominatim";
    private static final List<String> TOUCHED_KEYS = List.of(
            "geocoding.primary-provider", "geocoding.fallback-provider",
            "geocoding.nominatim.enabled", "geocoding.nominatim.url",
            "geocoding.photon.enabled", "geocoding.photon.url",
            "geocoding.chibigeo.enabled", "geocoding.chibigeo.url", "geocoding.chibigeo.api-key",
            "geocoding.googlemaps.enabled", "geocoding.googlemaps.api-key",
            "geocoding.mapbox.enabled", "geocoding.mapbox.access-token",
            "geocoding.geoapify.enabled", "geocoding.geoapify.api-key",
            "geocoding.proxy.enabled", "geocoding.proxy.type", "geocoding.proxy.host", "geocoding.proxy.port",
            "geocoding.proxy.username", "geocoding.proxy.password", "geocoding.proxy.non-proxy-hosts");

    @Inject
    SystemSettingsService settings;

    @Inject
    GeocodingProviderFactory geocoding;

    @Inject
    CustomGeocodingProviderService customProviders;

    @Inject
    GeocodingValidationService validation;

    enum Provider {
        NOMINATIM("nominatim", "nominatim"),
        PHOTON("photon", "photon"),
        CHIBIGEO("chibigeo", "chibigeo"),
        GOOGLE("googlemaps", "google"),
        MAPBOX("mapbox", "mapbox"),
        GEOAPIFY("geoapify", "geoapify"),
        CUSTOM_PHOTON_PROVIDER(CUSTOM_PHOTON, "custom-photon"),
        CUSTOM_NOMINATIM_PROVIDER(CUSTOM_NOMINATIM, "custom-nominatim");

        final String id;
        final String hostLabel;

        Provider(String id, String hostLabel) {
            this.id = id;
            this.hostLabel = hostLabel;
        }

        String host() {
            return hostLabel + TEST_DOMAIN;
        }
    }

    @BeforeEach
    void setUp() {
        GeocodingProxyTestResource.provider.reset();
        GeocodingProxyTestResource.socks.reset();
        set("geocoding.nominatim.url", providerUrl("nominatim"));
        set("geocoding.photon.enabled", "true");
        set("geocoding.photon.url", providerUrl("photon"));
        set("geocoding.chibigeo.api-key", "chibi-key");
        set("geocoding.chibigeo.enabled", "true");
        set("geocoding.chibigeo.url", providerUrl("chibigeo") + "/v1/photon");
        set("geocoding.googlemaps.api-key", "google-key");
        set("geocoding.googlemaps.enabled", "true");
        set("geocoding.mapbox.access-token", "mapbox-token");
        set("geocoding.mapbox.enabled", "true");
        set("geocoding.geoapify.api-key", "geoapify-key");
        set("geocoding.geoapify.enabled", "true");
        set("geocoding.fallback-provider", "");
        customProviders.create(customProvider(CUSTOM_PHOTON, "photon", providerUrl("custom-photon")));
        customProviders.create(customProvider(CUSTOM_NOMINATIM, "nominatim", providerUrl("custom-nominatim")));
    }

    @AfterEach
    void tearDown() {
        TOUCHED_KEYS.forEach(settings::resetToDefault);
        customProviders.deleteFromBackupImport(CUSTOM_PHOTON);
        customProviders.deleteFromBackupImport(CUSTOM_NOMINATIM);
    }

    @ParameterizedTest
    @EnumSource(Provider.class)
    void socks5CarriesReverseCandidateAndForwardCallsAndLetsTheProxyResolveHostnames(Provider provider) {
        useProxy("SOCKS5", null, null, null);

        assertThat(reverse(provider)).isNotNull();
        assertThat(candidates(provider)).isNotEmpty();
        assertThat(forward(provider)).isNotEmpty();

        List<Request> requests = providerRequests();
        assertThat(requests).hasSize(3);
        assertThat(requests).allSatisfy(request -> assertThat(request.host()).startsWith(provider.host()));
        assertThat(socksConnects())
                .isNotEmpty()
                .allSatisfy(connect -> {
                    assertThat(connect.version()).isEqualTo(5);
                    assertThat(connect.addressType()).isEqualTo("DOMAIN");
                    assertThat(connect.host()).isEqualTo(provider.host());
                });
    }

    @Test
    void providerCredentialsAndCustomHeadersStillArriveThroughTheProxy() {
        useProxy("SOCKS5", null, null, null);

        reverse(Provider.CHIBIGEO);
        reverse(Provider.CUSTOM_PHOTON_PROVIDER);
        reverse(Provider.CUSTOM_NOMINATIM_PROVIDER);

        List<Request> requests = providerRequests();
        assertThat(requests.get(0).apiKeyHeader()).isEqualTo("chibi-key");
        assertThat(requests.get(1).customHeader()).isEqualTo("custom-photon");
        assertThat(requests.get(2).customHeader()).isEqualTo("custom-nominatim");
        assertThat(requests.get(2).userAgent()).startsWith("GeoPulse/");
    }

    @Test
    void socks5UsernameAndPasswordAreSentAndWrongCredentialsNeverFallBackToDirect() {
        GeocodingProxyTestResource.socks.requireCredentials("geo", "s3cret");

        useProxy("SOCKS5", "geo", "s3cret", null);
        assertThat(reverse(Provider.PHOTON)).isNotNull();
        assertThat(socksConnects()).singleElement().extracting(Connect::user).isEqualTo("geo");

        GeocodingProxyTestResource.provider.reset();
        useProxy("SOCKS5", "geo", "wrong", null);
        set("geocoding.photon.url", directUrl());
        assertThatThrownBy(() -> reverse(Provider.PHOTON)).isNotNull();
        assertThat(providerRequests()).as("a rejected proxy login must not turn into a direct request").isEmpty();
    }

    @Test
    void socks4SendsTheUserIdAndLeavesHostnameResolutionToTheProxy() {
        useProxy("SOCKS4", "geo-user", null, null);

        assertThat(reverse(Provider.NOMINATIM)).isNotNull();

        assertThat(socksConnects()).singleElement().satisfies(connect -> {
            assertThat(connect.version()).isEqualTo(4);
            assertThat(connect.addressType()).isEqualTo("SOCKS4A_DOMAIN");
            assertThat(connect.host()).isEqualTo(Provider.NOMINATIM.host());
            assertThat(connect.user()).isEqualTo("geo-user");
        });
    }

    @Test
    void anUnreachableProxyFailsTheCallInsteadOfConnectingDirectly() throws IOException {
        int closedPort;
        try (ServerSocket socket = new ServerSocket(0)) {
            closedPort = socket.getLocalPort();
        }
        useProxy("SOCKS5", null, null, null);
        set("geocoding.proxy.port", String.valueOf(closedPort));
        set("geocoding.nominatim.url", directUrl());

        assertThatThrownBy(() -> reverse(Provider.NOMINATIM)).isNotNull();
        assertThatThrownBy(() -> forward(Provider.NOMINATIM)).isNotNull();
        assertThat(providerRequests()).isEmpty();
    }

    @Test
    void invalidProxySettingsFailClosed() {
        set("geocoding.proxy.enabled", "true");
        set("geocoding.nominatim.url", directUrl());

        assertThatThrownBy(() -> reverse(Provider.NOMINATIM)).isNotNull();
        assertThat(providerRequests()).isEmpty();
    }

    @Test
    void bypassListSendsMatchingHostsDirectAndKeepsLookalikeHostsOnTheProxy() {
        useProxy("SOCKS5", null, null, "127.0.0.1, *.lan");
        set("geocoding.nominatim.url", directUrl());
        // With unescaped regex matching "*.lan" would also match "photonxlan" and send it direct,
        // where the name does not resolve.
        set("geocoding.photon.url", "http://photonxlan:" + GeocodingProxyTestResource.provider.port());

        assertThat(reverse(Provider.NOMINATIM)).isNotNull();
        assertThat(reverse(Provider.PHOTON)).isNotNull();

        assertThat(providerRequests()).hasSize(2);
        assertThat(socksConnects()).singleElement().extracting(Connect::host).isEqualTo("photonxlan");
    }

    @Test
    void disabledProxyKeepsDirectConnections() {
        useProxy("SOCKS5", null, null, null);
        set("geocoding.proxy.enabled", "false");
        set("geocoding.nominatim.url", directUrl());

        assertThat(reverse(Provider.NOMINATIM)).isNotNull();

        assertThat(providerRequests()).hasSize(1);
        assertThat(socksConnects()).isEmpty();
    }

    @Test
    void httpErrorsFromStartupBoundProvidersStillFailTheCall() {
        useProxy("SOCKS5", null, null, null);
        GeocodingProxyTestResource.provider.forceStatus(500);

        for (Provider provider : List.of(Provider.GOOGLE, Provider.MAPBOX, Provider.GEOAPIFY)) {
            assertThatThrownBy(() -> reverse(provider)).as(provider.name()).isNotNull();
        }
        assertThat(providerRequests()).hasSize(3);
    }

    @Test
    void adminValidationRejectsInconsistentProxySettings() {
        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "")))
                .contains("host");
        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "proxy.lan",
                "geocoding.proxy.port", "70000"))).contains("port");
        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "proxy.lan",
                "geocoding.proxy.type", "SOCKS4", "geocoding.proxy.password", "secret"))).contains("SOCKS4");
        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "proxy.lan",
                "geocoding.proxy.username", "only-user"))).contains("password");
        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "socks5://proxy.lan")))
                .contains("host");
        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "proxy.lan",
                "geocoding.proxy.non-proxy-hosts", "10.0.0.0/8"))).contains("10.0.0.0/8");

        assertThat(validate(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "proxy.lan",
                "geocoding.proxy.port", "1080", "geocoding.proxy.type", "SOCKS5",
                "geocoding.proxy.non-proxy-hosts", "localhost, *.lan, 192.168.*"))).isNull();
        assertThat(validate(Map.of("geocoding.proxy.enabled", "false"))).isNull();
    }

    private Object reverse(Provider provider) {
        return await(geocoding.reconcileWithProvider(provider.id, POINT));
    }

    private List<?> candidates(Provider provider) {
        return await(geocoding.reconciliationCandidates(provider.id, POINT));
    }

    private List<?> forward(Provider provider) {
        set("geocoding.primary-provider", provider.id);
        return await(geocoding.forwardSearch("Proxy Test Place", null, 5));
    }

    private static <T> T await(Uni<T> uni) {
        return uni.await().atMost(TIMEOUT);
    }

    private void useProxy(String type, String user, String password, String nonProxyHosts) {
        set("geocoding.proxy.type", type);
        set("geocoding.proxy.host", "127.0.0.1");
        set("geocoding.proxy.port", String.valueOf(GeocodingProxyTestResource.socks.port()));
        setOrReset("geocoding.proxy.username", user);
        setOrReset("geocoding.proxy.password", password);
        setOrReset("geocoding.proxy.non-proxy-hosts", nonProxyHosts);
        set("geocoding.proxy.enabled", "true");
    }

    private void set(String key, String value) {
        settings.setValue(key, value, null);
    }

    private void setOrReset(String key, String value) {
        if (value == null) {
            settings.resetToDefault(key);
        } else {
            set(key, value);
        }
    }

    private String validate(Map<String, String> changes) {
        return validation.validateGeocodingChanges(changes.entrySet().stream().map(entry -> {
            UpdateSettingRequest request = new UpdateSettingRequest();
            request.setKey(entry.getKey());
            request.setValue(entry.getValue());
            return request;
        }).toList());
    }

    private static String directUrl() {
        return "http://127.0.0.1:" + GeocodingProxyTestResource.provider.port();
    }

    private static List<Request> providerRequests() {
        return GeocodingProxyTestResource.provider.requests();
    }

    private static List<Connect> socksConnects() {
        return GeocodingProxyTestResource.socks.connects();
    }

    private static CustomGeocodingProviderRequest customProvider(String name, String type, String url) {
        CustomGeocodingProviderRequest request = new CustomGeocodingProviderRequest();
        request.setName(name);
        request.setDisplayName(name);
        request.setType(type);
        request.setUrl(url);
        request.setEnabled(true);
        request.setHeaders(Map.of("X-Proxy-Test", type.equals("photon") ? "custom-photon" : "custom-nominatim"));
        return request;
    }
}
