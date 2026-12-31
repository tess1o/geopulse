package generation

import (
	"context"
	"fmt"
	"math"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Water knows which points are on water, for users with boat trips.
type Water interface {
	// Ensure imports the map of water surfaces if it is not there yet, which may take minutes. It is called outside of transactions.
	// It tells what it does.
	Ensure(ctx context.Context, tell func(key, text string, percent int, values map[string]any)) error
	// Version names the installed map, or is "" without one.
	Version(ctx context.Context, tx pg.DB) (string, error)
	// Prepare finds out for all points of a period whether they are on water, and returns the version it did that with. It
	// fails when there is no map. If tell is not nil, it is told how many points of how many are done.
	Prepare(ctx context.Context, tx pg.DB, userID uuid.UUID, from, until time.Time, tell func(done, all int64)) (string, error)
}

// surface is where a point is.
type surface uint8

const (
	unknownSurface surface = iota
	onLand
	onWater
)

// ensureWater must come before a rebuild for a user with boat trips.
func (s *Service) ensureWater(ctx context.Context, userID uuid.UUID, job *follower) error {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil || !cfg.BoatEnabled {
		return err
	}
	if job == nil { // the regular job often has nothing to rebuild
		if pending, err := pendingRequest(ctx, s.db, userID); err != nil || pending == nil || pending.parked() {
			return err
		}
	}
	if err := s.water.Ensure(ctx, func(key, text string, percent int, values map[string]any) {
		job.reportWith(key, text, 3, percent, nil, values)
	}); err != nil {
		return fmt.Errorf("boat trips: %w", err)
	}
	return nil
}

// prepareWater must come before points of a period are read. Without boat trips it does nothing.
func (t *Session) prepareWater(ctx context.Context, from, until Micros) (err error) {
	if !t.o.BoatEnabled || t.waterReady {
		return nil
	}
	t.job.report("preparingBoatSetup", "Preparing Boat setup", 3, 25, map[string]any{"boatEvidenceAvailable": false})
	var tell func(done, all int64)
	if t.job != nil {
		tell = func(done, all int64) {
			counters := map[string]any{"waterPointsDone": done, "waterPointsTotal": all}
			t.job.report("checkingPointsForWater", fmt.Sprintf("Checking which points are on water: %d of %d", done, all), 3, 25+int(10*done/max(all, 1)), counters)
		}
	}
	if t.water, err = t.waterMap.Prepare(ctx, t.Tx, t.UserID, from.Time(), until.Time(), tell); err != nil {
		return fmt.Errorf("boat trips: %w", err)
	}
	t.job.report("boatEvidenceReady", "Boat water evidence ready", 3, 35, map[string]any{"boatEvidenceAvailable": true})
	return nil
}

const (
	// Between two points that are closer or farther apart nobody knows what was in between.
	minWaterStep = 5.0
	maxWaterStep = 10_000.0

	minWaterToSplit  = 300.0 // meters
	minLandToSplit   = 100.0
	waterTimeToSplit = 120.0 // seconds
	landTimeToSplit  = 60.0
)

// WaterStats tells how much of a trip was on water.
type WaterStats struct {
	Distance float64 // meters; a step from land to water counts half
	Ratio    float64 // of the whole distance
	Longest  float64 // meters without touching land
	Samples  int
}

// waterStats returns nil without boat trips, and when it is not known for all points.
func (o *options) waterStats(points []Point) *WaterStats {
	if !o.BoatEnabled {
		return nil
	}
	s := WaterStats{}
	total, current := 0.0, 0.0
	var last *Point
	for i := range points {
		p := &points[i]
		if !o.accurate(p) {
			continue
		}
		previous := last
		if last = p; previous == nil {
			continue
		}
		step := previous.distance(p)
		if step < minWaterStep || step > maxWaterStep {
			current = 0
			continue
		}
		if previous.Surface == unknownSurface || p.Surface == unknownSurface {
			return nil
		}
		total += step
		s.Samples++
		switch {
		case previous.Surface == onWater && p.Surface == onWater:
			s.Distance += step
			current += step
			s.Longest = max(s.Longest, current)
			continue
		case previous.Surface != p.Surface:
			// The shore is somewhere in between, so half is the fair estimate.
			s.Distance += step / 2
		}
		current = 0
	}
	if s.Samples == 0 || total <= 0 {
		return nil
	}
	s.Ratio = s.Distance / total
	return &s
}

// isBoat looks at the water; the speed only rules out what no boat can do.
func (o *options) isBoat(average, highest float64, w *WaterStats) bool {
	return o.BoatEnabled && w != nil && average <= o.BoatMaxPlausibleSpeed && highest <= o.BoatMaxPlausibleSpeed &&
		w.Ratio >= o.BoatMinWaterRatio && w.Distance >= o.BoatMinWaterDistanceMeters && w.Longest >= o.BoatMinContinuousWaterDistanceMeters
}

// shoreFinder notices when somebody went from water to land or the other way during a trip, such as from a ferry to a walk.
// It looks at each point once, although it is asked after every one.
type shoreFinder struct {
	minWater, minLand float64 // meters

	seen     int
	start    int // of the current run of points on the same surface
	surface  surface
	distance float64
	water    *run // the latest that were long enough
	land     *run
}

// run are points in a row on the same surface.
type run struct{ start, end int }

func (o *options) newShoreFinder() *shoreFinder {
	return &shoreFinder{minWater: max(minWaterToSplit, o.BoatMinContinuousWaterDistanceMeters), minLand: max(minLandToSplit, o.radius)}
}

// find returns the last point before the shore, once the way since then is long enough as well.
func (f *shoreFinder) find(points []Point) (last int, found bool) {
	for ; f.seen < len(points); f.seen++ {
		s := points[f.seen].Surface
		if f.seen == 0 || s != f.surface {
			f.endRun(points)
			f.start, f.surface, f.distance = f.seen, s, 0
		} else if s != unknownSurface {
			f.distance += points[f.seen-1].distance(&points[f.seen])
		}
	}
	if f.seen < 4 || f.start == 0 || f.surface == unknownSurface || f.start == f.seen-1 {
		return 0, false
	}
	before := f.water
	if f.surface == onWater {
		before = f.land
	}
	if before == nil || !f.enough(f.distance, f.time(points, f.start, f.seen-1)) {
		return 0, false
	}
	return before.end, true
}

func (f *shoreFinder) endRun(points []Point) {
	if f.seen == 0 || f.surface == unknownSurface {
		return
	}
	end := f.seen - 1
	distance := 0.0
	for i := end; i > f.start; i-- { // backwards, as in Java: the sum may differ in the last digit
		distance += points[i-1].distance(&points[i])
	}
	if !f.enough(distance, f.time(points, f.start, end)) {
		return
	}
	if f.surface == onWater {
		f.water = &run{f.start, end}
	} else {
		f.land = &run{f.start, end}
	}
}

func (f *shoreFinder) time(points []Point, from, to int) float64 {
	return math.Trunc(float64(points[to].Time-points[from].Time) / float64(second))
}

func (f *shoreFinder) enough(meters, seconds float64) bool {
	if f.surface == onWater {
		return meters >= f.minWater && seconds >= waterTimeToSplit
	}
	return meters >= f.minLand && seconds >= landTimeToSplit
}

// splitAtShore ends the current trip where it left the water or the land, and goes on with another one.
func (d *Detector) splitAtShore() bool {
	if !d.BoatEnabled {
		return false
	}
	if d.shore == nil {
		d.shore = d.newShoreFinder()
	}
	last, found := d.shore.find(d.points)
	if !found || last < 1 {
		return false
	}
	why := textReason("WATER_TRANSITION", "toWater", d.shore.surface == onWater)
	d.finishTrip(d.points[:last+1], why)
	d.begin(inTrip, why, d.points[last:]...)
	return true
}
