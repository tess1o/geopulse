package org.github.tess1o.geopulse.immich.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;

import java.util.List;

@JsonIgnoreProperties(ignoreUnknown = true)
public record ImmichSmartSearchResponse(Assets assets) {
    @JsonIgnoreProperties(ignoreUnknown = true)
    public record Assets(List<ImmichAsset> items, String nextPage) {
    }
}
