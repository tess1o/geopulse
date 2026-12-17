package org.github.tess1o.geopulse.geocoding.rest;

import io.vertx.core.http.HttpServerRequest;
import jakarta.annotation.security.RolesAllowed;
import jakarta.inject.Inject;
import jakarta.ws.rs.DELETE;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.core.Context;
import jakarta.ws.rs.core.MediaType;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.admin.model.ActionType;
import org.github.tess1o.geopulse.admin.model.TargetType;
import org.github.tess1o.geopulse.admin.service.AuditLogService;
import org.github.tess1o.geopulse.auth.security.SecurityRoles;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.geocoding.service.GeocodingCacheService;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.github.tess1o.geopulse.shared.api.UserIpAddress;

import java.util.Map;

@Path("/admin/geocoding/cache/unused")
@Produces(MediaType.APPLICATION_JSON)
@Tag(name = ApiTags.ADMIN_GEOCODING_PROVIDERS)
public class AdminGeocodingCacheResource {
    @Inject GeocodingCacheService cacheService;
    @Inject AuditLogService auditLog;
    @Inject CurrentUserService currentUser;
    @Context HttpServerRequest httpRequest;

    public record CacheCount(long count) { }

    @GET
    @RolesAllowed({SecurityRoles.ADMIN, SecurityRoles.DEMO_ADMIN_READ})
    @Operation(summary = "Count unused shared geocoding cache entries",
            description = "Counts provider cache entries with no remaining stay or correction reference. Private place customizations are excluded.")
    public CacheCount countUnused() {
        return new CacheCount(cacheService.countUnused());
    }

    @DELETE
    @RolesAllowed(SecurityRoles.ADMIN)
    @Operation(summary = "Purge unused shared geocoding cache entries",
            description = "Deletes unreferenced shared provider entries in batches and returns the deleted count. "
                    + "Private customizations are preserved. Future stays may query the provider again. Recorded in the admin audit log.")
    public CacheCount purgeUnused() {
        long deleted = cacheService.purgeUnused();
        auditLog.logAction(currentUser.getCurrentUserId(), ActionType.GEOCODING_CACHE_PURGED,
                TargetType.SETTING, "geocoding.cache", Map.of("deletedCount", deleted), UserIpAddress.resolve(httpRequest));
        return new CacheCount(deleted);
    }
}
