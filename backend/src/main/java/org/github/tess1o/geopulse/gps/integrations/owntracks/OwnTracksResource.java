package org.github.tess1o.geopulse.gps.integrations.owntracks;

import org.github.tess1o.geopulse.gpssource.service.GpsSourceIngestStatusService;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.AUTHENTICATION_REQUIRED;

import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.ws.rs.*;
import jakarta.ws.rs.core.MediaType;
import jakarta.ws.rs.core.Response;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.gps.integrations.owntracks.model.OwnTracksLocationMessage;
import org.github.tess1o.geopulse.gps.integrations.owntracks.service.OwnTracksPoiService;
import org.github.tess1o.geopulse.gps.integrations.owntracks.service.OwnTracksPayloadDecryptionService;
import org.github.tess1o.geopulse.gps.integrations.owntracks.service.OwnTracksTagService;
import org.github.tess1o.geopulse.gps.service.auth.GpsIntegrationAuthenticatorRegistry;
import org.github.tess1o.geopulse.gps.service.GpsPointService;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;
import org.github.tess1o.geopulse.shared.api.ApiPaths;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.jboss.resteasy.reactive.RestHeader;

import java.time.Instant;
import java.util.*;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.enums.SchemaType;
import org.eclipse.microprofile.openapi.annotations.media.Content;
import org.eclipse.microprofile.openapi.annotations.media.Schema;
import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.eclipse.microprofile.openapi.annotations.security.SecurityRequirement;
import org.github.tess1o.geopulse.shared.openapi.ApiSecuritySchemes;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;
import org.eclipse.microprofile.openapi.annotations.media.ExampleObject;
import org.eclipse.microprofile.openapi.annotations.parameters.RequestBody;
import org.github.tess1o.geopulse.shared.openapi.GpsIngestExamples;

@Path(ApiPaths.GPS_INGEST + "/owntracks")
@ApplicationScoped
@Consumes(MediaType.APPLICATION_JSON)
@Produces(MediaType.APPLICATION_JSON)
@Slf4j
@Tag(name = ApiTags.GPS_TRACKER_INGEST)
@SecurityRequirement(name = ApiSecuritySchemes.GPS_SOURCE_BASIC)
public class OwnTracksResource {

    @ConfigProperty(name = "geopulse.owntracks.ping.timestamp.override", defaultValue = "false")
    private boolean timestampOverride;

    private static final ObjectMapper MAPPER = new ObjectMapper();
    private static final String EMPTY_JSON_ARRAY = "[]";

    private final GpsPointService gpsPointService;
    private final GpsIntegrationAuthenticatorRegistry authRegistry;
    private final OwnTracksPoiService ownTracksPoiService;
    private final OwnTracksTagService ownTracksTagService;
    private final OwnTracksPayloadDecryptionService payloadDecryptionService;
    private final GpsSourceIngestStatusService ingestStatusService;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    public OwnTracksResource(GpsPointService gpsPointService,
                           GpsIntegrationAuthenticatorRegistry authRegistry,
                           OwnTracksPoiService ownTracksPoiService,
                           OwnTracksTagService ownTracksTagService,
                           OwnTracksPayloadDecryptionService payloadDecryptionService,
                           GpsSourceIngestStatusService ingestStatusService) {
        this.gpsPointService = gpsPointService;
        this.authRegistry = authRegistry;
        this.ownTracksPoiService = ownTracksPoiService;
        this.ownTracksTagService = ownTracksTagService;
        this.payloadDecryptionService = payloadDecryptionService;
        this.ingestStatusService = ingestStatusService;
    }

    @POST
    @Operation(summary = "Ingest OwnTracks location",
            description = "Receives an OwnTracks HTTP-mode message and stores location updates as GPS points for the "
                    + "user who owns the OwnTracks GPS source. Encrypted payloads are decrypted with the source's "
                    + "encryption key. Messages other than `location`, and payloads that cannot be decrypted, are "
                    + "accepted and ignored, as is an empty body. OwnTracks points of interest and tags in the message are stored too.")
    @APIResponse(responseCode = "200", description = "Message accepted or ignored. The body is an empty JSON array.",
            content = @Content(mediaType = MediaType.APPLICATION_JSON,
                    schema = @Schema(type = SchemaType.ARRAY, implementation = Object.class)))
    public Response handleOwnTracks(@RequestBody(content = @Content(mediaType = MediaType.APPLICATION_JSON,
                    schema = @Schema(implementation = OwnTracksLocationMessage.class),
                    examples = @ExampleObject(name = "location", value = GpsIngestExamples.OWNTRACKS)))
                                    Map<String, Object> payload,
                                    @HeaderParam("Authorization") String ownTrackAuth,
                                    @Parameter(description = "OwnTracks device identifier. When missing, the device "
                                            + "is taken from the message topic (`owntracks/<user>/<device>`).",
                                            example = "phone")
                                    @RestHeader("X-Limit-D") String deviceId) {
        long requestStart = metricsStart();
        String result = "success";

        try {
            if (payload == null
                    || (!"location".equals(payload.get("_type")) && !payloadDecryptionService.isEncryptedPayload(payload))) {
                result = "skipped";
                return Response.ok(EMPTY_JSON_ARRAY).build();
            }

            long stageStart = metricsStart();
            var authResult = authRegistry.authenticate(GpsSourceType.OWNTRACKS, ownTrackAuth);
            recordStage(stageStart, "auth", authResult.isEmpty() ? "unauthorized" : "success");
            if (authResult.isEmpty()) {
                result = "unauthorized";
                throw new GeoPulseException(AUTHENTICATION_REQUIRED, "Authentication required");
            }

            UUID userId = authResult.get().getUserId();
            var config = authResult.get().getConfig();
            stageStart = metricsStart();
            Optional<Map<String, Object>> resolvedPayload = payloadDecryptionService.decryptIfNeeded(payload, config);
            recordStage(stageStart, "decrypt", resolvedPayload.isEmpty() ? "skipped" : "success");
            if (resolvedPayload.isEmpty()) {
                result = "decrypt_failed";
                return Response.ok(EMPTY_JSON_ARRAY).build();
            }

            Map<String, Object> locationPayload = resolvedPayload.get();
            if (!"location".equals(locationPayload.get("_type"))) {
                result = "skipped";
                return Response.ok(EMPTY_JSON_ARRAY).build();
            }

            OwnTracksLocationMessage ownTracksLocationMessage = MAPPER.convertValue(locationPayload, OwnTracksLocationMessage.class);
            String resolvedDeviceId = resolveDeviceId(deviceId, ownTracksLocationMessage.getTopic());

            if (timestampOverride) {
                if ("p".equals(ownTracksLocationMessage.getT())) {
                    ownTracksLocationMessage.setTst(Instant.now().getEpochSecond());
                }
            }

            // Handle POI if present
            if (ownTracksLocationMessage.getPoi() != null && !ownTracksLocationMessage.getPoi().trim().isEmpty()) {
                stageStart = metricsStart();
                String poiResult = "success";
                try {
                    ownTracksPoiService.handlePoi(ownTracksLocationMessage, userId);
                } catch (Exception e) {
                    poiResult = "error";
                    log.error("Failed to handle OwnTracks POI: {}", e.getMessage(), e);
                    // Continue processing GPS point even if POI handling fails
                } finally {
                    recordStage(stageStart, "poi", poiResult);
                }
            }

            // Handle tag (including null/empty to end active tags)
            stageStart = metricsStart();
            String tagResult = "success";
            try {
                ownTracksTagService.handleTag(ownTracksLocationMessage, userId);
            } catch (Exception e) {
                tagResult = "error";
                log.error("Failed to handle OwnTracks tag: {}", e.getMessage(), e);
                // Continue processing GPS point even if tag handling fails
            } finally {
                recordStage(stageStart, "tag", tagResult);
            }

            var summary = gpsPointService.saveOwnTracksGpsPoint(
                    ownTracksLocationMessage, userId, resolvedDeviceId, GpsSourceType.OWNTRACKS, config);
            if (summary != null) summary.logCompletion(GpsSourceType.OWNTRACKS, requestStart);
            ingestStatusService.recordIngest(config, summary);
            return Response.ok(EMPTY_JSON_ARRAY).build();
        } catch (Exception e) {
            result = "error";
            throw e;
        } finally {
            recordRequest(requestStart, result);
        }
    }

    private String resolveDeviceId(String headerDeviceId, String payloadTopic) {
        if (headerDeviceId != null && !headerDeviceId.isBlank()) {
            return headerDeviceId;
        }
        if (payloadTopic == null || payloadTopic.isBlank()) {
            return headerDeviceId;
        }

        String[] topicParts = payloadTopic.split("/");
        if (topicParts.length == 3 && "owntracks".equals(topicParts[0])) {
            return topicParts[2];
        }
        return headerDeviceId;
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordRequest(long startedAtNanos, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.gps.ingest.duration", startedAtNanos,
                "component", "gps",
                "source", GpsSourceType.OWNTRACKS.name(),
                "transport", "http",
                "result", result);
    }

    private void recordStage(long startedAtNanos, String stage, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.gps.ingest.stage.duration", startedAtNanos,
                "component", "gps",
                "source", GpsSourceType.OWNTRACKS.name(),
                "stage", stage,
                "result", result);
    }
}
