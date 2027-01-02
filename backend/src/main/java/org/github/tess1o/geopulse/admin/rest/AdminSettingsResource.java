package org.github.tess1o.geopulse.admin.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.vertx.core.http.HttpServerRequest;
import jakarta.annotation.security.RolesAllowed;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import jakarta.ws.rs.*;
import jakarta.ws.rs.core.Context;
import jakarta.ws.rs.core.MediaType;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.admin.dto.BulkUpdateRequest;
import org.github.tess1o.geopulse.admin.dto.MapMatchingProviderTestResponse;
import org.github.tess1o.geopulse.admin.dto.MapMatchingRebuildResponse;
import org.github.tess1o.geopulse.admin.dto.PanoramaxTestResponse;
import org.github.tess1o.geopulse.admin.dto.PoiTestResponse;
import org.github.tess1o.geopulse.admin.dto.SettingResetResponse;
import org.github.tess1o.geopulse.admin.dto.UpdateSettingRequest;
import org.github.tess1o.geopulse.admin.model.ActionType;
import org.github.tess1o.geopulse.admin.model.SettingInfo;
import org.github.tess1o.geopulse.admin.model.TargetType;
import org.github.tess1o.geopulse.admin.service.AuditLogService;
import org.github.tess1o.geopulse.admin.service.GeocodingValidationService;
import org.github.tess1o.geopulse.admin.service.LogLevelService;
import org.github.tess1o.geopulse.admin.service.SystemSettingsService;
import org.github.tess1o.geopulse.admin.service.WeatherValidationService;
import org.github.tess1o.geopulse.auth.security.SecurityRoles;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.geofencing.client.AppriseClientResult;
import org.github.tess1o.geopulse.geofencing.model.dto.AppriseTestRequest;
import org.github.tess1o.geopulse.geofencing.service.AppriseNotificationService;
import org.github.tess1o.geopulse.mapmatching.service.MapMatchingConfiguration;
import org.github.tess1o.geopulse.mapmatching.service.MapMatchingWorker;
import org.github.tess1o.geopulse.mapmatching.dto.MapMatchingAdminStatusDTO;
import org.github.tess1o.geopulse.mapmatching.model.MapMatchingRebuildMode;
import org.github.tess1o.geopulse.mapmatching.model.MapMatchingRebuildResult;
import org.github.tess1o.geopulse.poi.service.PoiConfigurationService;
import org.github.tess1o.geopulse.integration.model.ExternalIntegrationHealthStatus;
import org.github.tess1o.geopulse.integration.model.ExternalIntegrationType;
import org.github.tess1o.geopulse.integration.service.ExternalIntegrationHealthService;
import org.github.tess1o.geopulse.shared.api.UserIpAddress;
import org.github.tess1o.geopulse.weather.dto.WeatherTestResponse;
import org.github.tess1o.geopulse.weather.service.WeatherService;
import org.github.tess1o.geopulse.geofencing.model.dto.AppriseTestResponse;

import java.net.URI;
import java.net.URLEncoder;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;
import java.util.stream.Collectors;

import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.extensions.Extension;
import org.github.tess1o.geopulse.shared.openapi.ApiExtensions;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.*;

/**
 * REST resource for admin settings management.
 */
@Path("/admin/settings")
@Produces(MediaType.APPLICATION_JSON)
@Consumes(MediaType.APPLICATION_JSON)
@Slf4j
@Tag(name = ApiTags.ADMIN_SYSTEM_SETTINGS)
public class AdminSettingsResource {

    @Context
    HttpServerRequest httpRequest;

    @Inject
    SystemSettingsService settingsService;

    @Inject
    ObjectMapper objectMapper;

    @Inject
    AuditLogService auditLogService;

    @Inject
    CurrentUserService currentUserService;

    @Inject
    GeocodingValidationService geocodingValidationService;

    @Inject
    WeatherValidationService weatherValidationService;

    @Inject
    AppriseNotificationService appriseNotificationService;

    @Inject
    WeatherService weatherService;

    @Inject
    MapMatchingConfiguration mapMatchingConfiguration;

    @Inject
    MapMatchingWorker mapMatchingWorker;

    @Inject
    ExternalIntegrationHealthService integrationHealthService;

    @Inject
    LogLevelService logLevelService;

    @Inject
    PoiConfigurationService poiConfigurationService;

    /**
     * Get all settings grouped by category.
     */
    @GET
    @RolesAllowed({SecurityRoles.ADMIN, SecurityRoles.DEMO_ADMIN_READ})
    @Operation(summary = "List all settings",
            description = "Returns all server-wide settings grouped by category. Each setting has its current value, "
                    + "type, description, default value, and whether it still uses the default from the environment "
                    + "configuration.")
    public Map<String, List<SettingInfo>> getAllSettings() {
        return settingsService.getAllSettings();
    }

    /**
     * Get settings for a specific category.
     */
    @GET
    @Path("/categories/{category}")
    @RolesAllowed({SecurityRoles.ADMIN, SecurityRoles.DEMO_ADMIN_READ})
    @Operation(summary = "List settings in a category",
            description = "Returns the server-wide settings of one category.")
    public List<SettingInfo> getSettingsByCategory(
            @Parameter(description = "Settings category: `auth`, `geocoding`, `weather`, `poi`, `map-matching`, "
                    + "`panoramax`, `ai`, `gps`, `import`, `export`, or `system`.", example = "geocoding")
            @PathParam("category") String category) {
        return settingsService.getSettingsByCategory(category);
    }

    @GET
    @Path("/logging-status")
    @RolesAllowed({SecurityRoles.ADMIN, SecurityRoles.DEMO_ADMIN_READ})
    @Operation(summary = "Get logging status",
            description = "Returns the current application log level and related logging configuration.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public LogLevelService.LoggingStatus getLoggingStatus() {
        return logLevelService.getStatus();
    }

    /**
     * Update a setting value.
     * <p>
     * Note: Geocoding settings should use the bulk update endpoint to ensure
     * proper validation of interdependent settings. This endpoint is primarily
     * used for other categories (auth, ai, import, export).
     */
    @PUT
    @Path("/keys/{key}")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Update a setting",
            description = "Saves a new value for one setting in the database, overriding the environment default. "
                    + "The value is validated against the setting type, and the change is recorded in the audit log "
                    + "(secrets are redacted). Use the bulk endpoint for geocoding and weather settings, which "
                    + "depend on each other.")
    public void updateSetting(
            @Parameter(description = "Setting key, as returned by `GET /api/v1/admin/settings`.",
                    example = "auth.registration.enabled")
            @PathParam("key") String key, UpdateSettingRequest request) {

        UUID adminId = currentUserService.getCurrentUserId();
        boolean redactValues = settingsService.isSensitiveForAudit(key)
                || SystemSettingsService.APPLICATION_LOG_LEVEL_KEY.equals(key);
        String oldValue = redactValues ? "[redacted]" : settingsService.getString(key);

        try {
            settingsService.setValue(key, request.getValue(), adminId);
        } catch (IllegalArgumentException e) {
            // Validation failures are client errors (400), not unmapped 500s.
            throw new GeoPulseException(INVALID_ADMIN_SETTINGS, e.getMessage(), e);
        }

        // Audit log
        String ipAddress = UserIpAddress.resolve(httpRequest);
        auditSettingChange(adminId, key, oldValue, request.getValue(), redactValues, ipAddress);

    }

    /**
     * Reset a setting to default (delete from DB).
     */
    @DELETE
    @Path("/keys/{key}")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Reset a setting",
            description = "Deletes the saved value of a setting so the default from the environment configuration "
                    + "applies again, and returns that default.")
    public SettingResetResponse resetSetting(
            @Parameter(description = "Setting key, as returned by `GET /api/v1/admin/settings`.",
                    example = "auth.registration.enabled")
            @PathParam("key") String key) {

        UUID adminId = currentUserService.getCurrentUserId();
        boolean redactValues = settingsService.isSensitiveForAudit(key)
                || SystemSettingsService.APPLICATION_LOG_LEVEL_KEY.equals(key);
        String oldValue = redactValues ? "[redacted]" : settingsService.getString(key);

        settingsService.resetToDefault(key);

        // Audit log
        String ipAddress = UserIpAddress.resolve(httpRequest);
        auditSettingReset(adminId, key, oldValue, redactValues, ipAddress);

        return new SettingResetResponse(settingsService.getDefaultValue(key));
    }

    /**
     * Bulk update multiple settings atomically.
     * All settings are validated before any changes are made.
     * If any validation fails, no settings are updated (transaction rollback).
     * <p>
     * This endpoint is particularly important for geocoding settings, which have
     * interdependencies (e.g., enabling a provider requires both a flag and credentials).
     * Context-aware validation ensures all pending changes are considered together.
     */
    @POST
    @Path("/bulk")
    @Transactional
    @RolesAllowed(SecurityRoles.ADMIN)
    @APIResponse(responseCode = "204", description = "Settings saved")
    @Operation(summary = "Update several settings",
            description = "Saves several settings in one transaction. Geocoding and weather changes are validated "
                    + "together (for example, enabling a provider together with its API key); if any value is "
                    + "invalid, nothing is saved.")
    public void bulkUpdateSettings(BulkUpdateRequest request) {

        UUID adminId = currentUserService.getCurrentUserId();
        String ipAddress = UserIpAddress.resolve(httpRequest);

        // 1. Validate ALL provider settings together with full context
        List<UpdateSettingRequest> geocodingSettings = request.getSettings().stream()
                .filter(s -> s.getKey().startsWith("geocoding."))
                .collect(Collectors.toList());

        if (!geocodingSettings.isEmpty()) {
            String validationError = geocodingValidationService.validateGeocodingChanges(geocodingSettings);
            if (validationError != null) {
                throw new GeoPulseException(INVALID_ADMIN_SETTINGS, validationError);
            }
        }

        List<UpdateSettingRequest> weatherSettings = request.getSettings().stream()
                .filter(s -> s.getKey().startsWith("weather."))
                .collect(Collectors.toList());

        if (!weatherSettings.isEmpty()) {
            String validationError = weatherValidationService.validateWeatherChanges(weatherSettings);
            if (validationError != null) {
                throw new GeoPulseException(INVALID_ADMIN_SETTINGS, validationError);
            }
        }

        // 2. Group settings by save order (same order as before for validation)
        List<UpdateSettingRequest> credentialSettings = request.getSettings().stream()
                .filter(s -> s.getKey().contains(".api-key") || s.getKey().contains(".access-token"))
                .collect(Collectors.toList());

        List<UpdateSettingRequest> enabledSettings = request.getSettings().stream()
                .filter(s -> s.getKey().contains(".enabled"))
                .collect(Collectors.toList());

        List<UpdateSettingRequest> providerSettings = request.getSettings().stream()
                .filter(s -> s.getKey().equals("geocoding.primary-provider") ||
                        s.getKey().equals("geocoding.fallback-provider") ||
                        s.getKey().equals("weather.primary-provider") ||
                        s.getKey().equals("weather.secondary-provider"))
                .collect(Collectors.toList());

        List<UpdateSettingRequest> otherSettings = request.getSettings().stream()
                .filter(s -> !s.getKey().contains(".api-key") &&
                        !s.getKey().contains(".access-token") &&
                        !s.getKey().contains(".enabled") &&
                        !s.getKey().equals("geocoding.primary-provider") &&
                        !s.getKey().equals("geocoding.fallback-provider") &&
                        !s.getKey().equals("weather.primary-provider") &&
                        !s.getKey().equals("weather.secondary-provider"))
                .collect(Collectors.toList());

        // 3. Save in correct order (within transaction)
        List<UpdateSettingRequest> orderedSettings = new ArrayList<>();
        orderedSettings.addAll(credentialSettings);
        orderedSettings.addAll(enabledSettings);
        orderedSettings.addAll(providerSettings);
        orderedSettings.addAll(otherSettings);

        for (UpdateSettingRequest settingUpdate : orderedSettings) {
            boolean redactValues = settingsService.isSensitiveForAudit(settingUpdate.getKey())
                    || SystemSettingsService.APPLICATION_LOG_LEVEL_KEY.equals(settingUpdate.getKey());
            String oldValue = redactValues ? "[redacted]" : settingsService.getString(settingUpdate.getKey());
            try {
                settingsService.setValue(settingUpdate.getKey(), settingUpdate.getValue(), adminId);
            } catch (IllegalArgumentException e) {
                // Validation failures are client errors (400), not unmapped 500s.
                throw new GeoPulseException(INVALID_ADMIN_SETTINGS, e.getMessage(), e);
            }

            // Audit log each change
            auditSettingChange(adminId, settingUpdate.getKey(), oldValue, settingUpdate.getValue(),
                    redactValues, ipAddress);
        }

        // Transaction commits when this method returns.
    }

    private void auditSettingChange(UUID adminId, String key, String oldValue, String newValue,
                                    boolean redactValues, String ipAddress) {
        if (SystemSettingsService.APPLICATION_LOG_LEVEL_KEY.equals(key)) {
            auditLogService.logAction(adminId, ActionType.SETTING_CHANGED, TargetType.SETTING,
                    key, Map.of(), ipAddress);
            return;
        }
        auditLogService.logSettingChange(adminId, key, oldValue, newValue, redactValues, ipAddress);
    }

    private void auditSettingReset(UUID adminId, String key, String oldValue,
                                   boolean redactValues, String ipAddress) {
        if (SystemSettingsService.APPLICATION_LOG_LEVEL_KEY.equals(key)) {
            auditLogService.logAction(adminId, ActionType.SETTING_RESET, TargetType.SETTING,
                    key, Map.of(), ipAddress);
            return;
        }
        auditLogService.logSettingReset(adminId, key, oldValue, redactValues, ipAddress);
    }

    /**
     * Test Apprise connectivity using current system settings.
     */
    @POST
    @Path("/system-notifications/apprise/connection-tests")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Test Apprise",
            description = "Sends a test notification through Apprise with the given settings and returns whether it "
                    + "worked.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public AppriseTestResponse testAppriseConnection(AppriseTestRequest request) {
        AppriseClientResult result = appriseNotificationService.testConnection(request);
        if (result == null) {
            return new AppriseTestResponse(false, 0, "Apprise test failed: no response from client");
        }

        String message = result.getMessage() != null && !result.getMessage().isBlank()
                ? result.getMessage()
                : (result.isSuccess() ? "Apprise endpoint is reachable" : "Apprise test failed");

        return new AppriseTestResponse(result.isSuccess(), result.getStatusCode(), message);
    }

    @POST
    @Path("/weather/connection-tests")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Test the weather provider",
            description = "Checks that the configured weather provider can be reached with the saved settings.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public WeatherTestResponse testWeatherConnection() {
        return weatherService.testProviderConnection();
    }

    @POST
    @Path("/panoramax/connection-tests")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Test Panoramax",
            description = "Checks that the configured Panoramax endpoint is reachable and offers vector tiles for "
                    + "the street-level imagery layer.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public PanoramaxTestResponse testPanoramaxConnection() {
        String endpoint = settingsService.getString("panoramax.endpoint").trim();
        try {
            HttpRequest request = HttpRequest.newBuilder(URI.create(endpoint))
                    .timeout(Duration.ofSeconds(10))
                    .GET()
                    .build();
            HttpResponse<String> response = HttpClient.newHttpClient().send(request, HttpResponse.BodyHandlers.ofString());
            boolean hasVectorTiles = response.statusCode() >= 200 && response.statusCode() < 300
                    && hasVectorTiles(objectMapper.readTree(response.body()));
            return new PanoramaxTestResponse(hasVectorTiles, endpoint,
                    hasVectorTiles ? null : "No Panoramax vector-tile link found");
        } catch (Exception exception) {
            return new PanoramaxTestResponse(false, endpoint,
                    "Could not reach Panoramax endpoint: " + exception.getMessage());
        }
    }

    /**
     * Probes the configured place-discovery endpoints.
     *
     * <p>Reads the effective configuration and calls it, so an admin editing a URL gets
     * immediate feedback. Never throws - a failure is data in the response, matching the
     * other connection tests.
     */
    @POST
    @Path("/poi/connection-tests")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Test place discovery",
            description = "Checks that the Wikidata and Wikimedia Commons endpoints used by **Places to Visit** are "
                    + "reachable.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public PoiTestResponse testPoiConnection() {
        // Read through PoiConfigurationService, never by raw settings key: the keys are the short
        // poi.* names, and going through the service means a blank setting falls back to the same
        // default here as it does for the real clients.
        String wikidataEndpoint = poiConfigurationService.getWikidataEndpoint();
        String commonsEndpoint = poiConfigurationService.getCommonsEndpoint();
        String userAgent = poiConfigurationService.getUserAgent();

        PoiEndpointProbe wikidata = probeWikidata(wikidataEndpoint, userAgent);
        PoiEndpointProbe commons = probeCommons(commonsEndpoint, userAgent);

        return new PoiTestResponse(wikidata.ok() && commons.ok(),
                wikidata.ok(), wikidataEndpoint, wikidata.detail(),
                commons.ok(), commonsEndpoint, commons.detail());
    }

    private record PoiEndpointProbe(boolean ok, String detail) {
    }

    private PoiEndpointProbe probeWikidata(String endpoint, String userAgent) {
        try {
            // Deliberately the smallest possible query: this runs against shared public
            // infrastructure and must not be a load source.
            String body = "query=" + URLEncoder.encode(
                    "SELECT ?item WHERE { ?item wdt:P31 wd:Q5 } LIMIT 1", StandardCharsets.UTF_8);
            HttpRequest request = HttpRequest.newBuilder(URI.create(endpoint + "/sparql"))
                    .timeout(Duration.ofSeconds(20))
                    .header("User-Agent", userAgent)
                    .header("Accept", "application/sparql-results+json")
                    .header("Content-Type", "application/x-www-form-urlencoded")
                    .POST(HttpRequest.BodyPublishers.ofString(body))
                    .build();
            HttpResponse<String> response = HttpClient.newHttpClient()
                    .send(request, HttpResponse.BodyHandlers.ofString());
            boolean ok = response.statusCode() >= 200 && response.statusCode() < 300;
            return new PoiEndpointProbe(ok, ok ? null : "Wikidata returned HTTP " + response.statusCode());
        } catch (Exception exception) {
            return new PoiEndpointProbe(false, "Could not reach Wikidata: " + exception.getMessage());
        }
    }

    private PoiEndpointProbe probeCommons(String endpoint, String userAgent) {
        try {
            // siteinfo rather than imageinfo: it proves the API answers without depending
            // on any particular file still existing.
            URI uri = URI.create(endpoint + "/w/api.php?action=query&meta=siteinfo&format=json");
            HttpRequest request = HttpRequest.newBuilder(uri)
                    .timeout(Duration.ofSeconds(15))
                    .header("User-Agent", userAgent)
                    .GET()
                    .build();
            HttpResponse<String> response = HttpClient.newHttpClient()
                    .send(request, HttpResponse.BodyHandlers.ofString());
            boolean ok = response.statusCode() >= 200 && response.statusCode() < 300
                    && objectMapper.readTree(response.body()).path("query").path("general").isObject();
            return new PoiEndpointProbe(ok, ok ? null : "Commons did not return API metadata (HTTP "
                    + response.statusCode() + ")");
        } catch (Exception exception) {
            return new PoiEndpointProbe(false, "Could not reach Commons: " + exception.getMessage());
        }
    }

    static boolean hasVectorTiles(JsonNode catalog) {
        JsonNode links = catalog.path("links");
        if (!links.isArray()) {
            return false;
        }
        for (JsonNode link : links) {
            if ("xyz".equals(link.path("rel").asText())) {
                return true;
            }
        }
        return false;
    }

    @POST
    @Path("/map-matching/valhalla/connection-tests")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Test Valhalla",
            description = "Checks that the configured Valhalla server, used for map matching and route drawing, is "
                    + "reachable.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public MapMatchingProviderTestResponse testValhallaConnection() {
        if (!mapMatchingConfiguration.valhallaConfigured()) {
            return new MapMatchingProviderTestResponse(
                    false, 0, "valhalla", null, "Valhalla base URL is not configured");
        }

        String baseUrl = mapMatchingConfiguration.valhallaBaseUrl();
        URI statusUri = URI.create(baseUrl.endsWith("/") ? baseUrl + "status" : baseUrl + "/status");
        try (HttpClient client = HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(Math.max(1, mapMatchingConfiguration.getConnectTimeoutSeconds())))
                .build()) {
            HttpRequest request = HttpRequest.newBuilder(statusUri)
                    .timeout(Duration.ofSeconds(Math.max(1, mapMatchingConfiguration.getReadTimeoutSeconds())))
                    .GET()
                    .build();
            HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
            String detail = response.statusCode() >= 200 && response.statusCode() < 300
                    ? "Valhalla endpoint is reachable"
                    : limitErrorBody(response.body());
            boolean success = response.statusCode() >= 200 && response.statusCode() < 300;

            if (success) {
                integrationHealthService.recordSuccess(ExternalIntegrationType.MAP_MATCHING, "valhalla");
                return new MapMatchingProviderTestResponse(
                        true, response.statusCode(), "valhalla", statusUri.toString(), null);
            }
            integrationHealthService.recordFailure(ExternalIntegrationType.MAP_MATCHING, "valhalla",
                    ExternalIntegrationHealthStatus.PROVIDER_UNAVAILABLE, "HTTP_" + response.statusCode(),
                    detail, null, null);
            return new MapMatchingProviderTestResponse(
                    false, response.statusCode(), "valhalla", statusUri.toString(), detail);
        } catch (Exception e) {
            String detail = "Valhalla connection failed";
            integrationHealthService.recordFailure(ExternalIntegrationType.MAP_MATCHING, "valhalla",
                    ExternalIntegrationHealthStatus.PROVIDER_UNAVAILABLE, e.getClass().getSimpleName(),
                    e.getMessage(), null, null);
            return new MapMatchingProviderTestResponse(false, 0, "valhalla", statusUri.toString(), detail);
        }
    }

    @GET
    @Path("/map-matching/status")
    @RolesAllowed({SecurityRoles.ADMIN, SecurityRoles.DEMO_ADMIN_READ})
    @Operation(summary = "Get map matching status",
            description = "Returns the state of the background map matching worker: whether it is enabled, the "
                    + "provider, and queue and result counts.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public MapMatchingAdminStatusDTO mapMatchingStatus() {
        return mapMatchingWorker.status();
    }

    /**
     * Re-runs map matching over the stored history. Without a {@code mode} the re-run is limited to
     * targets that never produced a usable match; {@code mode=ALL} deletes every stored result,
     * matched routes included, and matches the whole history again.
     */
    @POST
    @Path("/map-matching/rebuilds")
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Re-run map matching",
            description = "Re-runs map matching over the stored history of all users. By default only trips that "
                    + "never got a usable match are queued again; with `mode=ALL` every stored result is deleted "
                    + "and the whole history is matched again. Requires map matching, historical backfill, and "
                    + "Valhalla to be configured.")
    public MapMatchingRebuildResponse rebuildMapMatching(
            @Parameter(description = "`UNSUCCESSFUL` (default) or `ALL`.", example = "UNSUCCESSFUL")
            @QueryParam("mode") String mode) {
        if (!mapMatchingConfiguration.isEnabled()) {
            throw new GeoPulseException(MAP_MATCHING_DISABLED, "Map matching is disabled");
        }
        if (!mapMatchingConfiguration.backfillEnabled()) {
            throw new GeoPulseException(MAP_MATCHING_BACKFILL_DISABLED, "Historical backfill is disabled");
        }
        if (!"valhalla".equals(mapMatchingConfiguration.provider()) || !mapMatchingConfiguration.valhallaConfigured()) {
            throw new GeoPulseException(MAP_MATCHING_PROVIDER_NOT_CONFIGURED, "Valhalla is not configured");
        }
        MapMatchingRebuildMode rebuildMode = parseRebuildMode(mode);

        MapMatchingRebuildResult result = mapMatchingWorker.rebuildMapMatching(rebuildMode);
        UUID adminId = currentUserService.getCurrentUserId();
        String ipAddress = UserIpAddress.resolve(httpRequest);
        boolean fullRebuild = rebuildMode == MapMatchingRebuildMode.ALL;
        auditLogService.logAction(
                adminId,
                fullRebuild ? ActionType.MAP_MATCHING_CACHE_CLEARED : ActionType.MAP_MATCHING_HISTORICAL_REBUILD,
                TargetType.SETTING,
                fullRebuild ? "map-matching.cache" : "map-matching.historical-rebuild",
                Map.of("mode", rebuildMode.name(),
                        "queuedUsers", result.queuedUsers(),
                        "affectedTargets", result.affectedTargets()),
                ipAddress
        );

        return new MapMatchingRebuildResponse(
                result.mode(), result.queuedUsers(), result.affectedTargets(), result.purgedDetachedTargets());
    }

    private MapMatchingRebuildMode parseRebuildMode(String mode) {
        if (mode == null || mode.isBlank()) {
            return MapMatchingRebuildMode.UNSUCCESSFUL;
        }
        try {
            return MapMatchingRebuildMode.valueOf(mode.trim().toUpperCase(Locale.ROOT));
        } catch (IllegalArgumentException e) {
            throw new GeoPulseException(MAP_MATCHING_MODE_INVALID, "Unknown map matching mode: " + mode, e);
        }
    }

    private String limitErrorBody(String body) {
        if (body == null || body.isBlank()) {
            return "Valhalla endpoint returned an error";
        }
        String trimmed = body.trim();
        return trimmed.length() <= 500 ? trimmed : trimmed.substring(0, 500);
    }
}
