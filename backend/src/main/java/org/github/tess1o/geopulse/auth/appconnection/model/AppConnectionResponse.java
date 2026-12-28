package org.github.tess1o.geopulse.auth.appconnection.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;
import java.util.UUID;

/** A new request to connect the phone app. */
public record AppConnectionResponse(
        UUID id,
        @Schema(description = "One-time code for the QR code. Returned only here.") String code,
        Instant expiresAt,
        @Schema(description = "The server's configured public address (`GEOPULSE_PUBLIC_BASE_URL`), when it is set.",
                examples = "https://geopulse.example.com", nullable = true) String publicBaseUrl) {
}
