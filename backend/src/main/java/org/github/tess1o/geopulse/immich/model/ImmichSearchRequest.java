package org.github.tess1o.geopulse.immich.model;

import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.Builder;
import lombok.Data;

import java.util.List;

@Data
@Builder(toBuilder = true)
@JsonInclude(JsonInclude.Include.NON_NULL)
public class ImmichSearchRequest {
    private String takenAfter;
    private String takenBefore;
    private String type;
    private String city;
    private String country;
    /** Immich 1.135+; an asset must be in every listed album, so send one album per search for "any of". */
    private List<String> albumIds;
    private Integer page;
    private Integer size;
    
    @JsonProperty("withExif")
    private boolean withExif;
}
