package org.github.tess1o.geopulse.admin.service;

import jakarta.annotation.PostConstruct;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Event;
import jakarta.inject.Inject;
import jakarta.transaction.Status;
import jakarta.transaction.Synchronization;
import jakarta.transaction.TransactionSynchronizationRegistry;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.auth.oidc.http.OidcTlsConfig;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.Config;
import org.eclipse.microprofile.config.ConfigProvider;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.admin.event.LoggingSettingsChangedEvent;
import org.github.tess1o.geopulse.admin.model.*;
import org.github.tess1o.geopulse.admin.repository.SystemSettingsRepository;
import org.github.tess1o.geopulse.ai.service.AIEncryptionService;
import org.github.tess1o.geopulse.shared.system.ProcessIdentity;
import org.github.tess1o.geopulse.mapmatching.event.MapMatchingSettingsChangedEvent;
import org.github.tess1o.geopulse.user.model.DistanceUnit;
import org.github.tess1o.geopulse.user.model.TemperatureUnit;
import org.github.tess1o.geopulse.weather.event.WeatherSettingsChangedEvent;

import java.time.Duration;
import java.time.Instant;
import java.util.*;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;
import java.util.function.LongSupplier;

/**
 * Service for managing system settings with environment variable fallback.
 * <p>
 * Pattern: Check DB first, fall back to env var if not found.
 * Similar to TimelineConfigurationProvider pattern.
 * <p>
 * Database lookups are cached in memory for {@code geopulse.settings.cache.ttl}, because background jobs read
 * settings every few seconds and each read would otherwise keep a pooled database connection busy. GeoPulse runs as a
 * single backend, so changes made through this service evict the cache once their transaction ends and are visible
 * immediately. Only rows changed directly in the database wait for the TTL; {@link #invalidateCache()} clears it.
 */
@ApplicationScoped
@Slf4j
public class SystemSettingsService {

    private final SystemSettingsRepository repository;
    private final Config config;
    private final AIEncryptionService encryptionService;
    private final Event<WeatherSettingsChangedEvent> weatherSettingsChangedEvent;
    private final Event<MapMatchingSettingsChangedEvent> mapMatchingSettingsChangedEvent;
    private final Event<LoggingSettingsChangedEvent> loggingSettingsChangedEvent;
    private final TransactionSynchronizationRegistry transactions;

    // Settings cache. A lookup is cached only while no write is pending and no write started during the database
    // read, so a reader can never store a value older than a change made through this service.
    private static final Duration MAX_CACHE_TTL = Duration.ofDays(365);
    private final long cacheTtlNanos; // 0 = cache disabled
    private final Map<String, CachedLookup> cache = new ConcurrentHashMap<>();
    private final AtomicLong cacheGeneration = new AtomicLong();
    private final AtomicInteger pendingWrites = new AtomicInteger();
    LongSupplier nanoTime = System::nanoTime;

    private record StoredSetting(String value, ValueType valueType, String encryptionKeyId) {
    }

    private record CachedLookup(Optional<StoredSetting> stored, long expiresAtNanos) {
    }

    private static final String IMPORT_DROP_FOLDER_IDENTITY_KEY = "import.drop-folder.runtime-identity";
    private static final String DEFAULT_DISTANCE_UNIT_KEY = "system.user.default-distance-unit";
    private static final String DEFAULT_TEMPERATURE_UNIT_KEY = "system.user.default-temperature-unit";
    public static final String APPLICATION_LOG_LEVEL_KEY = "system.logging.application-level";
    private static final String APPRISE_DESTINATION_KEY = "backup.health.apprise.destination";

    // Mapping from setting keys to their env var names and defaults
    private static final Map<String, SettingDefinition> SETTING_DEFINITIONS = new LinkedHashMap<>();

    static {
        // Authentication settings
        SETTING_DEFINITIONS.put("auth.registration.enabled",
                new SettingDefinition("geopulse.auth.registration.enabled", "true", ValueType.BOOLEAN, "auth", "Enable/disable all registration"));
        SETTING_DEFINITIONS.put("auth.password-registration.enabled",
                new SettingDefinition("geopulse.auth.password-registration.enabled", "true", ValueType.BOOLEAN, "auth", "Enable/disable password registration"));
        SETTING_DEFINITIONS.put("auth.oidc.registration.enabled",
                new SettingDefinition("geopulse.auth.oidc.registration.enabled", "true", ValueType.BOOLEAN, "auth", "Enable/disable OIDC registration"));
        SETTING_DEFINITIONS.put("auth.oidc.auto-link-accounts",
                new SettingDefinition("geopulse.oidc.auto-link-accounts", "false", ValueType.BOOLEAN, "auth", "Auto-link OIDC accounts by email"));
        SETTING_DEFINITIONS.put("auth.oidc.callback-base-url",
                new SettingDefinition("geopulse.oidc.callback-base-url", "", ValueType.STRING, "auth", "Base URL used to build OIDC callback URLs"));
        SETTING_DEFINITIONS.put("auth.oidc.jwks-cache.ttl-hours",
                new SettingDefinition("geopulse.oidc.jwks-cache.ttl-hours", "24", ValueType.INTEGER, "auth", "Hours to cache OIDC provider signing keys"));
        SETTING_DEFINITIONS.put("auth.oidc.tls.ca-cert-path",
                new SettingDefinition("geopulse.oidc.tls.ca-cert-path", "", ValueType.STRING, "auth", "Path to a PEM file with custom CA certificate(s) trusted for OIDC providers"));
        SETTING_DEFINITIONS.put("auth.oidc.rp-logout.enabled",
                new SettingDefinition("geopulse.oidc.rp-logout.enabled", "true", ValueType.BOOLEAN, "auth", "Sign out of the OIDC provider too when signing out of GeoPulse"));
        SETTING_DEFINITIONS.put("auth.oidc.cleanup.session-states.enabled",
                new SettingDefinition("geopulse.oidc.cleanup.session-states.enabled", "true", ValueType.BOOLEAN, "auth", "Clean up expired OIDC session state records"));
        SETTING_DEFINITIONS.put("auth.login.enabled",
                new SettingDefinition("geopulse.auth.login.enabled", "true", ValueType.BOOLEAN, "auth", "Enable/disable all login"));
        SETTING_DEFINITIONS.put("auth.password-login.enabled",
                new SettingDefinition("geopulse.auth.password-login.enabled", "true", ValueType.BOOLEAN, "auth", "Enable/disable password login"));
        SETTING_DEFINITIONS.put("auth.oidc.login.enabled",
                new SettingDefinition("geopulse.auth.oidc.login.enabled", "true", ValueType.BOOLEAN, "auth", "Enable/disable OIDC login"));
        SETTING_DEFINITIONS.put("auth.oidc.auto-launch.enabled",
                new SettingDefinition("geopulse.auth.oidc.auto-launch.enabled", "false", ValueType.BOOLEAN, "auth", "Go straight to the only OIDC provider when password login is disabled"));
        SETTING_DEFINITIONS.put("auth.admin-login-bypass.enabled",
                new SettingDefinition("geopulse.auth.admin-login-bypass.enabled", "true", ValueType.BOOLEAN, "auth", "Allow admins to bypass login restrictions"));
        SETTING_DEFINITIONS.put("auth.guest-root-redirect-to-login.enabled",
                new SettingDefinition("geopulse.auth.guest-root-redirect-to-login.enabled", "false", ValueType.BOOLEAN, "auth", "Redirect signed-out users from / to /login"));

        // Geocoding settings - General
        SETTING_DEFINITIONS.put("geocoding.primary-provider",
                new SettingDefinition("geocoding.provider.primary", "nominatim", ValueType.STRING, "geocoding", "Primary geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.fallback-provider",
                new SettingDefinition("geocoding.provider.fallback", "", ValueType.STRING, "geocoding", "Fallback geocoding provider (optional)"));
        SETTING_DEFINITIONS.put("geocoding.delay-ms",
                new SettingDefinition("geocoding.provider.delay.ms", "1000", ValueType.INTEGER, "geocoding", "Delay between geocoding requests (milliseconds)"));
        SETTING_DEFINITIONS.put("geocoding.geoapify.delay-ms",
                new SettingDefinition("geocoding.provider.geoapify.delay.ms", "0", ValueType.INTEGER, "geocoding", "Delay between Geoapify requests (milliseconds)"));
        SETTING_DEFINITIONS.put("geocoding.chibigeo.delay-ms",
                new SettingDefinition("geocoding.provider.chibigeo.delay.ms", "0", ValueType.INTEGER, "geocoding", "Delay between ChibiGeo requests (milliseconds)"));

        // Geocoding settings - Provider Availability
        SETTING_DEFINITIONS.put("geocoding.nominatim.enabled",
                new SettingDefinition("geocoding.provider.nominatim.enabled", "true", ValueType.BOOLEAN, "geocoding", "Enable Nominatim geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.nominatim.public-host-forward-search-enabled",
                new SettingDefinition("geocoding.nominatim.public-host-forward-search-enabled", "false", ValueType.BOOLEAN, "geocoding", "Allow Nominatim forward search on public nominatim.openstreetmap.org (self-hosted remains allowed)"));
        SETTING_DEFINITIONS.put("geocoding.nominatim.url",
                new SettingDefinition("quarkus.rest-client.nominatim-api.url", "", ValueType.STRING, "geocoding", "Custom Nominatim server URL (optional)"));
        SETTING_DEFINITIONS.put("geocoding.nominatim.language",
                new SettingDefinition("geocoding.nominatim.language", "", ValueType.STRING, "geocoding", "Nominatim language preference (BCP 47: en-US, de, uk, ja)"));

        SETTING_DEFINITIONS.put("geocoding.photon.enabled",
                new SettingDefinition("geocoding.provider.photon.enabled", "false", ValueType.BOOLEAN, "geocoding", "Enable Photon geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.photon.url",
                new SettingDefinition("quarkus.rest-client.photon-api.url", "", ValueType.STRING, "geocoding", "Custom Photon server URL (optional)"));
        SETTING_DEFINITIONS.put("geocoding.photon.language",
                new SettingDefinition("geocoding.photon.language", "", ValueType.STRING, "geocoding", "Photon language preference (allowed: de, pl, el, en, es, fa, fr, it, ja, ko; empty = provider default)"));

        SETTING_DEFINITIONS.put("geocoding.googlemaps.enabled",
                new SettingDefinition("geocoding.provider.googlemaps.enabled", "false", ValueType.BOOLEAN, "geocoding", "Enable Google Maps geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.googlemaps.api-key",
                new SettingDefinition("geocoding.provider.googlemaps.api-key", "", ValueType.ENCRYPTED, "geocoding", "Google Maps API key (encrypted)"));
        SETTING_DEFINITIONS.put("geocoding.googlemaps.language",
                new SettingDefinition("geocoding.provider.googlemaps.language", "", ValueType.STRING, "geocoding", "Google Maps language preference (supported Google language code, e.g., en, uk, pt-BR, zh-CN)"));

        SETTING_DEFINITIONS.put("geocoding.mapbox.enabled",
                new SettingDefinition("geocoding.provider.mapbox.enabled", "false", ValueType.BOOLEAN, "geocoding", "Enable Mapbox geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.mapbox.access-token",
                new SettingDefinition("geocoding.mapbox.access-token", "", ValueType.ENCRYPTED, "geocoding", "Mapbox access token (encrypted)"));

        SETTING_DEFINITIONS.put("geocoding.geoapify.enabled",
                new SettingDefinition("geocoding.provider.geoapify.enabled", "false", ValueType.BOOLEAN, "geocoding", "Enable Geoapify geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.geoapify.api-key",
                new SettingDefinition("geocoding.provider.geoapify.api-key", "", ValueType.ENCRYPTED, "geocoding", "Geoapify API key (encrypted)"));
        SETTING_DEFINITIONS.put("geocoding.geoapify.language",
                new SettingDefinition("geocoding.provider.geoapify.language", "", ValueType.STRING, "geocoding", "Geoapify language preference (optional)"));

        // Place discovery (POIs worth visiting) and their photos (Wikimedia Commons).
        // Keys follow the geopulse.poi.* convention so the env vars are GEOPULSE_POI_*.
        // The endpoint entries must NOT point at quarkus.rest-client.*.url: those bind at
        // startup, so an Admin UI change would be saved and silently ignored. The clients
        // are built per call from these properties instead (see PoiRestClientFactory).
        SETTING_DEFINITIONS.put("poi.enabled",
                new SettingDefinition("geopulse.poi.enabled", "true", ValueType.BOOLEAN, "poi", "Enable place discovery"));
        SETTING_DEFINITIONS.put("poi.wikidata.endpoint",
                new SettingDefinition("geopulse.poi.wikidata.endpoint", "https://query.wikidata.org", ValueType.STRING, "poi", "Wikidata Query Service base URL (self-hostable)"));
        SETTING_DEFINITIONS.put("poi.commons.endpoint",
                new SettingDefinition("geopulse.poi.commons.endpoint", "https://commons.wikimedia.org", ValueType.STRING, "poi", "Wikimedia Commons API base URL"));
        SETTING_DEFINITIONS.put("poi.user-agent",
                new SettingDefinition("geopulse.poi.user-agent", "GeoPulse (+https://github.com/tess1o/geopulse)", ValueType.STRING, "poi", "User-Agent sent to Wikidata and Commons (identify your instance!)"));
        SETTING_DEFINITIONS.put("poi.language",
                new SettingDefinition("geopulse.poi.language", "en", ValueType.STRING, "poi", "Preferred language for place names and descriptions"));
        SETTING_DEFINITIONS.put("poi.max-results",
                new SettingDefinition("geopulse.poi.max-results", "40", ValueType.INTEGER, "poi", "Maximum places fetched per area"));
        SETTING_DEFINITIONS.put("poi.commons.thumb-width",
                new SettingDefinition("geopulse.poi.commons.thumb-width", "640", ValueType.INTEGER, "poi", "Photo thumbnail width in pixels"));
        SETTING_DEFINITIONS.put("poi.cache.ttl-days",
                new SettingDefinition("geopulse.poi.cache.ttl-days", "30", ValueType.INTEGER, "poi", "Days to cache place data before refetching"));
        SETTING_DEFINITIONS.put("poi.cache.image-ttl-days",
                new SettingDefinition("geopulse.poi.cache.image-ttl-days", "90", ValueType.INTEGER, "poi", "Days to cache photos before refetching"));
        SETTING_DEFINITIONS.put("poi.attribution.enabled",
                new SettingDefinition("geopulse.poi.attribution.enabled", "true", ValueType.BOOLEAN, "poi", "Show photo and data attribution (required by the Wikimedia licences)"));

        SETTING_DEFINITIONS.put("geocoding.chibigeo.enabled",
                new SettingDefinition("geocoding.provider.chibigeo.enabled", "false", ValueType.BOOLEAN, "geocoding", "Enable ChibiGeo geocoding provider"));
        SETTING_DEFINITIONS.put("geocoding.chibigeo.url",
                new SettingDefinition("quarkus.rest-client.chibigeo-api.url", "", ValueType.STRING, "geocoding", "Custom ChibiGeo Photon-compatible server URL (optional)"));
        SETTING_DEFINITIONS.put("geocoding.chibigeo.api-key",
                new SettingDefinition("geocoding.provider.chibigeo.api-key", "", ValueType.ENCRYPTED, "geocoding", "ChibiGeo API key (encrypted)"));
        SETTING_DEFINITIONS.put("geocoding.chibigeo.language",
                new SettingDefinition("geocoding.provider.chibigeo.language", "", ValueType.STRING, "geocoding", "ChibiGeo language preference (allowed Photon codes; empty = provider default)"));
        // Geocoding settings - SOCKS proxy for every provider request (read per call, no restart needed)
        SETTING_DEFINITIONS.put("geocoding.proxy.enabled",
                new SettingDefinition("geocoding.proxy.enabled", "false", ValueType.BOOLEAN, "geocoding", "Send all geocoding provider requests through a SOCKS proxy"));
        SETTING_DEFINITIONS.put("geocoding.proxy.type",
                new SettingDefinition("geocoding.proxy.type", "SOCKS5", ValueType.STRING, "geocoding", "Geocoding proxy type: SOCKS5 or SOCKS4 (SOCKS4a)"));
        SETTING_DEFINITIONS.put("geocoding.proxy.host",
                new SettingDefinition("geocoding.proxy.host", "", ValueType.STRING, "geocoding", "Geocoding proxy host name or IP address"));
        SETTING_DEFINITIONS.put("geocoding.proxy.port",
                new SettingDefinition("geocoding.proxy.port", "1080", ValueType.INTEGER, "geocoding", "Geocoding proxy port"));
        SETTING_DEFINITIONS.put("geocoding.proxy.username",
                new SettingDefinition("geocoding.proxy.username", "", ValueType.STRING, "geocoding", "Geocoding proxy username (SOCKS4: user ID)"));
        SETTING_DEFINITIONS.put("geocoding.proxy.password",
                new SettingDefinition("geocoding.proxy.password", "", ValueType.ENCRYPTED, "geocoding", "Geocoding proxy password, SOCKS5 only (encrypted)"));
        SETTING_DEFINITIONS.put("geocoding.proxy.non-proxy-hosts",
                new SettingDefinition("geocoding.proxy.non-proxy-hosts", "", ValueType.STRING, "geocoding", "Provider hosts that bypass the geocoding proxy (comma-separated, * wildcards)"));
        SETTING_DEFINITIONS.put("geocoding.cache.max-bbox-area-km2",
                new SettingDefinition("geocoding.cache.max-bbox-area-km2", "5000", ValueType.INTEGER, "geocoding", "Maximum provider bounding box area accepted for cache matching"));
        SETTING_DEFINITIONS.put("geocoding.reconcile.item.max-attempts",
                new SettingDefinition("geocoding.reconcile.item.max-attempts", "4", ValueType.INTEGER, "geocoding", "Maximum attempts when reconciling one cached geocoding record"));
        SETTING_DEFINITIONS.put("geocoding.reconcile.circuit-open-wait-ms",
                new SettingDefinition("geocoding.reconcile.circuit-open-wait.ms", "20000", ValueType.INTEGER, "geocoding", "Milliseconds to wait when a provider circuit is open during reconciliation"));
        SETTING_DEFINITIONS.put("geocoding.reconcile.inter-item-delay-ms",
                new SettingDefinition("geocoding.reconcile.inter-item-delay.ms", "1000", ValueType.INTEGER, "geocoding", "Delay between reconciled geocoding records in milliseconds"));

        // GPS processing defaults
        SETTING_DEFINITIONS.put("gps.filter.inaccurate-data.enabled",
                new SettingDefinition("geopulse.gps.filter.inaccurate-data.enabled", "false", ValueType.BOOLEAN, "gps", "Default: filter inaccurate GPS data"));
        SETTING_DEFINITIONS.put("gps.max-allowed-accuracy",
                new SettingDefinition("geopulse.gps.max-allowed-accuracy", "100", ValueType.INTEGER, "gps", "Max allowed accuracy (meters)"));
        SETTING_DEFINITIONS.put("gps.max-allowed-speed",
                new SettingDefinition("geopulse.gps.max-allowed-speed", "250", ValueType.INTEGER, "gps", "Max allowed speed (km/h)"));

        // Weather settings
        SETTING_DEFINITIONS.put("weather.enabled",
                new SettingDefinition("geopulse.weather.enabled", "true", ValueType.BOOLEAN, "weather", "Enable weather samples for timeline stays and trips"));
        SETTING_DEFINITIONS.put("weather.primary-provider",
                new SettingDefinition("geopulse.weather.primary-provider", "OPEN_METEO", ValueType.STRING, "weather", "Primary weather provider"));
        SETTING_DEFINITIONS.put("weather.secondary-provider",
                new SettingDefinition("geopulse.weather.secondary-provider", "", ValueType.STRING, "weather", "Secondary weather provider used as fallback"));
        SETTING_DEFINITIONS.put("weather.open-meteo.enabled",
                new SettingDefinition("geopulse.weather.open-meteo.enabled", "true", ValueType.BOOLEAN, "weather", "Enable Open-Meteo weather provider"));
        SETTING_DEFINITIONS.put("weather.open-meteo.forecast-url",
                new SettingDefinition("geopulse.weather.open-meteo.forecast-url", "https://api.open-meteo.com", ValueType.STRING, "weather", "Open-Meteo forecast API base URL"));
        SETTING_DEFINITIONS.put("weather.open-meteo.archive-url",
                new SettingDefinition("geopulse.weather.open-meteo.archive-url", "https://archive-api.open-meteo.com", ValueType.STRING, "weather", "Open-Meteo archive API base URL"));
        SETTING_DEFINITIONS.put("weather.open-meteo.api-key",
                new SettingDefinition("geopulse.weather.open-meteo.api-key", "", ValueType.ENCRYPTED, "weather", "Optional Open-Meteo API key (encrypted)"));
        SETTING_DEFINITIONS.put("weather.pirate.enabled",
                new SettingDefinition("geopulse.weather.pirate.enabled", "false", ValueType.BOOLEAN, "weather", "Enable Pirate Weather provider"));
        SETTING_DEFINITIONS.put("weather.pirate.base-url",
                new SettingDefinition("geopulse.weather.pirate.base-url", "https://api.pirateweather.net", ValueType.STRING, "weather", "Pirate Weather forecast API base URL"));
        SETTING_DEFINITIONS.put("weather.pirate.time-machine-url",
                new SettingDefinition("geopulse.weather.pirate.time-machine-url", "https://timemachine.pirateweather.net", ValueType.STRING, "weather", "Pirate Weather time machine API base URL"));
        SETTING_DEFINITIONS.put("weather.pirate.api-key",
                new SettingDefinition("geopulse.weather.pirate.api-key", "", ValueType.ENCRYPTED, "weather", "Pirate Weather API key (encrypted)"));
        SETTING_DEFINITIONS.put("weather.ongoing.enabled",
                new SettingDefinition("geopulse.weather.ongoing.enabled", "true", ValueType.BOOLEAN, "weather", "Fetch weather for active latest stays/trips"));
        SETTING_DEFINITIONS.put("weather.ongoing.interval-minutes",
                new SettingDefinition("geopulse.weather.ongoing.interval-minutes", "60", ValueType.INTEGER, "weather", "Minimum minutes between ongoing weather samples"));
        SETTING_DEFINITIONS.put("weather.backfill.enabled",
                new SettingDefinition("geopulse.weather.backfill.enabled", "false", ValueType.BOOLEAN, "weather", "Enable historical weather backfill target discovery"));
        SETTING_DEFINITIONS.put("weather.quota.daily-request-limit",
                new SettingDefinition("geopulse.weather.quota.daily-request-limit", "10000", ValueType.INTEGER, "weather", "Daily provider request limit"));
        SETTING_DEFINITIONS.put("weather.quota.ongoing-reserve",
                new SettingDefinition("geopulse.weather.quota.ongoing-reserve", "500", ValueType.INTEGER, "weather", "Daily request reserve kept for ongoing weather samples"));
        SETTING_DEFINITIONS.put("weather.coordinate-precision",
                new SettingDefinition("geopulse.weather.coordinate-precision", "2", ValueType.INTEGER, "weather", "Decimal precision for weather coordinate buckets"));
        SETTING_DEFINITIONS.put("weather.failed-target-retry.enabled",
                new SettingDefinition("geopulse.weather.failed-target-retry.enabled", "true", ValueType.BOOLEAN, "weather", "Retry stale failed weather targets after cooldown"));
        SETTING_DEFINITIONS.put("weather.failed-target-retry.cooldown-hours",
                new SettingDefinition("geopulse.weather.failed-target-retry.cooldown-hours", "24", ValueType.INTEGER, "weather", "Hours before a failed weather target can be retried"));
        SETTING_DEFINITIONS.put("weather.open-meteo.connect-timeout-seconds",
                new SettingDefinition("geopulse.weather.open-meteo.connect-timeout-seconds", "5", ValueType.INTEGER, "weather", "Open-Meteo connection timeout in seconds"));
        SETTING_DEFINITIONS.put("weather.open-meteo.read-timeout-seconds",
                new SettingDefinition("geopulse.weather.open-meteo.read-timeout-seconds", "15", ValueType.INTEGER, "weather", "Open-Meteo read timeout in seconds"));
        SETTING_DEFINITIONS.put("weather.pirate.connect-timeout-seconds",
                new SettingDefinition("geopulse.weather.pirate.connect-timeout-seconds", "5", ValueType.INTEGER, "weather", "Pirate Weather connection timeout in seconds"));
        SETTING_DEFINITIONS.put("weather.pirate.read-timeout-seconds",
                new SettingDefinition("geopulse.weather.pirate.read-timeout-seconds", "15", ValueType.INTEGER, "weather", "Pirate Weather read timeout in seconds"));
        SETTING_DEFINITIONS.put("weather.targets.completed-retention-days",
                new SettingDefinition("geopulse.weather.targets.completed-retention-days", "7", ValueType.INTEGER, "weather", "Days to retain completed weather target records"));
        SETTING_DEFINITIONS.put("weather.targets.failed-retention-days",
                new SettingDefinition("geopulse.weather.targets.failed-retention-days", "30", ValueType.INTEGER, "weather", "Days to retain failed weather target records"));
        SETTING_DEFINITIONS.put("weather.targets.in-progress-timeout-minutes",
                new SettingDefinition("geopulse.weather.targets.in-progress-timeout-minutes", "60", ValueType.INTEGER, "weather", "Minutes before in-progress weather targets are considered stale"));

        // Map matching settings
        SETTING_DEFINITIONS.put("map-matching.enabled",
                new SettingDefinition("geopulse.timeline.map-matching.enabled", "false", ValueType.BOOLEAN, "map-matching", "Enable map matching globally"));
        SETTING_DEFINITIONS.put("map-matching.automatic.enabled",
                new SettingDefinition("geopulse.timeline.map-matching.automatic.enabled", "false", ValueType.BOOLEAN, "map-matching", "Automatically map-match stable new trips for all users"));
        SETTING_DEFINITIONS.put("map-matching.backfill.enabled",
                new SettingDefinition("geopulse.timeline.map-matching.backfill.enabled", "false", ValueType.BOOLEAN, "map-matching", "Discover and map-match historical trips for all users"));
        SETTING_DEFINITIONS.put("map-matching.automatic.quiet-period-minutes",
                new SettingDefinition("geopulse.timeline.map-matching.automatic.quiet-period-minutes", "15", ValueType.INTEGER, "map-matching", "Minutes after a trip ends before it is matched automatically"));
        SETTING_DEFINITIONS.put("map-matching.provider",
                new SettingDefinition("geopulse.timeline.map-matching.provider", "valhalla", ValueType.STRING, "map-matching", "Map matching provider"));
        SETTING_DEFINITIONS.put("map-matching.valhalla.base-url",
                new SettingDefinition("geopulse.timeline.map-matching.valhalla.base-url", "", ValueType.STRING, "map-matching", "Valhalla API base URL"));
        SETTING_DEFINITIONS.put("map-matching.valhalla.connect-timeout-seconds",
                new SettingDefinition("geopulse.timeline.map-matching.connect-timeout-seconds", "3", ValueType.INTEGER, "map-matching", "Valhalla connection timeout in seconds"));
        SETTING_DEFINITIONS.put("map-matching.valhalla.read-timeout-seconds",
                new SettingDefinition("geopulse.timeline.map-matching.read-timeout-seconds", "20", ValueType.INTEGER, "map-matching", "Valhalla read timeout in seconds"));
        SETTING_DEFINITIONS.put("map-matching.max-input-points",
                new SettingDefinition("geopulse.timeline.map-matching.max-input-points", "100", ValueType.INTEGER, "map-matching", "Maximum GPS points sent in each contiguous Valhalla trace chunk"));
        SETTING_DEFINITIONS.put("map-matching.max-trip-duration-hours",
                new SettingDefinition("geopulse.timeline.map-matching.max-trip-duration-hours", "24", ValueType.INTEGER, "map-matching", "Maximum trip duration eligible for map matching"));
        SETTING_DEFINITIONS.put("map-matching.worker.batch-size",
                new SettingDefinition("geopulse.timeline.map-matching.worker.batch-size", "5", ValueType.INTEGER, "map-matching", "Map matching targets processed per worker run"));
        SETTING_DEFINITIONS.put("map-matching.max-attempts",
                new SettingDefinition("geopulse.timeline.map-matching.max-attempts", "3", ValueType.INTEGER, "map-matching", "Maximum attempts per map matching target"));
        SETTING_DEFINITIONS.put("map-matching.quality.min-raw-distance-meters",
                new SettingDefinition("geopulse.timeline.map-matching.quality.min-raw-distance-meters", "500", ValueType.INTEGER, "map-matching", "Minimum raw chunk distance before matched-route quality checks apply"));
        SETTING_DEFINITIONS.put("map-matching.quality.min-distance-coverage-percent",
                new SettingDefinition("geopulse.timeline.map-matching.quality.min-distance-coverage-percent", "35", ValueType.INTEGER, "map-matching", "Minimum matched distance as a percent of raw chunk distance"));
        SETTING_DEFINITIONS.put("map-matching.quality.max-discontinuity-percent",
                new SettingDefinition("geopulse.timeline.map-matching.quality.max-discontinuity-percent", "10", ValueType.INTEGER, "map-matching", "Maximum unmatched gap distance between matched fragments as a percent of raw chunk distance"));
        SETTING_DEFINITIONS.put("map-matching.quality.max-short-discontinuity-meters",
                new SettingDefinition("geopulse.timeline.map-matching.quality.max-short-discontinuity-meters", "100", ValueType.INTEGER, "map-matching", "Minimum absolute unmatched gap allowance between matched fragments"));

        // Panoramax is a public, browser-facing STAC endpoint. Never store credentials here.
        SETTING_DEFINITIONS.put("panoramax.enabled",
                new SettingDefinition("geopulse.panoramax.enabled", "true", ValueType.BOOLEAN, "panoramax", "Enable Panoramax coverage on Timeline maps"));
        SETTING_DEFINITIONS.put("panoramax.endpoint",
                new SettingDefinition("geopulse.panoramax.endpoint", "https://api.panoramax.xyz/api", ValueType.STRING, "panoramax", "Public Panoramax STAC API endpoint"));

        // Import settings
        SETTING_DEFINITIONS.put("import.bulk-insert-batch-size",
                new SettingDefinition("geopulse.import.bulk-insert-batch-size", "500", ValueType.INTEGER, "import", "Bulk insert batch size"));
        SETTING_DEFINITIONS.put("import.merge-batch-size",
                new SettingDefinition("geopulse.import.merge-batch-size", "250", ValueType.INTEGER, "import", "Merge batch size"));
        SETTING_DEFINITIONS.put("import.large-file-threshold-mb",
                new SettingDefinition("geopulse.import.large-file-threshold-mb", "100", ValueType.INTEGER, "import", "Large file threshold (MB)"));
        SETTING_DEFINITIONS.put("import.temp-file-retention-hours",
                new SettingDefinition("geopulse.import.temp-file-retention-hours", "24", ValueType.INTEGER, "import", "Temp file retention (hours)"));
        SETTING_DEFINITIONS.put("import.drop-folder.enabled",
                new SettingDefinition("geopulse.import.drop-folder.enabled", "false", ValueType.BOOLEAN, "import", "Enable drop folder imports (requires restart)"));
        SETTING_DEFINITIONS.put("import.drop-folder.path",
                new SettingDefinition("geopulse.import.drop-folder.path", "/data/geopulse-import", ValueType.STRING, "import", "Drop folder path (requires restart)"));
        SETTING_DEFINITIONS.put("import.drop-folder.poll-interval-seconds",
                new SettingDefinition("geopulse.import.drop-folder.poll-interval-seconds", "10", ValueType.INTEGER, "import", "Drop folder scan interval (seconds, requires restart)"));
        SETTING_DEFINITIONS.put("import.drop-folder.stable-age-seconds",
                new SettingDefinition("geopulse.import.drop-folder.stable-age-seconds", "10", ValueType.INTEGER, "import", "Min file age before import (seconds, requires restart)"));
        SETTING_DEFINITIONS.put("import.drop-folder.geopulse-max-size-mb",
                new SettingDefinition("geopulse.import.drop-folder.geopulse-max-size-mb", "200", ValueType.INTEGER, "import", "Max GeoPulse ZIP size for drop imports (MB, requires restart)"));

        // Chunked upload settings
        SETTING_DEFINITIONS.put("import.chunk-size-mb",
                new SettingDefinition("geopulse.import.chunk-size-mb", "50", ValueType.INTEGER, "import", "Size of each upload chunk in megabytes"));
        SETTING_DEFINITIONS.put("import.max-file-size-gb",
                new SettingDefinition("geopulse.import.max-file-size-gb", "10", ValueType.INTEGER, "import", "Maximum file size allowed (GB)"));
        SETTING_DEFINITIONS.put("import.upload-timeout-hours",
                new SettingDefinition("geopulse.import.upload-timeout-hours", "2", ValueType.INTEGER, "import", "Upload session timeout (hours)"));
        SETTING_DEFINITIONS.put("import.transaction-timeout-minutes",
                new SettingDefinition("geopulse.import.transaction-timeout-minutes", "1440", ValueType.INTEGER, "import", "Maximum transaction duration for one import job"));
        SETTING_DEFINITIONS.put("import.upload-cleanup-minutes",
                new SettingDefinition("geopulse.import.upload-cleanup-minutes", "15", ValueType.INTEGER, "import", "How often expired chunked upload sessions are cleaned up"));

        // GeoNames import settings
        SETTING_DEFINITIONS.put("import.geonames.cities.enabled",
                new SettingDefinition("geopulse.geonames.import.enabled", "true", ValueType.BOOLEAN, "import", "Enable GeoNames city dataset import"));
        SETTING_DEFINITIONS.put("import.geonames.cities.url",
                new SettingDefinition("geopulse.geonames.import.url", "https://download.geonames.org/export/dump/cities500.zip", ValueType.STRING, "import", "GeoNames city dataset archive URL"));
        SETTING_DEFINITIONS.put("import.geonames.cities.batch-size",
                new SettingDefinition("geopulse.geonames.import.batch-size", "1000", ValueType.INTEGER, "import", "GeoNames city import batch size"));
        SETTING_DEFINITIONS.put("import.geonames.cities.min-row-threshold",
                new SettingDefinition("geopulse.geonames.import.min-row-threshold", "100000", ValueType.INTEGER, "import", "Minimum staged GeoNames city rows required before replacing data"));
        SETTING_DEFINITIONS.put("import.geonames.cities.force-refresh",
                new SettingDefinition("geopulse.geonames.import.force-refresh", "false", ValueType.BOOLEAN, "import", "Reimport GeoNames city data even when existing data passes the threshold"));
        SETTING_DEFINITIONS.put("import.geonames.cities.connect-timeout-seconds",
                new SettingDefinition("geopulse.geonames.import.connect-timeout-seconds", "20", ValueType.INTEGER, "import", "GeoNames city download connection timeout in seconds"));
        SETTING_DEFINITIONS.put("import.geonames.cities.read-timeout-seconds",
                new SettingDefinition("geopulse.geonames.import.read-timeout-seconds", "300", ValueType.INTEGER, "import", "GeoNames city download read timeout in seconds"));
        SETTING_DEFINITIONS.put("import.geonames.countries.enabled",
                new SettingDefinition("geopulse.geonames.country-import.enabled", "true", ValueType.BOOLEAN, "import", "Enable GeoNames country dataset import"));
        SETTING_DEFINITIONS.put("import.geonames.countries.url",
                new SettingDefinition("geopulse.geonames.country-import.url", "https://download.geonames.org/export/dump/countryInfo.txt", ValueType.STRING, "import", "GeoNames country dataset URL"));
        SETTING_DEFINITIONS.put("import.geonames.countries.batch-size",
                new SettingDefinition("geopulse.geonames.country-import.batch-size", "200", ValueType.INTEGER, "import", "GeoNames country import batch size"));
        SETTING_DEFINITIONS.put("import.geonames.countries.min-row-threshold",
                new SettingDefinition("geopulse.geonames.country-import.min-row-threshold", "200", ValueType.INTEGER, "import", "Minimum staged GeoNames country rows required before replacing data"));
        SETTING_DEFINITIONS.put("import.geonames.countries.force-refresh",
                new SettingDefinition("geopulse.geonames.country-import.force-refresh", "false", ValueType.BOOLEAN, "import", "Reimport GeoNames country data even when existing data passes the threshold"));
        SETTING_DEFINITIONS.put("import.geonames.countries.connect-timeout-seconds",
                new SettingDefinition("geopulse.geonames.country-import.connect-timeout-seconds", "20", ValueType.INTEGER, "import", "GeoNames country download connection timeout in seconds"));
        SETTING_DEFINITIONS.put("import.geonames.countries.read-timeout-seconds",
                new SettingDefinition("geopulse.geonames.country-import.read-timeout-seconds", "120", ValueType.INTEGER, "import", "GeoNames country download read timeout in seconds"));

        // Streaming batch sizes for each format
        SETTING_DEFINITIONS.put("import.geojson-streaming-batch-size",
                new SettingDefinition("geopulse.import.geojson.streaming-batch-size", "500", ValueType.INTEGER, "import", "GeoJSON streaming parser batch size"));
        SETTING_DEFINITIONS.put("import.googletimeline-streaming-batch-size",
                new SettingDefinition("geopulse.import.googletimeline.streaming-batch-size", "500", ValueType.INTEGER, "import", "Google Timeline streaming parser batch size"));
        SETTING_DEFINITIONS.put("import.gpx-streaming-batch-size",
                new SettingDefinition("geopulse.import.gpx.streaming-batch-size", "500", ValueType.INTEGER, "import", "GPX streaming parser batch size"));
        SETTING_DEFINITIONS.put("import.csv-streaming-batch-size",
                new SettingDefinition("geopulse.import.csv.streaming-batch-size", "500", ValueType.INTEGER, "import", "CSV streaming parser batch size"));
        SETTING_DEFINITIONS.put("import.owntracks-streaming-batch-size",
                new SettingDefinition("geopulse.import.owntracks.streaming-batch-size", "500", ValueType.INTEGER, "import", "OwnTracks streaming parser batch size"));

        // Export settings
        SETTING_DEFINITIONS.put("export.max-jobs-per-user",
                new SettingDefinition("geopulse.export.max-jobs-per-user", "5", ValueType.INTEGER, "export", "Maximum export jobs per user"));
        SETTING_DEFINITIONS.put("export.job-expiry-hours",
                new SettingDefinition("geopulse.export.job-expiry-hours", "24", ValueType.INTEGER, "export", "Hours before export jobs expire"));
        SETTING_DEFINITIONS.put("export.concurrent-jobs-limit",
                new SettingDefinition("geopulse.export.concurrent-jobs-limit", "3", ValueType.INTEGER, "export", "Maximum concurrent export jobs to process"));
        SETTING_DEFINITIONS.put("export.batch-size",
                new SettingDefinition("geopulse.export.batch-size", "1000", ValueType.INTEGER, "export", "Default batch size for streaming exports"));
        SETTING_DEFINITIONS.put("export.trip-point-limit",
                new SettingDefinition("geopulse.export.trip-point-limit", "10000", ValueType.INTEGER, "export", "Maximum GPS points per trip export"));
        SETTING_DEFINITIONS.put("export.temp-file-retention-hours",
                new SettingDefinition("geopulse.export.temp-file-retention-hours", "24", ValueType.INTEGER, "export", "Temp file retention (hours)"));

        // Full backup settings
        SETTING_DEFINITIONS.put("backup.password",
                new SettingDefinition("geopulse.backup.password", "", ValueType.ENCRYPTED, "backup", "Full backup password; keep a recovery copy outside GeoPulse"));
        SETTING_DEFINITIONS.put("backup.scheduled.enabled",
                new SettingDefinition("geopulse.backup.scheduled.enabled", "false", ValueType.BOOLEAN, "backup", "Enable scheduled full backups"));
        SETTING_DEFINITIONS.put("backup.scheduled.cron",
                new SettingDefinition("geopulse.backup.scheduled.cron", "0 0 3 * * ?", ValueType.STRING, "backup", "Cron expression for scheduled full backups"));
        SETTING_DEFINITIONS.put("backup.local.path",
                new SettingDefinition("geopulse.backup.local.path", "/data/geopulse-backups", ValueType.STRING, "backup", "Local folder path for encrypted full backup files"));
        SETTING_DEFINITIONS.put("backup.retention.count",
                new SettingDefinition("geopulse.backup.retention.count", "7", ValueType.INTEGER, "backup", "Number of local full backups to retain"));
        SETTING_DEFINITIONS.put("backup.operation.timeout-minutes",
                new SettingDefinition("geopulse.backup.operation.timeout-minutes", "120", ValueType.INTEGER, "backup", "Maximum duration for full backup and restore operations"));
        SETTING_DEFINITIONS.put("backup.health.max-age-days",
                new SettingDefinition("geopulse.backup.health.max-age-days", "2", ValueType.INTEGER, "backup", "Maximum age of the latest local backup before an alert"));
        SETTING_DEFINITIONS.put("backup.health.apprise.enabled",
                new SettingDefinition("geopulse.backup.health.apprise.enabled", "false", ValueType.BOOLEAN, "backup", "Send backup health alerts through Apprise"));
        SETTING_DEFINITIONS.put("backup.health.apprise.routing-mode",
                new SettingDefinition("geopulse.backup.health.apprise.routing-mode", "URLS", ValueType.STRING, "backup", "Apprise routing mode for backup health alerts"));
        SETTING_DEFINITIONS.put("backup.health.apprise.destination",
                new SettingDefinition("geopulse.backup.health.apprise.destination", "", ValueType.STRING, "backup", "Apprise destination URLs for backup health alerts"));
        SETTING_DEFINITIONS.put("backup.health.apprise.config-key",
                new SettingDefinition("geopulse.backup.health.apprise.config-key", "", ValueType.STRING, "backup", "Apprise config key for backup health alerts"));
        SETTING_DEFINITIONS.put("backup.health.apprise.tag",
                new SettingDefinition("geopulse.backup.health.apprise.tag", "", ValueType.STRING, "backup", "Optional Apprise tag for backup health alerts"));

        // System performance
        SETTING_DEFINITIONS.put(DEFAULT_DISTANCE_UNIT_KEY,
                new SettingDefinition("geopulse.user.default-distance-unit", "KILOMETERS", ValueType.STRING, "system", "Default distance unit for newly created users"));
        SETTING_DEFINITIONS.put(DEFAULT_TEMPERATURE_UNIT_KEY,
                new SettingDefinition("geopulse.user.default-temperature-unit", "CELSIUS", ValueType.STRING, "system", "Default temperature unit for newly created users"));
        SETTING_DEFINITIONS.put("system.timeline.processing.thread-pool-size",
                new SettingDefinition("geopulse.timeline.processing.thread-pool-size", "2", ValueType.INTEGER, "system", "Timeline processing threads"));
        SETTING_DEFINITIONS.put("system.timeline.view.item-limit",
                new SettingDefinition("geopulse.timeline.view.item-limit", "150", ValueType.INTEGER, "system", "Max timeline items in view"));
        SETTING_DEFINITIONS.put("system.version-check.github-api-url",
                new SettingDefinition("geopulse.version-check.github-api-url", "https://api.github.com/repos/tess1o/geopulse/releases/latest", ValueType.STRING, "system", "GitHub API URL used to check for GeoPulse updates"));
        SETTING_DEFINITIONS.put("system.version-check.release-url",
                new SettingDefinition("geopulse.version-check.release-url", "https://github.com/tess1o/geopulse/releases", ValueType.STRING, "system", "Fallback release page URL for update notifications"));
        SETTING_DEFINITIONS.put("system.version-check.cache-ttl-minutes",
                new SettingDefinition("geopulse.version-check.cache-ttl-minutes", "60", ValueType.INTEGER, "system", "Minutes to cache version update checks"));
        SETTING_DEFINITIONS.put("system.version-check.connect-timeout-seconds",
                new SettingDefinition("geopulse.version-check.connect-timeout-seconds", "5", ValueType.INTEGER, "system", "Version check connection timeout in seconds"));
        SETTING_DEFINITIONS.put("system.version-check.read-timeout-seconds",
                new SettingDefinition("geopulse.version-check.read-timeout-seconds", "8", ValueType.INTEGER, "system", "Version check read timeout in seconds"));
        SETTING_DEFINITIONS.put("system.water-dataset.url",
                new SettingDefinition("geopulse.water-dataset.url", "https://github.com/tess1o/GeoPulse/releases/download/water-surfaces-v1/geopulse-water-surfaces-v1.copy.gz", ValueType.STRING, "system", "Water dataset archive URL used for Boat setup"));
        SETTING_DEFINITIONS.put("system.water-dataset.sha256",
                new SettingDefinition("geopulse.water-dataset.sha256", "", ValueType.STRING, "system", "Expected SHA-256 checksum for the water dataset archive"));
        SETTING_DEFINITIONS.put("system.water-dataset.auto-import",
                new SettingDefinition("geopulse.water-dataset.auto-import", "true", ValueType.BOOLEAN, "system", "Automatically import the Boat water dataset when needed"));
        SETTING_DEFINITIONS.put("system.water-dataset.connect-timeout-seconds",
                new SettingDefinition("geopulse.water-dataset.connect-timeout-seconds", "30", ValueType.INTEGER, "system", "Water dataset download connection timeout in seconds"));
        SETTING_DEFINITIONS.put("system.water-dataset.download-timeout-hours",
                new SettingDefinition("geopulse.water-dataset.download-timeout-hours", "6", ValueType.INTEGER, "system", "Maximum duration for a water dataset download"));
        SETTING_DEFINITIONS.put("system.water-dataset.download-stall-timeout-seconds",
                new SettingDefinition("geopulse.water-dataset.download-stall-timeout-seconds", "120", ValueType.INTEGER, "system", "Seconds without downloaded bytes before the water dataset download is treated as stalled"));
        SETTING_DEFINITIONS.put("system.water-dataset.setup-start-timeout-minutes",
                new SettingDefinition("geopulse.water-dataset.setup-start-timeout-minutes", "5", ValueType.INTEGER, "system", "Minutes before a queued Boat setup job is considered failed to start"));
        SETTING_DEFINITIONS.put("system.notifications.apprise.enabled",
                new SettingDefinition("geopulse.notifications.apprise.enabled", "false", ValueType.BOOLEAN, "system", "Enable/disable Apprise external notifications"));
        SETTING_DEFINITIONS.put("system.notifications.apprise.api-url",
                new SettingDefinition("geopulse.notifications.apprise.api-url", "", ValueType.STRING, "system", "Apprise API base URL (for example http://apprise-api:8000)"));
        SETTING_DEFINITIONS.put("system.notifications.apprise.auth-token",
                new SettingDefinition("geopulse.notifications.apprise.auth-token", "", ValueType.ENCRYPTED, "system", "Optional Apprise API key/token"));
        SETTING_DEFINITIONS.put("system.notifications.apprise.timeout-ms",
                new SettingDefinition("geopulse.notifications.apprise.timeout-ms", "5000", ValueType.INTEGER, "system", "Apprise HTTP timeout in milliseconds"));
        SETTING_DEFINITIONS.put("system.notifications.apprise.verify-tls",
                new SettingDefinition("geopulse.notifications.apprise.verify-tls", "true", ValueType.BOOLEAN, "system", "Verify TLS certificates when connecting to Apprise"));
        SETTING_DEFINITIONS.put("system.notifications.geofence-events.cleanup.enabled",
                new SettingDefinition("geopulse.notifications.geofence-events.cleanup.enabled", "true", ValueType.BOOLEAN, "system", "Enable scheduled cleanup of old geofence notification events"));
        SETTING_DEFINITIONS.put("system.notifications.geofence-events.retention-days",
                new SettingDefinition("geopulse.notifications.geofence-events.retention-days", "90", ValueType.INTEGER, "system", "Delete geofence events older than N days"));
        SETTING_DEFINITIONS.put("system.notifications.user-notifications.cleanup.enabled",
                new SettingDefinition("geopulse.notifications.user-notifications.cleanup.enabled", "true", ValueType.BOOLEAN, "system", "Enable scheduled cleanup of old user inbox notifications"));
        SETTING_DEFINITIONS.put("system.notifications.user-notifications.retention-days",
                new SettingDefinition("geopulse.notifications.user-notifications.retention-days", "90", ValueType.INTEGER, "system", "Delete user inbox notifications older than N days"));
        SETTING_DEFINITIONS.put(APPLICATION_LOG_LEVEL_KEY,
                new SettingDefinition("geopulse.log.level", "inherit", ValueType.STRING, "system", "Application log level: ERROR, WARN, INFO, or DEBUG; reset to inherit the environment/default"));

        // AI Assistant settings
        SETTING_DEFINITIONS.put("ai.default-system-message",
                new SettingDefinition("geopulse.ai.default-system-message", "", ValueType.STRING, "ai", "Global default system message for AI assistant (empty = use built-in default)"));
        SETTING_DEFINITIONS.put("ai.logging.enabled",
                new SettingDefinition("geopulse.ai.logging.enabled", "false", ValueType.BOOLEAN, "ai", "Enable detailed AI request/response logging for debugging"));
        SETTING_DEFINITIONS.put("ai.chat-memory.max-messages",
                new SettingDefinition("geopulse.ai.chat-memory.max-messages", "10", ValueType.INTEGER, "ai", "Maximum number of messages to keep in conversation history per user"));
        SETTING_DEFINITIONS.put("ai.tool-result.max-length",
                new SettingDefinition("geopulse.ai.tool-result.max-length", "12000", ValueType.INTEGER, "ai", "Maximum characters in tool results (prevents token limit errors)"));
    }

    @Inject
    public SystemSettingsService(
            SystemSettingsRepository repository,
            AIEncryptionService encryptionService,
            Event<WeatherSettingsChangedEvent> weatherSettingsChangedEvent,
            Event<MapMatchingSettingsChangedEvent> mapMatchingSettingsChangedEvent,
            Event<LoggingSettingsChangedEvent> loggingSettingsChangedEvent,
            TransactionSynchronizationRegistry transactions,
            @ConfigProperty(name = "geopulse.settings.cache.enabled", defaultValue = "true") boolean cacheEnabled,
            @ConfigProperty(name = "geopulse.settings.cache.ttl", defaultValue = "1h") Duration cacheTtl) {
        this.repository = repository;
        this.encryptionService = encryptionService;
        this.weatherSettingsChangedEvent = weatherSettingsChangedEvent;
        this.mapMatchingSettingsChangedEvent = mapMatchingSettingsChangedEvent;
        this.loggingSettingsChangedEvent = loggingSettingsChangedEvent;
        this.transactions = transactions;
        this.cacheTtlNanos = cacheTtlNanos(cacheEnabled, cacheTtl);
        this.config = ConfigProvider.getConfig();
    }

    // Retained for focused unit tests and non-CDI callers that predate the
    // map-matching settings event. CDI always uses the @Inject constructor.
    // These read the database on every call, as they did before the cache existed.
    public SystemSettingsService(
            SystemSettingsRepository repository,
            AIEncryptionService encryptionService,
            Event<WeatherSettingsChangedEvent> weatherSettingsChangedEvent) {
        this(repository, encryptionService, weatherSettingsChangedEvent, null);
    }

    public SystemSettingsService(
            SystemSettingsRepository repository,
            AIEncryptionService encryptionService,
            Event<WeatherSettingsChangedEvent> weatherSettingsChangedEvent,
            Event<MapMatchingSettingsChangedEvent> mapMatchingSettingsChangedEvent) {
        this(repository, encryptionService, weatherSettingsChangedEvent, mapMatchingSettingsChangedEvent, null,
                null, false, Duration.ZERO);
    }

    private static long cacheTtlNanos(boolean enabled, Duration ttl) {
        if (!enabled || ttl == null || ttl.isNegative() || ttl.isZero()) {
            return 0;
        }
        return (ttl.compareTo(MAX_CACHE_TTL) > 0 ? MAX_CACHE_TTL : ttl).toNanos();
    }

    @PostConstruct
    void logCacheConfiguration() {
        if (cacheTtlNanos > 0) {
            log.info("System settings cache enabled with TTL {}", Duration.ofNanos(cacheTtlNanos));
        } else {
            log.info("System settings cache disabled: every settings read queries the database");
        }
    }

    /**
     * Drop every cached settings lookup. Settings changed through this service are evicted automatically; call this
     * after changing the system_settings table any other way.
     */
    public void invalidateCache() {
        cacheGeneration.incrementAndGet();
        cache.clear();
    }

    /**
     * Get a setting value. Checks DB first, falls back to env var.
     */
    public String getString(String key) {
        return getValue(key);
    }

    public boolean getBoolean(String key) {
        String value = getValue(key);
        return Boolean.parseBoolean(value);
    }

    public int getInteger(String key) {
        String value = getValue(key);
        try {
            return Integer.parseInt(value);
        } catch (NumberFormatException e) {
            log.warn("Invalid integer value for setting {}: {}", key, value);
            SettingDefinition def = SETTING_DEFINITIONS.get(key);
            return def != null ? Integer.parseInt(def.defaultValue()) : 0;
        }
    }

    public DistanceUnit getDefaultDistanceUnit() {
        return parseDistanceUnitOrDefault(getValue(DEFAULT_DISTANCE_UNIT_KEY));
    }

    public TemperatureUnit getDefaultTemperatureUnit() {
        return parseTemperatureUnitOrDefault(getValue(DEFAULT_TEMPERATURE_UNIT_KEY));
    }

    public Map<String, SettingDefinition> getSettingDefinitions() {
        return Collections.unmodifiableMap(SETTING_DEFINITIONS);
    }

    public boolean isSensitiveForAudit(String key) {
        SettingDefinition definition = SETTING_DEFINITIONS.get(key);
        return APPRISE_DESTINATION_KEY.equals(key)
                || (definition != null && definition.valueType() == ValueType.ENCRYPTED);
    }

    public void validateValueForImport(String key, String value) {
        SettingDefinition def = SETTING_DEFINITIONS.get(key);
        if (def == null) {
            throw new IllegalArgumentException("Unknown setting key: " + key);
        }
        if (APPLICATION_LOG_LEVEL_KEY.equals(key)) {
            value = value == null ? "" : value.trim().toUpperCase(Locale.ROOT);
        }
        validateValue(value, def.valueType());
        validateSettingConstraints(key, value);
    }

    /**
     * Get value with DB-first, env-fallback pattern.
     */
    private String getValue(String key) {
        // Check DB first
        Optional<StoredSetting> dbSetting = lookup(key);
        if (dbSetting.isPresent()) {
            StoredSetting stored = dbSetting.get();

            // Decrypt if type is ENCRYPTED. The cache keeps the encrypted form, so secrets are not held in plain text.
            if (stored.valueType() == ValueType.ENCRYPTED) {
                try {
                    String decrypted = encryptionService.decrypt(
                            stored.value(),
                            stored.encryptionKeyId()
                    );
                    return decrypted;
                } catch (Exception e) {
                    log.error("Failed to decrypt setting {}: {}", key, e.getMessage());
                    throw new SettingDecryptionFailedException("Decryption failed for setting: " + key, e);
                }
            }

            return stored.value();
        }

        // Fall back to env var
        SettingDefinition def = SETTING_DEFINITIONS.get(key);
        if (def != null) {
            String envValue = config.getOptionalValue(def.envVarName(), String.class)
                    .orElse(def.defaultValue());
            envValue = normalizeConfigFallbackValue(envValue);
            if (DEFAULT_DISTANCE_UNIT_KEY.equals(key)) {
                envValue = parseDistanceUnitOrDefault(envValue).name();
            }
            if (DEFAULT_TEMPERATURE_UNIT_KEY.equals(key)) {
                envValue = parseTemperatureUnitOrDefault(envValue).name();
            }
            return envValue;
        }

        log.warn("Unknown setting key: {}", key);
        return "";
    }

    /**
     * The database row for a setting, from the cache when it holds a fresh entry.
     */
    private Optional<StoredSetting> lookup(String key) {
        if (cacheTtlNanos <= 0) {
            return load(key);
        }
        long now = nanoTime.getAsLong();
        CachedLookup cached = cache.get(key);
        if (cached != null && now - cached.expiresAtNanos() < 0) {
            return cached.stored();
        }

        long generation = cacheGeneration.get();
        Optional<StoredSetting> loaded = load(key);
        if (pendingWrites.get() == 0 && cacheGeneration.get() == generation) {
            CachedLookup entry = new CachedLookup(loaded, now + cacheTtlNanos);
            cache.put(key, entry);
            // A write that began after the check above may have evicted this key before the put: undo the put.
            if (pendingWrites.get() != 0 || cacheGeneration.get() != generation) {
                cache.remove(key, entry);
            }
        }
        return loaded;
    }

    private Optional<StoredSetting> load(String key) {
        return repository.findByKey(key)
                .map(entity -> new StoredSetting(entity.getValue(), entity.getValueType(), entity.getEncryptionKeyId()));
    }

    /**
     * Run a change to one setting row so the cache cannot keep the old value. The key is evicted now, nothing is
     * cached while the change is pending, and the key is evicted again when the transaction commits or rolls back.
     * Observers of the change events that run before that still read the committed row, because a pending write
     * bypasses the cache.
     */
    private void writeSetting(String key, Runnable write) {
        pendingWrites.incrementAndGet();
        cacheGeneration.incrementAndGet();
        cache.remove(key);
        boolean endsWithTransaction = endWriteWhenTransactionCompletes(key);
        try {
            write.run();
        } finally {
            if (!endsWithTransaction) {
                endWrite(key);
            }
        }
    }

    private boolean endWriteWhenTransactionCompletes(String key) {
        if (transactions == null) {
            return false;
        }
        try {
            if (transactions.getTransactionStatus() != Status.STATUS_ACTIVE) {
                return false;
            }
            transactions.registerInterposedSynchronization(new Synchronization() {
                @Override
                public void beforeCompletion() {
                }

                @Override
                public void afterCompletion(int status) {
                    endWrite(key);
                }
            });
            return true;
        } catch (RuntimeException e) {
            log.warn("Could not tie settings cache eviction for {} to the transaction; evicting right after the write",
                    key, e);
            return false;
        }
    }

    private void endWrite(String key) {
        cacheGeneration.incrementAndGet();
        cache.remove(key);
        pendingWrites.decrementAndGet();
    }

    /**
     * Get the default value (from env var or hardcoded default).
     */
    public String getDefaultValue(String key) {
        SettingDefinition def = SETTING_DEFINITIONS.get(key);
        if (def != null) {
            String defaultValue = config.getOptionalValue(def.envVarName(), String.class)
                    .orElse(def.defaultValue());
            defaultValue = normalizeConfigFallbackValue(defaultValue);
            if (DEFAULT_DISTANCE_UNIT_KEY.equals(key)) {
                return parseDistanceUnitOrDefault(defaultValue).name();
            }
            if (DEFAULT_TEMPERATURE_UNIT_KEY.equals(key)) {
                return parseTemperatureUnitOrDefault(defaultValue).name();
            }
            return defaultValue;
        }
        return "";
    }

    private String normalizeConfigFallbackValue(String value) {
        if (value == null) {
            return "";
        }
        if (value.length() >= 2 && value.startsWith("\"") && value.endsWith("\"")) {
            return value.substring(1, value.length() - 1);
        }
        return value;
    }

    /**
     * Check if a setting is using the default value (not overridden in DB).
     */
    public boolean isDefault(String key) {
        return lookup(key).isEmpty();
    }

    /**
     * Set a setting value in DB.
     */
    @Transactional
    public void setValue(String key, String value, UUID updatedBy) {
        SettingDefinition def = SETTING_DEFINITIONS.get(key);
        if (def == null) {
            throw new IllegalArgumentException("Unknown setting key: " + key);
        }

        if (APPLICATION_LOG_LEVEL_KEY.equals(key)) {
            value = value == null ? "" : value.trim().toUpperCase(Locale.ROOT);
        }

        // Validate value type
        validateValue(value, def.valueType());
        validateSettingConstraints(key, value);
        if (DEFAULT_DISTANCE_UNIT_KEY.equals(key)) {
            value = parseDistanceUnit(value).name();
        }
        if (DEFAULT_TEMPERATURE_UNIT_KEY.equals(key)) {
            value = parseTemperatureUnit(value).name();
        }

        // Encrypt if type is ENCRYPTED
        String storedValue = value;
        String keyId = null;
        if (def.valueType() == ValueType.ENCRYPTED) {
            storedValue = encryptionService.encrypt(value);
            keyId = encryptionService.getCurrentKeyId();
        }

        String valueToStore = storedValue;
        String encryptionKeyId = keyId;
        writeSetting(key, () -> {
            Optional<SystemSettingsEntity> existing = repository.findByKey(key);
            if (existing.isPresent()) {
                SystemSettingsEntity entity = existing.get();
                entity.setValue(valueToStore);
                entity.setUpdatedBy(updatedBy);
                entity.setUpdatedAt(Instant.now());
                entity.setEncryptionKeyId(encryptionKeyId);
            } else {
                SystemSettingsEntity entity = SystemSettingsEntity.builder()
                        .key(key)
                        .value(valueToStore)
                        .valueType(def.valueType())
                        .category(def.category())
                        .description(def.description())
                        .updatedBy(updatedBy)
                        .updatedAt(Instant.now())
                        .encryptionKeyId(encryptionKeyId)
                        .build();
                repository.persist(entity);
            }
        });

        log.info("Setting {} updated by user {}", key, updatedBy);
        fireWeatherSettingsChanged(key);
        fireMapMatchingSettingsChanged(key);
        fireLoggingSettingsChanged(key);
    }

    /**
     * Reset a setting to default (delete from DB).
     */
    @Transactional
    public void resetToDefault(String key) {
        writeSetting(key, () -> repository.deleteByKey(key));
        log.info("Setting {} reset to default", key);
        fireWeatherSettingsChanged(key);
        fireMapMatchingSettingsChanged(key);
        fireLoggingSettingsChanged(key);
    }

    private void fireWeatherSettingsChanged(String key) {
        if (key != null && key.startsWith("weather.")) {
            weatherSettingsChangedEvent.fire(new WeatherSettingsChangedEvent(key));
        }
    }

    private void fireMapMatchingSettingsChanged(String key) {
        if (key != null && key.startsWith("map-matching.")) {
            if (mapMatchingSettingsChangedEvent != null) {
                mapMatchingSettingsChangedEvent.fire(new MapMatchingSettingsChangedEvent(key));
            }
        }
    }

    private void fireLoggingSettingsChanged(String key) {
        if (key != null && key.startsWith("system.logging.") && loggingSettingsChangedEvent != null) {
            loggingSettingsChangedEvent.fire(new LoggingSettingsChangedEvent(key));
        }
    }

    /**
     * Get all settings for a category.
     */
    public List<SettingInfo> getSettingsByCategory(String category) {
        List<SettingInfo> result = new ArrayList<>();

        for (Map.Entry<String, SettingDefinition> entry : SETTING_DEFINITIONS.entrySet()) {
            String key = entry.getKey();
            SettingDefinition def = entry.getValue();

            if (def.category().equals(category)) {
                String currentValue = getValue(key);
                String defaultValue = getDefaultValue(key);
                boolean isDefault = isDefault(key);

                // Mask encrypted values in API responses
                String displayValue = currentValue;
                String displayDefault = defaultValue;

                if (def.valueType() == ValueType.ENCRYPTED) {
                    displayValue = currentValue.isEmpty() ? "" : "********";
                    displayDefault = defaultValue.isEmpty() ? "" : "********";
                }

                result.add(new SettingInfo(
                        key,
                        displayValue,
                        def.valueType(),
                        def.category(),
                        def.description(),
                        isDefault,
                        displayDefault
                ));
            }
        }

        if ("import".equals(category)) {
            String identity = ProcessIdentity.describe();
            result.add(new SettingInfo(
                    IMPORT_DROP_FOLDER_IDENTITY_KEY,
                    identity,
                    ValueType.STRING,
                    "import",
                    "Effective user/group running GeoPulse (read-only)",
                    true,
                    identity
            ));
        }

        return result;
    }

    /**
     * Get all settings grouped by category.
     */
    public Map<String, List<SettingInfo>> getAllSettings() {
        Map<String, List<SettingInfo>> result = new LinkedHashMap<>();

        for (String category : List.of("auth", "geocoding", "weather", "poi", "map-matching", "panoramax", "ai", "gps", "import", "export", "system")) {
            result.put(category, getSettingsByCategory(category));
        }

        return result;
    }

    private void validateValue(String value, ValueType type) {
        switch (type) {
            case BOOLEAN:
                if (!value.equalsIgnoreCase("true") && !value.equalsIgnoreCase("false")) {
                    throw new IllegalArgumentException("Invalid boolean value: " + value);
                }
                break;
            case INTEGER:
                try {
                    Integer.parseInt(value);
                } catch (NumberFormatException e) {
            throw new IllegalArgumentException("Invalid integer value: " + value, e);
                }
                break;
            case STRING:
            case ENCRYPTED:
                // Any string is valid
                break;
        }
    }

    private void validateSettingConstraints(String key, String value) {
        if (APPLICATION_LOG_LEVEL_KEY.equals(key)
                && !Set.of("ERROR", "WARN", "INFO", "DEBUG").contains(value.toUpperCase(Locale.ROOT))) {
            throw new IllegalArgumentException("Setting " + key + " must be ERROR, WARN, INFO, or DEBUG; use reset to inherit");
        }
        if ("system.notifications.geofence-events.retention-days".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 1) {
                throw new IllegalArgumentException("Setting " + key + " must be at least 1 day");
            }
        }
        if ("system.notifications.user-notifications.retention-days".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 1) {
                throw new IllegalArgumentException("Setting " + key + " must be at least 1 day");
            }
        }
        if (DEFAULT_DISTANCE_UNIT_KEY.equals(key)) {
            parseDistanceUnit(value);
        }
        if (DEFAULT_TEMPERATURE_UNIT_KEY.equals(key)) {
            parseTemperatureUnit(value);
        }
        if ("weather.ongoing.interval-minutes".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 30) {
                throw new IllegalArgumentException("Setting " + key + " must be at least 30 minutes");
            }
        }
        if ("weather.quota.daily-request-limit".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 0) {
                throw new IllegalArgumentException("Setting " + key + " must be zero or greater");
            }
        }
        if ("weather.quota.ongoing-reserve".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 0) {
                throw new IllegalArgumentException("Setting " + key + " must be zero or greater");
            }
        }
        if ("weather.coordinate-precision".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 0 || parsed > 5) {
                throw new IllegalArgumentException("Setting " + key + " must be between 0 and 5");
            }
        }
        if (key.startsWith("weather.") && SETTING_DEFINITIONS.get(key).valueType() == ValueType.INTEGER
                && !"weather.quota.daily-request-limit".equals(key)
                && !"weather.quota.ongoing-reserve".equals(key)
                && !"weather.coordinate-precision".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed < 1) {
                throw new IllegalArgumentException("Setting " + key + " must be at least 1");
            }
        }
        if (key.startsWith("weather.") && (key.endsWith("-url") || key.endsWith(".url"))) {
            validateOptionalHttpUrl(key, value);
        }
        if ("panoramax.endpoint".equals(key)) {
            validateOptionalHttpUrl(key, value);
        }
        if ("weather.primary-provider".equals(key) || "weather.secondary-provider".equals(key)) {
            String normalized = value == null ? "" : value.trim().replace('-', '_').toUpperCase(Locale.ROOT);
            if (!normalized.isBlank()
                    && !normalized.equals("OPEN_METEO")
                    && !normalized.equals("PIRATE_WEATHER")) {
                throw new IllegalArgumentException("Setting " + key + " must be OPEN_METEO, PIRATE_WEATHER, or empty");
            }
        }
        if ("map-matching.provider".equals(key)) {
            String normalized = value == null ? "" : value.trim().toLowerCase(Locale.ROOT);
            if (!"valhalla".equals(normalized)) {
                throw new IllegalArgumentException("Setting " + key + " must be valhalla");
            }
        }
        if ("map-matching.valhalla.base-url".equals(key)) {
            String normalized = value == null ? "" : value.trim();
            if (!normalized.isBlank()
                    && !normalized.startsWith("http://")
                    && !normalized.startsWith("https://")) {
                throw new IllegalArgumentException("Setting " + key + " must start with http:// or https://");
            }
        }
        if (key.startsWith("map-matching.") && SETTING_DEFINITIONS.get(key).valueType() == ValueType.INTEGER) {
            int parsed = Integer.parseInt(value);
            if (parsed < 1) {
                throw new IllegalArgumentException("Setting " + key + " must be at least 1");
            }
        }
        if ("map-matching.quality.min-distance-coverage-percent".equals(key)
                || "map-matching.quality.max-discontinuity-percent".equals(key)) {
            int parsed = Integer.parseInt(value);
            if (parsed > 100) {
                throw new IllegalArgumentException("Setting " + key + " must be at most 100");
            }
        }
        if (key.startsWith("auth.oidc.") && key.endsWith("-url")) {
            validateOptionalHttpUrl(key, value);
        }
        if ("auth.oidc.tls.ca-cert-path".equals(key) && value != null && !value.isBlank()) {
            OidcTlsConfig.validate(value.trim());
        }
        if ("auth.oidc.jwks-cache.ttl-hours".equals(key)) {
            requireIntegerAtLeast(key, value, 1);
        }
        if (key.startsWith("geocoding.reconcile.") || "geocoding.cache.max-bbox-area-km2".equals(key)) {
            requireIntegerAtLeast(key, value, 1);
        }
        if (key.startsWith("import.geonames.") && key.endsWith(".url")) {
            validateRequiredHttpUrl(key, value);
        }
        if (key.startsWith("import.geonames.") && SETTING_DEFINITIONS.get(key).valueType() == ValueType.INTEGER) {
            requireIntegerAtLeast(key, value, 1);
        }
        if ("import.transaction-timeout-minutes".equals(key) || "import.upload-cleanup-minutes".equals(key)) {
            requireIntegerAtLeast(key, value, 1);
        }
        if (key.startsWith("system.version-check.") && key.endsWith("-url")) {
            validateRequiredHttpUrl(key, value);
        }
        if (key.startsWith("system.version-check.") && SETTING_DEFINITIONS.get(key).valueType() == ValueType.INTEGER) {
            requireIntegerAtLeast(key, value, 1);
        }
        if ("system.water-dataset.url".equals(key)) {
            validateRequiredHttpUrl(key, value);
        }
        if ("system.water-dataset.sha256".equals(key)) {
            String trimmed = value == null ? "" : value.trim();
            if (!trimmed.isBlank() && !trimmed.matches("^[a-fA-F0-9]{64}$")) {
                throw new IllegalArgumentException("Setting " + key + " must be a SHA-256 hex digest");
            }
        }
        if (key.startsWith("system.water-dataset.") && SETTING_DEFINITIONS.get(key).valueType() == ValueType.INTEGER) {
            requireIntegerAtLeast(key, value, 1);
        }
    }

    private void requireIntegerAtLeast(String key, String value, int minimum) {
        int parsed = Integer.parseInt(value);
        if (parsed < minimum) {
            throw new IllegalArgumentException("Setting " + key + " must be at least " + minimum);
        }
    }

    private void validateOptionalHttpUrl(String key, String value) {
        String trimmed = value == null ? "" : value.trim();
        if (!trimmed.isBlank()) {
            validateRequiredHttpUrl(key, trimmed);
        }
    }

    private void validateRequiredHttpUrl(String key, String value) {
        String trimmed = value == null ? "" : value.trim();
        if (trimmed.isBlank()
                || (!trimmed.startsWith("http://") && !trimmed.startsWith("https://"))) {
            throw new IllegalArgumentException("Setting " + key + " must start with http:// or https://");
        }
    }

    private DistanceUnit parseDistanceUnitOrDefault(String value) {
        try {
            return parseDistanceUnit(value);
        } catch (IllegalArgumentException e) {
            log.warn("Invalid default distance unit '{}'. Falling back to KILOMETERS", value);
            return DistanceUnit.KILOMETERS;
        }
    }

    private DistanceUnit parseDistanceUnit(String value) {
        if (value == null) {
            throw new IllegalArgumentException("Setting " + DEFAULT_DISTANCE_UNIT_KEY + " must be KILOMETERS or MILES");
        }

        try {
            return DistanceUnit.valueOf(value.trim().toUpperCase(Locale.ROOT));
        } catch (IllegalArgumentException e) {
            throw new IllegalArgumentException("Setting " + DEFAULT_DISTANCE_UNIT_KEY + " must be KILOMETERS or MILES", e);
        }
    }

    private TemperatureUnit parseTemperatureUnitOrDefault(String value) {
        try {
            return parseTemperatureUnit(value);
        } catch (IllegalArgumentException e) {
            log.warn("Invalid default temperature unit '{}'. Falling back to CELSIUS", value);
            return TemperatureUnit.CELSIUS;
        }
    }

    private TemperatureUnit parseTemperatureUnit(String value) {
        if (value == null) {
            throw new IllegalArgumentException("Setting " + DEFAULT_TEMPERATURE_UNIT_KEY + " must be CELSIUS or FAHRENHEIT");
        }

        try {
            return TemperatureUnit.valueOf(value.trim().toUpperCase(Locale.ROOT));
        } catch (IllegalArgumentException e) {
            throw new IllegalArgumentException("Setting " + DEFAULT_TEMPERATURE_UNIT_KEY + " must be CELSIUS or FAHRENHEIT", e);
        }
    }
}
