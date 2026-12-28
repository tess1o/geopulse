package org.github.tess1o.geopulse.auth.appconnection.model;

import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.Pattern;
import jakarta.validation.constraints.Size;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

public record AppConnectionSessionRequest(
        @NotBlank(message = "code is required")
        @Size(max = AppConnectionFormats.CODE_MAX_LENGTH, message = "code is too long") String code,
        @NotNull(message = "codeVerifier is required")
        @Pattern(regexp = AppConnectionFormats.VERIFIER, message = "codeVerifier must be 43 to 128 URL-safe characters")
        @Schema(description = "The secret whose hash was sent as `codeChallenge`.") String codeVerifier) {
}
