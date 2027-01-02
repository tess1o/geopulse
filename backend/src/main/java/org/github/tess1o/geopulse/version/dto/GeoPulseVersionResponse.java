package org.github.tess1o.geopulse.version.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

public record GeoPulseVersionResponse(
        String version,
        @Schema(description = "Which implementation of the server is running.", enumeration = {"java", "go"})
        String backend
) {
    /** The Go backend, which has the same API, says "go". */
    public static final String BACKEND = "java";
}
