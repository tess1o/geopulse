package org.github.tess1o.geopulse.search.model;

import java.time.LocalDate;
import java.util.UUID;

public record TimelineSearchCursor(LocalDate beforeDay, LocalDate fromDate, LocalDate toDate,
                                   String timezone, String queryHash, UUID userId) {
}
