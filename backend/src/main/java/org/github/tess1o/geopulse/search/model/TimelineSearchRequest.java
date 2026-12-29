package org.github.tess1o.geopulse.search.model;

public record TimelineSearchRequest(TimelineSearchQuery query, String cursor, Integer limit) {
}
