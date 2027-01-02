// Package timelineconfig holds the options of timeline detection and path display.
package timelineconfig

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Config is what applies to one user. Speeds are in km/h.
//
//openapi:schema TimelineConfig
type Config struct {
	UseVelocityAccuracy                    bool    `json:"useVelocityAccuracy"`
	StaypointVelocityThreshold             float64 `json:"staypointVelocityThreshold"`
	StaypointMaxAccuracyThreshold          float64 `json:"staypointMaxAccuracyThreshold"`
	StaypointRadiusMeters                  int     `json:"staypointRadiusMeters"`
	StaypointMinDurationMinutes            int     `json:"staypointMinDurationMinutes"`
	IsMergeEnabled                         bool    `json:"isMergeEnabled"`
	MergeMaxDistanceMeters                 int     `json:"mergeMaxDistanceMeters"`
	MergeMaxTimeGapMinutes                 int     `json:"mergeMaxTimeGapMinutes"`
	TripDetectionAlgorithm                 string  `json:"tripDetectionAlgorithm"`
	PathSimplificationEnabled              bool    `json:"pathSimplificationEnabled"`
	PathSimplificationTolerance            float64 `json:"pathSimplificationTolerance"`
	PathMaxPoints                          int     `json:"pathMaxPoints"`
	PathAdaptiveSimplification             bool    `json:"pathAdaptiveSimplification"`
	DataGapThresholdSeconds                int     `json:"dataGapThresholdSeconds"`
	DataGapMinDurationSeconds              int     `json:"dataGapMinDurationSeconds"`
	GapStayInferenceEnabled                bool    `json:"gapStayInferenceEnabled"`
	GapStayInferenceMaxGapHours            int     `json:"gapStayInferenceMaxGapHours"`
	GapTripInferenceEnabled                bool    `json:"gapTripInferenceEnabled"`
	GapTripInferenceMinDistanceMeters      int     `json:"gapTripInferenceMinDistanceMeters"`
	GapTripInferenceMinGapHours            int     `json:"gapTripInferenceMinGapHours"`
	GapTripInferenceMaxGapHours            int     `json:"gapTripInferenceMaxGapHours"`
	WalkingMaxAvgSpeed                     float64 `json:"walkingMaxAvgSpeed"`
	WalkingMaxMaxSpeed                     float64 `json:"walkingMaxMaxSpeed"`
	CarEnabled                             bool    `json:"carEnabled"`
	MotorcycleEnabled                      bool    `json:"motorcycleEnabled"`
	PublicTransportationEnabled            bool    `json:"publicTransportationEnabled"`
	PreferredMotorizedType                 string  `json:"preferredMotorizedType"`
	CarMinAvgSpeed                         float64 `json:"carMinAvgSpeed"`
	CarMinMaxSpeed                         float64 `json:"carMinMaxSpeed"`
	ShortDistanceKm                        float64 `json:"shortDistanceKm"`
	TripArrivalDetectionMinDurationSeconds int     `json:"tripArrivalDetectionMinDurationSeconds"`
	TripSustainedStopMinDurationSeconds    int     `json:"tripSustainedStopMinDurationSeconds"`
	TripArrivalMinPoints                   int     `json:"tripArrivalMinPoints"`
	BicycleEnabled                         bool    `json:"bicycleEnabled"`
	BicycleMinAvgSpeed                     float64 `json:"bicycleMinAvgSpeed"`
	BicycleMaxAvgSpeed                     float64 `json:"bicycleMaxAvgSpeed"`
	BicycleMaxMaxSpeed                     float64 `json:"bicycleMaxMaxSpeed"`
	RunningEnabled                         bool    `json:"runningEnabled"`
	RunningMinAvgSpeed                     float64 `json:"runningMinAvgSpeed"`
	RunningMaxAvgSpeed                     float64 `json:"runningMaxAvgSpeed"`
	RunningMaxMaxSpeed                     float64 `json:"runningMaxMaxSpeed"`
	TrainEnabled                           bool    `json:"trainEnabled"`
	TrainMinAvgSpeed                       float64 `json:"trainMinAvgSpeed"`
	TrainMaxAvgSpeed                       float64 `json:"trainMaxAvgSpeed"`
	TrainMinMaxSpeed                       float64 `json:"trainMinMaxSpeed"`
	TrainMaxMaxSpeed                       float64 `json:"trainMaxMaxSpeed"`
	TrainMaxSpeedVariance                  float64 `json:"trainMaxSpeedVariance"`
	FlightEnabled                          bool    `json:"flightEnabled"`
	FlightMinAvgSpeed                      float64 `json:"flightMinAvgSpeed"`
	FlightMinMaxSpeed                      float64 `json:"flightMinMaxSpeed"`
	FlightMinDistanceKm                    float64 `json:"flightMinDistanceKm"`
	FlightAltitudeDetectionEnabled         bool    `json:"flightAltitudeDetectionEnabled"`
	FlightAltitudeMinHeightMeters          float64 `json:"flightAltitudeMinHeightMeters"`
	FlightAltitudeMinVerticalSpeed         float64 `json:"flightAltitudeMinVerticalSpeed"`
	BoatEnabled                            bool    `json:"boatEnabled"`
	BoatMinWaterRatio                      float64 `json:"boatMinWaterRatio"`
	BoatMinWaterDistanceMeters             float64 `json:"boatMinWaterDistanceMeters"`
	BoatMinContinuousWaterDistanceMeters   float64 `json:"boatMinContinuousWaterDistanceMeters"`
	BoatMaxPlausibleSpeed                  float64 `json:"boatMaxPlausibleSpeed"`

	// GapStays is the same for all users, and only in the environment.
	GapStays config.GapStays `json:"-"`
}

//go:embed defaults.properties
var defaultsFile string

type Store struct {
	db       pg.DB
	defaults Config
}

func NewStore(db pg.DB, cfg *config.Config) (*Store, error) {
	options := map[string]jsontext.Value{}
	for line := range strings.Lines(defaultsFile) {
		name, expression, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(name, "#") {
			continue
		}
		text := settings.Default(expression, cfg.Env)
		value := jsontext.Value(text)
		if !value.IsValid() { // a word like CAR, not a number or a boolean
			value, _ = jsontext.AppendQuote(nil, text)
		}
		options[name] = value
	}
	all, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := json.Unmarshal(all, &s.defaults); err != nil {
		return nil, fmt.Errorf("timeline options in the environment: %w", err)
	}
	s.defaults.GapStays = cfg.GapStays
	return s, nil
}

// MaxAccuracy is the accuracy in meters above which points are ignored, or nil when all points count.
func (c *Config) MaxAccuracy() *float64 {
	if !c.UseVelocityAccuracy || c.StaypointMaxAccuracyThreshold <= 0 {
		return nil
	}
	return &c.StaypointMaxAccuracyThreshold
}
