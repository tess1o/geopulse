package org.github.tess1o.geopulse.memories.rest;

import io.smallrye.common.annotation.Blocking;
import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.DELETE;
import jakarta.ws.rs.DefaultValue;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.core.MediaType;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.memories.model.dto.HiddenMemoryDto;
import org.github.tess1o.geopulse.memories.model.dto.HideMemoryRequest;
import org.github.tess1o.geopulse.memories.model.dto.MemoryEditionDto;
import org.github.tess1o.geopulse.memories.model.dto.MemoryPhotosDto;
import org.github.tess1o.geopulse.memories.service.HiddenMemoriesService;
import org.github.tess1o.geopulse.memories.service.MemoriesService;
import org.github.tess1o.geopulse.immich.service.ImmichService;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.jboss.resteasy.reactive.RestResponse;

import java.time.DateTimeException;
import java.time.Duration;
import java.time.Instant;
import java.time.ZoneId;
import java.util.List;
import java.util.concurrent.CompletionStage;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_MEMORY_PHOTO_RANGE;

@Path("/memories")
@ApplicationScoped
@Consumes(MediaType.APPLICATION_JSON)
@Produces(MediaType.APPLICATION_JSON)
@RolesAllowed({"USER", "ADMIN"})
@Tag(name = ApiTags.MEMORIES)
public class MemoriesResource {

    static final Duration MAX_PHOTO_RANGE = Duration.ofDays(400);
    static final int MAX_PHOTOS = 6;

    private final MemoriesService memoriesService;
    private final ImmichService immichService;
    private final HiddenMemoriesService hiddenMemoriesService;
    private final CurrentUserService currentUserService;

    public MemoriesResource(MemoriesService memoriesService, ImmichService immichService,
                            HiddenMemoriesService hiddenMemoriesService, CurrentUserService currentUserService) {
        this.memoriesService = memoriesService;
        this.immichService = immichService;
        this.hiddenMemoriesService = hiddenMemoriesService;
        this.currentUserService = currentUserService;
    }

    @GET
    @APIResponse(responseCode = "200", description = "The edition's memories")
    @APIResponse(responseCode = "400", description = "Not a Sunday, or an edition that has not started")
    @Operation(summary = "Get an edition of memories",
            description = "Returns at most five memories for the seven days from the edition's Sunday in earlier "
                    + "years: events of those days, first recorded visits, trip and label anniversaries, and a place "
                    + "to rediscover. Dates are local where the user was. Without `edition`, returns the edition of "
                    + "the current week in the profile timezone.")
    public MemoryEditionDto getEdition(
            @Parameter(description = "The Sunday the edition starts on; defaults to the current edition.",
                    example = "2026-12-13")
            @QueryParam("edition") String edition) {
        var user = currentUserService.getCurrentUser();
        return memoriesService.edition(user.getId(), ZoneId.of(user.getTimezone()), edition);
    }

    @GET
    @Path("/photos")
    @Blocking
    @APIResponse(responseCode = "200", description = "Up to `limit` photos; empty when Immich is off, slow or failing")
    @APIResponse(responseCode = "400", description = "Not a range of at most 400 days, or a limit outside 1 to 6")
    @Operation(summary = "Get photos of a memory",
            description = "Returns up to `limit` photos taken in `[start, end)`, spread over it, from one small "
                    + "Immich search of a card's `photoWindow`, with how many photos that search found and whether "
                    + "Immich has more. Never waits more than a few seconds.")
    public CompletionStage<MemoryPhotosDto> getPhotos(
            @Parameter(description = "Start, as an ISO-8601 instant.", example = "2023-12-14T00:00:00Z")
            @QueryParam("start") String start,
            @Parameter(description = "End (exclusive), as an ISO-8601 instant.", example = "2023-12-18T00:00:00Z")
            @QueryParam("end") String end,
            @Parameter(description = "How many photos to return, 1 to 6.", example = "3")
            @QueryParam("limit") @DefaultValue("3") int limit) {
        if (limit < 1 || limit > MAX_PHOTOS) {
            throw new GeoPulseException(INVALID_MEMORY_PHOTO_RANGE, "limit must be 1 to " + MAX_PHOTOS);
        }
        if (start == null || end == null) {
            throw new GeoPulseException(INVALID_MEMORY_PHOTO_RANGE, "start and end are required");
        }
        Instant from;
        Instant to;
        try {
            from = Instant.parse(start);
            to = Instant.parse(end);
        } catch (DateTimeException e) {
            throw new GeoPulseException(INVALID_MEMORY_PHOTO_RANGE, "start and end must be ISO-8601 instants", e);
        }
        if (!from.isBefore(to) || Duration.between(from, to).compareTo(MAX_PHOTO_RANGE) > 0) {
            throw new GeoPulseException(INVALID_MEMORY_PHOTO_RANGE,
                    "start must be before end, at most " + MAX_PHOTO_RANGE.toDays() + " days apart");
        }
        return immichService.previewPhotos(currentUserService.getCurrentUserId(), from, to, limit)
                .thenApply(preview -> new MemoryPhotosDto(preview.photos(), preview.found(), preview.complete()));
    }

    @GET
    @Path("/hidden")
    @Operation(summary = "List hidden memories",
            description = "Returns the rules the signed-in user saved to hide memories, newest first.")
    public List<HiddenMemoryDto> getHidden() {
        return hiddenMemoriesService.list(currentUserService.getCurrentUserId());
    }

    @POST
    @Path("/hidden")
    @APIResponse(responseCode = "201", description = "Rule saved",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = HiddenMemoryDto.class)))
    @APIResponse(responseCode = "200", description = "The same rule already existed; it is returned unchanged")
    @APIResponse(responseCode = "400", description = "Invalid rule")
    @Operation(summary = "Hide memories",
            description = "Saves one of a memory card's hide targets. EVENT and DATES rules need `dateFrom` and "
                    + "`dateTo` (local dates, inclusive), which also end their key; other rules have no dates. "
                    + "Hiding what is already hidden returns the existing rule.")
    public RestResponse<HiddenMemoryDto> hide(@Valid @NotNull HideMemoryRequest request) {
        var hidden = hiddenMemoriesService.hide(currentUserService.getCurrentUserId(), request);
        return hidden.created()
                ? RestResponse.status(RestResponse.Status.CREATED, hidden.rule())
                : RestResponse.ok(hidden.rule());
    }

    @DELETE
    @Path("/hidden/{id}")
    @APIResponse(responseCode = "204", description = "Rule removed")
    @APIResponse(responseCode = "404", description = "No such rule for the signed-in user")
    @Operation(summary = "Unhide memories", description = "Removes a hide rule; its memories can appear again.")
    public void unhide(@Parameter(description = "Rule id.", example = "12") @PathParam("id") long id) {
        hiddenMemoriesService.unhide(currentUserService.getCurrentUserId(), id);
    }
}
