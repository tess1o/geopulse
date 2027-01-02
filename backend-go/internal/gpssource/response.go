package gpssource

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// Status is what arrived last from a source.
//
//openapi:schema GpsSourceIngestStatusDTO
type Status struct {
	LastReceivedAt          *time.Time               `json:"lastReceivedAt"`
	LastSavedAt             *time.Time               `json:"lastSavedAt"`
	LastSavedPointTimestamp *time.Time               `json:"lastSavedPointTimestamp"`
	LastRejectedAt          *time.Time               `json:"lastRejectedAt"`
	LastRejectionCode       *string                  `json:"lastRejectionCode"`
	LastRejectionParams     web.JSON[map[string]any] `json:"lastRejectionParams"`
	LastAuthFailureAt       *time.Time               `json:"lastAuthFailureAt"`
	LastAuthFailureCode     *string                  `json:"lastAuthFailureCode"`
}
