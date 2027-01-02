package timelineconfig

import (
	"encoding/json/jsontext"

	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// changesRequest has the options to be changed. Null and names that do not exist are ignored.
type changesRequest map[string]jsontext.Value

// changes checks all values and returns them by name.
func (q changesRequest) changes() (map[string]any, error) {
	var check problem.Check
	changes := map[string]any{}
	for _, o := range options {
		sent, ok := q[o.name]
		if !ok || sent.Kind() == 'n' {
			continue
		}
		value, err := o.read(sent, &check)
		if err != nil {
			p := problem.BadRequest("BAD_REQUEST", "Malformed request body")
			p.Field = o.name
			return nil, p
		}
		if value != nil {
			changes[o.name] = value
		}
	}
	return changes, check.Err()
}

// read returns nil when there is no value.
func (o *option) read(sent jsontext.Value, check *problem.Check) (any, error) {
	switch o.kind {
	case boolean:
		return read[bool](sent, func(*bool) {})
	case text:
		return read(sent, func(v *string) { check.Pattern(o.name, v, o.pattern, o.low) })
	case whole:
		return read(sent, func(v *int) { check.Range(o.name, v, int(o.least), int(o.most), o.low, o.high) })
	default:
		return read(sent, func(v *float64) { check.BetweenWith(o.name, v, o.least, o.most, o.low, o.high) })
	}
}

func read[T any](sent jsontext.Value, check func(*T)) (any, error) {
	var v *T
	if err := lenient.Unmarshal(sent, &v); err != nil || v == nil {
		return nil, err
	}
	check(v)
	return *v, nil
}

// preferencesPatch describes the options validated by changesRequest. The runtime reader keeps the raw values
// so it can apply changes in the same order and name the first malformed option.
//
//openapi:schema UpdateTimelinePreferencesRequest
type preferencesPatch struct {
	UseVelocityAccuracy                    *bool    `json:"useVelocityAccuracy"`
	StaypointVelocityThreshold             *float64 `json:"staypointVelocityThreshold"`
	StaypointMaxAccuracyThreshold          *float64 `json:"staypointMaxAccuracyThreshold"`
	TripDetectionAlgorithm                 *string  `json:"tripDetectionAlgorithm"`
	StaypointRadiusMeters                  *int     `json:"staypointRadiusMeters"`
	StaypointMinDurationMinutes            *int     `json:"staypointMinDurationMinutes"`
	IsMergeEnabled                         *bool    `json:"isMergeEnabled"`
	MergeMaxDistanceMeters                 *int     `json:"mergeMaxDistanceMeters"`
	MergeMaxTimeGapMinutes                 *int     `json:"mergeMaxTimeGapMinutes"`
	DataGapThresholdSeconds                *int     `json:"dataGapThresholdSeconds"`
	DataGapMinDurationSeconds              *int     `json:"dataGapMinDurationSeconds"`
	GapStayInferenceEnabled                *bool    `json:"gapStayInferenceEnabled"`
	GapStayInferenceMaxGapHours            *int     `json:"gapStayInferenceMaxGapHours"`
	GapTripInferenceEnabled                *bool    `json:"gapTripInferenceEnabled"`
	GapTripInferenceMinDistanceMeters      *int     `json:"gapTripInferenceMinDistanceMeters"`
	GapTripInferenceMinGapHours            *int     `json:"gapTripInferenceMinGapHours"`
	GapTripInferenceMaxGapHours            *int     `json:"gapTripInferenceMaxGapHours"`
	WalkingMaxAvgSpeed                     *float64 `json:"walkingMaxAvgSpeed"`
	WalkingMaxMaxSpeed                     *float64 `json:"walkingMaxMaxSpeed"`
	CarEnabled                             *bool    `json:"carEnabled"`
	MotorcycleEnabled                      *bool    `json:"motorcycleEnabled"`
	PublicTransportationEnabled            *bool    `json:"publicTransportationEnabled"`
	PreferredMotorizedType                 *string  `json:"preferredMotorizedType"`
	CarMinAvgSpeed                         *float64 `json:"carMinAvgSpeed"`
	CarMinMaxSpeed                         *float64 `json:"carMinMaxSpeed"`
	ShortDistanceKm                        *float64 `json:"shortDistanceKm"`
	TripArrivalDetectionMinDurationSeconds *int     `json:"tripArrivalDetectionMinDurationSeconds"`
	TripSustainedStopMinDurationSeconds    *int     `json:"tripSustainedStopMinDurationSeconds"`
	TripArrivalMinPoints                   *int     `json:"tripArrivalMinPoints"`
	BicycleEnabled                         *bool    `json:"bicycleEnabled"`
	BicycleMinAvgSpeed                     *float64 `json:"bicycleMinAvgSpeed"`
	BicycleMaxAvgSpeed                     *float64 `json:"bicycleMaxAvgSpeed"`
	BicycleMaxMaxSpeed                     *float64 `json:"bicycleMaxMaxSpeed"`
	RunningEnabled                         *bool    `json:"runningEnabled"`
	RunningMinAvgSpeed                     *float64 `json:"runningMinAvgSpeed"`
	RunningMaxAvgSpeed                     *float64 `json:"runningMaxAvgSpeed"`
	RunningMaxMaxSpeed                     *float64 `json:"runningMaxMaxSpeed"`
	TrainEnabled                           *bool    `json:"trainEnabled"`
	TrainMinAvgSpeed                       *float64 `json:"trainMinAvgSpeed"`
	TrainMaxAvgSpeed                       *float64 `json:"trainMaxAvgSpeed"`
	TrainMinMaxSpeed                       *float64 `json:"trainMinMaxSpeed"`
	TrainMaxMaxSpeed                       *float64 `json:"trainMaxMaxSpeed"`
	TrainMaxSpeedVariance                  *float64 `json:"trainMaxSpeedVariance"`
	FlightEnabled                          *bool    `json:"flightEnabled"`
	FlightMinAvgSpeed                      *float64 `json:"flightMinAvgSpeed"`
	FlightMinMaxSpeed                      *float64 `json:"flightMinMaxSpeed"`
	FlightMinDistanceKm                    *float64 `json:"flightMinDistanceKm"`
	FlightAltitudeDetectionEnabled         *bool    `json:"flightAltitudeDetectionEnabled"`
	FlightAltitudeMinHeightMeters          *float64 `json:"flightAltitudeMinHeightMeters"`
	FlightAltitudeMinVerticalSpeed         *float64 `json:"flightAltitudeMinVerticalSpeed"`
	BoatEnabled                            *bool    `json:"boatEnabled"`
	BoatMinWaterRatio                      *float64 `json:"boatMinWaterRatio"`
	BoatMinWaterDistanceMeters             *float64 `json:"boatMinWaterDistanceMeters"`
	BoatMinContinuousWaterDistanceMeters   *float64 `json:"boatMinContinuousWaterDistanceMeters"`
	BoatMaxPlausibleSpeed                  *float64 `json:"boatMaxPlausibleSpeed"`
}

func (*preferencesPatch) Validate(c *problem.Check) {
	for _, o := range options {
		switch o.kind {
		case text:
			c.Pattern(o.name, nil, o.pattern, o.low)
		case whole:
			c.Range(o.name, nil, int(o.least), int(o.most), o.low, o.high)
		case decimal:
			c.BetweenWith(o.name, nil, o.least, o.most, o.low, o.high)
		}
	}
}
