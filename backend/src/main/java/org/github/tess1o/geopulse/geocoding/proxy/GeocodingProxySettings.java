package org.github.tess1o.geopulse.geocoding.proxy;

import io.quarkus.proxy.ProxyType;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.function.Function;
import java.util.regex.Pattern;

/**
 * The SOCKS proxy every geocoding provider request goes through (issue #713).
 *
 * <p>Settings are parsed and validated here in one place, both for the admin bulk-save validation
 * (pending values) and for each provider call (saved values). A call never goes direct because the
 * proxy settings are broken: {@link #from} throws instead and the call fails.
 *
 * <p>The bypass list is matched by this class rather than handed to Vert.x, whose {@code nonProxyHosts}
 * turns {@code *} into an unescaped regex, so {@code *.example.com} would also bypass {@code fooXexampleYcom}.
 */
public final class GeocodingProxySettings {

    public static final String ENABLED_KEY = "geocoding.proxy.enabled";
    public static final String TYPE_KEY = "geocoding.proxy.type";
    public static final String HOST_KEY = "geocoding.proxy.host";
    public static final String PORT_KEY = "geocoding.proxy.port";
    public static final String USERNAME_KEY = "geocoding.proxy.username";
    public static final String PASSWORD_KEY = "geocoding.proxy.password";
    public static final String NON_PROXY_HOSTS_KEY = "geocoding.proxy.non-proxy-hosts";
    public static final String KEY_PREFIX = "geocoding.proxy.";

    public static final GeocodingProxySettings DISABLED =
            new GeocodingProxySettings(false, null, null, 0, null, null, List.of(), List.of());

    private static final Pattern HOST_NAME = Pattern.compile("[a-z0-9]([a-z0-9-]*[a-z0-9])?(\\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*");
    private static final Pattern IPV6 = Pattern.compile("[0-9a-f:.]+");
    private static final Pattern BYPASS_ENTRY = Pattern.compile("[a-z0-9*.-]+");
    private static final Pattern BYPASS_IPV6_ENTRY = Pattern.compile("[0-9a-f:.*]*:[0-9a-f:.*]*");

    private final boolean enabled;
    private final ProxyType type;
    private final String host;
    private final int port;
    private final String username;
    private final String password;
    private final List<String> nonProxyHosts;
    private final List<Pattern> bypassPatterns;

    private GeocodingProxySettings(boolean enabled, ProxyType type, String host, int port, String username,
                                   String password, List<String> nonProxyHosts, List<Pattern> bypassPatterns) {
        this.enabled = enabled;
        this.type = type;
        this.host = host;
        this.port = port;
        this.username = username;
        this.password = password;
        this.nonProxyHosts = nonProxyHosts;
        this.bypassPatterns = bypassPatterns;
    }

    /**
     * Parse the proxy settings from a setting lookup (setting key to its current value).
     *
     * @throws IllegalArgumentException with an admin-readable message when the proxy is enabled but the
     *                                  settings are incomplete or inconsistent
     */
    public static GeocodingProxySettings from(Function<String, String> setting) {
        if (!Boolean.parseBoolean(trim(setting.apply(ENABLED_KEY)))) {
            return DISABLED;
        }

        ProxyType type = parseType(trim(setting.apply(TYPE_KEY)));
        String host = parseHost(trim(setting.apply(HOST_KEY)));
        int port = parsePort(trim(setting.apply(PORT_KEY)));
        String username = emptyToNull(trim(setting.apply(USERNAME_KEY)));
        String password = emptyToNull(setting.apply(PASSWORD_KEY));

        if (type == ProxyType.SOCKS4 && password != null) {
            throw new IllegalArgumentException("SOCKS4 does not support proxy passwords. Leave the geocoding proxy "
                    + "password empty; the username is sent as the SOCKS4 user ID.");
        }
        if (type == ProxyType.SOCKS5 && (username == null) != (password == null)) {
            throw new IllegalArgumentException("SOCKS5 proxy authentication needs both a username and a password.");
        }

        List<String> nonProxyHosts = parseNonProxyHosts(setting.apply(NON_PROXY_HOSTS_KEY));
        List<Pattern> patterns = nonProxyHosts.stream().map(GeocodingProxySettings::globPattern).toList();
        return new GeocodingProxySettings(true, type, host, port, username, password, nonProxyHosts, patterns);
    }

    /** Whether a request to this provider host has to go through the proxy. */
    public boolean appliesTo(String destinationHost) {
        if (!enabled) {
            return false;
        }
        if (destinationHost == null) {
            return true;
        }
        String normalized = stripBrackets(destinationHost.toLowerCase(Locale.ROOT));
        return bypassPatterns.stream().noneMatch(pattern -> pattern.matcher(normalized).matches());
    }

    public boolean enabled() {
        return enabled;
    }

    public ProxyType type() {
        return type;
    }

    public String host() {
        return host;
    }

    public int port() {
        return port;
    }

    public String username() {
        return username;
    }

    public String password() {
        return password;
    }

    public List<String> nonProxyHosts() {
        return nonProxyHosts;
    }

    /** Log-safe description: never includes the password. */
    @Override
    public String toString() {
        if (!enabled) {
            return "disabled";
        }
        return type + " " + host + ":" + port
                + (username == null ? "" : " (user " + username + ")")
                + (nonProxyHosts.isEmpty() ? "" : ", bypass " + nonProxyHosts);
    }

    private static ProxyType parseType(String value) {
        String normalized = value == null || value.isEmpty() ? "SOCKS5" : value.toUpperCase(Locale.ROOT);
        return switch (normalized) {
            case "SOCKS5" -> ProxyType.SOCKS5;
            case "SOCKS4" -> ProxyType.SOCKS4;
            default -> throw new IllegalArgumentException("Geocoding proxy type must be SOCKS5 or SOCKS4, not '" + value + "'.");
        };
    }

    private static String parseHost(String value) {
        if (value == null || value.isEmpty()) {
            throw new IllegalArgumentException("Geocoding proxy host is required when the proxy is enabled.");
        }
        String host = stripBrackets(value.toLowerCase(Locale.ROOT));
        boolean ipv6 = host.indexOf(':') >= 0 && IPV6.matcher(host).matches();
        if (!ipv6 && !HOST_NAME.matcher(host).matches()) {
            throw new IllegalArgumentException("Geocoding proxy host must be a host name or IP address, without a "
                    + "scheme, port or credentials: '" + value + "'.");
        }
        return host;
    }

    private static int parsePort(String value) {
        if (value == null || value.isEmpty()) {
            return 1080;
        }
        try {
            int port = Integer.parseInt(value);
            if (port >= 1 && port <= 65535) {
                return port;
            }
        } catch (NumberFormatException ignored) {
            // Reported below.
        }
        throw new IllegalArgumentException("Geocoding proxy port must be between 1 and 65535, not '" + value + "'.");
    }

    private static List<String> parseNonProxyHosts(String value) {
        List<String> entries = new ArrayList<>();
        if (value == null) {
            return entries;
        }
        for (String raw : value.split(",")) {
            String entry = stripBrackets(raw.trim().toLowerCase(Locale.ROOT));
            if (entry.isEmpty()) {
                continue;
            }
            if (!BYPASS_ENTRY.matcher(entry).matches() && !BYPASS_IPV6_ENTRY.matcher(entry).matches()) {
                throw new IllegalArgumentException("Unsupported geocoding proxy bypass entry '" + raw.trim()
                        + "'. Use host names, IP addresses or * wildcards such as *.lan or 192.168.*; "
                        + "CIDR ranges, ports and URLs are not supported.");
            }
            entries.add(entry);
        }
        return List.copyOf(entries);
    }

    private static Pattern globPattern(String entry) {
        String[] literals = entry.split("\\*", -1);
        StringBuilder regex = new StringBuilder();
        for (int i = 0; i < literals.length; i++) {
            if (i > 0) {
                regex.append(".*");
            }
            if (!literals[i].isEmpty()) {
                regex.append(Pattern.quote(literals[i]));
            }
        }
        return Pattern.compile(regex.toString());
    }

    private static String stripBrackets(String host) {
        return host.startsWith("[") && host.endsWith("]") ? host.substring(1, host.length() - 1) : host;
    }

    private static String trim(String value) {
        return value == null ? null : value.trim();
    }

    private static String emptyToNull(String value) {
        return value == null || value.isEmpty() ? null : value;
    }
}
