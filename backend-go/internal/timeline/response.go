package timeline

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema TripReconstructionWaypointDto
type manualWaypoint struct {
	Latitude  float64 `json:"latitude" example:"49.8397" openapi:"required"`
	Longitude float64 `json:"longitude" example:"24.0297" openapi:"required"`
}

type manualRouteJSON = web.JSON[*[]manualWaypoint]

//openapi:schema GpsPoint
type timelinePathPoint struct {
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Timestamp time.Time `json:"timestamp"`
}

type timelinePath []timelinePathPoint

func (changedSetting) SchemaOf() any { return changedSettingSchema{} }

//openapi:schema TimelineExplanationSettingChange
type changedSettingSchema struct {
	// Setting name, e.g. staypointRadiusMeters.
	Setting   string        `json:"setting"`
	BuiltWith web.AnyNumber `json:"builtWith"`
	Current   web.AnyNumber `json:"current"`
}
