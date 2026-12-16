package org.github.tess1o.geopulse.immich.model;

import com.fasterxml.jackson.annotation.JsonIgnore;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.Data;

import java.util.List;

@Data
public class ImmichSearchResponse {
    @JsonProperty("assets")
    private ImmichSearchAssets assets;

    // Set on a merged multi-page result that stopped at the client's page limit before Immich ran out of pages
    @JsonIgnore
    private boolean truncated;

    @Data
    public static class ImmichSearchAssets {
        private Integer total;
        private Integer count;
        private Integer page;
        private Integer nextPage;
        private List<ImmichAsset> items;
    }
}
