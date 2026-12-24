package org.github.tess1o.geopulse.admin.rest;

import jakarta.annotation.Priority;
import jakarta.inject.Inject;
import jakarta.ws.rs.Priorities;
import jakarta.ws.rs.container.ContainerRequestContext;
import jakarta.ws.rs.container.ContainerRequestFilter;
import jakarta.ws.rs.container.ResourceInfo;
import jakarta.ws.rs.core.Context;
import jakarta.ws.rs.ext.Provider;
import org.github.tess1o.geopulse.admin.service.BackupMaintenanceService;
import io.quarkiverse.httpproblem.HttpProblem;
import org.github.tess1o.geopulse.shared.api.MatchedRoutePath;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.RESTORE_IN_PROGRESS;

import java.util.Locale;
import java.util.Set;

/** Blocks the API during a stuck restore. Paths are matched route templates ({@link MatchedRoutePath}). */
@Provider
@Priority(Priorities.AUTHORIZATION)
public class BackupRestoreGuardFilter implements ContainerRequestFilter {
    public static final String RESTORE_BLOCK_HEADER = "X-GeoPulse-Restore-Blocked";
    private static final String RESTORE_BLOCK_MESSAGE =
            "GeoPulse is unavailable while full restore activation requires administrator attention.";
    private static final Set<String> PUBLIC_GET_PATHS = Set.of(
            "api/v1/system/maintenance", "api/v1/system/health",
            "api/v1/system/version", "api/v1/system/version/status");
    private static final String ADMIN_STATUS_PATH = "api/v1/admin/backups/status";
    private static final Set<String> RECOVERY_POST_PATHS = Set.of(
            "api/v1/admin/backups/restore/retry", "api/v1/admin/backups/restore/discard");
    private static final String LOGOUT_PATH = "api/v1/auth/sessions/current";

    @Inject BackupMaintenanceService maintenanceService;

    @Context
    ResourceInfo resourceInfo;

    @Override
    public void filter(ContainerRequestContext requestContext) {
        if (!maintenanceService.isRestoreBlocked()) return;
        String method = requestContext.getMethod().toUpperCase(Locale.ROOT);
        String path = MatchedRoutePath.of(resourceInfo);
        if ("OPTIONS".equals(method)
                || ("GET".equals(method) && PUBLIC_GET_PATHS.contains(path))
                || ("GET".equals(method) && ADMIN_STATUS_PATH.equals(path))
                || ("POST".equals(method) && RECOVERY_POST_PATHS.contains(path))
                || ("DELETE".equals(method) && LOGOUT_PATH.equals(path))) {
            return;
        }
        throw HttpProblem.builder()
                .withStatus(RESTORE_IN_PROGRESS.statusCode())
                .withTitle(RESTORE_IN_PROGRESS.title())
                .withDetail(RESTORE_BLOCK_MESSAGE)
                .with("code", RESTORE_IN_PROGRESS)
                .withHeader(RESTORE_BLOCK_HEADER, "true")
                .withHeader("Cache-Control", "no-store")
                .build();
    }
}
