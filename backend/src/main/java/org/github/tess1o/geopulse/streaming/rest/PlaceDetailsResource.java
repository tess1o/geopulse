package org.github.tess1o.geopulse.streaming.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.RequestScoped;
import jakarta.inject.Inject;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.ws.rs.*;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import jakarta.ws.rs.core.StreamingOutput;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.openapi.annotations.enums.SchemaType;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.shared.api.PageResponse;
import org.github.tess1o.geopulse.geocoding.service.LocationTimezoneService;
import org.github.tess1o.geopulse.streaming.model.dto.PlaceDetailsDTO;
import org.github.tess1o.geopulse.streaming.model.dto.PlaceGeometryDTO;
import org.github.tess1o.geopulse.streaming.model.dto.PlacePhotoSearchWindowDTO;
import org.github.tess1o.geopulse.streaming.model.dto.PlaceVisitDTO;
import org.github.tess1o.geopulse.streaming.model.dto.UpdatePlaceNameRequest;
import org.github.tess1o.geopulse.streaming.service.PlaceDetailsService;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.jboss.resteasy.reactive.RestResponse;

import java.io.BufferedWriter;
import java.io.OutputStreamWriter;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.time.ZoneId;
import java.time.format.DateTimeFormatter;
import java.util.List;
import java.util.Locale;
import java.util.Optional;
import java.util.UUID;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.extensions.Extension;
import org.github.tess1o.geopulse.shared.openapi.ApiExtensions;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_PAGE;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_PLACE_REQUEST;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.PLACE_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.PLACE_RENAME_NOT_ALLOWED;

/**
 * REST API resource for place details and visit history.
 * Provides endpoints to view comprehensive information about specific locations.
 */
@Path("/places")
@Produces(MediaType.APPLICATION_JSON)
@Consumes(MediaType.APPLICATION_JSON)
@Slf4j
@RequestScoped
@Tag(name = ApiTags.PLACES)
public class PlaceDetailsResource {

    @Inject
    PlaceDetailsService placeDetailsService;

    @Inject
    CurrentUserService currentUserService;

    @Inject
    LocationTimezoneService locationTimezoneService;

    /**
     * Get comprehensive details for a specific place including statistics.
     *
     * @param type place type ("favorite" or "geocoding")
     * @param id   place ID
     * @return place details with statistics
     */
    @GET
    @Path("/{type}/{id}")
    @RolesAllowed({"USER", "ADMIN"})
    @Operation(summary = "Get place details",
            description = "Returns a place with its name, coordinates or area, and visit statistics such as the "
                    + "number of visits, total and average time spent, and first and last visit.")
    public PlaceDetailsDTO getPlaceDetails(
            @Parameter(description = "`favorite` for a favorite place or area, `geocoding` for a reverse-geocoded "
                    + "location.", example = "favorite")
            @PathParam("type") String type,
            @Parameter(description = "ID of the favorite or geocoding result.")
            @PathParam("id") Long id,
            @Parameter(description = "Add the local timezone of the place (`locationTimezone`), resolved from the "
                    + "nearest GeoNames city. Defaults to `false`.")
            @QueryParam("includeLocationTimezones") @DefaultValue("false") boolean includeLocationTimezones) {
        UserEntity user = currentUserService.getCurrentUser();
        UUID userId = user.getId();
        log.info("Place details request from user {} for {}:{}", userId, type, id);

        PlaceDetailsDTO details = placeDetailsService.getPlaceDetails(type, id, userId, user.getTimezone())
                .orElseThrow(() -> new GeoPulseException(PLACE_NOT_FOUND, "Place not found or access denied"));
        if (includeLocationTimezones) {
            double[] center = geometryCenter(details.getGeometry());
            if (center != null) {
                details.setLocationTimezone(locationTimezoneService.resolve(center[0], center[1], "places"));
            }
        }
        return details;
    }

    /** [lat, lon] of a point place, or the middle of an area's bounding box. */
    private static double[] geometryCenter(PlaceGeometryDTO geometry) {
        if (geometry == null) {
            return null;
        }
        if (geometry.getLatitude() != null && geometry.getLongitude() != null) {
            return new double[]{geometry.getLatitude(), geometry.getLongitude()};
        }
        if (geometry.getNorthEast() != null && geometry.getSouthWest() != null) {
            return new double[]{
                    (geometry.getNorthEast()[0] + geometry.getSouthWest()[0]) / 2,
                    (geometry.getNorthEast()[1] + geometry.getSouthWest()[1]) / 2};
        }
        return null;
    }

    /**
     * Get merged photo search window for stays near this place geometry.
     * Useful for finding Immich photos across nearby places (for example close streets).
     *
     * @param type place type ("favorite" or "geocoding")
     * @param id place ID
     * @param radiusMeters nearby radius in meters (default 100)
     * @return min/max visit window and number of matched stays
     */
    @GET
    @Path("/{type}/{id}/photo-search-window")
    @RolesAllowed({"USER", "ADMIN"})
    @Operation(summary = "Get the photo search window of a place",
            description = "Returns the earliest and latest visit times of stays at or near a place, and how many "
                    + "stays matched. Used to search Immich for photos taken there.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public PlacePhotoSearchWindowDTO getPlacePhotoSearchWindow(
            @Parameter(description = "`favorite` for a favorite place or area, `geocoding` for a reverse-geocoded "
                    + "location.", example = "favorite")
            @PathParam("type") String type,
            @Parameter(description = "ID of the favorite or geocoding result.")
            @PathParam("id") Long id,
            @Parameter(description = "Include stays within this distance of the place, in meters (up to 5000). "
                    + "Defaults to 100.")
            @QueryParam("radiusMeters") @DefaultValue("100") double radiusMeters) {

        UUID userId = currentUserService.getCurrentUserId();
        log.info("Place photo search window request from user {} for {}:{} (radius={}m)",
                userId, type, id, radiusMeters);

        if (radiusMeters <= 0 || radiusMeters > 5000) {
            throw new GeoPulseException(INVALID_PLACE_REQUEST, "radiusMeters must be between 0 and 5000");
        }

        return placeDetailsService.getPlacePhotoSearchWindow(type, id, userId, radiusMeters)
                .orElseThrow(() -> new GeoPulseException(PLACE_NOT_FOUND, "Place not found or access denied"));
    }

    /**
     * Get paginated visit history for a specific place.
     *
     * @param type          place type ("favorite" or "geocoding")
     * @param id            place ID
     * @param page          zero-based page number (default: 0)
     * @param size          page size (default: 50, max: 200)
     * @param sortBy        field to sort by (default: "timestamp")
     * @param sortDirection sort direction "asc" or "desc" (default: "desc")
     * @return paginated list of visits
     */
    @GET
    @Path("/{type}/{id}/visits")
    @RolesAllowed({"USER", "ADMIN"})
    @Operation(summary = "List visits to a place",
            description = "Returns the stays at a place one page at a time.")
    public PageResponse<PlaceVisitDTO> getPlaceVisits(
            @Parameter(description = "`favorite` for a favorite place or area, `geocoding` for a reverse-geocoded "
                    + "location.", example = "favorite")
            @PathParam("type") String type,
            @Parameter(description = "ID of the favorite or geocoding result.")
            @PathParam("id") Long id,
            @Parameter(description = "Page number, starting at 0.")
            @QueryParam("page") @DefaultValue("0") int page,
            @Parameter(description = "Page size, up to 200. Defaults to 50.")
            @QueryParam("size") @DefaultValue("50") int size,
            @Parameter(description = "Sort field: `timestamp` or `stayDuration`. Defaults to `timestamp`.")
            @QueryParam("sortBy") @DefaultValue("timestamp") String sortBy,
            @Parameter(description = "Sort direction: `asc` or `desc`. Defaults to `desc`.")
            @QueryParam("sortDirection") @DefaultValue("desc") String sortDirection,
            @Parameter(description = "Add the local timezone of each visit (`locationTimezone`), resolved from the "
                    + "nearest GeoNames city. Defaults to `false`.")
            @QueryParam("includeLocationTimezones") @DefaultValue("false") boolean includeLocationTimezones) {

        UUID userId = currentUserService.getCurrentUserId();
        log.info("Place visits request from user {} for {}:{} (page={}, size={}, sortBy={}, dir={})",
                userId, type, id, page, size, sortBy, sortDirection);

        if (page < 0) {
            throw new GeoPulseException(INVALID_PAGE, "Page number must be non-negative");
        }
        PageResponse<PlaceVisitDTO> visits =
                placeDetailsService.getPlaceVisits(type, id, userId, page, size, sortBy, sortDirection);
        if (includeLocationTimezones) {
            locationTimezoneService.assign(visits.items(), PlaceVisitDTO::getLatitude, PlaceVisitDTO::getLongitude,
                    PlaceVisitDTO::setLocationTimezone, "place_visits");
        }
        return visits;
    }

    /**
     * Update place name (only for favorite locations).
     *
     * @param type place type (must be "favorite")
     * @param id   place ID
     * @param request request body containing new name
     * @return success response
     */
    @PUT
    @Path("/{type}/{id}")
    @RolesAllowed({"USER", "ADMIN"})
    @APIResponse(responseCode = "204", description = "Place name updated")
    @Operation(summary = "Rename a place",
            description = "Renames one version of a favorite place, keeping its city, country, location and period. "
                    + "Every visit named after this version gets the new name. Reverse-geocoded locations cannot be "
                    + "renamed here; edit them with `PUT /api/v1/geocoding/{id}`.")
    public RestResponse<Void> updatePlaceName(
            @Parameter(description = "Must be `favorite`.", example = "favorite")
            @PathParam("type") String type,
            @Parameter(description = "Favorite ID.")
            @PathParam("id") Long id,
            @NotNull @Valid UpdatePlaceNameRequest request) {

        UUID userId = currentUserService.getCurrentUserId();
        log.info("Update place name request from user {} for {}:{}", userId, type, id);

        boolean updated = placeDetailsService.updatePlaceName(type, id, userId, request.name().trim(),
                request.expectedRevision());
        if (!updated) {
            throw new GeoPulseException(PLACE_RENAME_NOT_ALLOWED,
                    "Only favorite locations can be renamed");
        }
        return RestResponse.noContent();
    }

    /**
     * Export all visits for a place as CSV.
     * Streams data to avoid memory issues with large datasets.
     *
     * @param type          place type ("favorite" or "geocoding")
     * @param id            place ID
     * @param sortBy        field to sort by (default: "timestamp")
     * @param sortDirection sort direction "asc" or "desc" (default: "desc")
     * @return CSV file with all visits
     */
    @GET
    @Path("/{type}/{id}/visits/export")
    @Produces("text/csv")
    @RolesAllowed({"USER", "ADMIN"})
    @APIResponse(responseCode = "200", description = "Place visits CSV export",
            content = @Content(mediaType = "text/csv", schema = @Schema(type = SchemaType.STRING)))
    @Operation(summary = "Export visits to a place as CSV",
            description = "Downloads all stays at a place as a CSV file with location, start and end time, duration, "
                    + "and day of week.")
    public Response exportPlaceVisits(
            @Parameter(description = "`favorite` for a favorite place or area, `geocoding` for a reverse-geocoded "
                    + "location.", example = "favorite")
            @PathParam("type") String type,
            @Parameter(description = "ID of the favorite or geocoding result.")
            @PathParam("id") Long id,
            @Parameter(description = "Sort field: `timestamp` or `stayDuration`. Defaults to `timestamp`.")
            @QueryParam("sortBy") @DefaultValue("timestamp") String sortBy,
            @Parameter(description = "Sort direction: `asc` or `desc`. Defaults to `desc`.")
            @QueryParam("sortDirection") @DefaultValue("desc") String sortDirection) {

        UserEntity user = currentUserService.getCurrentUser();
        UUID userId = user.getId();
        log.info("Export visits request from user {} for {}:{}", userId, type, id);

            // Get place details for metadata
            Optional<PlaceDetailsDTO> placeDetailsOpt = placeDetailsService.getPlaceDetails(
                    type, id, userId, user.getTimezone());
            if (placeDetailsOpt.isEmpty()) {
                throw new GeoPulseException(PLACE_NOT_FOUND, "Place not found or access denied");
            }

            PlaceDetailsDTO placeDetails = placeDetailsOpt.get();

            ZoneId userZone = ZoneId.of(user.getTimezone());

            // Get all visits
            List<PlaceVisitDTO> visits = placeDetailsService.getAllPlaceVisits(
                    type, id, userId, sortBy, sortDirection);

            // Create streaming output for CSV
            StreamingOutput stream = output -> {
                try (BufferedWriter writer = new BufferedWriter(
                        new OutputStreamWriter(output, StandardCharsets.UTF_8))) {

                    // Write CSV header
                    writer.write("Location Name,Latitude,Longitude,Visit Date,Visit Time,End Date,End Time,Duration (hours),Duration (formatted),Day of Week");
                    writer.newLine();

                    // Date formatters, in the user's profile timezone like the rest of the app
                    DateTimeFormatter dateFormatter = DateTimeFormatter.ofPattern("yyyy-MM-dd")
                            .withZone(userZone);
                    DateTimeFormatter timeFormatter = DateTimeFormatter.ofPattern("HH:mm:ss")
                            .withZone(userZone);
                    DateTimeFormatter dayFormatter = DateTimeFormatter.ofPattern("EEEE")
                            .withZone(userZone);

                    // Write data rows
                    for (PlaceVisitDTO visit : visits) {
                        Instant startTime = visit.getTimestamp();
                        Instant endTime = startTime.plusSeconds(visit.getStayDuration());

                        // Format duration
                        String formattedDuration = formatDuration(visit.getStayDuration());
                        double durationHours = visit.getStayDuration() / 3600.0;

                        // Write row with proper CSV escaping
                        writer.write(escapeCsv(visit.getLocationName()));
                        writer.write(",");
                        writer.write(String.format("%.6f", visit.getLatitude()));
                        writer.write(",");
                        writer.write(String.format("%.6f", visit.getLongitude()));
                        writer.write(",");
                        writer.write(dateFormatter.format(startTime));
                        writer.write(",");
                        writer.write(timeFormatter.format(startTime));
                        writer.write(",");
                        writer.write(dateFormatter.format(endTime));
                        writer.write(",");
                        writer.write(timeFormatter.format(endTime));
                        writer.write(",");
                        writer.write(String.format("%.2f", durationHours));
                        writer.write(",");
                        writer.write(escapeCsv(formattedDuration));
                        writer.write(",");
                        writer.write(dayFormatter.format(startTime));
                        writer.newLine();
                    }

                    writer.flush();
                }
            };

            // Generate filename
            String sanitizedName = placeDetails.getLocationName()
                    .replaceAll("[^a-zA-Z0-9]", "_")
                    .toLowerCase(Locale.ROOT);
            String filename = String.format("%s_visits_%s.csv",
                    sanitizedName,
                    DateTimeFormatter.ofPattern("yyyy-MM-dd").format(Instant.now().atZone(userZone)));

            return Response.ok(stream)
                    .header("Content-Disposition", "attachment; filename=\"" + filename + "\"")
                    .header("Content-Type", "text/csv; charset=utf-8")
                    .build();

    }

    /**
     * Escape CSV field value.
     * Wraps in quotes if contains comma, quote, or newline.
     */
    private String escapeCsv(String value) {
        if (value == null) {
            return "";
        }
        if (value.contains(",") || value.contains("\"") || value.contains("\n") || value.contains("\r")) {
            return "\"" + value.replace("\"", "\"\"") + "\"";
        }
        return value;
    }

    /**
     * Format duration in seconds to human-readable format.
     */
    private String formatDuration(long seconds) {
        if (seconds < 60) {
            return seconds + "s";
        } else if (seconds < 3600) {
            long minutes = seconds / 60;
            return minutes + "m";
        } else if (seconds < 86400) {
            long hours = seconds / 3600;
            long minutes = (seconds % 3600) / 60;
            return minutes > 0 ? hours + "h " + minutes + "m" : hours + "h";
        } else {
            long days = seconds / 86400;
            long hours = (seconds % 86400) / 3600;
            return hours > 0 ? days + "d " + hours + "h" : days + "d";
        }
    }

}
