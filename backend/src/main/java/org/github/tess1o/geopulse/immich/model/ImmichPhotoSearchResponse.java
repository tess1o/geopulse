package org.github.tess1o.geopulse.immich.model;

import com.fasterxml.jackson.annotation.JsonInclude;
import lombok.Builder;
import lombok.Data;

import java.util.List;

@Data
@Builder
public class ImmichPhotoSearchResponse {
    private List<ImmichPhotoDto> photos;
    private Integer totalCount;
    @JsonInclude(JsonInclude.Include.NON_DEFAULT)
    private boolean truncated;
}
