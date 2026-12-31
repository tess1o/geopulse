package generation

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

func stored(meters, seconds int64, average, highest, variance float64) *explainedTrip {
	known := func(v float64) pgtype.Float8 { return pgtype.Float8{Float64: v, Valid: true} }
	return &explainedTrip{storedTrip: storedTrip{ID: 14625, Distance: meters, Seconds: seconds, AvgSpeed: known(average), MaxSpeed: known(highest), Variance: known(variance)}, Source: "AUTO"}
}

func (t *TypeExplanation) step(kind TripType) step {
	for _, s := range t.Steps {
		if s.Type == kind {
			return s
		}
	}
	return step{}
}

// decided is the type the steps lead to.
func (t *TypeExplanation) decided() (found TripType) {
	for _, s := range t.Steps {
		if s.Passed {
			found = s.Type
		}
	}
	return found
}

func TestExplanationOfAWalkThatLooksLikeARun(t *testing.T) {
	o := travelOptions()
	o.WalkingMaxAvgSpeed = 6.8
	o.RunningEnabled, o.RunningMinAvgSpeed, o.RunningMaxAvgSpeed, o.RunningMaxMaxSpeed = true, 7, 14, 18
	trip := stored(5002, 2230, 1.2788565022421496, 1.5, 0.11779286281646476)
	trip.Type = "RUNNING"
	got := o.explainType(trip)
	walk := got.step(Walk)
	if got.Current != "RUNNING" || got.Automatic != Walk || !got.Statistics.Plausible || !walk.Passed || !strings.Contains(walk.Reason, "Retaining GPS speeds") ||
		*walk.Checks[0].Actual < 4.603 || *walk.Checks[0].Actual > 4.604 || got.Distance != 5002 || !strings.Contains(got.Reason, "WALK based on low speeds (4.6 km/h)") {
		t.Errorf("%+v", got)
	}
	trip.Source = "MANUAL"
	if got := o.explainType(trip).Reason; !strings.HasPrefix(got, "Manual override is active: effective classification is RUNNING. Automatic") {
		t.Error(got)
	}
	trip.AvgSpeed, trip.MaxSpeed = pgtype.Float8{}, pgtype.Float8{}
	if got := o.explainType(trip); got.Automatic != Running || strings.Contains(got.step(Running).Reason, "null") || got.Statistics.Average != nil {
		t.Errorf("without speeds: %+v", got)
	}
}

// The page marks the type that was decided for among the steps, so the steps must lead to it.
func TestExplanationAgreesWithType(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	some := func(values ...float64) float64 {
		return values[random.IntN(len(values))] * (0.8 + 0.4*random.Float64())
	}
	yes := func() bool { return random.IntN(3) > 0 }
	seen := map[TripType]int{}
	for range 200_000 {
		o := newOptions(&timelineconfig.Config{WalkingMaxAvgSpeed: 6, WalkingMaxMaxSpeed: 8, ShortDistanceKm: 1,
			CarEnabled: yes(), MotorcycleEnabled: !yes(), PublicTransportationEnabled: !yes(), PreferredMotorizedType: []string{"CAR", "motorcycle", "PUBLIC_TRANSPORT"}[random.IntN(3)], CarMinAvgSpeed: 10, CarMinMaxSpeed: 15,
			BicycleEnabled: yes(), BicycleMinAvgSpeed: 8, BicycleMaxAvgSpeed: 25, BicycleMaxMaxSpeed: 35, RunningEnabled: yes(), RunningMinAvgSpeed: 7, RunningMaxAvgSpeed: 14, RunningMaxMaxSpeed: 18,
			TrainEnabled: yes(), TrainMinAvgSpeed: 30, TrainMaxAvgSpeed: 150, TrainMinMaxSpeed: 40, TrainMaxMaxSpeed: 180, TrainMaxSpeedVariance: 15,
			FlightEnabled: yes(), FlightMinAvgSpeed: some(40, 250), FlightMinMaxSpeed: some(60, 400), FlightMinDistanceKm: some(0, 20, 100), FlightAltitudeDetectionEnabled: yes(),
			FlightAltitudeMinHeightMeters: 300, FlightAltitudeMinVerticalSpeed: 1.5,
			BoatEnabled: yes(), BoatMinWaterRatio: 0.6, BoatMinWaterDistanceMeters: 2000, BoatMinContinuousWaterDistanceMeters: 1000, BoatMaxPlausibleSpeed: 120})
		speed := some(0, 4, 5, 8, 12, 20, 60, 120, 300, 700, 2000) // km/h
		seconds := int64(some(0, 60, 600, 3600, 20000))
		trip := stored(int64(speed/3.6*float64(seconds)), seconds, speed/3.6*some(0.1, 0.5, 1, 1, 1, 3), speed/3.6*some(1, 1.3, 2, 8), some(0, 5, 40))
		if !yes() {
			trip.AvgSpeed, trip.MaxSpeed, trip.Variance = pgtype.Float8{}, pgtype.Float8{}, pgtype.Float8{}
		} else if !yes() {
			trip.Variance = pgtype.Float8{}
		}
		if yes() {
			trip.Height, trip.VerticalSpeed, trip.Altitudes = pg.Float{V: some(100, 1000), Valid: true}, pg.Float{V: some(0.5, 3), Valid: true}, new(50)
		}
		if yes() {
			known := func(v float64) pgtype.Float8 { return pgtype.Float8{Float64: v, Valid: true} }
			trip.WaterKnown, trip.WaterRatio, trip.WaterDistance, trip.WaterLongest = true, known(some(0.3, 0.9)), known(some(1000, 5000)), known(some(500, 3000))
		}
		got := o.explainType(trip)
		seen[got.Automatic]++
		if got.decided() != got.Automatic {
			t.Fatalf("the steps say %s, the type is %s: %+v\n%+v", got.decided(), got.Automatic, trip, got.Steps)
		}
	}
	if len(seen) != 10 {
		t.Errorf("not all types: %v", seen)
	}
}
