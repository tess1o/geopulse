package org.github.tess1o.geopulse.auth.appconnection.rest;

import io.vertx.core.http.HttpServerRequest;
import jakarta.annotation.security.PermitAll;
import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.RequestScoped;
import jakarta.inject.Inject;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.DELETE;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.core.Context;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.auth.appconnection.model.AppAuthorizationRequest;
import org.github.tess1o.geopulse.auth.appconnection.model.AppAuthorizationResponse;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionClaimRequest;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionClaimResponse;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionResponse;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionSessionRequest;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionStatusResponse;
import org.github.tess1o.geopulse.auth.appconnection.service.AppConnectionAttemptLimiter;
import org.github.tess1o.geopulse.auth.appconnection.service.AppConnectionService;
import org.github.tess1o.geopulse.auth.model.AuthResponse;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.auth.service.SessionContextFactory;
import org.github.tess1o.geopulse.auth.session.model.SessionAuthMethod;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.api.UserIpAddress;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;

import java.util.Optional;
import java.util.UUID;
import java.util.function.Supplier;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.ACCESS_DENIED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.APP_CONNECTION_INVALID;

/** Connecting the phone app from the web UI, see {@link AppConnectionService}. */
@Path("/auth/app-connections")
@Produces(MediaType.APPLICATION_JSON)
@RequestScoped
@Tag(name = ApiTags.MOBILE_SIGN_IN)
public class AppConnectionResource {

    @Inject
    AppConnectionService appConnectionService;

    @Inject
    AppConnectionAttemptLimiter attemptLimiter;

    @Inject
    CurrentUserService currentUserService;

    @Inject
    SessionContextFactory sessionContextFactory;

    @Context
    HttpServerRequest request;

    @POST
    @RolesAllowed({"USER", "ADMIN"})
    @APIResponse(responseCode = "201", content = @Content(schema = @Schema(implementation = AppConnectionResponse.class)))
    @Operation(summary = "Start connecting the mobile app",
            description = "Creates a one-time code for a QR code, valid for 5 minutes. The app claims it with `POST "
                    + "/api/v1/auth/app-connections/claims`; it signs in only after this browser session allows it. "
                    + "A new code cancels the browser's previous one. Needs a signed-in session, not an API token.")
    public Response create() {
        return noStore(Response.status(Response.Status.CREATED)
                .entity(appConnectionService.create(currentUserService.getCurrentUserId(), browserSession())));
    }

    @GET
    @Path("/{id}")
    @RolesAllowed({"USER", "ADMIN"})
    @Operation(summary = "Get the state of a mobile app connection",
            description = "Only for the browser session that started it.")
    public AppConnectionStatusResponse status(@PathParam("id") UUID id) {
        return appConnectionService.status(id, browserSession());
    }

    @POST
    @Path("/{id}/approval")
    @RolesAllowed({"USER", "ADMIN"})
    @Operation(summary = "Allow the mobile app that claimed the code",
            description = "Let the user first compare `confirmationNumber` with the number the app shows.")
    public void approve(@PathParam("id") UUID id) {
        appConnectionService.approve(id, browserSession());
    }

    @DELETE
    @Path("/{id}")
    @RolesAllowed({"USER", "ADMIN"})
    @Operation(summary = "Deny or cancel a mobile app connection")
    public void cancel(@PathParam("id") UUID id) {
        appConnectionService.cancel(id, browserSession());
    }

    @POST
    @Path("/authorizations")
    @Consumes(MediaType.APPLICATION_JSON)
    @RolesAllowed({"USER", "ADMIN"})
    @APIResponse(responseCode = "201", content = @Content(schema = @Schema(implementation = AppAuthorizationResponse.class)))
    @Operation(summary = "Authorize the mobile app that opened this browser",
            description = "Creates a one-time code for the app that opened the sign-in page and sent its PKCE challenge. "
                    + "Only that app can exchange it, with `POST /api/v1/auth/app-connections/sessions`. Needs a "
                    + "signed-in session, not an API token.")
    public Response authorize(@Valid @NotNull AppAuthorizationRequest body) {
        return noStore(Response.status(Response.Status.CREATED).entity(appConnectionService.authorize(
                currentUserService.getCurrentUserId(), browserSession(), body.codeChallenge())));
    }

    @POST
    @Path("/claims")
    @Consumes(MediaType.APPLICATION_JSON)
    @PermitAll
    @Operation(summary = "Claim a scanned code",
            description = "Called by the mobile app. Binds the code to the app's secret and returns the number to show "
                    + "while the user allows the app in the browser.")
    public AppConnectionClaimResponse claim(@Valid @NotNull AppConnectionClaimRequest body) {
        return limited(() -> appConnectionService.claim(body.code(), body.codeChallenge()));
    }

    @POST
    @Path("/sessions")
    @Consumes(MediaType.APPLICATION_JSON)
    @PermitAll
    @APIResponse(responseCode = "200", description = "Signed in",
            content = @Content(schema = @Schema(implementation = AuthResponse.class)))
    @APIResponse(responseCode = "202", description = "The user has not allowed the app yet. Ask again in a moment.")
    @Operation(summary = "Exchange an allowed code for a session",
            description = "Called by the mobile app. Returns an access token and a refresh token, renewed with `POST "
                    + "/api/v1/auth/api-sessions/current/refresh`. Works once.")
    public Response redeem(@Valid @NotNull AppConnectionSessionRequest body) {
        Optional<AuthResponse> session = limited(() -> appConnectionService.redeem(body.code(), body.codeVerifier(),
                sessionContextFactory.context(SessionAuthMethod.MOBILE_CODE)));
        return noStore(session.map(Response::ok).orElseGet(Response::accepted));
    }

    private UUID browserSession() {
        return currentUserService.getCurrentSessionId()
                .orElseThrow(() -> new GeoPulseException(ACCESS_DENIED, "Sign in to connect the mobile app"));
    }

    private <T> T limited(Supplier<T> attempt) {
        String address = UserIpAddress.resolve(request);
        attemptLimiter.check(address);
        try {
            return attempt.get();
        } catch (GeoPulseException e) {
            if (e.code() == APP_CONNECTION_INVALID) {
                attemptLimiter.recordFailure(address);
            }
            throw e;
        }
    }

    private static Response noStore(Response.ResponseBuilder response) {
        return response.header("Cache-Control", "no-store").header("Pragma", "no-cache").build();
    }
}
