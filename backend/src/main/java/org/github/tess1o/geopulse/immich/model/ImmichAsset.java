package org.github.tess1o.geopulse.immich.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.Data;

import java.time.OffsetDateTime;
@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class ImmichAsset {
    private String id;
    private String originalFileName;
    private String type;
    @JsonProperty("isFavorite")
    private Boolean isFavorite;
    private Integer width;
    private Integer height;
    
    @JsonProperty("fileCreatedAt")
    private OffsetDateTime takenAt;
    
    @JsonProperty("exifInfo")
    private ImmichExifInfo exifInfo;

    private String ownerId;
    @JsonProperty("isArchived")
    private Boolean isArchived;
    @JsonProperty("isTrashed")
    private Boolean isTrashed;
    // "timeline", "archive", "hidden" or "locked" on Immich versions that replaced isArchived with it
    private String visibility;
}
