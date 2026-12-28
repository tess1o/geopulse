// Generated from frontend/src/constants/adminSettingsMetadata.js: the web's label and description of each system
// setting, so both UIs name them the same. Settings missing here fall back to the server's description.

extension AdminSetting {
    static let webLabels: [String: (label: String, description: String)] = [
        "ai.chat-memory.max-messages": ("Chat Memory Size", "Maximum number of messages to keep in conversation history per user"),
        "ai.logging.enabled": (
            "Enable AI Request/Response Logging", "Log detailed AI requests and responses for debugging (changes apply immediately)"
        ),
        "ai.tool-result.max-length": (
            "Tool Result Max Length", "Maximum characters in tool results to prevent token limit errors (12000 ≈ 3000 tokens)"
        ),
        "auth.admin-login-bypass.enabled": ("Admin Login Bypass", "Allow admins to bypass login restrictions (prevents lockout)"),
        "auth.guest-root-redirect-to-login.enabled": (
            "Redirect Guests From Root", "Redirect signed-out users from \"/\" to \"/login\" instead of showing Home"
        ),
        "auth.login.enabled": ("Login Enabled", "Allow users to log in (master switch)"),
        "auth.oidc.auto-launch.enabled": (
            "Auto-Launch OIDC Login",
            "With password login disabled and exactly one OIDC provider, go straight to that provider from the login page. Open /login?autoLaunch=0 to see the login page."
        ),
        "auth.oidc.auto-link-accounts": ("Auto-Link OIDC Accounts", "Automatically link OIDC accounts by email (security risk)"),
        "auth.oidc.callback-base-url": ("OIDC Callback Base URL", "Optional public base URL used to build OIDC callback redirects"),
        "auth.oidc.cleanup.session-states.enabled": ("OIDC Session Cleanup", "Clean up expired OIDC login session state records"),
        "auth.oidc.jwks-cache.ttl-hours": ("JWKS Cache TTL", "Hours to cache OIDC provider signing keys"),
        "auth.oidc.login.enabled": ("OIDC Login", "Allow login via OIDC providers"),
        "auth.oidc.registration.enabled": ("OIDC Registration", "Allow registration via OIDC providers"),
        "auth.oidc.rp-logout.enabled": (
            "Sign Out of OIDC Provider", "When signing out of GeoPulse, also sign out of the OIDC provider if it supports it"
        ),
        "auth.oidc.tls.ca-cert-path": (
            "OIDC Custom CA Certificate Path",
            "Path to a PEM file with CA certificate(s) trusted for OIDC provider connections, in addition to system defaults. Use when your identity provider uses a private CA. The file must be mounted into the container."
        ),
        "auth.password-login.enabled": ("Password Login", "Allow login with email/password"),
        "auth.password-registration.enabled": ("Password Registration", "Allow registration with email/password"),
        "auth.registration.enabled": ("Registration Enabled", "Allow new users to register"),
        "backup.local.path": ("Backup Folder Path", "Backend container folder where local full backup ZIP files are written"),
        "backup.operation.timeout-minutes": ("Backup Timeout Minutes", "Maximum duration for full backup and restore operations"),
        "backup.retention.count": ("Backup Retention Count", "Number of local full backup files to keep"),
        "backup.scheduled.cron": ("Backup Schedule Cron", "Cron expression used to schedule automatic full backups"),
        "backup.scheduled.enabled": ("Scheduled Backups", "Enable automatic full backups written to the local backup folder"),
        "export.batch-size": ("Batch Size", "Number of records to process in each batch during export"),
        "export.concurrent-jobs-limit": ("Concurrent Jobs Limit", "Maximum number of export jobs processed simultaneously"),
        "export.job-expiry-hours": ("Job Expiry (Hours)", "Hours before completed export jobs are automatically deleted"),
        "export.max-jobs-per-user": ("Max Jobs Per User", "Maximum number of export jobs a user can have at once"),
        "export.temp-file-retention-hours": ("Temp File Retention (Hours)", "How long to keep temporary export files before cleanup"),
        "export.trip-point-limit": ("Trip Point Limit", "Maximum GPS points per single trip export"),
        "geocoding.cache.max-bbox-area-km2": (
            "Cache BBox Limit", "Maximum provider bounding box area accepted for geocoding cache matching"
        ),
        "geocoding.chibigeo.api-key": ("ChibiGeo API Key", "API key for ChibiGeo (encrypted, enter to update)"),
        "geocoding.chibigeo.delay-ms": ("ChibiGeo Delay", "Delay between ChibiGeo requests (milliseconds)"),
        "geocoding.chibigeo.enabled": ("ChibiGeo", "Enable ChibiGeo geocoding provider"),
        "geocoding.chibigeo.language": (
            "ChibiGeo Language",
            "Photon-compatible language code (allowed: de, pl, el, en, es, fa, fr, it, ja, ko). Leave empty for provider default"
        ),
        "geocoding.chibigeo.url": ("ChibiGeo URL", "Photon-compatible ChibiGeo URL"),
        "geocoding.delay-ms": ("Request Delay", "Delay between geocoding requests (milliseconds)"),
        "geocoding.fallback-provider": (
            "Fallback Provider", "Fallback for new provider calls only; does not rewrite existing cached records"
        ),
        "geocoding.geoapify.api-key": ("Geoapify API Key", "API key for Geoapify (encrypted, enter to update)"),
        "geocoding.geoapify.delay-ms": ("Geoapify Delay", "Delay between Geoapify requests (milliseconds)"),
        "geocoding.geoapify.enabled": ("Geoapify", "Enable Geoapify geocoding provider"),
        "geocoding.geoapify.language": ("Geoapify Language", "Language preference for Geoapify responses (optional)"),
        "geocoding.googlemaps.api-key": ("Google Maps API Key", "API key for Google Maps (encrypted, enter to update)"),
        "geocoding.googlemaps.enabled": ("Google Maps", "Enable Google Maps geocoding provider"),
        "geocoding.googlemaps.language": (
            "Google Maps Language", "See supported languages: https://developers.google.com/maps/faq#languagesupport"
        ),
        "geocoding.mapbox.access-token": ("Mapbox Access Token", "Access token for Mapbox (encrypted, enter to update)"),
        "geocoding.mapbox.enabled": ("Mapbox", "Enable Mapbox geocoding provider"),
        "geocoding.nominatim.enabled": ("Nominatim", "Enable Nominatim geocoding provider"),
        "geocoding.nominatim.language": ("Nominatim Language", "Language preference (BCP 47: en-US, de, uk, ja, etc.)"),
        "geocoding.nominatim.public-host-forward-search-enabled": (
            "Nominatim Forward Search",
            "Allow Nominatim search/autocomplete on public nominatim.openstreetmap.org (self-hosted Nominatim is always allowed)"
        ),
        "geocoding.nominatim.url": ("Nominatim URL", "Custom Nominatim server URL (optional)"),
        "geocoding.photon.enabled": ("Photon", "Enable Photon geocoding provider"),
        "geocoding.photon.language": (
            "Photon Language", "Photon language code (allowed: de, pl, el, en, es, fa, fr, it, ja, ko). Leave empty for provider default"
        ),
        "geocoding.photon.url": ("Photon URL", "Custom Photon server URL (optional)"),
        "geocoding.primary-provider": (
            "Primary Provider", "Primary geocoding service for new lookups only; existing cached records stay unchanged until reconciled"
        ),
        "geocoding.proxy.enabled": (
            "Use SOCKS5 Proxy",
            "Send all geocoding provider requests, including custom providers, through a SOCKS5 proxy. SOCKS4 is not supported"
        ),
        "geocoding.proxy.host": ("Proxy Host", "Host name or IP address of the proxy, without scheme or port"),
        "geocoding.proxy.non-proxy-hosts": (
            "Bypass Hosts",
            "Provider hosts that connect directly: comma-separated host names or IPs, * wildcards (e.g. *.lan, 192.168.*). No CIDR ranges"
        ),
        "geocoding.proxy.password": ("Proxy Password", "Optional. Needs a username too (encrypted, enter to update)"),
        "geocoding.proxy.port": ("Proxy Port", "Port of the SOCKS5 proxy (usually 1080)"),
        "geocoding.proxy.username": ("Proxy Username", "Optional. Needs a password too"),
        "geocoding.reconcile.circuit-open-wait-ms": (
            "Circuit Open Wait", "Milliseconds to wait when provider circuit breaker is open during reconciliation"
        ),
        "geocoding.reconcile.inter-item-delay-ms": ("Reconcile Pacing", "Delay between reconciled geocoding records in milliseconds"),
        "geocoding.reconcile.item.max-attempts": ("Reconcile Attempts", "Maximum attempts when reconciling one cached geocoding record"),
        "import.bulk-insert-batch-size": ("Bulk Insert Batch Size", "Number of GPS points to insert in a single database batch"),
        "import.chunk-size-mb": ("Chunk Size (MB)", "Size of each upload chunk for large file uploads"),
        "import.csv-streaming-batch-size": ("CSV Batch Size", "Batch size for streaming CSV parser"),
        "import.drop-folder.enabled": ("Drop Folder Enabled", "Enable drop folder imports"),
        "import.drop-folder.geopulse-max-size-mb": ("Drop GeoPulse Max Size (MB)", "Max GeoPulse ZIP size for drop imports"),
        "import.drop-folder.path": ("Drop Folder Path", "Filesystem path for drop folder imports"),
        "import.drop-folder.poll-interval-seconds": ("Drop Scan Interval (Seconds)", "How often to scan the drop folder"),
        "import.drop-folder.runtime-identity": (
            "Drop Folder Process Identity", "Effective user/group running the backend process (read-only)"
        ),
        "import.drop-folder.stable-age-seconds": ("Drop File Stable Age (Seconds)", "Minimum file age before import begins"),
        "import.geojson-streaming-batch-size": ("GeoJSON Batch Size", "Batch size for streaming GeoJSON parser"),
        "import.geonames.cities.batch-size": ("City Batch Size", "Rows processed per GeoNames city import batch"),
        "import.geonames.cities.connect-timeout-seconds": (
            "City Connect Timeout", "Seconds to wait while connecting to the GeoNames city download"
        ),
        "import.geonames.cities.enabled": ("City Import Enabled", "Enable GeoNames city dataset import"),
        "import.geonames.cities.force-refresh": ("Force City Refresh", "Reimport city data even when existing data passes the threshold"),
        "import.geonames.cities.min-row-threshold": (
            "City Row Threshold", "Minimum staged GeoNames city rows required before replacing data"
        ),
        "import.geonames.cities.read-timeout-seconds": ("City Read Timeout", "Seconds to wait for GeoNames city download reads"),
        "import.geonames.cities.url": ("City Dataset URL", "GeoNames city dataset ZIP archive URL"),
        "import.geonames.countries.batch-size": ("Country Batch Size", "Rows processed per GeoNames country import batch"),
        "import.geonames.countries.connect-timeout-seconds": (
            "Country Connect Timeout", "Seconds to wait while connecting to the GeoNames country download"
        ),
        "import.geonames.countries.enabled": ("Country Import Enabled", "Enable GeoNames country dataset import"),
        "import.geonames.countries.force-refresh": (
            "Force Country Refresh", "Reimport country data even when existing data passes the threshold"
        ),
        "import.geonames.countries.min-row-threshold": (
            "Country Row Threshold", "Minimum staged GeoNames country rows required before replacing data"
        ),
        "import.geonames.countries.read-timeout-seconds": ("Country Read Timeout", "Seconds to wait for GeoNames country download reads"),
        "import.geonames.countries.url": ("Country Dataset URL", "GeoNames country dataset URL"),
        "import.googletimeline-streaming-batch-size": ("Google Timeline Batch Size", "Batch size for streaming Google Timeline parser"),
        "import.gpx-streaming-batch-size": ("GPX Batch Size", "Batch size for streaming GPX parser"),
        "import.large-file-threshold-mb": (
            "Large File Threshold (MB)", "Files larger than this are stored as temp files instead of in memory"
        ),
        "import.max-file-size-gb": ("Max File Size (GB)", "Maximum file size allowed for imports"),
        "import.merge-batch-size": ("Merge Batch Size", "Batch size when merging data with duplicate detection"),
        "import.owntracks-streaming-batch-size": ("OwnTracks Batch Size", "Batch size for streaming OwnTracks parser"),
        "import.temp-file-retention-hours": ("Temp File Retention (Hours)", "How long to keep temporary import files before cleanup"),
        "import.transaction-timeout-minutes": ("Import Transaction Timeout", "Maximum transaction duration for one import job"),
        "import.upload-cleanup-minutes": ("Upload Cleanup Interval", "How often expired chunked upload sessions are cleaned up"),
        "import.upload-timeout-hours": ("Upload Timeout (Hours)", "How long an upload session remains valid"),
        "map-matching.automatic.enabled": ("Automatic Future Matching", "Map-match stable new trips for all users after the quiet period"),
        "map-matching.automatic.quiet-period-minutes": ("Quiet Period", "Minutes after a trip ends before it is matched automatically"),
        "map-matching.backfill.enabled": (
            "Historical Backfill", "Discover historical trips for all users in the background; progress is resumable"
        ),
        "map-matching.enabled": ("Enable Map Matching", "Global prerequisite for user opt-in map matching"),
        "map-matching.max-attempts": ("Max Attempts", "Maximum retry attempts for each map matching target"),
        "map-matching.max-input-points": ("Max Input Points", "Maximum GPS points sent to Valhalla per trip"),
        "map-matching.max-trip-duration-hours": ("Max Trip Duration", "Trips longer than this many hours are skipped"),
        "map-matching.provider": ("Provider", "Map matching engine used for trip route refinement"),
        "map-matching.quality.max-discontinuity-percent": (
            "Maximum Gap Percent", "Maximum unmatched gap distance between matched fragments as a percent of raw chunk distance"
        ),
        "map-matching.quality.max-short-discontinuity-meters": (
            "Short Gap Allowance", "Minimum absolute gap allowance between matched fragments"
        ),
        "map-matching.quality.min-distance-coverage-percent": (
            "Minimum Coverage", "Minimum matched distance as a percent of raw chunk distance"
        ),
        "map-matching.quality.min-raw-distance-meters": (
            "Quality Check Distance", "Minimum raw chunk distance before partial-match quality checks apply"
        ),
        "map-matching.valhalla.base-url": ("Valhalla Base URL", "Base URL for the self-hosted Valhalla service"),
        "map-matching.valhalla.connect-timeout-seconds": ("Connect Timeout", "Seconds to wait while opening a Valhalla connection"),
        "map-matching.valhalla.read-timeout-seconds": ("Read Timeout", "Seconds to wait for Valhalla map matching responses"),
        "map-matching.worker.batch-size": ("Worker Batch Size", "Map matching targets processed per scheduled worker run"),
        "panoramax.enabled": ("Enable Panoramax Coverage", "Show Panoramax street-level imagery coverage on Timeline maps"),
        "panoramax.endpoint": ("Panoramax STAC Endpoint", "Public Panoramax STAC API endpoint used for coverage and imagery"),
        "poi.attribution.enabled": ("Show Attribution", "Display photo credits and data attribution. Required by the Wikimedia licences"),
        "poi.cache.image-ttl-days": ("Photo Cache TTL (days)", "How long cached photo bytes are reused before refetching"),
        "poi.cache.ttl-days": (
            "Place Cache TTL (days)", "How long cached place data is reused before refetching. Longer is kinder to the shared API"
        ),
        "poi.commons.endpoint": ("Commons Endpoint", "Wikimedia Commons API base URL, used to resolve photo credits"),
        "poi.commons.thumb-width": (
            "Photo Thumbnail Width", "Requested thumbnail width in pixels. Commons does the resizing, so larger means slower"
        ),
        "poi.enabled": ("Enable Place Discovery", "Suggest places worth visiting, with photos, when planning a trip"),
        "poi.language": ("Preferred Language", "Language for place names and descriptions (e.g. en, de, uk)"),
        "poi.max-results": ("Max Results Per Area", "Upper limit on places fetched from Wikidata for one area"),
        "poi.user-agent": (
            "User-Agent",
            "Sent to Wikidata and Commons. Keep it identifying: an anonymous client is the one that gets rate-limited or blocked"
        ),
        "poi.wikidata.endpoint": (
            "Wikidata Endpoint", "Wikidata Query Service base URL. Point at a self-hosted instance to avoid the public rate limits"
        ),
        "system.logging.application-level": (
            "Application Log Level",
            "ERROR, WARN, INFO, or DEBUG. Reset to use GEOPULSE_LOG_LEVEL or the application default; TRACE is unavailable in production."
        ),
        "system.notifications.apprise.api-url": (
            "Apprise API URL", "Base URL of the Apprise API service (for example http://apprise-api:8000)"
        ),
        "system.notifications.apprise.auth-token": (
            "Apprise API Token", "Optional API token/key used for authenticating with Apprise (encrypted)"
        ),
        "system.notifications.apprise.enabled": (
            "Enable Apprise Notifications", "Enable delivery of geofence alerts to Apprise destinations"
        ),
        "system.notifications.apprise.timeout-ms": ("Apprise Timeout (ms)", "HTTP request timeout when sending notifications to Apprise"),
        "system.notifications.apprise.verify-tls": (
            "Verify TLS Certificates", "Whether HTTPS certificate validation is enabled for Apprise requests"
        ),
        "system.notifications.geofence-events.cleanup.enabled": (
            "Enable Geofence Event Cleanup", "Enable automatic cleanup of old geofence notification events"
        ),
        "system.notifications.geofence-events.retention-days": (
            "Retention (Days)", "Delete geofence notification events older than this number of days"
        ),
        "system.timeline.processing.thread-pool-size": (
            "Timeline Processing Threads", "Number of worker threads used for timeline processing"
        ),
        "system.timeline.view.item-limit": (
            "Timeline View Item Limit", "Maximum number of timeline items returned in a single view request"
        ),
        "system.user.default-distance-unit": ("Default Distance Unit", "Distance unit assigned to newly created users"),
        "system.user.default-temperature-unit": ("Default Temperature Unit", "Temperature unit assigned to newly created users"),
        "system.version-check.cache-ttl-minutes": ("Update Cache TTL", "Minutes to cache version update checks"),
        "system.version-check.connect-timeout-seconds": ("Update Connect Timeout", "Seconds to wait while connecting to the update API"),
        "system.version-check.github-api-url": ("Release API URL", "GitHub-compatible API URL used to check for GeoPulse updates"),
        "system.version-check.read-timeout-seconds": ("Update Read Timeout", "Seconds to wait for update API responses"),
        "system.version-check.release-url": ("Release Page URL", "Fallback release page URL shown with update information"),
        "system.water-dataset.auto-import": ("Water Auto-Import", "Automatically import the water dataset when Boat setup requires it"),
        "system.water-dataset.connect-timeout-seconds": (
            "Water Connect Timeout", "Seconds to wait while connecting to the water dataset download"
        ),
        "system.water-dataset.download-stall-timeout-seconds": (
            "Water Stall Timeout", "Seconds without downloaded bytes before the water download fails"
        ),
        "system.water-dataset.download-timeout-hours": ("Water Download Timeout", "Maximum duration for a water dataset download"),
        "system.water-dataset.setup-start-timeout-minutes": (
            "Boat Setup Start Timeout", "Minutes before a queued Boat setup job is treated as failed to start"
        ),
        "system.water-dataset.sha256": ("Water Dataset Checksum", "Optional expected SHA-256 checksum for the water dataset archive"),
        "system.water-dataset.url": ("Water Dataset URL", "Water dataset archive URL used for Boat setup"),
        "weather.backfill.enabled": ("Historical Weather Backfill", "Discover historical weather targets automatically"),
        "weather.coordinate-precision": ("Coordinate Precision", "Decimal precision for weather location buckets"),
        "weather.enabled": ("Enable Weather", "Enable weather samples for timeline stays and trips"),
        "weather.failed-target-retry.cooldown-hours": ("Failed Retry Cooldown", "Hours before a failed weather target can be retried"),
        "weather.failed-target-retry.enabled": ("Retry Failed Targets", "Retry stale failed weather targets after cooldown"),
        "weather.ongoing.enabled": ("Ongoing Weather", "Create weather targets for active latest stays and trips"),
        "weather.ongoing.interval-minutes": ("Ongoing Interval", "Minimum minutes between ongoing weather samples (minimum 30)"),
        "weather.open-meteo.api-key": ("Open-Meteo API Key", "Optional Open-Meteo API key (encrypted)"),
        "weather.open-meteo.archive-url": ("Archive URL", "Open-Meteo historical archive API base URL"),
        "weather.open-meteo.connect-timeout-seconds": (
            "Open-Meteo Connect Timeout", "Seconds to wait while opening an Open-Meteo connection"
        ),
        "weather.open-meteo.enabled": ("Enable Open-Meteo", "Enable Open-Meteo as a selectable weather provider"),
        "weather.open-meteo.forecast-url": ("Forecast URL", "Open-Meteo forecast API base URL"),
        "weather.open-meteo.read-timeout-seconds": ("Open-Meteo Read Timeout", "Seconds to wait for Open-Meteo responses"),
        "weather.pirate.api-key": ("Pirate Weather API Key", "Pirate Weather API key (encrypted)"),
        "weather.pirate.base-url": ("Pirate Weather Forecast URL", "Pirate Weather forecast API base URL"),
        "weather.pirate.connect-timeout-seconds": ("Pirate Connect Timeout", "Seconds to wait while opening a Pirate Weather connection"),
        "weather.pirate.enabled": ("Enable Pirate Weather", "Enable Pirate Weather as a selectable weather provider"),
        "weather.pirate.read-timeout-seconds": ("Pirate Read Timeout", "Seconds to wait for Pirate Weather responses"),
        "weather.pirate.time-machine-url": ("Pirate Weather Time Machine URL", "Pirate Weather historical time machine API base URL"),
        "weather.primary-provider": ("Primary Provider", "Weather provider used first for new weather samples"),
        "weather.quota.daily-request-limit": ("Daily Request Limit", "Maximum provider requests per UTC day"),
        "weather.quota.ongoing-reserve": ("Ongoing Reserve", "Requests reserved for ongoing weather samples each day"),
        "weather.secondary-provider": (
            "Secondary Provider", "Optional fallback provider used when the primary provider cannot return a sample"
        ),
        "weather.targets.completed-retention-days": ("Completed Target Retention", "Days to retain completed weather target records"),
        "weather.targets.failed-retention-days": ("Failed Target Retention", "Days to retain failed weather target records"),
        "weather.targets.in-progress-timeout-minutes": (
            "In-Progress Target Timeout", "Minutes before in-progress weather targets are considered stale"
        )
    ]
}
