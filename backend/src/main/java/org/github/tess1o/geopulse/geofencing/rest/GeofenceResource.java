package org.github.tess1o.geopulse.geofencing.rest;

import io.quarkus.security.identity.SecurityIdentity;
import org.github.tess1o.geopulse.auth.service.ApiTokenScopeChecker;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import jakarta.annotation.security.RolesAllowed;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.DefaultValue;
import jakarta.ws.rs.DELETE;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.PATCH;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.PUT;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.geofencing.client.AppriseClientResult;
import org.github.tess1o.geopulse.geofencing.model.dto.AppriseTestRequest;
import org.github.tess1o.geopulse.geofencing.model.dto.AppriseTestResponse;
import org.github.tess1o.geopulse.geofencing.model.dto.CreateGeofenceRuleRequest;
import org.github.tess1o.geopulse.geofencing.model.dto.CreateNotificationTemplateRequest;
import org.github.tess1o.geopulse.geofencing.model.dto.GeofenceEventDto;
import org.github.tess1o.geopulse.shared.api.PageResponse;
import org.github.tess1o.geopulse.geofencing.model.dto.GeofenceEventQueryDto;
import org.github.tess1o.geopulse.geofencing.model.dto.GeofenceRuleDto;
import org.github.tess1o.geopulse.geofencing.model.dto.NotificationTemplateDto;
import org.github.tess1o.geopulse.geofencing.model.dto.TemplateDeliveryCapabilitiesDto;
import org.github.tess1o.geopulse.geofencing.model.dto.UpdateGeofenceRuleRequest;
import org.github.tess1o.geopulse.geofencing.model.dto.UpdateNotificationTemplateRequest;
import org.github.tess1o.geopulse.geofencing.model.entity.GeofenceEventType;
import org.github.tess1o.geopulse.geofencing.service.AppriseNotificationService;
import org.github.tess1o.geopulse.geofencing.service.GeofenceEventService;
import org.github.tess1o.geopulse.geofencing.service.GeofenceRuleService;
import org.github.tess1o.geopulse.geofencing.service.NotificationTemplateService;
import org.github.tess1o.geopulse.shared.api.CountResponse;
import org.github.tess1o.geopulse.shared.api.UpdatedCountResponse;
import org.jboss.resteasy.reactive.RestResponse;

import java.time.Instant;
import java.time.format.DateTimeParseException;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.NoSuchElementException;
import java.util.UUID;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.extensions.Extension;
import org.github.tess1o.geopulse.shared.openapi.ApiExtensions;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.APPRISE_TEST_FAILED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.GEOFENCE_EVENT_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.GEOFENCE_RULE_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_GEOFENCE_QUERY;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_GEOFENCE_RULE;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_NOTIFICATION_TEMPLATE;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.NOTIFICATION_TEMPLATE_NOT_FOUND;

@Path("/geofences")
@ApplicationScoped
@Consumes(MediaType.APPLICATION_JSON)
@Produces(MediaType.APPLICATION_JSON)
@RolesAllowed({"USER", "ADMIN"})
@Tag(name = ApiTags.GEOFENCES)
public class GeofenceResource {

    private final GeofenceRuleService ruleService;
    private final GeofenceEventService eventService;
    private final NotificationTemplateService templateService;
    private final AppriseNotificationService appriseNotificationService;
    private final CurrentUserService currentUserService;

    @Inject
    SecurityIdentity securityIdentity;

    @Inject
    ApiTokenScopeChecker scopeChecker;

    @Inject
    public GeofenceResource(GeofenceRuleService ruleService,
                            GeofenceEventService eventService,
                            NotificationTemplateService templateService,
                            AppriseNotificationService appriseNotificationService,
                            CurrentUserService currentUserService) {
        this.ruleService = ruleService;
        this.eventService = eventService;
        this.templateService = templateService;
        this.appriseNotificationService = appriseNotificationService;
        this.currentUserService = currentUserService;
    }

    @GET
    @Path("/rules")
    @Operation(summary = "List geofence rules",
            description = "Returns the geofence rules of the signed-in user.")
    public List<GeofenceRuleDto> getRules() {
        return ruleService.listRules(currentUserService.getCurrentUserId());
    }

    @POST
    @Path("/rules")
    @APIResponse(responseCode = "201", description = "Geofence rule created",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = GeofenceRuleDto.class)))
    @Operation(summary = "Create a geofence rule",
            description = "Creates a rule that watches a rectangular area for one or more people (yourself or "
                    + "friends who share their live location with you) and records an event when they enter, leave, "
                    + "or both. `cooldownSeconds` suppresses repeated events, and templates choose how each event "
                    + "is delivered.")
    public RestResponse<GeofenceRuleDto> createRule(@NotNull @Valid CreateGeofenceRuleRequest request) {
        try {
            GeofenceRuleDto created = ruleService.createRule(currentUserService.getCurrentUserId(), request);
            return RestResponse.status(Response.Status.CREATED, created);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_GEOFENCE_RULE, INVALID_GEOFENCE_RULE.title(), exception);
        }
    }

    @PATCH
    @Path("/rules/{ruleId}")
    @Operation(summary = "Update a geofence rule",
            description = "Changes some fields of a geofence rule; fields that are not sent stay unchanged.")
    public GeofenceRuleDto updateRule(
            @Parameter(description = "Geofence rule ID.")
            @PathParam("ruleId") Long ruleId,
            @NotNull @Valid UpdateGeofenceRuleRequest request) {
        try {
            return ruleService.updateRule(currentUserService.getCurrentUserId(), ruleId, request);
        } catch (NoSuchElementException exception) {
            throw new GeoPulseException(GEOFENCE_RULE_NOT_FOUND, GEOFENCE_RULE_NOT_FOUND.title(), Map.of("ruleId", ruleId), exception);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_GEOFENCE_RULE, INVALID_GEOFENCE_RULE.title(), Map.of("ruleId", ruleId), exception);
        }
    }

    @DELETE
    @Path("/rules/{ruleId}")
    @APIResponse(responseCode = "204", description = "Geofence rule deleted")
    @Operation(summary = "Delete a geofence rule",
            description = "Deletes a geofence rule.")
    public RestResponse<Void> deleteRule(
            @Parameter(description = "Geofence rule ID.")
            @PathParam("ruleId") Long ruleId) {
        try {
            ruleService.deleteRule(currentUserService.getCurrentUserId(), ruleId);
            return RestResponse.noContent();
        } catch (NoSuchElementException exception) {
            throw new GeoPulseException(GEOFENCE_RULE_NOT_FOUND, GEOFENCE_RULE_NOT_FOUND.title(), Map.of("ruleId", ruleId), exception);
        }
    }

    @GET
    @Path("/events")
    @Operation(summary = "List geofence events",
            description = "Returns enter and leave events recorded by the signed-in user's rules, one page at a "
                    + "time, with filters. To poll for new events, pass `afterId` with the largest event `id` seen so "
                    + "far: only newer events are returned, oldest first, and the sort parameters are ignored.")
    public PageResponse<GeofenceEventDto> getEvents(
            @Parameter(description = "Page number, starting at 0.")
            @QueryParam("page") @DefaultValue("0") int page,
            @Parameter(description = "Page size, up to 200. Defaults to 25.")
            @QueryParam("size") @DefaultValue("25") int pageSize,
            @Parameter(description = "Sort field: `occurredAt` (default), `subjectDisplayName`, or `eventType`.")
            @QueryParam("sortBy") @DefaultValue("occurredAt") String sortBy,
            @Parameter(description = "Sort direction: `asc` or `desc`. Defaults to `desc`.")
            @QueryParam("sortDirection") @DefaultValue("desc") String sortDir,
            @Parameter(description = "Return only events not marked as seen. Defaults to `false`.")
            @QueryParam("unreadOnly") @DefaultValue("false") boolean unreadOnly,
            @Parameter(description = "Only events at or after this ISO-8601 instant.")
            @QueryParam("from") String dateFromValue,
            @Parameter(description = "Only events at or before this ISO-8601 instant.")
            @QueryParam("to") String dateToValue,
            @Parameter(description = "Comma-separated user IDs of the people the events are about.")
            @QueryParam("subjectUserIds") String subjectUserIdsValue,
            @Parameter(description = "Comma-separated event types: `ENTER`, `LEAVE`.", example = "ENTER")
            @QueryParam("eventTypes") String eventTypesValue,
            @Parameter(description = "Only events with an `id` greater than this, oldest first.", example = "1520")
            @QueryParam("afterId") Long afterId) {
        GeofenceEventQueryDto query = GeofenceEventQueryDto.builder()
                .page(page)
                .pageSize(pageSize)
                .sortBy(sortBy)
                .sortDir(sortDir)
                .unreadOnly(unreadOnly)
                .dateFrom(parseInstant(dateFromValue, "dateFrom"))
                .dateTo(parseInstant(dateToValue, "dateTo"))
                .subjectUserIds(parseUuidList(subjectUserIdsValue, "subjectUserIds"))
                .eventTypes(parseEventTypes(eventTypesValue))
                .afterId(afterId)
                .build();
        return eventService.listEventsPage(currentUserService.getCurrentUserId(), query);
    }

    @GET
    @Path("/events/unread-count")
    @Operation(summary = "Count unread geofence events",
            description = "Returns the number of geofence events not yet marked as seen.")
    public CountResponse getUnreadEventCount() {
        return new CountResponse(eventService.countUnread(currentUserService.getCurrentUserId()));
    }

    @PATCH
    @Path("/events/{eventId}/read-status")
    @Operation(summary = "Mark a geofence event as seen",
            description = "Marks one geofence event as seen.")
    public GeofenceEventDto markEventSeen(
            @Parameter(description = "Geofence event ID.")
            @PathParam("eventId") Long eventId) {
        try {
            return eventService.markSeen(currentUserService.getCurrentUserId(), eventId);
        } catch (NoSuchElementException exception) {
            throw new GeoPulseException(GEOFENCE_EVENT_NOT_FOUND, "Geofence event not found",
                    Map.of("eventId", eventId), exception);
        }
    }

    @PATCH
    @Path("/events/read-status")
    @Operation(summary = "Mark all geofence events as seen",
            description = "Marks every unread geofence event as seen and returns how many were updated.")
    public UpdatedCountResponse markAllEventsSeen() {
        return new UpdatedCountResponse(eventService.markAllSeen(currentUserService.getCurrentUserId()));
    }

    @GET
    @Path("/templates")
    @Operation(summary = "List notification templates",
            description = "Returns the notification templates of the signed-in user. A template defines the title "
                    + "and body of a geofence notification and where it is sent: in-app, through Apprise, or both. For "
                    + "an API token without full access, `destination` is left out, since Apprise URLs often contain "
                    + "secrets.")
    public List<NotificationTemplateDto> getTemplates() {
        List<NotificationTemplateDto> templates = templateService.listTemplates(currentUserService.getCurrentUserId());
        if (scopeChecker.isLimitedApiToken(securityIdentity)) {
            templates.forEach(template -> template.setDestination(null));
        }
        return templates;
    }

    @GET
    @Path("/templates/capabilities")
    @Operation(summary = "Get notification delivery options",
            description = "Returns whether Apprise delivery is enabled and configured on this server, so clients "
                    + "know which template destinations work.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public TemplateDeliveryCapabilitiesDto getTemplateCapabilities() {
        return TemplateDeliveryCapabilitiesDto.builder()
                .appriseEnabled(appriseNotificationService.isEnabled())
                .appriseConfigured(appriseNotificationService.isConfigured())
                .build();
    }

    @POST
    @Path("/templates/connection-tests")
    @Operation(summary = "Send a test notification",
            description = "Sends a test message through Apprise with the given destination settings and returns the "
                    + "result.")
    @Extension(name = ApiExtensions.INTERNAL, value = "true", parseValue = true)
    public AppriseTestResponse testTemplateConnection(@NotNull @Valid AppriseTestRequest request) {
        AppriseClientResult result = appriseNotificationService.testConnection(request);
        if (result == null) {
            throw new GeoPulseException(APPRISE_TEST_FAILED, "Apprise test returned no response");
        }
        return new AppriseTestResponse(result.isSuccess(), result.getStatusCode(), result.getMessage());
    }

    @POST
    @Path("/templates")
    @APIResponse(responseCode = "201", description = "Notification template created",
            content = @Content(mediaType = MediaType.APPLICATION_JSON, schema = @Schema(implementation = NotificationTemplateDto.class)))
    @Operation(summary = "Create a notification template",
            description = "Creates a notification template. The title and body can contain placeholders filled in "
                    + "from the event, such as `{{subjectName}}`, `{{eventVerb}}`, `{{geofenceName}}`, "
                    + "`{{timestamp}}`, `{{lat}}`, and `{{lon}}`. A template can be the default for enter or leave "
                    + "events.")
    public RestResponse<NotificationTemplateDto> createTemplate(
            @NotNull @Valid CreateNotificationTemplateRequest request) {
        try {
            NotificationTemplateDto created = templateService.createTemplate(currentUserService.getCurrentUserId(), request);
            return RestResponse.status(Response.Status.CREATED, created);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_NOTIFICATION_TEMPLATE, INVALID_NOTIFICATION_TEMPLATE.title(), exception);
        }
    }

    @PATCH
    @Path("/templates/{templateId}")
    @Operation(summary = "Update a notification template",
            description = "Changes some fields of a notification template; fields that are not sent stay unchanged.")
    public NotificationTemplateDto updateTemplate(
            @Parameter(description = "Notification template ID.")
            @PathParam("templateId") Long templateId,
            @NotNull @Valid UpdateNotificationTemplateRequest request) {
        try {
            return templateService.updateTemplate(currentUserService.getCurrentUserId(), templateId, request);
        } catch (NoSuchElementException exception) {
            throw new GeoPulseException(NOTIFICATION_TEMPLATE_NOT_FOUND, NOTIFICATION_TEMPLATE_NOT_FOUND.title(), Map.of("templateId", templateId), exception);
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_NOTIFICATION_TEMPLATE, INVALID_NOTIFICATION_TEMPLATE.title(), Map.of("templateId", templateId), exception);
        }
    }

    @DELETE
    @Path("/templates/{templateId}")
    @APIResponse(responseCode = "204", description = "Notification template deleted")
    @Operation(summary = "Delete a notification template",
            description = "Deletes a notification template.")
    public RestResponse<Void> deleteTemplate(
            @Parameter(description = "Notification template ID.")
            @PathParam("templateId") Long templateId) {
        try {
            templateService.deleteTemplate(currentUserService.getCurrentUserId(), templateId);
            return RestResponse.noContent();
        } catch (NoSuchElementException exception) {
            throw new GeoPulseException(NOTIFICATION_TEMPLATE_NOT_FOUND, NOTIFICATION_TEMPLATE_NOT_FOUND.title(), Map.of("templateId", templateId), exception);
        }
    }

    private Instant parseInstant(String value, String paramName) {
        if (value == null || value.isBlank()) {
            return null;
        }
        try {
            return Instant.parse(value.trim());
        } catch (DateTimeParseException exception) {
            throw new GeoPulseException(INVALID_GEOFENCE_QUERY,
                    "Invalid " + paramName + " value. Expected ISO-8601 instant", exception);
        }
    }

    private List<String> parseCsvValues(String value) {
        if (value == null || value.isBlank()) {
            return List.of();
        }
        return Arrays.stream(value.split(","))
                .map(String::trim)
                .filter(item -> !item.isEmpty())
                .distinct()
                .toList();
    }

    private List<UUID> parseUuidList(String value, String paramName) {
        List<String> rawValues = parseCsvValues(value);
        if (rawValues.isEmpty()) {
            return List.of();
        }
        try {
            return rawValues.stream().map(UUID::fromString).distinct().toList();
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_GEOFENCE_QUERY,
                    "Invalid UUID in " + paramName + " filter", exception);
        }
    }

    private List<GeofenceEventType> parseEventTypes(String value) {
        List<String> rawValues = parseCsvValues(value);
        if (rawValues.isEmpty()) {
            return List.of();
        }
        try {
            return rawValues.stream()
                    .map(item -> GeofenceEventType.valueOf(item.toUpperCase(Locale.ROOT)))
                    .distinct()
                    .toList();
        } catch (IllegalArgumentException exception) {
            throw new GeoPulseException(INVALID_GEOFENCE_QUERY,
                    "Invalid eventTypes filter. Supported values: ENTER, LEAVE", exception);
        }
    }
}
