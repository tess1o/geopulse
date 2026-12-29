package org.github.tess1o.geopulse.immich;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.github.tess1o.geopulse.immich.model.*;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportPreview;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportRequest;

@RegisterForReflection(targets = {
        ImmichPreferences.class,
        ImmichSearchRequest.class,
        ImmichSearchResponse.class,
        ImmichSearchResponse.ImmichSearchAssets.class,
        ImmichSmartSearchRequest.class,
        ImmichSmartSearchResponse.class,
        ImmichSmartSearchResponse.Assets.class,
        ImmichAsset.class,
        ImmichAlbum.class,
        ImmichPhotoDto.class,
        ImmichPhotoSearchRequest.class,
        ImmichPhotoSearchResponse.class,
        ImmichConfigResponse.class,
        UpdateImmichConfigRequest.class,
        ImmichExifInfo.class,
        TestImmichConnectionRequest.class,
        TestImmichConnectionResponse.class,
        ImmichConnectionStatus.class,
        ImmichPhotoMapMarkerDto.class,
        ImmichPhotoMapMarkersResponse.class,
        ImmichUser.class,
        ImmichTimelineImportRequest.class,
        ImmichTimelineImportPreview.class,
        ImmichTimelineImportPreview.Skipped.class,
        ImmichTimelineImportPreview.Stay.class
})
public class ImmichNativeConfig {
}
