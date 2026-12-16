package org.github.tess1o.geopulse.coverage.service;

import java.util.UUID;

/**
 * The run no longer holds the user's processing flag: its token was cleared, as account deletion does. Whatever it
 * was saving is rolled back, and it must stop.
 */
public class CoverageLeaseLostException extends RuntimeException {

    public CoverageLeaseLostException(UUID userId) {
        super("Coverage processing for user " + userId + " no longer holds the processing flag");
    }
}
