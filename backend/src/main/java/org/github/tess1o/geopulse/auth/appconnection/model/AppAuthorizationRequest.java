package org.github.tess1o.geopulse.auth.appconnection.model;

import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.Pattern;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

public record AppAuthorizationRequest(
        @NotNull(message = "codeChallenge is required")
        @Pattern(regexp = AppConnectionFormats.CHALLENGE, message = "codeChallenge must be a base64url SHA-256 hash")
        @Schema(description = "PKCE S256 challenge of the app that opened this browser.",
                examples = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM") String codeChallenge) {
}
