package org.github.tess1o.geopulse.immich.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import io.smallrye.common.annotation.Blocking;
import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.RequestScoped;
import jakarta.inject.Inject;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.PUT;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import org.eclipse.microprofile.openapi.annotations.enums.SchemaType;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.immich.model.ImmichAlbum;
import org.github.tess1o.geopulse.immich.model.ImmichConfigResponse;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoMapMarkersResponse;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichPhotoSearchResponse;
import org.github.tess1o.geopulse.immich.model.TestImmichConnectionRequest;
import org.github.tess1o.geopulse.immich.model.TestImmichConnectionResponse;
import org.github.tess1o.geopulse.immich.model.UpdateImmichConfigRequest;
import org.github.tess1o.geopulse.immich.service.ImmichService;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportPreview;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportRequest;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportService;
import org.github.tess1o.geopulse.importdata.model.ImportJobResponse;
import org.github.tess1o.geopulse.shared.api.ApiPaths;
import org.jboss.resteasy.reactive.RestResponse;

import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.format.DateTimeParseException;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.extensions.Extension;
import org.github.tess1o.geopulse.shared.openapi.ApiExtensions;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.IMMICH_PHOTO_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_IMMICH_CONFIG;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_IMMICH_SEARCH;

@Path(ApiPaths.INTEGRATIONS + "/immich")
@Produces(MediaType.APPLICATION_JSON)
@Consumes(MediaType.APPLICATION_JSON)
@RequestScoped
@RolesAllowed({"USER", "ADMIN"})
@Tag(name = ApiTags.IMMICH)
public class ImmichResource {

    @Inject
    ImmichService immichService;

    @Inject
    ImmichTimelineImportService immichTimelineImportService;

    @Inject
    CurrentUserService currentUserService;

    @GET
    @Blocking
    @APIResponse(responseCode = "204", description = "Immich is not configured")
    @APIResponse(responseCode = "200", description = "Immich configuration",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = ImmichConfigResponse.class)))
    @Operation(summary = "Get Immich settings",
            description = "Returns the signed-in user's Immich server URL, API key, and whether the integration is "
                    + "enabled, or `204 No Content` when Immich is not configured.")
    public RestResponse<ImmichConfigResponse> getImmichConfig() {
        return getConfig(currentUserService.getCurrentUserId());
    }

    @PUT
    @Blocking
    @APIResponse(responseCode = "204", description = "Immich configuration updated")
    @Operation(summary = "Save Immich settings",
            description = "Saves the Immich server URL and API key of the signed-in user and enables or disables the "
                    + "integration.")
    public RestResponse<Void> updateImmichConfig(@NotNull @Valid UpdateImmichConfigRequest request) {
        return updateConfig(currentUserService.getCurrentUserId(), request);
    }

    @GET
    @Path("/photos/search")
    @Blocking
    @Operation(summary = "Search Immich photos",
            description = "Searches the user's Immich library for photos taken in a time range, optionally near a "
                    + "location or in a city or country. Returns photo metadata; load the images through the "
                    + "thumbnail, preview, and download endpoints.")
    public CompletableFuture<ImmichPhotoSearchResponse> searchPhotos(
            @Parameter(description = "Start of the time range, as an ISO-8601 date-time with offset. Required.",
                    example = "2025-06-01T00:00:00Z")
            @QueryParam("from") String startDate,
            @Parameter(description = "End of the time range, as an ISO-8601 date-time with offset. Required.",
                    example = "2025-06-30T23:59:59Z")
            @QueryParam("to") String endDate,
            @Parameter(description = "Latitude of a search center. Use with `longitude` and `radiusMeters`.")
            @QueryParam("latitude") Double latitude,
            @Parameter(description = "Longitude of a search center.")
            @QueryParam("longitude") Double longitude,
            @Parameter(description = "Search radius around the center, in meters.")
            @QueryParam("radiusMeters") Double radiusMeters,
            @Parameter(description = "Only photos Immich places in this city.")
            @QueryParam("city") String city,
            @Parameter(description = "Only photos Immich places in this country.")
            @QueryParam("country") String country,
            @Parameter(description = "Maximum number of photos.")
            @QueryParam("limit") Integer limit) {
        return searchPhotosForUser(currentUserService.getCurrentUserId(), startDate, endDate,
                latitude, longitude, radiusMeters, city, country, limit);
    }

    @GET
    @Path("/photos/map-markers")
    @Blocking
    @Operation(summary = "Get photo map markers",
            description = "Returns Immich photos matching the search, grouped into map markers by rounded "
                    + "coordinates, with the number of photos per marker.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public CompletableFuture<ImmichPhotoMapMarkersResponse> getPhotoMapMarkers(
            @Parameter(description = "Start of the time range, as an ISO-8601 date-time with offset. Required.",
                    example = "2025-06-01T00:00:00Z")
            @QueryParam("from") String startDate,
            @Parameter(description = "End of the time range, as an ISO-8601 date-time with offset. Required.",
                    example = "2025-06-30T23:59:59Z")
            @QueryParam("to") String endDate,
            @Parameter(description = "Latitude of a search center. Use with `longitude` and `radiusMeters`.")
            @QueryParam("latitude") Double latitude,
            @Parameter(description = "Longitude of a search center.")
            @QueryParam("longitude") Double longitude,
            @Parameter(description = "Search radius around the center, in meters.")
            @QueryParam("radiusMeters") Double radiusMeters,
            @Parameter(description = "Only photos Immich places in this city.")
            @QueryParam("city") String city,
            @Parameter(description = "Only photos Immich places in this country.")
            @QueryParam("country") String country,
            @Parameter(description = "Decimal places used to group nearby photos into one marker.")
            @QueryParam("coordinatePrecision") Integer coordinatePrecision) {
        return photoMapMarkersForUser(currentUserService.getCurrentUserId(), startDate, endDate,
                latitude, longitude, radiusMeters, city, country, coordinatePrecision);
    }

    @GET
    @Path("/photos/by-marker")
    @Blocking
    @Operation(summary = "List photos of a map marker",
            description = "Returns the photos behind one marker from the map-markers endpoint. Send the same search "
                    + "parameters and precision, plus the marker coordinates.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public CompletableFuture<ImmichPhotoSearchResponse> getPhotosForMapMarker(
            @Parameter(description = "Start of the time range, as an ISO-8601 date-time with offset. Required.",
                    example = "2025-06-01T00:00:00Z")
            @QueryParam("from") String startDate,
            @Parameter(description = "End of the time range, as an ISO-8601 date-time with offset. Required.",
                    example = "2025-06-30T23:59:59Z")
            @QueryParam("to") String endDate,
            @Parameter(description = "Latitude of a search center. Use with `longitude` and `radiusMeters`.")
            @QueryParam("latitude") Double latitude,
            @Parameter(description = "Longitude of a search center.")
            @QueryParam("longitude") Double longitude,
            @Parameter(description = "Search radius around the center, in meters.")
            @QueryParam("radiusMeters") Double radiusMeters,
            @Parameter(description = "Only photos Immich places in this city.")
            @QueryParam("city") String city,
            @Parameter(description = "Only photos Immich places in this country.")
            @QueryParam("country") String country,
            @Parameter(description = "Latitude of the marker. Required.")
            @QueryParam("markerLatitude") Double markerLatitude,
            @Parameter(description = "Longitude of the marker. Required.")
            @QueryParam("markerLongitude") Double markerLongitude,
            @Parameter(description = "Decimal places used to group nearby photos into one marker.")
            @QueryParam("coordinatePrecision") Integer coordinatePrecision,
            @Parameter(description = "Maximum number of photos.")
            @QueryParam("limit") Integer limit) {
        return photosForMapMarkerForUser(currentUserService.getCurrentUserId(), startDate, endDate,
                latitude, longitude, radiusMeters, city, country, markerLatitude, markerLongitude,
                coordinatePrecision, limit);
    }

    @GET
    @Path("/albums")
    @Blocking
    @Operation(summary = "List Immich albums",
            description = "Returns the albums in the user's Immich library, for example to pick an album for a share "
                    + "link.")
    public CompletableFuture<List<ImmichAlbum>> listAlbums() {
        return immichService.listAlbums(currentUserService.getCurrentUserId());
    }

    @GET
    @Path("/timeline-imports/preview")
    @Blocking
    @Operation(summary = "Preview a timeline import from Immich photos",
            description = "Reads the user's own Immich photos, optionally only those in some albums and taken in a "
                    + "time range, and returns the stays an import would add to the timeline and the photos it "
                    + "would leave out. Nothing is saved. Photos only fill days without other GPS data. Reading a "
                    + "large library can take a while.")
    public ImmichTimelineImportPreview previewTimelineImport(
            @Parameter(description = "Only photos in at least one of these albums. Repeat for several albums.")
            @QueryParam("albumIds") List<String> albumIds,
            @Parameter(description = "Only photos taken at or after this time, as an ISO-8601 date-time with offset. "
                    + "Send together with `endTime`.", example = "2015-01-01T00:00:00Z")
            @QueryParam("startTime") String startTime,
            @Parameter(description = "Only photos taken at or before this time. Send together with `startTime`.",
                    example = "2015-12-31T23:59:59Z")
            @QueryParam("endTime") String endTime) {
        ImmichTimelineImportRequest request = new ImmichTimelineImportRequest(
                albumIds, parseInstant(startTime, "startTime"), parseInstant(endTime, "endTime"));
        return immichTimelineImportService.preview(currentUserService.getCurrentUserId(), request);
    }

    @POST
    @Path("/timeline-imports")
    @Blocking
    @Operation(summary = "Import timeline stays from Immich photos",
            description = "Starts an import job that adds the stays the preview shows: GPS points with the source "
                    + "`IMMICH`, placed where the photos were taken. Re-importing a period replaces the Immich "
                    + "points an earlier import added there. Only one import can run at a time; poll `GET "
                    + "/api/v1/imports/{importJobId}` for progress. Delete `/api/v1/gps/points/sources/IMMICH` to "
                    + "remove everything Immich imports added.")
    public ImportJobResponse startTimelineImport(@NotNull @Valid ImmichTimelineImportRequest request) {
        return ImportJobResponse.from(
                immichTimelineImportService.startImport(currentUserService.getCurrentUserId(), request));
    }

    @POST
    @Path("/connection-tests")
    @Blocking
    @Operation(summary = "Test an Immich connection",
            description = "Checks that GeoPulse can reach an Immich server with the given URL and API key, without "
                    + "saving them. When the API key is omitted, the saved key is used.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public CompletableFuture<TestImmichConnectionResponse> testImmichConnection(
            @NotNull @Valid TestImmichConnectionRequest request) {
        return immichService.testImmichConnection(currentUserService.getCurrentUserId(), request);
    }

    @GET
    @Path("/photos/{photoId}/thumbnail")
    @Produces("image/jpeg")
    @Blocking
    @APIResponse(responseCode = "200", description = "Immich photo thumbnail",
            content = @Content(mediaType = "image/jpeg",
                    schema = @Schema(type = SchemaType.STRING, format = "binary")))
    @Operation(summary = "Get a photo thumbnail",
            description = "Returns a small JPEG thumbnail of an Immich photo, fetched through GeoPulse.")
    public CompletableFuture<Response> getPhotoThumbnail(
            @Parameter(description = "Immich asset ID.")
            @PathParam("photoId") String photoId) {
        return photoBytes(currentUserService.getCurrentUserId(), photoId, PhotoVariant.THUMBNAIL);
    }

    @GET
    @Path("/photos/{photoId}/preview")
    @Produces("image/jpeg")
    @Blocking
    @APIResponse(responseCode = "200", description = "Immich photo preview",
            content = @Content(mediaType = "image/jpeg",
                    schema = @Schema(type = SchemaType.STRING, format = "binary")))
    @Operation(summary = "Get a photo preview",
            description = "Returns a larger JPEG preview of an Immich photo, fetched through GeoPulse.")
    public CompletableFuture<Response> getPhotoPreview(
            @Parameter(description = "Immich asset ID.")
            @PathParam("photoId") String photoId) {
        return photoBytes(currentUserService.getCurrentUserId(), photoId, PhotoVariant.PREVIEW);
    }

    @GET
    @Path("/photos/{photoId}/download")
    @Produces("image/jpeg")
    @Blocking
    @APIResponse(responseCode = "200", description = "Original Immich photo",
            content = @Content(mediaType = "image/jpeg",
                    schema = @Schema(type = SchemaType.STRING, format = "binary")))
    @Operation(summary = "Download a photo",
            description = "Downloads the original file of an Immich photo.")
    public CompletableFuture<Response> downloadPhoto(
            @Parameter(description = "Immich asset ID.")
            @PathParam("photoId") String photoId) {
        return photoBytes(currentUserService.getCurrentUserId(), photoId, PhotoVariant.ORIGINAL);
    }

    private RestResponse<ImmichConfigResponse> getConfig(UUID userId) {
        return immichService.getUserImmichConfig(userId)
                .map(RestResponse::ok)
                .orElseGet(RestResponse::noContent);
    }

    private RestResponse<Void> updateConfig(UUID userId, UpdateImmichConfigRequest request) {
        try {
            immichService.updateUserImmichConfig(userId, request);
            return RestResponse.noContent();
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_IMMICH_CONFIG, INVALID_IMMICH_CONFIG.title(), exception);
        }
    }

    private CompletableFuture<ImmichPhotoSearchResponse> searchPhotosForUser(
            UUID userId, String startDate, String endDate, Double latitude, Double longitude,
            Double radiusMeters, String city, String country, Integer limit) {
        ImmichPhotoSearchRequest request = buildSearchRequest(
                startDate, endDate, latitude, longitude, radiusMeters, city, country, limit);
        return immichService.searchPhotos(userId, request);
    }

    private CompletableFuture<ImmichPhotoMapMarkersResponse> photoMapMarkersForUser(
            UUID userId, String startDate, String endDate, Double latitude, Double longitude,
            Double radiusMeters, String city, String country, Integer coordinatePrecision) {
        ImmichPhotoSearchRequest request = buildSearchRequest(
                startDate, endDate, latitude, longitude, radiusMeters, city, country, null);
        return immichService.getPhotoMapMarkers(userId, request, coordinatePrecision);
    }

    private CompletableFuture<ImmichPhotoSearchResponse> photosForMapMarkerForUser(
            UUID userId, String startDate, String endDate, Double latitude, Double longitude,
            Double radiusMeters, String city, String country, Double markerLatitude,
            Double markerLongitude, Integer coordinatePrecision, Integer limit) {
        if (markerLatitude == null || markerLongitude == null) {
            throw new GeoPulseException(INVALID_IMMICH_SEARCH, "markerLatitude and markerLongitude are required",
                    Map.of("fields", "markerLatitude,markerLongitude"));
        }
        ImmichPhotoSearchRequest request = buildSearchRequest(
                startDate, endDate, latitude, longitude, radiusMeters, city, country, null);
        return immichService.getPhotosForMapMarker(
                userId, request, markerLatitude, markerLongitude, coordinatePrecision, limit);
    }

    private CompletableFuture<Response> photoBytes(UUID userId, String photoId, PhotoVariant variant) {
        CompletableFuture<byte[]> bytes = switch (variant) {
            case THUMBNAIL -> immichService.getPhotoThumbnail(userId, photoId);
            case PREVIEW -> immichService.getPhotoPreview(userId, photoId);
            case ORIGINAL -> immichService.getPhotoOriginal(userId, photoId);
        };

        return bytes.thenApply(image -> {
            Response.ResponseBuilder response = Response.ok(image).header("Cache-Control", "max-age=3600");
            if (variant == PhotoVariant.ORIGINAL) {
                response.header("Content-Disposition", "attachment; filename=\"photo_" + photoId + ".jpg\"");
            }
            return response.build();
        }).exceptionally(throwable -> {
            throw new GeoPulseException(IMMICH_PHOTO_NOT_FOUND, "Immich photo could not be retrieved",
                    Map.of("photoId", photoId));
        });
    }

    private ImmichPhotoSearchRequest buildSearchRequest(
            String startDate, String endDate, Double latitude, Double longitude,
            Double radiusMeters, String city, String country, Integer limit) {
        try {
            ImmichPhotoSearchRequest request = new ImmichPhotoSearchRequest();
            request.setStartDate(OffsetDateTime.parse(startDate));
            request.setEndDate(OffsetDateTime.parse(endDate));
            request.setLatitude(latitude);
            request.setLongitude(longitude);
            request.setRadiusMeters(radiusMeters);
            request.setCity(city);
            request.setCountry(country);
            request.setLimit(limit);
            return request;
        } catch (DateTimeParseException | NullPointerException exception) {
            throw new GeoPulseException(INVALID_IMMICH_SEARCH, "startDate and endDate must use ISO-8601 format", exception);
        }
    }

    private static Instant parseInstant(String value, String name) {
        if (value == null || value.isBlank()) {
            return null;
        }
        try {
            return OffsetDateTime.parse(value).toInstant();
        } catch (DateTimeParseException exception) {
            throw new GeoPulseException(INVALID_IMMICH_SEARCH, name + " must use ISO-8601 format", exception);
        }
    }

    private enum PhotoVariant {
        THUMBNAIL,
        PREVIEW,
        ORIGINAL
    }
}
