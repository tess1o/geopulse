package timelineconfig

import (
	"time"
	"uuid"
)

// Status tells how far boat trips are prepared for a user.
//
//openapi:schema BoatSetupStatusDTO
type BoatSetupStatus struct {
	JobID              *uuid.UUID            `json:"jobId,omitempty"`
	Status             BoatJobStatus         `json:"status"`
	DatasetStatus      BoatDatasetStatus     `json:"datasetStatus"`
	EnvironmentStatus  BoatEnvironmentStatus `json:"userEnvironmentStatus"`
	Phase              BoatPhase             `json:"phase"`
	ProgressPercentage int                   `json:"progressPercentage"`
	DownloadedBytes    *int64                `json:"downloadedBytes,omitempty"`
	TotalBytes         *int64                `json:"totalBytes,omitempty"`
	ProcessedGPSPoints *int64                `json:"processedGpsPoints,omitempty"`
	TotalGPSPoints     *int64                `json:"totalGpsPoints,omitempty"`
	ErrorCode          BoatErrorCode         `json:"errorCode,omitempty"`
	Error              *BoatMessage          `json:"error,omitempty"`
	DocsURL            *string               `json:"docsUrl,omitempty"`
	DatasetVersion     *string               `json:"datasetVersion,omitempty"`
	FeatureCount       int                   `json:"featureCount"`
	UpdatedAt          *time.Time            `json:"updatedAt,omitempty"`
}

//openapi:schema MessageDescriptor
type BoatMessage struct {
	// Stable frontend translation key
	Key string `json:"key"`
	// Primitive values used to format the Message
	Parameters map[string]any `json:"parameters,omitempty"`
	// English fallback text
	Fallback string `json:"fallback"`
}

//openapi:schema Status3
type BoatJobStatus string

const (
	setupStatusPending BoatJobStatus = "PENDING"
	setupStatusQueued  BoatJobStatus = "QUEUED"
	setupStatusRunning BoatJobStatus = "RUNNING"
	setupStatusReady   BoatJobStatus = "READY"
	setupStatusFailed  BoatJobStatus = "FAILED"
	setupStatusUnknown BoatJobStatus = "UNKNOWN"
)

//openapi:schema DatasetStatus
type BoatDatasetStatus string

const (
	datasetStatusNotImported BoatDatasetStatus = "NOT_IMPORTED"
	datasetStatusDownloading BoatDatasetStatus = "DOWNLOADING"
	datasetStatusImporting   BoatDatasetStatus = "IMPORTING"
	datasetStatusReady       BoatDatasetStatus = "READY"
	datasetStatusFailed      BoatDatasetStatus = "FAILED"
	datasetStatusUnknown     BoatDatasetStatus = "UNKNOWN"
)

//openapi:schema EnvironmentStatus
type BoatEnvironmentStatus string

const (
	environmentStatusPending BoatEnvironmentStatus = "PENDING"
	environmentStatusRunning BoatEnvironmentStatus = "RUNNING"
	environmentStatusReady   BoatEnvironmentStatus = "READY"
	environmentStatusFailed  BoatEnvironmentStatus = "FAILED"
	environmentStatusUnknown BoatEnvironmentStatus = "UNKNOWN"
)

//openapi:schema Phase
type BoatPhase string

const (
	setupPhaseBoatSetupIsReady                BoatPhase = "BOAT_SETUP_IS_READY"
	setupPhaseGpsWaterEvidenceNeedsEnrichment BoatPhase = "GPS_WATER_EVIDENCE_NEEDS_ENRICHMENT"
	setupPhaseWaterDatasetIsNotImported       BoatPhase = "WATER_DATASET_IS_NOT_IMPORTED"
	setupPhaseStartingBoatSetup               BoatPhase = "STARTING_BOAT_SETUP"
	setupPhaseBoatSetupCompleted              BoatPhase = "BOAT_SETUP_COMPLETED"
	setupPhaseReclassifyingExistingTrips      BoatPhase = "RECLASSIFYING_EXISTING_TRIPS"
	setupPhaseWaterDatasetReady               BoatPhase = "WATER_DATASET_READY"
	setupPhasePreparingWaterDatasetArtifact   BoatPhase = "PREPARING_WATER_DATASET_ARTIFACT"
	setupPhaseImportingWaterPolygons          BoatPhase = "IMPORTING_WATER_POLYGONS"
	setupPhaseUsingLocalWaterDatasetFile      BoatPhase = "USING_LOCAL_WATER_DATASET_FILE"
	setupPhaseDownloadingWaterDataset         BoatPhase = "DOWNLOADING_WATER_DATASET"
	setupPhaseGpsWaterEvidenceReady           BoatPhase = "GPS_WATER_EVIDENCE_READY"
	setupPhaseClassifyingGpsWaterEvidence     BoatPhase = "CLASSIFYING_GPS_WATER_EVIDENCE"
	setupPhaseWaitingForWaterDatasetImport    BoatPhase = "WAITING_FOR_WATER_DATASET_IMPORT"
	setupPhaseWaitingForGpsWaterEvidence      BoatPhase = "WAITING_FOR_GPS_WATER_EVIDENCE"
	setupPhaseBoatSetupWorkerDidNotStart      BoatPhase = "BOAT_SETUP_WORKER_DID_NOT_START"
	setupPhaseWaterDatasetSetupFailed         BoatPhase = "WATER_DATASET_SETUP_FAILED"
	setupPhaseBoatSetupFailed                 BoatPhase = "BOAT_SETUP_FAILED"
	setupPhaseUnknown                         BoatPhase = "UNKNOWN"
)

//openapi:schema ErrorCode
type BoatErrorCode string

const (
	setupErrorImportFailed               BoatErrorCode = "IMPORT_FAILED"
	setupErrorSetupFailed                BoatErrorCode = "SETUP_FAILED"
	setupErrorTripReclassificationFailed BoatErrorCode = "TRIP_RECLASSIFICATION_FAILED"
	setupErrorSetupWorkerStale           BoatErrorCode = "SETUP_WORKER_STALE"
	setupErrorUnknown                    BoatErrorCode = "UNKNOWN"
)
