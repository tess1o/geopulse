package org.github.tess1o.geopulse.importdata.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.Plan;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner.PhotoStay;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportRequest;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportService;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.shared.exportimport.ExportImportConstants;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.github.tess1o.geopulse.user.model.UserEntity;

import java.io.IOException;
import java.time.Instant;
import java.util.ArrayList;
import java.util.List;

/**
 * Imports stays planned from the user's Immich photos. Validation reads the photos from Immich and plans the stays;
 * processing replaces the Immich points of the imported period with the planned ones and regenerates the timeline.
 */
@ApplicationScoped
@Slf4j
public class ImmichImportStrategy extends BaseGpsImportStrategy {

    /** Phone GPS in a photo is usually good to a few tens of meters. */
    private static final double PHOTO_POINT_ACCURACY_METERS = 25.0;
    private static final int INSERT_BATCH_SIZE = 5000;

    @Inject
    ImmichTimelineImportService immichTimelineImportService;

    @Inject
    EntityManager entityManager;

    @Override
    public String getFormat() {
        return ImmichTimelineImportService.IMPORT_FORMAT;
    }

    @Override
    public List<String> validateAndDetectDataTypes(ImportJob job) throws IOException {
        ImmichTimelineImportRequest request = job.getImmichImportRequest();
        job.updateProgress(5, "Reading photos from Immich...");
        Plan plan = immichTimelineImportService.plan(job.getUserId(), request);
        if (plan.stays().isEmpty()) {
            throw new IllegalArgumentException("None of the " + plan.photosFound()
                    + " photos found can be added: they have no location, are not yours, or are on days that "
                    + "already have GPS data");
        }

        job.setImmichImportPlan(plan);
        // The imported period: re-importing it replaces the Immich points an earlier import added there
        job.setDataFirstTimestamp(request.hasTimeRange() ? request.startTime() : plan.stays().getFirst().start());
        job.setDataLastTimestamp(request.hasTimeRange() ? request.endTime() : plan.stays().getLast().end());
        job.setTotalRecordsFromValidation(plan.photosUsed());
        return List.of(ExportImportConstants.DataTypes.RAW_GPS);
    }

    @Override
    protected FormatValidationResult validateFormatSpecificData(ImportJob job) {
        throw new UnsupportedOperationException("Immich imports validate in validateAndDetectDataTypes");
    }

    @Override
    public void processImportData(ImportJob job) throws IOException {
        processStreamingImport(job, (importJob, user, clearMode) -> importStays(importJob, user),
                "Adding photo stays...", "photo stays");
    }

    private StreamingImportResult importStays(ImportJob job, UserEntity user) {
        Plan plan = job.getImmichImportPlan();
        int removed = entityManager.createQuery("""
                        DELETE FROM GpsPointEntity gp
                        WHERE gp.user.id = :userId AND gp.sourceType = :sourceType
                          AND gp.timestamp >= :start AND gp.timestamp <= :end
                        """)
                .setParameter("userId", user.getId())
                .setParameter("sourceType", GpsSourceType.IMMICH)
                .setParameter("start", job.getDataFirstTimestamp())
                .setParameter("end", job.getDataLastTimestamp())
                .executeUpdate();
        if (removed > 0) {
            log.info("Removed {} Immich points of an earlier import for user {}", removed, user.getId());
        }

        int imported = 0;
        int total = 0;
        Instant now = Instant.now();
        List<GpsPointEntity> batch = new ArrayList<>(INSERT_BATCH_SIZE);
        for (PhotoStay stay : plan.stays()) {
            for (Instant time : ImmichPhotoStayPlanner.pointTimes(stay)) {
                batch.add(toEntity(user, stay, time, now));
                total++;
                if (batch.size() == INSERT_BATCH_SIZE) {
                    imported += batchProcessor.processBatch(batch, false);
                    batch = new ArrayList<>(INSERT_BATCH_SIZE);
                }
            }
        }
        imported += batchProcessor.processBatch(batch, false);
        return new StreamingImportResult(imported, total - imported, total, job.getDataFirstTimestamp());
    }

    private static GpsPointEntity toEntity(UserEntity user, PhotoStay stay, Instant time, Instant now) {
        GpsPointEntity entity = new GpsPointEntity();
        entity.setUser(user);
        entity.setTimestamp(time);
        entity.setCoordinates(GeoUtils.createPoint(stay.longitude(), stay.latitude()));
        entity.setAccuracy(PHOTO_POINT_ACCURACY_METERS);
        entity.setSourceType(GpsSourceType.IMMICH);
        entity.setCreatedAt(now);
        return entity;
    }
}
