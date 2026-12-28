package org.github.tess1o.geopulse.auth.appconnection.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

public record AppConnectionStatusResponse(
        AppConnectionStatus status,
        @Schema(description = "The number the app shows too. Set once an app claimed the code.",
                examples = "482913", nullable = true) String confirmationNumber,
        Instant expiresAt) {
}
