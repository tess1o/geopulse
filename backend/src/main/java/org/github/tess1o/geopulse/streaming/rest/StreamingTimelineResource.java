package org.github.tess1o.geopulse.streaming.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.RequestScoped;
import jakarta.inject.Inject;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.DefaultValue;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.core.MediaType;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.shared.api.JobResponse;
import org.github.tess1o.geopulse.streaming.config.TimelineConfig;
import org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProvider;
import org.github.tess1o.geopulse.streaming.model.TimelineJobProgress;
import org.github.tess1o.geopulse.streaming.model.dto.LocationLookupResponseDTO;
import org.github.tess1o.geopulse.streaming.model.dto.MovementTimelineDTO;
import org.github.tess1o.geopulse.streaming.model.dto.MultiUserTimelineDTO;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineCountResponse;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineEventExplanationDetailsDTO;
import org.github.tess1o.geopulse.geocoding.service.LocationTimezoneService;
import org.github.tess1o.geopulse.streaming.service.AsyncTimelineGenerationService;
import org.github.tess1o.geopulse.streaming.service.MultiUserTimelineService;
import org.github.tess1o.geopulse.streaming.service.StreamingTimelineAggregator;
import org.github.tess1o.geopulse.streaming.service.TimelineJobProgressService;
import org.github.tess1o.geopulse.streaming.service.TimelineJobDiagnosticsService;
import org.github.tess1o.geopulse.streaming.service.TimelineLocationLookupService;
import org.github.tess1o.geopulse.streaming.service.explanation.TimelineEventExplanationService;
import org.jboss.resteasy.reactive.RestResponse;

import java.time.Instant;
import java.time.format.DateTimeParseException;
import java.util.Arrays;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.extensions.Extension;
import org.github.tess1o.geopulse.shared.openapi.ApiExtensions;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.DATA_GAP_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_LOCATION_LOOKUP;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_TIMELINE_JOB_ID;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_TIMELINE_REQUEST;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.STAY_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.TIMELINE_JOB_ACCESS_DENIED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.TIMELINE_JOB_ALREADY_ACTIVE;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.TIMELINE_JOB_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.TRIP_NOT_FOUND;

@Path("/timeline")
@Produces(MediaType.APPLICATION_JSON)
@Consumes(MediaType.APPLICATION_JSON)
@RolesAllowed({"USER", "ADMIN"})
@RequestScoped
@Tag(name = ApiTags.TIMELINE)
public class StreamingTimelineResource {

    @Inject StreamingTimelineAggregator streamingTimelineAggregator;
    @Inject CurrentUserService currentUserService;
    @Inject TimelineConfigurationProvider configurationProvider;
    @Inject TimelineJobProgressService jobProgressService;
    @Inject TimelineJobDiagnosticsService jobDiagnosticsService;
    @Inject AsyncTimelineGenerationService asyncTimelineGenerationService;
    @Inject org.github.tess1o.geopulse.streaming.config.TimelineConfigurationProperties timelineConfigurationProperties;
    @Inject MultiUserTimelineService multiUserTimelineService;
    @Inject TimelineLocationLookupService timelineLocationLookupService;
    @Inject LocationTimezoneService locationTimezoneService;
    @Inject TimelineEventExplanationService timelineEventExplanationService;

    @GET
    @Operation(summary = "Get the timeline",
            description = "Returns the stays, trips, and data gaps that overlap a time range, in chronological "
                    + "order. Items that start before `from` or end after `to` are included. Large ranges can "
                    + "return many items; check the size first with `GET /api/v1/timeline/count`.")
    public MovementTimelineDTO getTimeline(
            @Parameter(description = "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.",
                    example = "2025-06-01T00:00:00Z")
            @QueryParam("from") String startTime,
            @Parameter(description = "End of the time range, as an ISO-8601 instant. Defaults to now.",
                    example = "2025-06-07T23:59:59Z")
            @QueryParam("to") String endTime,
            @Parameter(description = "Add the local timezone of each stay, trip endpoint, and data gap "
                    + "(`locationTimezone`, `startLocationTimezone`, `endLocationTimezone`), resolved from the nearest "
                    + "GeoNames city. Defaults to `false`.")
            @QueryParam("includeLocationTimezones") @DefaultValue("false") boolean includeLocationTimezones) {
        TimeRange range = parseTimeRange(startTime, endTime);
        return streamingTimelineAggregator.getTimelineFromDb(
                currentUserService.getCurrentUserId(), range.start(), range.end(), includeLocationTimezones);
    }

    @GET
    @Path("/location-lookup")
    @Operation(summary = "Look up visits near a point",
            description = "Finds what you know about a map point: favorites that contain it, earlier stays matched "
                    + "to it, and the nearest stays, within a search radius.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public LocationLookupResponseDTO lookupLocation(
            @Parameter(description = "Latitude in decimal degrees.", example = "50.4501")
            @QueryParam("latitude") Double latitude,
            @Parameter(description = "Longitude in decimal degrees.", example = "30.5234")
            @QueryParam("longitude") Double longitude,
            @Parameter(description = "Add the local timezone (`locationTimezone`), resolved from the nearest GeoNames "
                    + "city. Defaults to `false`.")
            @QueryParam("includeLocationTimezones") @DefaultValue("false") boolean includeLocationTimezones) {
        if (latitude == null || longitude == null) {
            throw new GeoPulseException(INVALID_LOCATION_LOOKUP, "latitude and longitude are required");
        }
        try {
            LocationLookupResponseDTO lookup = timelineLocationLookupService.lookup(
                    currentUserService.getCurrentUserId(), latitude, longitude);
            if (includeLocationTimezones) {
                lookup.setLocationTimezone(locationTimezoneService.resolve(latitude, longitude, "location_lookup"));
            }
            return lookup;
        } catch (IllegalArgumentException e) {
            throw new GeoPulseException(INVALID_LOCATION_LOOKUP, "Invalid location",
                    Map.of("latitude", latitude, "longitude", longitude), e);
        }
    }

    @GET
    @Path("/count")
    @Operation(summary = "Count timeline items",
            description = "Returns the number of stays, trips, and data gaps in a time range, and the maximum number "
                    + "of items the web app shows at once. Use it to decide whether a range is small enough to load.")
    public TimelineCountResponse getTimelineCount(
            @Parameter(description = "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.",
                    example = "2025-06-01T00:00:00Z")
            @QueryParam("from") String startTime,
            @Parameter(description = "End of the time range, as an ISO-8601 instant. Defaults to now.",
                    example = "2025-06-07T23:59:59Z")
            @QueryParam("to") String endTime) {
        TimeRange range = parseTimeRange(startTime, endTime);
        Map<String, Long> counts = streamingTimelineAggregator.getTimelineItemCounts(
                currentUserService.getCurrentUserId(), range.start(), range.end());
        return new TimelineCountResponse(
                counts.getOrDefault("stays", 0L),
                counts.getOrDefault("trips", 0L),
                counts.getOrDefault("dataGaps", 0L),
                counts.getOrDefault("totalItems", 0L),
                timelineConfigurationProperties.getViewItemLimit().longValue());
    }

    @GET
    @Path("/preferences")
    @Operation(summary = "Get effective timeline settings",
            description = "Returns the timeline detection settings in effect for the signed-in user: the user's own "
                    + "preferences merged with the server defaults. Change them with `PUT "
                    + "/api/v1/preferences/timeline`.")
    public TimelineConfig getUserPreferences() {
        return configurationProvider.getConfigurationForUser(currentUserService.getCurrentUserId());
    }

    @GET
    @Path("/stays/{stayId}/explanation")
    @Operation(summary = "Explain a stay",
            description = "Why the timeline engine created this stay as it is: its recorded reasons, its GPS points "
                    + "and a few before and after it, which points were left out for their accuracy, and which "
                    + "points started and ended it.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public TimelineEventExplanationDetailsDTO explainStay(
            @Parameter(description = "Stay ID, as returned by the timeline.")
            @PathParam("stayId") Long stayId) {
        return timelineEventExplanationService.explainStay(stayId, currentUserService.getCurrentUserId())
                .orElseThrow(() -> new GeoPulseException(STAY_NOT_FOUND, "Stay not found or access denied",
                        Map.of("stayId", stayId)));
    }

    @GET
    @Path("/trips/{tripId}/explanation")
    @Operation(summary = "Explain a trip",
            description = "Why the timeline engine created this trip as it is: its recorded reasons, its GPS points "
                    + "and a few before and after it, which points were left out for their accuracy, and which "
                    + "points started and ended it. For why it has its movement type, see "
                    + "`GET /api/v1/trips/{tripId}/timeline/classification`.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public TimelineEventExplanationDetailsDTO explainTrip(
            @Parameter(description = "Trip ID, as returned by the timeline.")
            @PathParam("tripId") Long tripId) {
        return timelineEventExplanationService.explainTrip(tripId, currentUserService.getCurrentUserId())
                .orElseThrow(() -> new GeoPulseException(TRIP_NOT_FOUND, "Trip not found or access denied",
                        Map.of("tripId", tripId)));
    }

    @GET
    @Path("/data-gaps/{gapId}/explanation")
    @Operation(summary = "Explain a data gap",
            description = "Why the timeline has a data gap here: its recorded reason, the last point before it and "
                    + "the first point after it, and any points inside it that were left out for their accuracy.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public TimelineEventExplanationDetailsDTO explainDataGap(
            @Parameter(description = "Data gap ID, as returned by the timeline.")
            @PathParam("gapId") Long gapId) {
        return timelineEventExplanationService.explainDataGap(gapId, currentUserService.getCurrentUserId())
                .orElseThrow(() -> new GeoPulseException(DATA_GAP_NOT_FOUND, "Data gap not found or access denied",
                        Map.of("gapId", gapId)));
    }

    @GET
    @Path("/multi-user")
    @Operation(summary = "Get timelines of several users",
            description = "Returns the timelines of the signed-in user and of friends who share their timeline, for "
                    + "the same time range, so they can be compared. Without `userIds`, includes the signed-in user "
                    + "and every friend who granted timeline access.")
    public MultiUserTimelineDTO getMultiUserTimeline(
            @Parameter(description = "Start of the time range, as an ISO-8601 instant. Defaults to the earliest data.",
                    example = "2025-06-01T00:00:00Z")
            @QueryParam("from") String startTime,
            @Parameter(description = "End of the time range, as an ISO-8601 instant. Defaults to now.",
                    example = "2025-06-07T23:59:59Z")
            @QueryParam("to") String endTime,
            @Parameter(description = "Comma-separated user IDs to include. Each must be the signed-in user or a "
                    + "friend who granted timeline access.")
            @QueryParam("userIds") String userIds) {
        TimeRange range = parseTimeRange(startTime, endTime);
        return multiUserTimelineService.getMultiUserTimeline(
                currentUserService.getCurrentUserId(), range.start(), range.end(), parseUserIds(userIds));
    }

    @POST
    @Path("/jobs")
    @Operation(summary = "Regenerate the timeline",
            description = "Starts a background job that rebuilds the whole timeline of the signed-in user from GPS "
                    + "points, using the current timeline settings. Manual overrides are kept. Only one timeline "
                    + "job per user can run at a time. Poll `GET /api/v1/timeline/jobs/{jobId}` for progress.")
    public JobResponse regenerateAllTimeline() {
        try {
            return new JobResponse(asyncTimelineGenerationService
                    .regenerateTimelineAsync(currentUserService.getCurrentUserId()));
        } catch (IllegalStateException e) {
            throw new GeoPulseException(TIMELINE_JOB_ALREADY_ACTIVE, "A timeline job is already active", e);
        }
    }

    @GET
    @Path("/jobs/{jobId}")
    @Operation(summary = "Get timeline job progress",
            description = "Returns the progress of a timeline generation job: status, current step, and percentage.")
    public TimelineJobProgress getJobProgress(
            @Parameter(description = "Timeline job ID.")
            @PathParam("jobId") String jobId) {
        return ownJob(jobId);
    }

    @GET
    @Path("/jobs/{jobId}/diagnostics")
    @Operation(summary = "Get timeline job diagnostics",
            description = "Returns what is needed to understand a slow or failed timeline job: its steps with timings, "
                    + "counters and memory, the backend's limits and version, the settings that change how much work "
                    + "a rebuild is, and the database settings. It contains no coordinates, place names, notes or "
                    + "event times; the rebuilt period is given as dates only.")
    public Map<String, Object> getJobDiagnostics(
            @Parameter(description = "Timeline job ID.")
            @PathParam("jobId") String jobId) {
        return jobDiagnosticsService.diagnostics(ownJob(jobId));
    }

    /** The job, when it exists and belongs to the signed-in user. */
    private TimelineJobProgress ownJob(String jobId) {
        UUID jobUuid;
        try {
            jobUuid = UUID.fromString(jobId);
        } catch (IllegalArgumentException e) {
            throw new GeoPulseException(INVALID_TIMELINE_JOB_ID, "Invalid job ID format", Map.of("jobId", jobId), e);
        }
        TimelineJobProgress progress = jobProgressService.getJobProgress(jobUuid)
                .orElseThrow(() -> new GeoPulseException(TIMELINE_JOB_NOT_FOUND, "Timeline job not found",
                        Map.of("jobId", jobId)));
        if (!progress.getUserId().equals(currentUserService.getCurrentUserId())) {
            throw new GeoPulseException(TIMELINE_JOB_ACCESS_DENIED, "Access denied");
        }
        return progress;
    }

    @GET
    @Path("/jobs/current")
    @APIResponse(responseCode = "204", description = "No timeline job is running")
    @APIResponse(responseCode = "200", description = "Running timeline job",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = TimelineJobProgress.class)))
    @Operation(summary = "Get the running timeline job",
            description = "Returns the timeline job that is currently running for the signed-in user, or `204 No "
                    + "Content` when none is running.")
    public RestResponse<TimelineJobProgress> getActiveJob() {
        return jobProgressService.getUserActiveJob(currentUserService.getCurrentUserId())
                .map(RestResponse::ok)
                .orElseGet(RestResponse::noContent);
    }

    @GET
    @Path("/jobs/history")
    @Operation(summary = "List recent timeline jobs",
            description = "Returns recently finished timeline jobs of the signed-in user.")
    public List<TimelineJobProgress> getJobHistory() {
        return jobProgressService.getUserHistoryJobs(currentUserService.getCurrentUserId());
    }

    private static TimeRange parseTimeRange(String startTime, String endTime) {
        try {
            Instant start = startTime == null ? Instant.EPOCH : Instant.parse(startTime);
            Instant end = endTime == null ? Instant.now() : Instant.parse(endTime);
            if (start.isAfter(end)) {
                throw new GeoPulseException(INVALID_TIMELINE_REQUEST, "Start time must be before end time");
            }
            return new TimeRange(start, end);
        } catch (DateTimeParseException e) {
            throw new GeoPulseException(INVALID_TIMELINE_REQUEST, "Invalid time format. Use ISO-8601 format", e);
        }
    }

    private static List<UUID> parseUserIds(String userIds) {
        if (userIds == null || userIds.isBlank()) {
            return null;
        }
        try {
            return Arrays.stream(userIds.split(","))
                    .map(String::trim)
                    .map(UUID::fromString)
                    .toList();
        } catch (IllegalArgumentException e) {
            throw new GeoPulseException(INVALID_TIMELINE_REQUEST, "Invalid user ID format", e);
        }
    }

    private record TimeRange(Instant start, Instant end) {
    }
}
