package org.github.tess1o.geopulse.shared.http;

import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.net.InetAddress;
import java.net.UnknownHostException;
import java.util.ArrayList;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatCode;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@Tag("unit")
class OutboundUrlPolicyTest {

    @Test
    void hostNameThatResolvesToCloudMetadataIsRejected() {
        OutboundUrlPolicy.Resolver resolver = host -> new InetAddress[]{InetAddress.getByName("169.254.169.254")};

        assertThatThrownBy(() -> OutboundUrlPolicy.requireAllowedUrl("http://169.254.169.254.nip.io/", resolver))
                .isInstanceOf(OutboundUrlRejectedException.class)
                .hasMessageContaining("not allowed");
    }

    @Test
    void hostNameWithAnyMetadataAnswerAmongOthersIsRejected() {
        OutboundUrlPolicy.Resolver resolver = host -> new InetAddress[]{
                InetAddress.getByName("192.168.1.10"), InetAddress.getByName("fd00:ec2::254")};

        assertThatThrownBy(() -> OutboundUrlPolicy.requireAllowedUrl("https://immich.example.com", resolver))
                .isInstanceOf(OutboundUrlRejectedException.class);
    }

    @Test
    void hostNameThatCannotBeResolvedIsLeftToTheHttpClient() {
        OutboundUrlPolicy.Resolver resolver = host -> {
            throw new UnknownHostException(host);
        };

        assertThatCode(() -> OutboundUrlPolicy.requireAllowedUrl("http://immich.internal:2283", resolver))
                .doesNotThrowAnyException();
    }

    @Test
    void dockerServiceNameWithUnderscoreIsCheckedByItsName() {
        List<String> resolved = new ArrayList<>();
        OutboundUrlPolicy.Resolver resolver = host -> {
            resolved.add(host);
            return new InetAddress[]{InetAddress.getByName("172.18.0.4")};
        };

        assertThatCode(() -> OutboundUrlPolicy.requireAllowedUrl("http://immich_server:2283/", resolver))
                .doesNotThrowAnyException();
        assertThat(resolved).containsExactly("immich_server");
    }

    @ParameterizedTest
    @ValueSource(strings = {
            "http://169.254.169.254/latest/meta-data/",
            "http://[::ffff:a9fe:a9fe]/",
            "http://2852039166/",
            "http://user:pass@169.254.170.2/",
            "http://100.100.100.200/"})
    void metadataLiteralsInAnyNotationAreRejected(String url) {
        assertThatThrownBy(() -> OutboundUrlPolicy.requireAllowedUrl(url))
                .isInstanceOf(OutboundUrlRejectedException.class);
    }

    @ParameterizedTest
    @ValueSource(strings = {
            "http://127.0.0.1:2283",
            "http://[::1]:11434/v1",
            "http://192.168.0.2",
            "http://169.254.10.20:2283",
            "http://100.100.100.100",
            "https://user:pass@10.1.2.3/v1"})
    void selfHostedAddressesAreAllowed(String url) {
        assertThatCode(() -> OutboundUrlPolicy.requireAllowedUrl(url)).doesNotThrowAnyException();
    }

    @ParameterizedTest
    @ValueSource(strings = {"file:///etc/passwd", "gopher://host/", "immich.local:2283", "http:///path", "http://exa mple.com"})
    void urlsThatAreNotHttpWithAHostAreRejected(String url) {
        assertThatThrownBy(() -> OutboundUrlPolicy.requireAllowedUrl(url))
                .isInstanceOf(OutboundUrlRejectedException.class);
    }
}
