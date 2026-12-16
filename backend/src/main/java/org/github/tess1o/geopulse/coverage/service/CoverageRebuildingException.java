package org.github.tess1o.geopulse.coverage.service;

import java.util.UUID;

/** The user's lifetime coverage is being rebuilt as a whole, so totals read from it would be incomplete. */
public class CoverageRebuildingException extends RuntimeException {

    public CoverageRebuildingException(UUID userId) {
        super("Coverage for user " + userId + " is being rebuilt");
    }
}
