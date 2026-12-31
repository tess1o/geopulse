package favorite

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
	"uuid"
)

// pointResponse is a version as the list of favorites shows it.
type pointResponse struct {
	ID              int64      `json:"id"`
	Longitude       float64    `json:"longitude"`
	Latitude        float64    `json:"latitude"`
	Name            string     `json:"name"`
	UserID          uuid.UUID  `json:"userId"`
	Type            Type       `json:"type"`
	City            *string    `json:"city"`
	Country         *string    `json:"country"`
	ValidFrom       *time.Time `json:"validFrom"`
	ValidUntil      *time.Time `json:"validUntil"`
	HistoryID       uuid.UUID  `json:"historyId"`
	HistoryRevision int64      `json:"historyRevision"`
	Status          string     `json:"status"`
	PredecessorID   *int64     `json:"predecessorId"`
	SuccessorID     *int64     `json:"successorId"`
}

type areaResponse struct {
	pointResponse
	NorthEastLat float64        `json:"northEastLat"`
	NorthEastLon float64        `json:"northEastLon"`
	SouthWestLat float64        `json:"southWestLat"`
	SouthWestLon float64        `json:"southWestLon"`
	Geometry     jsontext.Value `json:"geometry"`
}

type favoritesResponse struct {
	Points []pointResponse `json:"points"`
	Areas  []areaResponse  `json:"areas"`
}

func listResponse(versions []*Version) (r favoritesResponse) {
	for _, v := range versions {
		p := pointResponse{v.ID, v.Longitude, v.Latitude, v.Name, v.UserID, v.Type, v.City, v.Country, v.ValidFrom, v.ValidUntil,
			v.HistoryID, v.Revision, v.Status, v.PredecessorID, v.SuccessorID}
		if v.Type == Point {
			r.Points = append(r.Points, p)
		} else {
			r.Areas = append(r.Areas, areaResponse{p, v.North, v.East, v.South, v.West, v.Geometry})
		}
	}
	return r
}

type versionResponse struct {
	ID            int64          `json:"id"`
	Type          Type           `json:"type"`
	Name          string         `json:"name"`
	City          *string        `json:"city"`
	Country       *string        `json:"country"`
	ValidFrom     *time.Time     `json:"validFrom"`
	ValidUntil    *time.Time     `json:"validUntil"`
	Status        string         `json:"status"`
	Latitude      float64        `json:"latitude"`
	Longitude     float64        `json:"longitude"`
	Geometry      jsontext.Value `json:"geometry"` // of an area
	PredecessorID *int64         `json:"predecessorId"`
	SuccessorID   *int64         `json:"successorId"`
}

type period struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

type favoriteHistory struct {
	ID       uuid.UUID         `json:"id"`
	Revision int64             `json:"revision"`
	Versions []versionResponse `json:"versions"`
	Gaps     []period          `json:"gaps"` // between two versions, when the place has none
}

func historyResponse(h History) favoriteHistory {
	r := favoriteHistory{ID: h.ID, Revision: h.Revision}
	for i, v := range h.Versions {
		version := versionResponse{v.ID, v.Type, v.Name, v.City, v.Country, v.ValidFrom, v.ValidUntil, v.Status, v.Latitude, v.Longitude,
			nil, v.PredecessorID, v.SuccessorID}
		if v.Type == Area {
			version.Geometry = v.Geometry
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

type changeResponse struct {
	JobID       *uuid.UUID        `json:"jobId"`
	RebuildFrom *time.Time        `json:"rebuildFrom"`
	Queued      bool              `json:"queued"`
	FavoriteID  *int64            `json:"favoriteId"`
	Histories   []favoriteHistory `json:"histories"`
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

type addAllResponse struct {
	bulkResponse
	CreatedFavoriteIDs []int64        `json:"createdFavoriteIds"`
	Failures           map[int]string `json:"failures"` // by position in the request
	JobID              *uuid.UUID     `json:"jobId"`
	RebuildFrom        *time.Time     `json:"rebuildFrom"`
	Queued             bool           `json:"queued"`
}

type setCitiesResponse struct {
	bulkResponse
	Failures map[int64]string `json:"failures"` // by ID of the favorite
}
