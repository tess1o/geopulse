package org.github.tess1o.geopulse.auth.appconnection.model;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.time.Instant;

public record AppConnectionClaimResponse(
        @Schema(description = "Show it to the user, who compares it with the browser's.", examples = "482913")
        String confirmationNumber,
        Instant expiresAt) {
}
