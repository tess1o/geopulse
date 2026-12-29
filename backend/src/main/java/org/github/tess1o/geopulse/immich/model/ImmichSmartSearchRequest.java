package org.github.tess1o.geopulse.immich.model;

import com.fasterxml.jackson.annotation.JsonInclude;

@JsonInclude(JsonInclude.Include.NON_NULL)
public record ImmichSmartSearchRequest(String query, String takenAfter, String takenBefore, String type,
                                       boolean withExif, int size, int page) {
}
