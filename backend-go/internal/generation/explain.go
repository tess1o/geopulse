package generation

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// TypeExplanation tells why a trip got its type: which types were considered, in the order of the decision, and what each would have needed.
//
//openapi:schema TripClassificationDetailsDTO
type TypeExplanation struct {
	TripID     int64      `json:"tripId"`
	Timestamp  time.Time  `json:"timestamp"`
	Seconds    int64      `json:"tripDurationSeconds"`
	Distance   int64      `json:"distanceMeters"`
	Current    string     `json:"currentClassification"`
	Automatic  TripType   `json:"algorithmClassification" openapi:"as=string"` // with the options as they are now
	Source     string     `json:"movementTypeSource"`                          // AUTO or MANUAL
	Statistics tripFacts  `json:"statistics"`
	Thresholds thresholds `json:"thresholds"`
	Steps      []step     `json:"steps"`
	Reason     string     `json:"finalReason"`
}

//
//openapi:schema TripStatistics
type tripFacts struct {
	Average       *float64 `json:"avgGpsSpeedKmh"`
	Highest       *float64 `json:"maxGpsSpeedKmh"`
	ByDistance    float64  `json:"calculatedAvgSpeedKmh"`
	Variance      *float64 `json:"speedVarianceKmh"`
	LowAccuracy   *int     `json:"lowAccuracyPointsCount"`
	Plausible     bool     `json:"gpsReliable"`
	WaterDistance *float64 `json:"waterDistanceMeters"`
	WaterRatio    *float64 `json:"waterDistanceRatio"`
	WaterLongest  *float64 `json:"longestWaterSegmentMeters"`
	WaterSamples  *int     `json:"waterSampleCount"`
	WaterKnown    bool     `json:"waterEvidenceAvailable"`
}

// thresholds are the options that matter. Those of a type that is switched off are nil.
//
//openapi:schema ClassificationThresholds
type thresholds struct {
	WalkingMaxAvgSpeed float64 `json:"walkingMaxAvgSpeed"`
	WalkingMaxMaxSpeed float64 `json:"walkingMaxMaxSpeed"`

	CarEnabled                  bool     `json:"carEnabled"`
	MotorcycleEnabled           bool     `json:"motorcycleEnabled"`
	PublicTransportationEnabled bool     `json:"publicTransportationEnabled"`
	PreferredMotorizedType      TripType `json:"preferredMotorizedType" openapi:"as=string"`
	CarMinAvgSpeed              *float64 `json:"carMinAvgSpeed"`
	CarMinMaxSpeed              *float64 `json:"carMinMaxSpeed"`

	BicycleEnabled     bool     `json:"bicycleEnabled"`
	BicycleMinAvgSpeed *float64 `json:"bicycleMinAvgSpeed"`
	BicycleMaxAvgSpeed *float64 `json:"bicycleMaxAvgSpeed"`
	BicycleMaxMaxSpeed *float64 `json:"bicycleMaxMaxSpeed"`

	RunningEnabled     bool     `json:"runningEnabled"`
	RunningMinAvgSpeed *float64 `json:"runningMinAvgSpeed"`
	RunningMaxAvgSpeed *float64 `json:"runningMaxAvgSpeed"`
	RunningMaxMaxSpeed *float64 `json:"runningMaxMaxSpeed"`

	TrainEnabled          bool     `json:"trainEnabled"`
	TrainMinAvgSpeed      *float64 `json:"trainMinAvgSpeed"`
	TrainMaxAvgSpeed      *float64 `json:"trainMaxAvgSpeed"`
	TrainMinMaxSpeed      *float64 `json:"trainMinMaxSpeed"`
	TrainMaxMaxSpeed      *float64 `json:"trainMaxMaxSpeed"`
	TrainMaxSpeedVariance *float64 `json:"trainMaxSpeedVariance"`

	FlightEnabled                  bool     `json:"flightEnabled"`
	FlightMinAvgSpeed              *float64 `json:"flightMinAvgSpeed"`
	FlightMinMaxSpeed              *float64 `json:"flightMinMaxSpeed"`
	FlightMinDistanceKm            *float64 `json:"flightMinDistanceKm"`
	FlightAltitudeDetectionEnabled *bool    `json:"flightAltitudeDetectionEnabled"`
	FlightAltitudeMinHeightMeters  *float64 `json:"flightAltitudeMinHeightMeters"`
	FlightAltitudeMinVerticalSpeed *float64 `json:"flightAltitudeMinVerticalSpeed"`

	BoatEnabled                          bool     `json:"boatEnabled"`
	BoatMinWaterRatio                    *float64 `json:"boatMinWaterRatio"`
	BoatMinWaterDistanceMeters           *float64 `json:"boatMinWaterDistanceMeters"`
	BoatMinContinuousWaterDistanceMeters *float64 `json:"boatMinContinuousWaterDistanceMeters"`
	BoatMaxPlausibleSpeed                *float64 `json:"boatMaxPlausibleSpeed"`
}

func (o *options) thresholds() thresholds {
	when := func(enabled bool, value float64) *float64 {
		if !enabled {
			return nil
		}
		return &value
	}
	t := thresholds{
		WalkingMaxAvgSpeed: o.WalkingMaxAvgSpeed, WalkingMaxMaxSpeed: o.WalkingMaxMaxSpeed,
		CarEnabled: o.CarEnabled, MotorcycleEnabled: o.MotorcycleEnabled, PublicTransportationEnabled: o.PublicTransportationEnabled, PreferredMotorizedType: Car,
		CarMinAvgSpeed: when(o.hasMotorVehicle(), o.CarMinAvgSpeed), CarMinMaxSpeed: when(o.hasMotorVehicle(), o.CarMinMaxSpeed),
		BicycleEnabled: o.BicycleEnabled, BicycleMinAvgSpeed: when(o.BicycleEnabled, o.BicycleMinAvgSpeed),
		BicycleMaxAvgSpeed: when(o.BicycleEnabled, o.BicycleMaxAvgSpeed), BicycleMaxMaxSpeed: when(o.BicycleEnabled, o.BicycleMaxMaxSpeed),
		RunningEnabled: o.RunningEnabled, RunningMinAvgSpeed: when(o.RunningEnabled, o.RunningMinAvgSpeed),
		RunningMaxAvgSpeed: when(o.RunningEnabled, o.RunningMaxAvgSpeed), RunningMaxMaxSpeed: when(o.RunningEnabled, o.RunningMaxMaxSpeed),
		TrainEnabled: o.TrainEnabled, TrainMinAvgSpeed: when(o.TrainEnabled, o.TrainMinAvgSpeed), TrainMaxAvgSpeed: when(o.TrainEnabled, o.TrainMaxAvgSpeed),
		TrainMinMaxSpeed: when(o.TrainEnabled, o.TrainMinMaxSpeed), TrainMaxMaxSpeed: when(o.TrainEnabled, o.TrainMaxMaxSpeed),
		TrainMaxSpeedVariance: when(o.TrainEnabled, o.TrainMaxSpeedVariance),
		FlightEnabled:         o.FlightEnabled, FlightMinAvgSpeed: when(o.FlightEnabled, o.FlightMinAvgSpeed), FlightMinMaxSpeed: when(o.FlightEnabled, o.FlightMinMaxSpeed),
		FlightMinDistanceKm:            when(o.FlightEnabled, o.FlightMinDistanceKm),
		FlightAltitudeMinHeightMeters:  when(o.FlightEnabled && o.FlightAltitudeDetectionEnabled, o.FlightAltitudeMinHeightMeters),
		FlightAltitudeMinVerticalSpeed: when(o.FlightEnabled && o.FlightAltitudeDetectionEnabled, o.FlightAltitudeMinVerticalSpeed),
		BoatEnabled:                    o.BoatEnabled, BoatMinWaterRatio: when(o.BoatEnabled, o.BoatMinWaterRatio),
		BoatMinWaterDistanceMeters:           when(o.BoatEnabled, o.BoatMinWaterDistanceMeters),
		BoatMinContinuousWaterDistanceMeters: when(o.BoatEnabled, o.BoatMinContinuousWaterDistanceMeters),
		BoatMaxPlausibleSpeed:                when(o.BoatEnabled, o.BoatMaxPlausibleSpeed),
	}
	for _, preferred := range []TripType{Motorcycle, PublicTransport} {
		if strings.EqualFold(o.PreferredMotorizedType, string(preferred)) {
			t.PreferredMotorizedType = preferred
		}
	}
	if o.FlightEnabled {
		t.FlightAltitudeDetectionEnabled = &o.FlightAltitudeDetectionEnabled
	}
	return t
}

// step is one type that was considered, or not because it is switched off or another one had been found.
//
//openapi:schema ClassificationStep
type step struct {
	Type    TripType `json:"tripType" openapi:"as=string"`
	Checked bool     `json:"checked"`
	Passed  bool     `json:"passed"`
	Reason  string   `json:"reason"`
	Checks  []check  `json:"checks"`
}

//
//openapi:schema ThresholdCheck
type check struct {
	Name      string   `json:"name"`
	Operator  string   `json:"operator"`
	Threshold float64  `json:"threshold"`
	Actual    *float64 `json:"actual"`
	Passed    bool     `json:"passed"`
}

// is compares a value with a threshold. A value that is not known does not pass.
func is(name string, actual *float64, operator string, threshold float64) check {
	c := check{Name: name, Operator: operator, Threshold: threshold, Actual: actual}
	if actual != nil {
		switch operator {
		case ">":
			c.Passed = *actual > threshold
		case ">=":
			c.Passed = *actual >= threshold
		case "<":
			c.Passed = *actual < threshold
		case "<=":
			c.Passed = *actual <= threshold
		case "==":
			c.Passed = *actual == threshold
		}
	}
	return c
}

func allPass(checks []check) bool {
	for _, c := range checks {
		if !c.Passed {
			return false
		}
	}
	return true
}

// ExplainType explains the type of a trip of the user.
func (s *Service) ExplainType(ctx context.Context, userID uuid.UUID, tripID int64) (*TypeExplanation, error) {
	trip, err := tripToExplain(ctx, s.db, userID, tripID)
	if err != nil {
		return nil, err
	}
	if trip == nil {
		return nil, problem.NotFound("TRIP_NOT_FOUND", "Trip not found or access denied").With(map[string]any{"tripId": tripID})
	}
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	o := newOptions(&cfg)
	return o.explainType(trip), nil
}

func (o *options) explainType(trip *explainedTrip) *TypeExplanation {
	event := trip.event()
	x := &explainer{options: o, trip: event, known: event.Speed.Known, km: float64(trip.Distance) / 1000, hours: float64(trip.Seconds) / 3600, variance: number(trip.Variance)}
	if x.hours > 0 {
		x.byDistance = x.km / x.hours
	}
	x.chooseSpeeds()
	out := &TypeExplanation{TripID: trip.ID, Timestamp: trip.Timestamp, Seconds: trip.Seconds, Distance: trip.Distance, Current: trip.Type, Automatic: o.classify(event),
		Source: trip.Source, Thresholds: o.thresholds()}
	out.Statistics = tripFacts{Average: kmh(number(trip.AvgSpeed)), Highest: kmh(number(trip.MaxSpeed)), ByDistance: x.byDistance, Variance: x.variance, LowAccuracy: trip.LowAccuracy,
		Plausible: x.plausible, WaterDistance: number(trip.WaterDistance), WaterRatio: number(trip.WaterRatio), WaterLongest: number(trip.WaterLongest), WaterKnown: trip.WaterKnown}
	if trip.WaterSamples.Valid {
		out.Statistics.WaterSamples = new(int(trip.WaterSamples.Int32))
	}
	out.Steps = x.steps()
	out.Reason = x.reason(out.Automatic)
	if out.Source == "MANUAL" {
		out.Reason = fmt.Sprintf("Manual override is active: effective classification is %s. %s", out.Current, out.Reason)
	}
	return out
}

func kmh(metersPerSecond *float64) *float64 {
	if metersPerSecond == nil {
		return nil
	}
	return new(*metersPerSecond * 3.6)
}

// explainer repeats the decision of classify in single steps. TestExplanationAgreesWithType compares the two.
type explainer struct {
	*options
	trip      *Event
	km, hours float64
	variance  *float64
	known     bool // the device recorded speeds

	byDistance       float64 // km/h
	average, highest float64 // the speeds that count
	plausible        bool    // what the device recorded fits to distance and time
	unusable         string  // why no type was considered, or ""
	source           string  // where the speeds come from
}

var tooFast = fmt.Sprintf("speeds above %.0f km/h are GPS errors", impossibleSpeed)

func (x *explainer) chooseSpeeds() {
	if !x.known {
		x.average, x.highest = x.byDistance, x.byDistance
		x.source = fmt.Sprintf("Using calculated average speed (%.1f km/h) because no GPS speeds were recorded", x.byDistance)
		switch {
		case x.hours <= 0 || x.km <= 0:
			x.unusable = "the trip has no distance or duration"
		case x.byDistance > impossibleSpeed && x.fromDistance(x.km, x.hours, x.byDistance) == "":
			x.unusable = tooFast
		}
		return
	}
	recorded, highest := x.trip.Speed.Avg*3.6, x.trip.Speed.Max*3.6
	x.plausible = x.options.plausible(recorded, highest, x.byDistance)
	x.average, x.highest = x.correctSpeeds(recorded, highest, x.byDistance, x.km)
	if x.byDistance > impossibleSpeed && (recorded > impossibleSpeed || highest > impossibleSpeed) || x.average > impossibleSpeed || x.highest > impossibleSpeed {
		x.unusable = tooFast
	}
	switch {
	case x.plausible && x.highest != highest:
		x.source = fmt.Sprintf("Using GPS average speed (%.1f km/h). GPS max (%.1f km/h) was a noise spike, using estimated max (%.1f km/h)", recorded, highest, x.highest)
	case x.plausible:
		x.source = fmt.Sprintf("Using GPS average speed (%.1f km/h) for classification", recorded)
		if x.byDistance > recorded && recorded <= x.WalkingMaxAvgSpeed && highest <= x.WalkingMaxMaxSpeed {
			x.source += fmt.Sprintf(" Retaining GPS speeds because average and maximum are within walking limits despite the higher calculated average (%.1f km/h).", x.byDistance)
		}
	case x.average != x.byDistance:
		x.source = fmt.Sprintf("Calculated speed (%.1f km/h) is unrealistically low but GPS shows movement (%.1f km/h). Trusting GPS.", x.byDistance, recorded)
	default:
		x.source = fmt.Sprintf("Using calculated average speed (%.1f km/h) because GPS (%.1f km/h) was unreliable", x.byDistance, recorded)
	}
}

type candidate struct {
	kind    TripType
	enabled bool
	name    string
	check   func() (passed bool, reason string, checks []check)
}

func (x *explainer) steps() (steps []step) {
	motorized := x.motorized()
	if motorized == Unknown {
		motorized = Car
	}
	types := []candidate{
		{Flight, x.FlightEnabled, "Flight", x.flight},
		{Boat, x.BoatEnabled, "Boat", x.boat},
		{Train, x.TrainEnabled, "Train", x.train},
		{Bicycle, x.BicycleEnabled, "Bicycle", x.bicycle},
		{Running, x.RunningEnabled, "Running", x.running},
		{motorized, x.hasMotorVehicle(), "Motor vehicle", x.motorVehicle},
		{Walk, true, "Walk", x.walk},
	}
	if !x.known { // a long journey is recognized before the water counts
		types[1], types[2] = types[2], types[1]
	}
	found := TripType("")
	for _, s := range types {
		next := step{Type: s.kind, Checks: []check{}}
		switch {
		case found != "":
			next.Reason = fmt.Sprintf("Not checked - higher priority type '%s' already matched", found)
		case !s.enabled:
			next.Reason = s.name + " detection is not enabled in configuration"
		case x.unusable != "":
			next.Reason = "Not checked - " + x.unusable
		default:
			next.Checked = true
			if next.Passed, next.Reason, next.Checks = s.check(); next.Passed {
				found = s.kind
			}
		}
		steps = append(steps, next)
	}
	if found == "" {
		return append(steps, step{Unknown, true, true, "Fallback classification when no other type matches", []check{}})
	}
	steps = append(steps, step{Unknown, false, false, fmt.Sprintf("Not checked - higher priority type '%s' already matched", found), []check{}})
	if limit := x.WalkingMaxMaxSpeed * walkTolerance; found == Walk && x.byDistance > limit {
		steps = append(steps, step{x.motorized(), true, true, fmt.Sprintf("Post-classification verification: Initial classification 'WALK' was corrected to '%s' because calculated "+
			"speed (%.1f km/h) exceeds realistic walking speed (%.1f km/h threshold)", x.motorized(), x.byDistance, limit), []check{}})
	}
	return steps
}

func (x *explainer) flight() (bool, string, []check) {
	if !x.known {
		// Any of these is enough
		rules := [][]check{
			{is("Extreme Distance", &x.km, ">", 1000), is("Minimum Speed (extreme distance)", &x.average, ">", 350)},
			{is("Long Distance", &x.km, ">", 300), is("High Speed (long distance)", &x.average, ">", 280)},
			{is("Short-haul Distance (min)", &x.km, ">", 350), is("Short-haul Distance (max)", &x.km, "<=", 600), is("Short-haul Speed", &x.average, ">", 110)},
			{is("Very Long Distance", &x.km, ">", 600), is("Modest Speed (very long distance)", &x.average, ">", 150)},
		}
		var checks []check
		byDistance := false
		for _, rule := range rules {
			byDistance = byDistance || allPass(rule)
			checks = append(checks, rule...)
		}
		if byDistance {
			return true, fmt.Sprintf("Flight detected (inferred trip): distance %.0f km and speed %.1f km/h match flight patterns. %s", x.km, x.average, x.source), checks
		}
		if passed, reason, usual := x.flightBySpeed(); passed && !x.isTrainByDistance() && !x.isBoat(x.average, x.highest, x.trip.Water) {
			return true, reason, append(checks, usual...)
		}
		return false, fmt.Sprintf("Not a flight (inferred trip): distance %.0f km and speed %.1f km/h don't match flight patterns. %s", x.km, x.average, x.source), checks
	}
	return x.flightBySpeed()
}

func (x *explainer) flightBySpeed() (bool, string, []check) {
	average, highest := is("Average Speed", &x.average, ">=", x.FlightMinAvgSpeed), is("Max Speed", &x.highest, ">=", x.FlightMinMaxSpeed)
	checks := []check{average, highest}
	farEnough := is("Minimum Distance", &x.km, ">=", x.FlightMinDistanceKm)
	if x.FlightMinDistanceKm > 0 {
		checks = append(checks, farEnough)
	}
	altitude := x.trip.Altitude
	evidence := altitude.Height.Valid && altitude.VerticalSpeed.Valid
	if x.FlightAltitudeDetectionEnabled && evidence {
		checks = append(checks, is("Height above start/end (m)", &altitude.Height.V, ">=", x.FlightAltitudeMinHeightMeters),
			is("Vertical speed (m/s)", &altitude.VerticalSpeed.V, ">=", x.FlightAltitudeMinVerticalSpeed))
	}
	fast, climbed := average.Passed || highest.Passed, x.climbedLikeAPlane(altitude)
	switch {
	case fast && farEnough.Passed:
		return true, fmt.Sprintf("Flight detected: average speed (%.1f km/h) OR max speed (%.1f km/h) exceeds flight thresholds. %s", x.average, x.highest, x.source), checks
	case climbed && farEnough.Passed:
		return true, fmt.Sprintf("Flight detected by altitude: the trip stayed %.0f m above its start and end with vertical speeds of %.1f m/s.", altitude.Height.V, altitude.VerticalSpeed.V), checks
	}
	var reason string
	if fast || climbed {
		what := "altitude"
		if fast {
			what = "speed"
		}
		reason = fmt.Sprintf("Not a flight: %s matches flight thresholds but distance (%.1f km) < %.1f km minimum. %s", what, x.km, x.FlightMinDistanceKm, x.source)
	} else {
		reason = fmt.Sprintf("Not a flight: average speed (%.1f km/h) < %.1f km/h AND max speed (%.1f km/h) < %.1f km/h. %s", x.average, x.FlightMinAvgSpeed, x.highest, x.FlightMinMaxSpeed, x.source)
	}
	switch {
	case !x.FlightAltitudeDetectionEnabled || evidence:
	case altitude.Samples == nil:
		reason += " Altitude rule not applied: altitude data was not calculated for this trip yet."
	default:
		reason += fmt.Sprintf(" Altitude rule not applied: too little GPS altitude data (%d points).", *altitude.Samples)
	}
	return false, reason, checks
}

func (x *explainer) boat() (bool, string, []check) {
	known := 0.0
	var ratio, distance, longest *float64
	if w := x.trip.Water; w != nil {
		known, ratio, distance, longest = 1, &w.Ratio, &w.Distance, &w.Longest
	}
	checks := []check{is("Water Evidence Available", &known, "==", 1), is("Water Distance Ratio", ratio, ">=", x.BoatMinWaterRatio),
		is("Water Distance", distance, ">=", x.BoatMinWaterDistanceMeters), is("Continuous Water Distance", longest, ">=", x.BoatMinContinuousWaterDistanceMeters),
		is("Max Plausible Speed", new(max(x.average, x.highest)), "<=", x.BoatMaxPlausibleSpeed)}
	if !allPass(checks) {
		return false, "Not a boat: water evidence is missing or below the configured sustained-water thresholds.", checks
	}
	return true, fmt.Sprintf("Boat detected: %.0f m on water, %.0f%% water ratio, and %.0f m continuous water segment.", *distance, *ratio*100, *longest), checks
}

func (x *explainer) trainByDistance() []check {
	return []check{is("Distance (min)", &x.km, ">", 100), is("Distance (max)", &x.km, "<", 1500), is("Speed (min)", &x.average, ">=", 50), is("Speed (max)", &x.average, "<=", 200),
		is("Duration (min hours)", &x.hours, ">=", 1)}
}

func (x *explainer) isTrainByDistance() bool { return x.TrainEnabled && allPass(x.trainByDistance()) }

func (x *explainer) train() (bool, string, []check) {
	if !x.known {
		checks := x.trainByDistance()
		if !allPass(checks) {
			return false, "Not a train (inferred trip): distance/speed/duration outside train patterns. " + x.source, checks
		}
		kind := "regional/intercity"
		if x.average > 150 {
			kind = "high-speed rail"
		}
		return true, fmt.Sprintf("Train detected (inferred trip - %s): distance %.0f km, speed %.1f km/h, duration %.1f hours. %s", kind, x.km, x.average, x.hours, x.source), checks
	}
	checks := []check{is("Average Speed (min)", &x.average, ">=", x.TrainMinAvgSpeed), is("Average Speed (max)", &x.average, "<=", x.TrainMaxAvgSpeed),
		is("Max Speed (min)", &x.highest, ">=", x.TrainMinMaxSpeed), is("Max Speed (max)", &x.highest, "<=", x.TrainMaxMaxSpeed),
		is("Speed Variance", x.variance, "<", x.TrainMaxSpeedVariance)}
	if !allPass(checks) {
		return false, "Not a train: speeds or variance outside train profile. " + x.source, checks
	}
	return true, fmt.Sprintf("Train detected: speed in range (%.1f-%.1f km/h) with low variance (%.1f). %s", x.average, x.highest, *x.variance, x.source), checks
}

func (x *explainer) bicycle() (bool, string, []check) {
	checks := []check{is("Average Speed (min)", &x.average, ">=", x.BicycleMinAvgSpeed), is("Average Speed (max)", &x.average, "<=", x.BicycleMaxAvgSpeed),
		is("Max Speed", &x.highest, "<=", x.BicycleMaxMaxSpeed)}
	if !allPass(checks) {
		return false, "Not a bicycle: speeds outside bicycle range. " + x.source, checks
	}
	return true, fmt.Sprintf("Bicycle detected: average speed %.1f km/h within bicycle range (%.1f-%.1f km/h). %s", x.average, x.BicycleMinAvgSpeed, x.BicycleMaxAvgSpeed, x.source), checks
}

func (x *explainer) running() (bool, string, []check) {
	checks := []check{is("Average Speed (min)", &x.average, ">=", x.RunningMinAvgSpeed), is("Average Speed (max)", &x.average, "<=", x.RunningMaxAvgSpeed),
		is("Max Speed", &x.highest, "<=", x.RunningMaxMaxSpeed)}
	if !allPass(checks) {
		return false, "Not running: speeds outside running range. " + x.source, checks
	}
	return true, fmt.Sprintf("Running detected: average speed %.1f km/h within running range (%.1f-%.1f km/h). %s", x.average, x.RunningMinAvgSpeed, x.RunningMaxAvgSpeed, x.source), checks
}

func (x *explainer) motorVehicle() (bool, string, []check) {
	checks := []check{is("Average Speed", &x.average, ">=", x.CarMinAvgSpeed), is("Max Speed", &x.highest, ">=", x.CarMinMaxSpeed)}
	if !checks[0].Passed && !checks[1].Passed {
		return false, fmt.Sprintf("Not a motor vehicle: average speed (%.1f km/h) < %.1f km/h AND max speed (%.1f km/h) < %.1f km/h. %s",
			x.average, x.CarMinAvgSpeed, x.highest, x.CarMinMaxSpeed, x.source), checks
	}
	return true, fmt.Sprintf("Motor vehicle detected and labeled as %s: average speed (%.1f km/h) OR max speed (%.1f km/h) exceeds motor vehicle thresholds. %s",
		x.motorized(), x.average, x.highest, x.source), checks
}

func (x *explainer) walk() (bool, string, []check) {
	checks := []check{is("Average Speed", &x.average, "<=", x.WalkingMaxAvgSpeed), is("Max Speed", &x.highest, "<=", x.WalkingMaxMaxSpeed)}
	if !allPass(checks) {
		return false, "Not a walk: speeds exceed walking limits. " + x.source, checks
	}
	return true, fmt.Sprintf("Walk detected: average speed %.1f km/h and max speed %.1f km/h both within walking limits. %s", x.average, x.highest, x.source), checks
}

// reason sums up the decision in one sentence.
func (x *explainer) reason(t TripType) string {
	speed := x.byDistance
	if x.plausible {
		speed = x.trip.Speed.Avg * 3.6
	}
	switch t {
	case Flight:
		return fmt.Sprintf("Automatic classification was FLIGHT because speed (%.1f km/h) matches air travel.", speed)
	case Train:
		return fmt.Sprintf("Automatic classification was TRAIN due to sustained high speeds (%.1f km/h) and consistency.", speed)
	case Boat:
		return fmt.Sprintf("Automatic classification was BOAT because the GPS path has sustained water evidence (%.0f m on water, %.0f%% water ratio).", x.trip.Water.Distance, x.trip.Water.Ratio*100)
	case Bicycle:
		return fmt.Sprintf("Automatic classification was BICYCLE based on moderate speeds (%.1f km/h).", speed)
	case Running:
		return fmt.Sprintf("Automatic classification was RUNNING based on speeds (%.1f km/h) consistent with running.", speed)
	case Car, Motorcycle, PublicTransport:
		return fmt.Sprintf("Automatic classification was %s due to motor-vehicle speed profile (avg %.1f km/h).", t, speed)
	case Walk:
		return fmt.Sprintf("Automatic classification was WALK based on low speeds (%.1f km/h).", speed)
	}
	return "Automatic classification resulted in UNKNOWN."
}
