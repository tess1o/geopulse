package timelineconfig

import (
	"math"
	"regexp"
)

// option is a setting of Config that users can change.
type option struct {
	name   string // in JSON
	effect effect
	kind   kind
	limits
}

type limits struct {
	least, most float64
	low, high   string // what to tell the user
	pattern     *regexp.Regexp
}

type kind int

const (
	boolean kind = iota
	whole
	decimal
	text
)

// effect is what a changed option means for the timeline that is there already.
type effect int

const (
	structural     effect = iota // it is rebuilt
	classification               // trips get another type, the rest stays
	neither                      // nothing changes until the next rebuild; for tripArrivalMinPoints this is a mistake of the Java backend
)

var options = []option{
	{"useVelocityAccuracy", structural, boolean, limits{}},
	{"staypointVelocityThreshold", structural, decimal, limits{least: 0.1, most: 100, low: "Staypoint velocity threshold must be at least 0.1", high: "Staypoint velocity threshold must be at most 100.0"}},
	{"staypointMaxAccuracyThreshold", structural, decimal, limits{least: 1, most: 1000, low: "Staypoint max accuracy threshold must be at least 1.0", high: "Staypoint max accuracy threshold must be at most 1000.0"}},
	{"tripDetectionAlgorithm", structural, text, limits{pattern: regexp.MustCompile(`^(single|multiple)$`), low: "Trip detection algorithm must be one of: single, multiple"}},
	{"staypointRadiusMeters", structural, whole, limits{least: 1, most: 10000, low: "Staypoint radius must be at least 1 meter", high: "Staypoint radius must be at most 10000 meters"}},
	{"staypointMinDurationMinutes", structural, whole, limits{least: 1, most: 1440, low: "Stay min duration must be at least 1 minute", high: "Stay min duration must be at most 1440 minutes (24 hours)"}},
	{"isMergeEnabled", structural, boolean, limits{}},
	{"mergeMaxDistanceMeters", structural, whole, limits{least: 1, most: 5000, low: "Merge max distance must be at least 1 meter", high: "Merge max distance must be at most 5000 meters"}},
	{"mergeMaxTimeGapMinutes", structural, whole, limits{least: 1, most: 720, low: "Merge max time gap must be at least 1 minute", high: "Merge max time gap must be at most 720 minutes (12 hours)"}},
	{"dataGapThresholdSeconds", structural, whole, limits{least: 1, most: math.MaxInt32, low: "Data Gap threshold (seconds) must be positive", high: ""}},
	{"dataGapMinDurationSeconds", structural, whole, limits{least: 1, most: math.MaxInt32, low: "Data Gap minimum duration (seconds) must be positive", high: ""}},
	{"gapStayInferenceEnabled", structural, boolean, limits{}},
	{"gapStayInferenceMaxGapHours", structural, whole, limits{least: 1, most: 168, low: "Gap stay inference max gap hours must be at least 1 hour", high: "Gap stay inference max gap hours must be at most 168 hours (1 week)"}},
	{"gapTripInferenceEnabled", structural, boolean, limits{}},
	{"gapTripInferenceMinDistanceMeters", structural, whole, limits{least: 1000, most: 1000000, low: "Gap trip inference min distance must be at least 1000 meters (1 km)", high: "Gap trip inference min distance must be at most 1000000 meters (1000 km)"}},
	{"gapTripInferenceMinGapHours", structural, whole, limits{least: 0, most: 24, low: "Gap trip inference min gap hours must be at least 0 hours", high: "Gap trip inference min gap hours must be at most 24 hours"}},
	{"gapTripInferenceMaxGapHours", structural, whole, limits{least: 1, most: 336, low: "Gap trip inference max gap hours must be at least 1 hour", high: "Gap trip inference max gap hours must be at most 336 hours (2 weeks)"}},
	{"walkingMaxAvgSpeed", classification, decimal, limits{least: 3, most: 10, low: "Walking max average speed must be at least 3.0 km/h", high: "Walking max average speed must be at most 10.0 km/h"}},
	{"walkingMaxMaxSpeed", classification, decimal, limits{least: 5, most: 15, low: "Walking max maximum speed must be at least 5.0 km/h", high: "Walking max maximum speed must be at most 15.0 km/h"}},
	{"carEnabled", classification, boolean, limits{}},
	{"motorcycleEnabled", classification, boolean, limits{}},
	{"publicTransportationEnabled", classification, boolean, limits{}},
	{"preferredMotorizedType", classification, text, limits{pattern: regexp.MustCompile(`^(CAR|MOTORCYCLE|PUBLIC_TRANSPORT)$`), low: "Preferred motorized type must be CAR, MOTORCYCLE, or PUBLIC_TRANSPORT"}},
	{"carMinAvgSpeed", classification, decimal, limits{least: 5, most: 25, low: "Motor vehicle min average speed must be at least 5.0 km/h", high: "Motor vehicle min average speed must be at most 25.0 km/h"}},
	{"carMinMaxSpeed", classification, decimal, limits{least: 10, most: 50, low: "Motor vehicle min maximum speed must be at least 10.0 km/h", high: "Motor vehicle min maximum speed must be at most 50.0 km/h"}},
	{"shortDistanceKm", classification, decimal, limits{least: 0.1, most: 3, low: "Short distance threshold must be at least 0.1 km", high: "Short distance threshold must be at most 3.0 km"}},
	{"tripArrivalDetectionMinDurationSeconds", structural, whole, limits{least: 10, most: 300, low: "Trip arrival detection min duration must be at least 10 seconds", high: "Trip arrival detection min duration must be at most 300 seconds (5 minutes)"}},
	{"tripSustainedStopMinDurationSeconds", structural, whole, limits{least: 10, most: 600, low: "Trip sustained stop min duration must be at least 10 seconds", high: "Trip sustained stop min duration must be at most 600 seconds (10 minutes)"}},
	{"tripArrivalMinPoints", neither, whole, limits{least: 2, most: 5, low: "Trip arrival min points must be at least 2", high: "Trip arrival min points must be at most 5"}},
	{"bicycleEnabled", classification, boolean, limits{}},
	{"bicycleMinAvgSpeed", classification, decimal, limits{least: 5, most: 15, low: "Bicycle min avg speed must be at least 5.0 km/h", high: "Bicycle min avg speed must be at most 15.0 km/h"}},
	{"bicycleMaxAvgSpeed", classification, decimal, limits{least: 15, most: 35, low: "Bicycle max avg speed must be at least 15.0 km/h", high: "Bicycle max avg speed must be at most 35.0 km/h"}},
	{"bicycleMaxMaxSpeed", classification, decimal, limits{least: 20, most: 80, low: "Bicycle max max speed must be at least 20.0 km/h", high: "Bicycle max max speed must be at most 80.0 km/h"}},
	{"runningEnabled", classification, boolean, limits{}},
	{"runningMinAvgSpeed", classification, decimal, limits{least: 5, most: 10, low: "Running min avg speed must be at least 5.0 km/h", high: "Running min avg speed must be at most 10.0 km/h"}},
	{"runningMaxAvgSpeed", classification, decimal, limits{least: 10, most: 18, low: "Running max avg speed must be at least 10.0 km/h", high: "Running max avg speed must be at most 18.0 km/h"}},
	{"runningMaxMaxSpeed", classification, decimal, limits{least: 12, most: 25, low: "Running max max speed must be at least 12.0 km/h", high: "Running max max speed must be at most 25.0 km/h"}},
	{"trainEnabled", classification, boolean, limits{}},
	{"trainMinAvgSpeed", classification, decimal, limits{least: 20, most: 50, low: "Train min avg speed must be at least 20.0 km/h", high: "Train min avg speed must be at most 50.0 km/h"}},
	{"trainMaxAvgSpeed", classification, decimal, limits{least: 80, most: 400, low: "Train max avg speed must be at least 80.0 km/h", high: "Train max avg speed must be at most 400.0 km/h"}},
	{"trainMinMaxSpeed", classification, decimal, limits{least: 60, most: 120, low: "Train min max speed must be at least 60.0 km/h", high: "Train min max speed must be at most 120.0 km/h"}},
	{"trainMaxMaxSpeed", classification, decimal, limits{least: 100, most: 500, low: "Train max max speed must be at least 100.0 km/h", high: "Train max max speed must be at most 500.0 km/h"}},
	{"trainMaxSpeedVariance", classification, decimal, limits{least: 5, most: 30, low: "Train max speed variance must be at least 5.0", high: "Train max speed variance must be at most 30.0"}},
	{"flightEnabled", classification, boolean, limits{}},
	{"flightMinAvgSpeed", classification, decimal, limits{least: 100, most: 600, low: "Flight min avg speed must be at least 100.0 km/h", high: "Flight min avg speed must be at most 600.0 km/h"}},
	{"flightMinMaxSpeed", classification, decimal, limits{least: 150, most: 900, low: "Flight min max speed must be at least 150.0 km/h", high: "Flight min max speed must be at most 900.0 km/h"}},
	{"flightMinDistanceKm", classification, decimal, limits{least: 0, most: 500, low: "Flight min distance must be at least 0.0 km", high: "Flight min distance must be at most 500.0 km"}},
	{"flightAltitudeDetectionEnabled", classification, boolean, limits{}},
	{"flightAltitudeMinHeightMeters", classification, decimal, limits{least: 50, most: 5000, low: "Flight altitude min height must be at least 50.0 m", high: "Flight altitude min height must be at most 5000.0 m"}},
	{"flightAltitudeMinVerticalSpeed", classification, decimal, limits{least: 0.3, most: 10, low: "Flight altitude min vertical speed must be at least 0.3 m/s", high: "Flight altitude min vertical speed must be at most 10.0 m/s"}},
	{"boatEnabled", classification, boolean, limits{}},
	{"boatMinWaterRatio", classification, decimal, limits{least: 0.10, most: 1.00, low: "Boat min water ratio must be at least 0.10", high: "Boat min water ratio must be at most 1.00"}},
	{"boatMinWaterDistanceMeters", classification, decimal, limits{least: 100, most: 100000, low: "Boat min water distance must be at least 100 meters", high: "Boat min water distance must be at most 100000 meters"}},
	{"boatMinContinuousWaterDistanceMeters", classification, decimal, limits{least: 100, most: 50000, low: "Boat min continuous water distance must be at least 100 meters", high: "Boat min continuous water distance must be at most 50000 meters"}},
	{"boatMaxPlausibleSpeed", classification, decimal, limits{least: 20, most: 300, low: "Boat max plausible speed must be at least 20.0 km/h", high: "Boat max plausible speed must be at most 300.0 km/h"}},
}

var byName = func() map[string]*option {
	m := map[string]*option{}
	for i := range options {
		m[options[i].name] = &options[i]
	}
	return m
}()
