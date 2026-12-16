package org.github.tess1o.geopulse.geocoding.proxy;

import io.quarkus.proxy.ProxyType;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

import java.util.HashMap;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@Tag("unit")
class GeocodingProxySettingsTest {

    @Test
    void disabledProxyIgnoresTheOtherSettings() {
        GeocodingProxySettings settings = parse(Map.of("geocoding.proxy.enabled", "false",
                "geocoding.proxy.host", "not a host", "geocoding.proxy.port", "99999"));

        assertThat(settings.enabled()).isFalse();
        assertThat(settings.appliesTo("photon.komoot.io")).isFalse();
        assertThat(settings).hasToString("disabled");
    }

    @Test
    void defaultsToSocks5OnPort1080() {
        GeocodingProxySettings settings = parse(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", "Proxy.LAN"));

        assertThat(settings.type()).isEqualTo(ProxyType.SOCKS5);
        assertThat(settings.host()).isEqualTo("proxy.lan");
        assertThat(settings.port()).isEqualTo(1080);
        assertThat(settings.username()).isNull();
        assertThat(settings.appliesTo("nominatim.openstreetmap.org")).isTrue();
    }

    @Test
    void acceptsIpAddressesIncludingBracketedIpv6() {
        assertThat(parse(enabled("10.0.0.5")).host()).isEqualTo("10.0.0.5");
        assertThat(parse(enabled("[::1]")).host()).isEqualTo("::1");
        assertThat(parse(enabled("fd00::5")).host()).isEqualTo("fd00::5");
    }

    @ParameterizedTest
    @CsvSource({
            "socks5://proxy.lan", "proxy.lan:1080", "user:pass@proxy.lan", "proxy lan", "proxy.lan/path"
    })
    void rejectsHostsWithSchemePortCredentialsOrPaths(String host) {
        assertThatThrownBy(() -> parse(enabled(host)))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("host");
    }

    @Test
    void requiresAHostWhenEnabled() {
        assertThatThrownBy(() -> parse(Map.of("geocoding.proxy.enabled", "true", "geocoding.proxy.host", " ")))
                .hasMessageContaining("host is required");
    }

    @ParameterizedTest
    @CsvSource({"0", "65536", "abc"})
    void rejectsPortsOutsideTheValidRange(String port) {
        Map<String, String> values = enabled("proxy.lan");
        values.put("geocoding.proxy.port", port);
        assertThatThrownBy(() -> parse(values)).hasMessageContaining("port");
    }

    @Test
    void rejectsUnknownTypes() {
        Map<String, String> values = enabled("proxy.lan");
        values.put("geocoding.proxy.type", "HTTP");
        assertThatThrownBy(() -> parse(values)).hasMessageContaining("SOCKS5 or SOCKS4");
    }

    @Test
    void socks5NeedsBothUsernameAndPassword() {
        Map<String, String> userOnly = enabled("proxy.lan");
        userOnly.put("geocoding.proxy.username", "geo");
        assertThatThrownBy(() -> parse(userOnly)).hasMessageContaining("username and a password");

        Map<String, String> passwordOnly = enabled("proxy.lan");
        passwordOnly.put("geocoding.proxy.password", "secret");
        assertThatThrownBy(() -> parse(passwordOnly)).hasMessageContaining("username and a password");

        Map<String, String> both = enabled("proxy.lan");
        both.put("geocoding.proxy.username", "geo");
        both.put("geocoding.proxy.password", " secret with spaces ");
        GeocodingProxySettings settings = parse(both);
        assertThat(settings.password()).as("passwords are used exactly as entered").isEqualTo(" secret with spaces ");
        assertThat(settings.toString()).doesNotContain("secret");
    }

    @Test
    void socks4TakesAUserIdButNoPassword() {
        Map<String, String> values = enabled("proxy.lan");
        values.put("geocoding.proxy.type", "socks4");
        values.put("geocoding.proxy.username", "geo");
        GeocodingProxySettings settings = parse(values);
        assertThat(settings.type()).isEqualTo(ProxyType.SOCKS4);
        assertThat(settings.username()).isEqualTo("geo");

        values.put("geocoding.proxy.password", "secret");
        assertThatThrownBy(() -> parse(values)).hasMessageContaining("SOCKS4");
    }

    @Test
    void bypassListMatchesExactHostsAndWildcardsCaseInsensitively() {
        Map<String, String> values = enabled("proxy.lan");
        values.put("geocoding.proxy.non-proxy-hosts", " localhost, *.LAN ,192.168.*,, [::1] ");
        GeocodingProxySettings settings = parse(values);

        assertThat(settings.nonProxyHosts()).containsExactly("localhost", "*.lan", "192.168.*", "::1");
        assertThat(settings.appliesTo("localhost")).isFalse();
        assertThat(settings.appliesTo("nominatim.home.lan")).isFalse();
        assertThat(settings.appliesTo("Photon.LAN")).isFalse();
        assertThat(settings.appliesTo("192.168.1.20")).isFalse();
        assertThat(settings.appliesTo("[::1]")).isFalse();

        assertThat(settings.appliesTo("lan")).as("*.lan needs a subdomain").isTrue();
        assertThat(settings.appliesTo("photon.komoot.io")).isTrue();
        assertThat(settings.appliesTo("10.0.0.1")).isTrue();
    }

    @Test
    void bypassWildcardsTreatDotsLiterally() {
        Map<String, String> values = enabled("proxy.lan");
        values.put("geocoding.proxy.non-proxy-hosts", "*.example.com,192.168.*");
        GeocodingProxySettings settings = parse(values);

        assertThat(settings.appliesTo("api.example.com")).isFalse();
        assertThat(settings.appliesTo("fooXexampleYcom")).isTrue();
        assertThat(settings.appliesTo("192X168Y999")).isTrue();
    }

    @ParameterizedTest
    @CsvSource({"10.0.0.0/8", "proxy.lan:8080", "http://nominatim.lan", "photon (home)"})
    void rejectsUnsupportedBypassEntries(String entry) {
        Map<String, String> values = enabled("proxy.lan");
        values.put("geocoding.proxy.non-proxy-hosts", "localhost," + entry);
        assertThatThrownBy(() -> parse(values)).hasMessageContaining("Unsupported geocoding proxy bypass entry");
    }

    private static Map<String, String> enabled(String host) {
        Map<String, String> values = new HashMap<>();
        values.put("geocoding.proxy.enabled", "true");
        values.put("geocoding.proxy.host", host);
        return values;
    }

    private static GeocodingProxySettings parse(Map<String, String> values) {
        return GeocodingProxySettings.from(values::get);
    }
}
