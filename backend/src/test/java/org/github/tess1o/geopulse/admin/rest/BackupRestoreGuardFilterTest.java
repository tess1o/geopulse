package org.github.tess1o.geopulse.admin.rest;

import io.quarkiverse.httpproblem.HttpProblem;
import jakarta.ws.rs.container.ContainerRequestContext;
import jakarta.ws.rs.core.UriInfo;
import org.github.tess1o.geopulse.admin.service.BackupMaintenanceService;
import org.github.tess1o.geopulse.auth.rest.AuthenticationResource;
import org.github.tess1o.geopulse.user.rest.UserResource;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.net.URI;

import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.shared.api.RealResourceMethods.resourceInfo;
import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.mockito.Mockito.*;

@Tag("unit")
class BackupRestoreGuardFilterTest {
    @Test
    void blocksApplicationRequestsWithConsistentMaintenanceResponse() {
        BackupRestoreGuardFilter filter = filter(true);
        ContainerRequestContext context = request(filter, "POST", UserResource.class, "registerUser");

        HttpProblem problem = assertThrows(HttpProblem.class, () -> filter.filter(context));

        assertThat(problem.getStatusCode()).isEqualTo(503);
        assertThat(problem.getHeaders()).containsEntry(BackupRestoreGuardFilter.RESTORE_BLOCK_HEADER, "true");
        assertThat(problem.getHeaders()).containsEntry("Cache-Control", "no-store");
        verify(context, never()).abortWith(any());
    }

    @Test
    void allowsOnlyPublicStatusAndRecoveryEndpointsWhileBlocked() {
        BackupRestoreGuardFilter filter = filter(true);
        ContainerRequestContext maintenance = request(filter, "GET", MaintenanceStatusResource.class, "status");
        assertDoesNotThrow(() -> filter.filter(maintenance));
        ContainerRequestContext retry = request(filter, "POST", AdminFullBackupResource.class, "retryPreparedRestore");
        assertDoesNotThrow(() -> filter.filter(retry));
        ContainerRequestContext logout = request(filter, "DELETE", AuthenticationResource.class, "logout");
        assertDoesNotThrow(() -> filter.filter(logout));
        ContainerRequestContext protectedAdmin = request(filter, "GET", AdminUserResource.class, "getUsers");
        assertThrows(HttpProblem.class, () -> filter.filter(protectedAdmin));

        verify(maintenance, never()).abortWith(any());
        verify(retry, never()).abortWith(any());
        verify(logout, never()).abortWith(any());
        verify(protectedAdmin, never()).abortWith(any());
    }

    @Test
    void doesNotInterfereOutsideBlockedRestoreState() {
        BackupRestoreGuardFilter filter = filter(false);
        ContainerRequestContext context = request(filter, "POST", UserResource.class, "registerUser");
        filter.filter(context);
        verify(context, never()).abortWith(any());
    }

    private BackupRestoreGuardFilter filter(boolean blocked) {
        BackupMaintenanceService maintenanceService = mock(BackupMaintenanceService.class);
        when(maintenanceService.isRestoreBlocked()).thenReturn(blocked);
        BackupRestoreGuardFilter filter = new BackupRestoreGuardFilter();
        filter.maintenanceService = maintenanceService;
        return filter;
    }

    /** GHSA-r3m9-95fw-whmm: the decision follows the matched route, not a request URI that only looks allowed. */
    @Test
    void decidesByMatchedRouteNotByRequestUri() {
        BackupRestoreGuardFilter filter = filter(true);
        ContainerRequestContext disguised = request(filter, "GET", AdminUserResource.class, "getUsers");
        UriInfo uriInfo = mock(UriInfo.class);
        when(disguised.getUriInfo()).thenReturn(uriInfo);
        when(uriInfo.getRequestUri())
                .thenReturn(URI.create("http://localhost/api/v1/system/maintenance"));

        assertThrows(HttpProblem.class, () -> filter.filter(disguised));
    }

    private ContainerRequestContext request(BackupRestoreGuardFilter filter, String method,
                                            Class<?> resourceClass, String methodName) {
        filter.resourceInfo = resourceInfo(resourceClass, methodName);
        ContainerRequestContext context = mock(ContainerRequestContext.class);
        when(context.getMethod()).thenReturn(method);
        return context;
    }
}
