package favorite

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/reconcile"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// pointResponse is a version as the list of favorites shows it.
//
//openapi:schema FavoritePointDto
type pointResponse struct {
	ID              int64         `json:"id"`
	Longitude       float64       `json:"longitude"`
	Latitude        float64       `json:"latitude"`
	Name            string        `json:"name"`
	UserID          uuid.UUID     `json:"userId"`
	Type            Type          `json:"type" openapi:"as=string"`
	City            *string       `json:"city"`
	Country         *string       `json:"country"`
	ValidFrom       *time.Time    `json:"validFrom"`
	ValidUntil      *time.Time    `json:"validUntil"`
	HistoryID       uuid.UUID     `json:"historyId"`
	HistoryRevision int64         `json:"historyRevision"`
	Status          versionStatus `json:"status"`
	PredecessorID   *int64        `json:"predecessorId"`
	SuccessorID     *int64        `json:"successorId"`
}

//openapi:schema FavoriteAreaDto
type areaResponse struct {
	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	UserID          uuid.UUID         `json:"userId"`
	Type            Type              `json:"type" openapi:"as=string"`
	NorthEastLat    float64           `json:"northEastLat"`
	NorthEastLon    float64           `json:"northEastLon"`
	SouthWestLat    float64           `json:"southWestLat"`
	SouthWestLon    float64           `json:"southWestLon"`
	City            *string           `json:"city"`
	Country         *string           `json:"country"`
	Geometry        web.JSON[polygon] `json:"geometry"`
	Latitude        float64           `json:"latitude"`
	Longitude       float64           `json:"longitude"`
	ValidFrom       *time.Time        `json:"validFrom"`
	ValidUntil      *time.Time        `json:"validUntil"`
	HistoryID       uuid.UUID         `json:"historyId"`
	HistoryRevision int64             `json:"historyRevision"`
	Status          versionStatus     `json:"status"`
	PredecessorID   *int64            `json:"predecessorId"`
	SuccessorID     *int64            `json:"successorId"`
}

//openapi:schema FavoriteLocationsDto
type favoritesResponse struct {
	Points []pointResponse `json:"points"`
	Areas  []areaResponse  `json:"areas"`
}

func listResponse(versions []*Version) (r favoritesResponse) {
	for _, v := range versions {
		p := pointResponse{v.ID, v.Longitude, v.Latitude, v.Name, v.UserID, v.Type, v.City, v.Country, v.ValidFrom, v.ValidUntil,
			v.HistoryID, v.Revision, versionStatus(v.Status), v.PredecessorID, v.SuccessorID}
		if v.Type == Point {
			r.Points = append(r.Points, p)
		} else {
			r.Areas = append(r.Areas, areaResponse{
				ID: p.ID, Name: p.Name, UserID: p.UserID, Type: p.Type, NorthEastLat: v.North, NorthEastLon: v.East, SouthWestLat: v.South, SouthWestLon: v.West,
				City: p.City, Country: p.Country, Geometry: web.JSON[polygon](v.Geometry), Latitude: p.Latitude, Longitude: p.Longitude, ValidFrom: p.ValidFrom,
				ValidUntil: p.ValidUntil, HistoryID: p.HistoryID, HistoryRevision: p.HistoryRevision, Status: p.Status, PredecessorID: p.PredecessorID, SuccessorID: p.SuccessorID,
			})
		}
	}
	return r
}

//openapi:schema FavoriteVersionDto
type versionResponse struct {
	ID int64 `json:"id"`
	// POINT or AREA.
	Type    Type    `json:"type" openapi:"as=string"`
	Name    string  `json:"name"`
	City    *string `json:"city"`
	Country *string `json:"country"`
	// Start of the period, inclusive; absent when unbounded.
	ValidFrom *time.Time `json:"validFrom"`
	// End of the period, exclusive; absent when unbounded.
	ValidUntil *time.Time    `json:"validUntil"`
	Status     versionStatus `json:"status"`
	// The point's position, or a point inside the area.
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// The area's shape; absent for a point.
	Geometry web.JSON[*polygon] `json:"geometry"` // of an area
	// The version that ends where this one starts, if any.
	PredecessorID *int64 `json:"predecessorId"`
	// The version that starts where this one ends, if any.
	SuccessorID *int64 `json:"successorId"`
}

//openapi:schema Gap
type period struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

//openapi:schema FavoriteHistoryDto
type favoriteHistory struct {
	ID uuid.UUID `json:"id"`
	// Changes with every edit of the history; pass it as expectedRevision.
	Revision int64             `json:"revision"`
	Versions []versionResponse `json:"versions"`
	// Periods between two versions when neither applies.
	Gaps []period `json:"gaps"` // between two versions, when the place has none
}

func historyResponse(h History) favoriteHistory {
	r := favoriteHistory{ID: h.ID, Revision: h.Revision}
	for i, v := range h.Versions {
		version := versionResponse{v.ID, v.Type, v.Name, v.City, v.Country, v.ValidFrom, v.ValidUntil, versionStatus(v.Status), v.Latitude, v.Longitude,
			nil, v.PredecessorID, v.SuccessorID}
		if v.Type == Area {
			version.Geometry = web.JSON[*polygon](v.Geometry)
		}
		r.Versions = append(r.Versions, version)
		if i == 0 {
			continue
		}
		if end := h.Versions[i-1].ValidUntil; end != nil && v.ValidFrom != nil && end.Before(*v.ValidFrom) {
			r.Gaps = append(r.Gaps, period{*end, *v.ValidFrom})
		}
	}
	return r
}

// MarshalJSONTo writes the history as clients get it, also from other packages.
func (h History) MarshalJSONTo(out *jsontext.Encoder) error {
	return json.MarshalEncode(out, historyResponse(h))
}

//openapi:schema FavoriteMutationResult
type changeResponse struct {
	// Timeline job applying the change, to poll with GET /api/v1/timeline/jobs/{jobId}. Absent when the timeline needs no rebuild, or when no job could
	// start now (see queued).
	JobID *uuid.UUID `json:"jobId"`
	// Start of the timeline period being regenerated; absent when the change needs no regeneration, such as a new name.
	RebuildFrom *time.Time `json:"rebuildFrom"`
	// Whether the regeneration waits for another job or the background job.
	Queued bool `json:"queued"`
	// The favorite the change created or changed, if a single one.
	FavoriteID *int64 `json:"favoriteId"`
	// The histories the change affected, as they are now.
	Histories []favoriteHistory `json:"histories"`
}

func resultResponse(r *Result) changeResponse {
	response := changeResponse{JobID: r.JobID, RebuildFrom: r.RebuildFrom, Queued: r.Queued, FavoriteID: r.FavoriteID}
	for _, h := range r.Histories {
		response.Histories = append(response.Histories, historyResponse(h))
	}
	return response
}

type bulkResponse struct {
	TotalRequested int `json:"totalRequested"`
	SuccessCount   int `json:"successCount"`
	FailedCount    int `json:"failedCount"`
}

func counts(total, failed int) bulkResponse { return bulkResponse{total, total - failed, failed} }

//openapi:schema BulkAddFavoritesResult
type addAllResponse struct {
	bulkResponse
	CreatedFavoriteIDs []int64        `json:"createdFavoriteIds"`
	Failures           map[int]string `json:"failures"` // by position in the request
	JobID              *uuid.UUID     `json:"jobId" openapi:"as=string"`
	RebuildFrom        *time.Time     `json:"rebuildFrom"`
	Queued             bool           `json:"queued"`
}

//openapi:schema BulkUpdateFavoritesResult
type setCitiesResponse struct {
	bulkResponse
	Failures map[int64]string `json:"failures"` // by ID of the favorite
}

func (History) SchemaOf() any { return favoriteHistory{} }

//openapi:schema FavoriteVersionStatus
type versionStatus string

const (
	versionActive    versionStatus = "ACTIVE"
	versionPast      versionStatus = "PAST"
	versionScheduled versionStatus = "SCHEDULED"
)

//openapi:schema DistinctValuesDto
type distinctValues struct {
	Cities    []string `json:"cities"`
	Countries []string `json:"countries"`
}

//openapi:schema JobResponse
type reconcileStarted struct {
	JobID uuid.UUID `json:"jobId"`
}

//openapi:schema ReconciliationJobProgress
type reconciliationProgress reconcile.Job
