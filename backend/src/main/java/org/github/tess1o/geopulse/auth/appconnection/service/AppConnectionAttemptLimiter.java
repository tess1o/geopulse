package org.github.tess1o.geopulse.auth.appconnection.service;

import jakarta.enterprise.context.ApplicationScoped;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import java.time.Duration;
import java.time.Instant;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.RATE_LIMIT_EXCEEDED;

/**
 * Limits wrong codes per address on the two public endpoints. Codes are too long to guess; this stops a client from
 * hammering the database with them. Only failures count, so phones behind one address (a proxy) don't block each other,
 * and a phone may ask as often as it needs while the user decides.
 */
@ApplicationScoped
public class AppConnectionAttemptLimiter {

    public static final int MAX_FAILURES = 30;
    private static final Duration WINDOW = Duration.ofMinutes(1);
    private static final int MAX_ADDRESSES = 10_000;
    private static final String UNKNOWN_ADDRESS = "unknown";

    private final Map<String, Window> failures = new ConcurrentHashMap<>();

    public void check(String address) {
        Window window = failures.get(key(address));
        if (window != null && window.count() >= MAX_FAILURES && Instant.now().isBefore(window.end())) {
            throw new GeoPulseException(RATE_LIMIT_EXCEEDED, "Too many attempts. Try again in a minute.");
        }
    }

    public void recordFailure(String address) {
        Instant now = Instant.now();
        if (failures.size() >= MAX_ADDRESSES) {
            failures.values().removeIf(window -> !now.isBefore(window.end()));
            if (failures.size() >= MAX_ADDRESSES) {
                failures.clear();
            }
        }
        failures.merge(key(address), new Window(1, now.plus(WINDOW)), (current, first) ->
                now.isBefore(current.end()) ? new Window(current.count() + 1, current.end()) : first);
    }

    public void reset() {
        failures.clear();
    }

    private static String key(String address) {
        return address == null ? UNKNOWN_ADDRESS : address;
    }

    private record Window(int count, Instant end) {
    }
}
