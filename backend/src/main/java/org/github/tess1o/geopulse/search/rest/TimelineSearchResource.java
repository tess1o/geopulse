package org.github.tess1o.geopulse.search.rest;

import com.fasterxml.jackson.databind.exc.MismatchedInputException;
import io.quarkus.resteasy.reactive.jackson.CustomDeserialization;
import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.RequestScoped;
import jakarta.inject.Inject;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.auth.model.ApiTokenScope;
import org.github.tess1o.geopulse.auth.security.RequiresApiTokenScope;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.search.TimelineSearchRequestReader;
import org.github.tess1o.geopulse.search.model.TimelineSearchCapabilities;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.search.model.TimelineSearchResponse;
import org.github.tess1o.geopulse.search.model.TimelineSearchTextMatch;
import org.github.tess1o.geopulse.search.service.TimelineSearchPhotoService;
import org.github.tess1o.geopulse.search.service.TimelineSearchService;
import org.github.tess1o.geopulse.shared.api.GeoPulseExceptionMapper;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.github.tess1o.geopulse.weather.service.WeatherConfigurationService;
import org.jboss.resteasy.reactive.server.ServerExceptionMapper;

@Path("/timeline/search")
@Consumes(MediaType.APPLICATION_JSON)
@Produces(MediaType.APPLICATION_JSON)
@RolesAllowed({"USER", "ADMIN"})
@RequestScoped
@Tag(name = ApiTags.TIMELINE)
public class TimelineSearchResource {

    @Inject CurrentUserService currentUser;
    @Inject TimelineSearchService search;
    @Inject TimelineSearchPhotoService photos;
    @Inject WeatherConfigurationService weatherConfiguration;
    @Inject GeoPulseExceptionMapper exceptionMapper;

    @GET
    @Path("/capabilities")
    @Operation(summary = "List the available timeline search filters",
            description = "Returns whether weather and photo filters are available for the signed-in user.")
    public TimelineSearchCapabilities capabilities() {
        var user = currentUser.getCurrentUser();
        return new TimelineSearchCapabilities(weatherConfiguration.isEnabled(), photos.isConfigured(user), photos.hasSmartSearch(user));
    }

    @POST
    @RequiresApiTokenScope(ApiTokenScope.READ)
    @CustomDeserialization(TimelineSearchRequestReader.class)
    @Operation(summary = "Find matching days in the authenticated user's timeline",
            description = "Searches recorded days using the requested filters and returns matching days with evidence and a pagination cursor.")
    public TimelineSearchResponse search(TimelineSearchRequest request) {
        return search.search(currentUser.getCurrentUser(), request);
    }

    @GET
    @Path("/text-match")
    @RequiresApiTokenScope(ApiTokenScope.READ)
    @Operation(summary = "Check whether a text-only search finds any day, without loading results or photos",
            description = "Returns whether the text matches at least one recorded day in the signed-in user’s timeline.")
    public TimelineSearchTextMatch textMatch(@Parameter(description = "Text to match.") @QueryParam("text") String text) {
        return search.textMatch(currentUser.getCurrentUser(), text);
    }

    @ServerExceptionMapper
    Response invalidRequest(MismatchedInputException exception) {
        return exceptionMapper.toResponse(TimelineSearchRequestReader.invalidRequest(exception));
    }
}
