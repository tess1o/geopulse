package org.github.tess1o.geopulse.version.dto;

import org.eclipse.microprofile.openapi.annotations.media.Schema;

public record VersionStatusResponse(
        String currentVersion,
        @Schema(description = "Which implementation of the server is running.", enumeration = {"java", "go"})
        String backend,
        String latestVersion,
        boolean updateAvailable,
        String releaseUrl,
        String publishedAt,
        String sourceStatus
) {
}
