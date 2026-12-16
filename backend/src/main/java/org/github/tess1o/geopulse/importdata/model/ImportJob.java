package org.github.tess1o.geopulse.importdata.model;

import lombok.Data;
import lombok.ToString;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichPhotoStayPlanner;
import org.github.tess1o.geopulse.immich.timelineimport.ImmichTimelineImportRequest;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

@Data
public class ImportJob {
    private UUID jobId;
    private UUID userId;
    private ImportStatus status;
    private ImportPhase phase;
    private String uploadedFileName;
    private long fileSizeBytes;
    private List<String> detectedDataTypes;
    private List<String> dataTypesToImport;
    private ImportOptions options;
    private String error;
    private int progress;
    private String progressMessage;
    private Instant createdAt;
    private Instant completedAt;
    private Instant estimatedProcessingTime;

    // Timeline job ID - tracks the associated timeline generation job
    // Created when timeline generation starts during import (nullable for legacy imports)
    private UUID timelineJobId;

    // Timestamps from data (captured during validation for use in clear mode)
    private Instant dataFirstTimestamp;
    private Instant dataLastTimestamp;

    // Total record count from validation (for accurate progress tracking during import)
    private int totalRecordsFromValidation;

    // Temporary file path for large files (memory optimization)
    // If set, use this instead of fileData
    private String tempFilePath;

    // Flag to track if data processing (GPS import, validation, etc.) is complete
    // Separate from overall status - job can be PROCESSING (waiting for timeline)
    // but data import is done. This prevents re-processing the same job.
    private boolean dataProcessingCompleted = false;

    // True when the import inserted or deleted GPS points, so coverage must be brought up to date.
    private boolean gpsDataChanged = false;

    // Whether coverage is updating in the background after this import; null when it imported no GPS data.
    private ImportCoverageUpdate coverageUpdate;

    // True when clear mode replaced the user's favorites, so the timeline must be regenerated in full.
    private boolean favoritesReplaced = false;

    // True when finishTimelineJob already recalculated the achievement badges for this import.
    private boolean badgesRecalculatedAfterImport = false;

    @ToString.Exclude
    private byte[] fileData;

    // Debug imports only: the options chosen, and what the import found once it completed
    private DebugImportRequest debugImportRequest;
    private DebugImportReport debugImportReport;

    // Immich photo imports only: which photos to use, and the stays planned from them during validation
    private ImmichTimelineImportRequest immichImportRequest;
    @ToString.Exclude
    private ImmichPhotoStayPlanner.Plan immichImportPlan;

    public ImportJob(UUID userId, ImportOptions options, String fileName, byte[] fileData) {
        this.jobId = UUID.randomUUID();
        this.userId = userId;
        this.options = options;
        this.uploadedFileName = fileName;
        this.fileData = fileData;
        this.fileSizeBytes = fileData.length;
        this.status = ImportStatus.VALIDATING;
        this.phase = ImportPhase.VALIDATING;
        this.progress = 0;
        this.progressMessage = "Validating file format...";
        this.createdAt = Instant.now();
        this.estimatedProcessingTime = Instant.now().plusSeconds(120); // 2 minutes estimate
    }
    
    /**
     * A job that reads its data from a connected service rather than from an uploaded file.
     */
    public static ImportJob fromService(UUID userId, ImportOptions options, String sourceName) {
        ImportJob job = new ImportJob(userId, options, sourceName, new byte[0]);
        job.setProgressMessage("Reading data from " + sourceName + "...");
        return job;
    }

    public void updateProgress(int progress, String message) {
        this.progress = progress;
        this.progressMessage = message;
    }

    /**
     * Get the import data as an InputStream, abstracting whether it's from memory or file.
     * This allows transparent handling of both small (in-memory) and large (file-based) imports.
     */
    public java.io.InputStream getDataStream() throws java.io.IOException {
        if (tempFilePath != null) {
            // Large file mode: stream from disk
            return java.nio.file.Files.newInputStream(java.nio.file.Paths.get(tempFilePath));
        } else if (fileData != null) {
            // Small file mode: stream from memory
            return new java.io.ByteArrayInputStream(fileData);
        } else {
            throw new IllegalStateException("ImportJob has neither tempFilePath nor fileData");
        }
    }

    /**
     * Check if this job uses a temporary file (vs in-memory data)
     */
    public boolean hasTempFile() {
        return tempFilePath != null;
    }
}
