package org.github.tess1o.geopulse.auth.appconnection.model;

import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.Pattern;
import jakarta.validation.constraints.Size;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

public record AppConnectionClaimRequest(
        @NotBlank(message = "code is required")
        @Size(max = AppConnectionFormats.CODE_MAX_LENGTH, message = "code is too long")
        @Schema(description = "The code of the QR code.") String code,
        @NotNull(message = "codeChallenge is required")
        @Pattern(regexp = AppConnectionFormats.CHALLENGE, message = "codeChallenge must be a base64url SHA-256 hash")
        @Schema(description = "PKCE S256 challenge: base64url SHA-256 of a secret the app keeps.",
                examples = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM") String codeChallenge) {
}
