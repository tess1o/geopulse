package geocode

import (
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/reconcile"
)

//openapi:schema PageResponseReverseGeocodingDTO
type resultPage struct {
	Items         []result `json:"items"`
	Page          int      `json:"page"`
	Size          int      `json:"size"`
	TotalElements int64    `json:"totalElements"`
	TotalPages    int64    `json:"totalPages" openapi:"format=int32"`
}

//openapi:schema DistinctValuesDto1
type distinctResponse struct {
	Cities    []string `json:"cities"`
	Countries []string `json:"countries"`
}

//openapi:schema CacheCount
type cacheCount struct {
	Count int64 `json:"count"`
}

//openapi:schema JobResponse
type jobStarted struct {
	JobID uuid.UUID `json:"jobId"`
}

//openapi:schema ReconciliationJobProgress
type reconciliationProgress reconcile.Job
