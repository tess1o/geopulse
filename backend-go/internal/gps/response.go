package gps

import (
	"time"
)

//openapi:schema RawGpsPointMapResponseDTO
type dotsResponse struct {
	Points        []MapPoint `json:"points"`
	TotalCount    int64      `json:"totalCount"`
	ReturnedCount int        `json:"returnedCount"`
	Limit         int        `json:"limit"`
	Limited       bool       `json:"limited"`
}

//openapi:schema GpsStatusDTO
type statusResponse struct {
	GeneratedAt    time.Time  `json:"generatedAt"`
	HasGpsData     bool       `json:"hasGpsData"`
	Timestamp      *time.Time `json:"latestGpsPointTimestamp"`
	EpochSeconds   *int64     `json:"latestGpsPointEpochSeconds"`
	AgeSeconds     *int64     `json:"latestGpsPointAgeSeconds"`
	AgeMinutes     *int64     `json:"latestGpsPointAgeMinutes"`
	ReceivedAt     *time.Time `json:"latestGpsPointReceivedAt"`
	SourceType     *string    `json:"latestSourceType"`
	DeviceID       *string    `json:"latestDeviceId"`
	TotalGpsPoints int64      `json:"totalGpsPoints"`
}

//openapi:schema PageResponseGpsPointDTO
type pageResponse struct {
	Items         []Point `json:"items"`
	Page          int     `json:"page"`
	Size          int     `json:"size"`
	TotalElements int64   `json:"totalElements"`
	TotalPages    int64   `json:"totalPages" openapi:"format=int32"`
}

//openapi:schema GpsPointUpdateResponse
type editResponse struct {
	Point Point `json:"point"`
	Refresh
}

//openapi:schema GpsPointBulkUpdateResponse
type bulkEditResponse struct {
	UpdatedCount int `json:"updatedCount"`
	Refresh
}

//openapi:schema GpsPointDeleteResponse
type deleteResponse struct {
	DeletedCount int `json:"deletedCount"`
	Refresh
}
