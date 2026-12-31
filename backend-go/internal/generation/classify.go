package generation

import (
	"math"
	"strings"
)

const (
	impossibleSpeed    = 1200.0 // km/h
	estimatedMaxFactor = 1.5    // highest speed when only the average is known
	noiseFactor        = 5.0    // a highest speed this many times the average is a GPS error
	maxRoadSpeed       = 250.0
	walkTolerance      = 1.2 // the distance of a walk gets longer with wrong points, but not by more than this
)

// classify decides how the user traveled. It looks at the speeds the device recorded, corrected by the average speed
// that follows from distance and time, because a device can report wrong speeds.
func (o *options) classify(trip *Event) TripType {
	meters := math.Trunc(trip.Distance)
	km, hours := meters/1000, seconds(trip.duration())/3600
	average := 0.0
	if hours > 0 {
		average = km / hours
	}
	t := o.travelType(trip, km, hours, average)
	if t == Walk && average > o.WalkingMaxMaxSpeed*walkTolerance {
		return o.motorized()
	}
	return t
}

func (o *options) travelType(trip *Event, km, hours, average float64) TripType {
	if !trip.Speed.Known {
		if hours <= 0 || km <= 0 {
			return Unknown
		}
		if t := o.fromDistance(km, hours, average); t != "" {
			return t
		}
		if o.isBoat(average, average, trip.Water) {
			return Boat
		}
		return o.fromSpeed(average, average, nil, km, trip)
	}
	recorded, highest := trip.Speed.Avg*3.6, trip.Speed.Max*3.6
	if average > impossibleSpeed && (recorded > impossibleSpeed || highest > impossibleSpeed) {
		return Unknown
	}
	recorded, highest = o.correctSpeeds(recorded, highest, average, km)
	return o.fromSpeed(recorded, highest, &trip.Speed.Variance, km, trip)
}

// fromDistance recognizes long journeys without any recorded speed, such as a flight in airplane mode.
func (o *options) fromDistance(km, hours, average float64) TripType {
	if o.FlightEnabled && (km > 1000 && average > 350 || km > 300 && average > 280 ||
		km > 350 && km <= 600 && average > 110 || km > 600 && average > 150) {
		return Flight
	}
	if o.TrainEnabled && km > 100 && km < 1500 && average >= 50 && average <= 200 && hours >= 1 {
		return Train
	}
	return ""
}

func (o *options) fromSpeed(average, highest float64, variance *float64, km float64, trip *Event) TripType {
	switch {
	case average > impossibleSpeed || highest > impossibleSpeed:
		return Unknown
	case o.FlightEnabled && km >= o.FlightMinDistanceKm &&
		(average >= o.FlightMinAvgSpeed || highest >= o.FlightMinMaxSpeed || o.climbedLikeAPlane(trip.Altitude)):
		return Flight
	case o.isBoat(average, highest, trip.Water):
		return Boat
	case o.TrainEnabled && average >= o.TrainMinAvgSpeed && average <= o.TrainMaxAvgSpeed &&
		highest >= o.TrainMinMaxSpeed && highest <= o.TrainMaxMaxSpeed && variance != nil && *variance < o.TrainMaxSpeedVariance:
		return Train
	case o.BicycleEnabled && average >= o.BicycleMinAvgSpeed && average <= o.BicycleMaxAvgSpeed && highest <= o.BicycleMaxMaxSpeed:
		return Bicycle
	case o.RunningEnabled && average >= o.RunningMinAvgSpeed && average <= o.RunningMaxAvgSpeed && highest <= o.RunningMaxMaxSpeed:
		return Running
	case o.hasMotorVehicle() && (average >= o.CarMinAvgSpeed || highest >= o.CarMinMaxSpeed):
		return o.motorized()
	case average <= o.WalkingMaxAvgSpeed && highest <= o.WalkingMaxMaxSpeed:
		return Walk
	}
	return Unknown
}

func (o *options) climbedLikeAPlane(a AltitudeStats) bool {
	return o.FlightAltitudeDetectionEnabled && a.Height.Valid && a.VerticalSpeed.Valid &&
		a.Height.V >= o.FlightAltitudeMinHeightMeters && a.VerticalSpeed.V >= o.FlightAltitudeMinVerticalSpeed
}

func (o *options) hasMotorVehicle() bool {
	return o.CarEnabled || o.MotorcycleEnabled || o.PublicTransportationEnabled
}

// motorized returns the kind of motor vehicle this user usually travels in; speeds do not tell them apart.
func (o *options) motorized() TripType {
	switch {
	case strings.EqualFold(o.PreferredMotorizedType, string(Motorcycle)) && o.MotorcycleEnabled:
		return Motorcycle
	case strings.EqualFold(o.PreferredMotorizedType, string(PublicTransport)) && o.PublicTransportationEnabled:
		return PublicTransport
	case o.CarEnabled:
		return Car
	case o.MotorcycleEnabled:
		return Motorcycle
	case o.PublicTransportationEnabled:
		return PublicTransport
	}
	return Unknown
}

// correctSpeeds checks the recorded speeds against the average that follows from distance and time.
func (o *options) correctSpeeds(recorded, highest, average, km float64) (float64, float64) {
	if o.plausible(recorded, highest, average) {
		if highest > recorded*noiseFactor {
			highest = recorded * estimatedMaxFactor
		}
		return recorded, highest
	}
	if average < 1 && recorded > 3 {
		return recorded, highest // the device was moving, so the distance must be wrong
	}
	if highest > average*noiseFactor && !o.isRoadSpeed(highest, km) {
		highest = average * estimatedMaxFactor
	}
	return average, highest
}

func (o *options) plausible(recorded, highest, average float64) bool {
	switch {
	case average <= 0:
		return true
	case average < 20:
		if recorded > average*2 {
			return false
		}
		if recorded < average/1.3 {
			return recorded <= o.WalkingMaxAvgSpeed && highest <= o.WalkingMaxMaxSpeed
		}
		return true
	case recorded > 200:
		return true
	}
	return math.Abs(recorded-average)/average <= 0.5
}

// isRoadSpeed tells whether a highest speed shows a motor vehicle, although the average is low: a drive with stops.
func (o *options) isRoadSpeed(highest, km float64) bool {
	if !o.hasMotorVehicle() || highest > maxRoadSpeed || km < o.ShortDistanceKm {
		return false
	}
	human := o.WalkingMaxMaxSpeed
	if o.RunningEnabled {
		human = max(human, o.RunningMaxMaxSpeed)
	}
	if o.BicycleEnabled {
		human = max(human, o.BicycleMaxMaxSpeed)
	}
	return highest > max(o.CarMinMaxSpeed, human)
}
