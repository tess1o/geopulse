package org.github.tess1o.geopulse.favorites.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.DELETE;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.PATCH;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.PUT;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.favorites.model.AddAreaToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.AddPointToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.BulkAddFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.BulkApplyFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.BulkAddFavoritesResult;
import org.github.tess1o.geopulse.favorites.model.BulkUpdateFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.BulkUpdateFavoritesResult;
import org.github.tess1o.geopulse.favorites.model.DistinctValuesDto;
import org.github.tess1o.geopulse.favorites.model.EditFavoriteDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteLocationsDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteReconcileRequest;
import org.github.tess1o.geopulse.favorites.model.FavoriteHistoryDateDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteHistoryDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteMutationResult;
import org.github.tess1o.geopulse.favorites.model.FavoritePeriodDto;
import org.github.tess1o.geopulse.favorites.model.FavoriteRevisionDto;
import org.github.tess1o.geopulse.favorites.model.SplitFavoriteDto;
import org.github.tess1o.geopulse.favorites.service.FavoriteChange;
import org.github.tess1o.geopulse.favorites.service.FavoriteHistoryService;
import org.github.tess1o.geopulse.favorites.service.FavoriteLocationService;
import org.github.tess1o.geopulse.geocoding.model.ReconciliationJobProgress;
import org.github.tess1o.geopulse.geocoding.service.ReconciliationJobProgressService;
import org.github.tess1o.geopulse.shared.api.JobResponse;
import org.jboss.resteasy.reactive.RestResponse;

import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.function.Supplier;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.extensions.Extension;
import org.github.tess1o.geopulse.shared.openapi.ApiExtensions;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.*;
import static org.github.tess1o.geopulse.streaming.service.AsyncTimelineGenerationService.ALREADY_RUNNING_JOB_NOTE;

@Path("/favorites")
@ApplicationScoped
@Consumes(MediaType.APPLICATION_JSON)
@Produces(MediaType.APPLICATION_JSON)
@RolesAllowed({"USER", "ADMIN"})
@Slf4j
@Tag(name = ApiTags.FAVORITES)
public class FavoritesResource {

    private final FavoriteLocationService service;
    private final CurrentUserService currentUserService;
    private final ReconciliationJobProgressService reconciliationProgressService;
    private final FavoriteHistoryService historyService;

    @Inject
    public FavoritesResource(FavoriteLocationService service,
                             CurrentUserService currentUserService,
                             ReconciliationJobProgressService reconciliationProgressService,
                             FavoriteHistoryService historyService) {
        this.service = service;
        this.currentUserService = currentUserService;
        this.reconciliationProgressService = reconciliationProgressService;
        this.historyService = historyService;
    }

    @GET
    @Operation(summary = "List favorites",
            description = "Returns all favorite points and areas of the signed-in user with their names, cities, and "
                    + "countries: every version of every place, each with the period it applies to, its history, "
                    + "the history's revision and its status now (ACTIVE, PAST or SCHEDULED).")
    public FavoriteLocationsDto getFavorites() {
        UUID userId = currentUserService.getCurrentUserId();
        log.info("User {} is retrieving favorites", userId);
        return service.getFavorites(userId);
    }

    @GET
    @Path("/histories/{historyId}")
    @APIResponse(responseCode = "200", description = "The place's history")
    @APIResponse(responseCode = "404", description = "History not found")
    @Operation(summary = "Get a favorite's history",
            description = "Returns the versions of one place over time, oldest first, with the gaps between them and "
                    + "the revision to send with changes. Every favorite belongs to a history; a favorite that never "
                    + "changed is the only version of its own.")
    public FavoriteHistoryDto getHistory(
            @Parameter(description = "History ID, as `historyId` in the favorites list.")
            @PathParam("historyId") UUID historyId) {
        return historyService.history(currentUserService.getCurrentUserId(), historyId);
    }

    @PUT
    @Path("/{favoriteId}")
    @APIResponse(responseCode = "200", description = "Favorite updated")
    @APIResponse(responseCode = "403", description = "Favorite is not owned by the current user")
    @APIResponse(responseCode = "409", description = "The history changed since `expectedRevision`")
    @Operation(summary = "Update a favorite",
            description = "Changes the name, city, country, a point's position or an area's shape of one version of a "
                    + "favorite. The new name applies to every visit named after this version. The period the version "
                    + "applies to is never changed here; see `PUT /favorites/{favoriteId}/period`. When the location "
                    + "changes, a background timeline regeneration starts from when the version applies and its job "
                    + "ID is returned; otherwise the job ID is empty." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult updateFavorite(
            @Parameter(description = "Favorite ID.")
            @PathParam("favoriteId") long favoriteId,
            @NotNull @Valid EditFavoriteDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> service.updateFavorite(userId, favoriteId, dto));
    }

    @PUT
    @Path("/{favoriteId}/period")
    @APIResponse(responseCode = "200", description = "Period changed")
    @APIResponse(responseCode = "409", description = "The history changed, or the period overlaps another version")
    @Operation(summary = "Change when a favorite applies",
            description = "Sets the period one version applies to. Both `validFrom` and `validUntil` must be sent; "
                    + "null means unbounded. The other versions keep their periods and must not overlap it; to move "
                    + "shared dates, send final-state PERIOD operations for all changed rows in one `POST /favorites/bulk-apply`."
                    + " Regenerates the timeline from the earliest changed date." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult setPeriod(
            @Parameter(description = "Favorite ID.")
            @PathParam("favoriteId") long favoriteId,
            @NotNull @Valid FavoritePeriodDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> historyService.setPeriod(userId, favoriteId, dto.getValidFrom(),
                dto.getValidUntil(), dto.getExpectedRevision()));
    }

    @POST
    @Path("/{favoriteId}/split")
    @APIResponse(responseCode = "200", description = "Favorite changed from the date")
    @APIResponse(responseCode = "409", description = "The history changed since `expectedRevision`")
    @Operation(summary = "Change a favorite from a date",
            description = "For a place that changed, such as a shop replaced by another at the same address. The "
                    + "version keeps applying before `effectiveFrom` and keeps naming earlier visits; a new version "
                    + "with the given name, and optionally city, country and location, applies from then until the "
                    + "end of the version's period. Regenerates the timeline from that date." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult split(
            @Parameter(description = "Favorite ID.")
            @PathParam("favoriteId") long favoriteId,
            @NotNull @Valid SplitFavoriteDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> historyService.split(userId, favoriteId, dto));
    }

    @POST
    @Path("/{favoriteId}/resume")
    @APIResponse(responseCode = "200", description = "Favorite applies again")
    @APIResponse(responseCode = "409", description = "The history changed, or another version applies then")
    @Operation(summary = "Apply an ended favorite again",
            description = "Creates a copy of the ended version in unoccupied time, from `at` until the next version. Regenerates the "
                    + "timeline from that date." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult resume(
            @Parameter(description = "Favorite ID.")
            @PathParam("favoriteId") long favoriteId,
            @NotNull @Valid FavoriteHistoryDateDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> historyService.resume(userId, favoriteId, dto.getAt(), dto.getExpectedRevision()));
    }

    @POST
    @Path("/{favoriteId}/undo-change")
    @APIResponse(responseCode = "200", description = "Change undone")
    @APIResponse(responseCode = "409", description = "The history changed since `expectedRevision`")
    @Operation(summary = "Undo a change of a favorite",
            description = "Removes this version; the version it took over from applies over its period instead. "
                    + "Later versions are kept." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult undoChange(
            @Parameter(description = "ID of the version to remove.")
            @PathParam("favoriteId") long favoriteId,
            @NotNull @Valid FavoriteRevisionDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> historyService.undoChange(userId, favoriteId, dto.getExpectedRevision()));
    }

    @DELETE
    @Path("/{favoriteId}")
    @APIResponse(responseCode = "200", description = "Favorite deleted")
    @APIResponse(responseCode = "404", description = "Favorite not found")
    @APIResponse(responseCode = "409", description = "The history changed since `expectedRevision`")
    @Operation(summary = "Delete a favorite",
            description = "Deletes one version of a favorite. Other versions keep their periods; visits in its "
                    + "period fall back to their reverse-geocoded names. Starts a background timeline regeneration so "
                    + "existing stays pick up the change; the response contains the job ID to poll with `GET "
                    + "/api/v1/timeline/jobs/{jobId}`." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult deleteFavorite(
            @Parameter(description = "Favorite ID.")
            @PathParam("favoriteId") long favoriteId,
            @Parameter(description = "Revision of the favorite's history the deletion is based on; not checked when "
                    + "absent.")
            @QueryParam("expectedRevision") Long expectedRevision) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> historyService.delete(userId, favoriteId, expectedRevision));
    }

    @POST
    @Path("/points")
    @APIResponse(responseCode = "201", description = "Point favorite created",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = FavoriteMutationResult.class)))
    @Operation(summary = "Add a favorite point",
            description = "Creates a favorite at a single location, optionally applying only from `validFrom` and/or "
                    + "until `validUntil`. Stays near the point that start in its period use the favorite's name. "
                    + "Starts a background timeline regeneration so existing stays pick up the change; the response "
                    + "contains the job ID to poll with `GET /api/v1/timeline/jobs/{jobId}`." + ALREADY_RUNNING_JOB_NOTE)
    public RestResponse<FavoriteMutationResult> addPointToFavorites(@NotNull @Valid AddPointToFavoritesDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return RestResponse.status(Response.Status.CREATED, apply(userId, () -> service.addFavorite(userId, dto)));
    }

    @POST
    @Path("/areas")
    @APIResponse(responseCode = "201", description = "Area favorite created",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = FavoriteMutationResult.class)))
    @Operation(summary = "Add a favorite area",
            description = "Creates a favorite covering a polygon or rectangle, such as a campus or a park, optionally "
                    + "applying only from `validFrom` and/or until `validUntil`. Stays inside the area that start in "
                    + "its period use the favorite's name. Starts a background timeline regeneration so existing "
                    + "stays pick up the change; the response contains the job ID to poll with `GET "
                    + "/api/v1/timeline/jobs/{jobId}`." + ALREADY_RUNNING_JOB_NOTE)
    public RestResponse<FavoriteMutationResult> addAreaToFavorites(@NotNull @Valid AddAreaToFavoritesDto dto) {
        UUID userId = currentUserService.getCurrentUserId();
        return RestResponse.status(Response.Status.CREATED, apply(userId, () -> service.addFavorite(userId, dto)));
    }

    @POST
    @Path("/bulk-apply")
    @APIResponse(responseCode = "409", description = "A history changed since its revision, or periods would overlap")
    @APIResponse(responseCode = "200", description = "Changes applied",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = FavoriteMutationResult.class)))
    @Operation(summary = "Apply queued favorite changes",
            description = "Atomically creates, edits, changes histories of and deletes favorites, in that order; "
                    + "history changes apply in the given order. Any failure rolls back all changes; a failing "
                    + "history change is reported with its `operationIndex`. One timeline regeneration starts after "
                    + "committing, from the earliest date the batch affects, and its job ID is returned; the job ID "
                    + "is empty when the batch needs none." + ALREADY_RUNNING_JOB_NOTE)
    public FavoriteMutationResult applyBulkChanges(@NotNull @Valid BulkApplyFavoritesDto request) {
        UUID userId = currentUserService.getCurrentUserId();
        return apply(userId, () -> service.applyBulkChanges(userId, request));
    }

    @POST
    @Path("/bulk")
    @APIResponse(responseCode = "201", description = "Favorites created",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = BulkAddFavoritesResult.class)))
    @Operation(summary = "Add several favorites",
            description = "Creates several favorite points and areas in one request, each optionally with a period. "
                    + "The response reports which ones succeeded. A single timeline regeneration job is started for "
                    + "all of them." + ALREADY_RUNNING_JOB_NOTE)
    public RestResponse<BulkAddFavoritesResult> bulkAddFavorites(@NotNull @Valid BulkAddFavoritesDto request) {
        if (request.getPoints().isEmpty() && request.getAreas().isEmpty()) {
            throw new GeoPulseException(NO_FAVORITES_PROVIDED, "No favorites provided for bulk add");
        }

        UUID userId = currentUserService.getCurrentUserId();
        try {
            BulkAddFavoritesResult result = service.bulkAddFavorites(userId, request);
            if (result.getSuccessCount() == 0) {
                throw new GeoPulseException(FAVORITES_BULK_CREATE_FAILED, "Failed to add any favorites");
            }
            FavoriteMutationResult outcome = service.afterCommit(userId,
                    new FavoriteChange(result.getRebuildFrom(), java.util.Set.of(), null));
            if (outcome.jobId() != null) {
                result.setJobId(outcome.jobId().toString());
            }
            result.setQueued(outcome.queued());
            return RestResponse.status(Response.Status.CREATED, result);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_FAVORITE, INVALID_FAVORITE.title(), exception);
        }
    }

    @PATCH
    @Path("/bulk-update")
    @Operation(summary = "Set city or country of several favorites",
            description = "Sets the city, the country, or both, on several favorites at once, for example to fix "
                    + "inconsistent names.")
    public BulkUpdateFavoritesResult bulkUpdateFavorites(@NotNull @Valid BulkUpdateFavoritesDto request) {
        try {
            BulkUpdateFavoritesResult result = service.bulkUpdateFavorites(
                    currentUserService.getCurrentUserId(), request);
            if (result.getSuccessCount() == 0) {
                throw new GeoPulseException(FAVORITES_BULK_UPDATE_FAILED, "Failed to update any favorites");
            }
            return result;
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_FAVORITE, INVALID_FAVORITE.title(), exception);
        }
    }

    @GET
    @Path("/distinct-values")
    @Operation(summary = "List favorite cities and countries",
            description = "Returns the distinct city and country names used by the signed-in user's favorites, for "
                    + "filters and autocomplete.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public DistinctValuesDto getDistinctValues() {
        return service.getDistinctValues(currentUserService.getCurrentUserId());
    }

    @POST
    @Path("/reconcile/bulk")
    @Operation(summary = "Re-resolve favorite addresses",
            description = "Starts a background job that looks up the city and country of favorites again with a "
                    + "chosen geocoding provider. Pass specific `favoriteIds`, or set `reconcileAll` with optional "
                    + "filters. Only one reconciliation job per user can run at a time. Poll `GET "
                    + "/api/v1/favorites/reconcile/jobs/{jobId}` for progress.")
    public JobResponse reconcileFavoritesBulk(@NotNull @Valid FavoriteReconcileRequest request) {
        UUID userId = currentUserService.getCurrentUserId();
        Optional<ReconciliationJobProgress> activeJob = reconciliationProgressService.getUserActiveJob(userId);
        if (activeJob.isPresent()) {
            throw new GeoPulseException(RECONCILIATION_ALREADY_ACTIVE,
                    "You already have an active reconciliation job",
                    Map.of("jobId", activeJob.get().getJobId().toString()));
        }
        return new JobResponse(service.reconcileWithProviderAsync(userId, request));
    }

    @GET
    @Path("/reconcile/jobs/{jobId}")
    @Operation(summary = "Get favorite reconciliation progress",
            description = "Returns the progress and result of a favorite reconciliation job.")
    public ReconciliationJobProgress getReconciliationJobProgress(
            @Parameter(description = "Reconciliation job ID.")
            @PathParam("jobId") String jobId) {
        UUID parsedJobId;
        try {
            parsedJobId = UUID.fromString(jobId);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_RECONCILIATION_JOB_ID, "Invalid job ID format", exception);
        }

        ReconciliationJobProgress progress = reconciliationProgressService.getJobProgress(parsedJobId)
                .orElseThrow(() -> new GeoPulseException(RECONCILIATION_JOB_NOT_FOUND, "Job not found"));
        if (!progress.getUserId().equals(currentUserService.getCurrentUserId())) {
            throw new GeoPulseException(RECONCILIATION_JOB_ACCESS_DENIED, "Access denied");
        }
        return progress;
    }
    /**
     * Runs a favorite change in its own transaction, then schedules the timeline regeneration it recorded. Validation
     * failures of older service methods arrive as IllegalArgumentException and SecurityException.
     */
    private FavoriteMutationResult apply(UUID userId, Supplier<FavoriteChange> change) {
        FavoriteChange committed;
        try {
            committed = change.get();
        } catch (SecurityException exception) {
            throw new GeoPulseException(FAVORITE_ACCESS_DENIED, "Not authorized to change this favorite", exception);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_FAVORITE, exception.getMessage() != null
                    ? exception.getMessage() : INVALID_FAVORITE.title(), exception);
        }
        return service.afterCommit(userId, committed);
    }
}
