package org.github.tess1o.geopulse.shared.http;

import java.net.InetAddress;
import java.net.URI;
import java.net.URISyntaxException;
import java.net.UnknownHostException;
import java.util.Set;

/**
 * Decides whether GeoPulse may send a request to a server URL a user configured for an integration such as Immich,
 * Memos or an AI provider. Self-hosted servers on the LAN, in Docker or on loopback stay allowed; the URL must be
 * http(s) with a host, and cloud metadata endpoints are refused, both as literal addresses and as what a host name
 * resolves to. A host that cannot be resolved here is allowed, since a proxy or the HTTP client may still reach it.
 */
public final class OutboundUrlPolicy {

    /** Cloud instance metadata endpoints: AWS EC2, ECS and EKS Pod Identity (IPv4 and IPv6), GCP, Azure, Alibaba. */
    private static final Set<InetAddress> METADATA_ADDRESSES = Set.of(
            literal("169.254.169.254"),
            literal("169.254.170.2"),
            literal("169.254.170.23"),
            literal("100.100.100.200"),
            literal("fd00:ec2::254"),
            literal("fd00:ec2::23"));

    static final String METADATA_REJECTION = "This server address is not allowed: it points to a cloud metadata endpoint";

    @FunctionalInterface
    interface Resolver {
        InetAddress[] resolve(String host) throws UnknownHostException;
    }

    private static final Resolver SYSTEM_RESOLVER = InetAddress::getAllByName;

    private OutboundUrlPolicy() {
    }

    /** Validates a configured server URL; blank values are left to the caller. */
    public static void requireAllowedUrl(String url) {
        requireAllowedUrl(url, SYSTEM_RESOLVER);
    }

    /** Validates the host of a request GeoPulse is about to send, such as the target of a redirect. */
    public static void requireAllowedHost(String host) {
        requireAllowedHost(host, SYSTEM_RESOLVER);
    }

    static void requireAllowedUrl(String url, Resolver resolver) {
        URI uri;
        try {
            uri = new URI(url.trim());
        } catch (URISyntaxException e) {
            throw new OutboundUrlRejectedException("The server URL is not a valid URL", e);
        }
        String scheme = uri.getScheme();
        if (!"http".equalsIgnoreCase(scheme) && !"https".equalsIgnoreCase(scheme)) {
            throw new OutboundUrlRejectedException("The server URL must start with http:// or https://");
        }
        String host = host(uri);
        if (host == null || host.isBlank()) {
            throw new OutboundUrlRejectedException("The server URL has no host");
        }
        requireAllowedHost(host, resolver);
    }

    static void requireAllowedHost(String host, Resolver resolver) {
        InetAddress[] addresses;
        try {
            addresses = resolver.resolve(host);
        } catch (UnknownHostException e) {
            return;
        }
        for (InetAddress address : addresses) {
            if (METADATA_ADDRESSES.contains(address)) {
                throw new OutboundUrlRejectedException(METADATA_REJECTION);
            }
        }
    }

    /** {@link URI#getHost()} is null for names it considers invalid, such as Docker service names with underscores. */
    private static String host(URI uri) {
        if (uri.getHost() != null) {
            return uri.getHost();
        }
        String authority = uri.getRawAuthority();
        if (authority == null) {
            return null;
        }
        String hostAndPort = authority.substring(authority.lastIndexOf('@') + 1);
        if (hostAndPort.startsWith("[")) {
            int end = hostAndPort.indexOf(']');
            return end < 0 ? null : hostAndPort.substring(0, end + 1);
        }
        int colon = hostAndPort.indexOf(':');
        return colon < 0 ? hostAndPort : hostAndPort.substring(0, colon);
    }

    private static InetAddress literal(String address) {
        try {
            return InetAddress.getByName(address);
        } catch (UnknownHostException e) {
            throw new IllegalStateException("Invalid metadata address " + address, e);
        }
    }
}
