package org.github.tess1o.geopulse.export;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.github.tess1o.geopulse.export.model.DebugExportRequest;
import org.github.tess1o.geopulse.export.dto.*;
import org.github.tess1o.geopulse.export.model.*;
import org.github.tess1o.geopulse.export.rest.ExportResource;

@RegisterForReflection(targets = {
        DebugExportRequest.class,
        ExportStatus.class,
        CreateExportRequest.class,
        RawGpsDataDto.class,
        RawGpsDataDto.GpsPointDto.class,
        DataGapsDataDto.class,
        FavoritesDataDto.class,
        LocationSourcesDataDto.class,
        LocationSourcesDataDto.SourceDto.class,
        TimelineLabelsDataDto.class,
        TimelineLabelsDataDto.TimelineLabelDto.class,
        TimelineOverridesDataDto.class,
        TimelineOverridesDataDto.TripMovementOverrideDto.class,
        TimelineOverridesDataDto.DataGapStayOverrideDto.class,
        TimelineOverridesDataDto.TripStaySplitOverrideDto.class,
        TimelineOverridesDataDto.StayNameOverrideDto.class,
        TimelineEditsDataDto.class,
        TimelineEditsDataDto.EditDto.class,
        TripWorkspaceDataDto.class,
        TripWorkspaceDataDto.TripDto.class,
        TripWorkspaceDataDto.TripPlanItemDto.class,
        TripWorkspaceDataDto.TripCollaboratorDto.class,
        NotificationTemplatesDataDto.class,
        NotificationTemplatesDataDto.NotificationTemplateDto.class,
        GeofencingDataDto.class,
        GeofencingDataDto.GeofenceRuleDto.class,
        GeofencingDataDto.SubjectDto.class,
        NotesDataDto.class,
        NotesDataDto.NoteDto.class,
        WeatherSamplesDataDto.class,
        WeatherSamplesDataDto.WeatherSampleDto.class,
        MapMatchingDataDto.class,
        MapMatchingDataDto.PathMatchDto.class,
        ReverseGeocodingDataDto.class,
        ReverseGeocodingDataDto.ReverseGeocodingLocationDto.class,
        UserInfoDataDto.class,
        UserInfoDataDto.UserDto.class,
        TimelineDataDto.class,
        TimelineDataDto.StayDto.class,
        TimelineDataDto.TripDto.class,
        TimelineDataDto.DataGapDto.class,
        ExportJobResponse.class,
        CreateExportRequest.class,
        ExportFormat.class,
        GpxLayout.class,
        OwnTracksLayout.class,
        ExportMetadataDto.class,
        FavoritesDataDto.class,
        ExportDateRange.class,
})
    public class ExportNativeConfig {
}
