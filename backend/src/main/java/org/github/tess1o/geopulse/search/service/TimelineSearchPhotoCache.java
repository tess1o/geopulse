package org.github.tess1o.geopulse.search.service;

import com.github.benmanes.caffeine.cache.Cache;
import com.github.benmanes.caffeine.cache.Caffeine;
import com.github.benmanes.caffeine.cache.Ticker;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Observes;
import jakarta.enterprise.event.TransactionPhase;
import org.github.tess1o.geopulse.immich.service.ImmichService;
import org.github.tess1o.geopulse.search.service.TimelineSearchPhotoService.PhotoDay;

import java.time.Duration;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.Map;
import java.util.UUID;
import java.util.function.Supplier;

@ApplicationScoped
public class TimelineSearchPhotoCache {
    private static final Duration TTL = Duration.ofSeconds(300);
    private static final int MAX_ENTRIES = 128;

    private final Ticker ticker;
    private final Cache<SmartKey, Map<LocalDate, PhotoDay>> smart;
    private final Cache<ConfigKey, String> owners;
    private final Cache<ConfigKey, Boolean> probes;

    public TimelineSearchPhotoCache() {
        this(Ticker.systemTicker());
    }

    TimelineSearchPhotoCache(Ticker ticker) {
        this.ticker = ticker;
        smart = newCache();
        owners = newCache();
        probes = newCache();
    }

    private <K, V> Cache<K, V> newCache() {
        return Caffeine.newBuilder().maximumSize(MAX_ENTRIES).expireAfterWrite(TTL).ticker(ticker).build();
    }

    long nowNanos() {
        return ticker.read();
    }

    Map<LocalDate, PhotoDay> smart(SmartKey key, Supplier<Map<LocalDate, PhotoDay>> search) {
        return smart.get(key, ignored -> search.get());
    }

    String owner(ConfigKey key, Supplier<String> lookup) {
        return owners.get(key, ignored -> lookup.get());
    }

    boolean probe(ConfigKey key, Supplier<Boolean> lookup) {
        return probes.get(key, ignored -> lookup.get());
    }

    void invalidate(@Observes(during = TransactionPhase.AFTER_SUCCESS) ImmichService.SettingsChanged event) {
        smart.asMap().keySet().removeIf(key -> key.config().userId().equals(event.userId()));
        owners.asMap().keySet().removeIf(key -> key.userId().equals(event.userId()));
        probes.asMap().keySet().removeIf(key -> key.userId().equals(event.userId()));
    }

    record ConfigKey(UUID userId, UUID revision) {
    }

    record SmartKey(ConfigKey config, String text, LocalDate from, LocalDate to, ZoneId zone) {
    }
}
