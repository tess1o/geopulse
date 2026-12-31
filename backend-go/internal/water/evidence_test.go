package water_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/water"
)

type M = testkit.M

var start = time.Date(2025, 2, 3, 0, 0, 0, 0, time.UTC)

func after(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }

type fixture struct {
	*testkit.Backend
	t       *testing.T
	user    *testkit.User
	version string
}

const lake, land = 10.5, 3.0 // longitudes

// begin installs a map with one lake, at longitudes 10 to 11 and latitudes 49 to 50, for a user with boats.
func begin(t *testing.T, env ...testkit.Env) *fixture {
	f := &fixture{Backend: testkit.Start(t, env...), t: t}
	f.Water.Hurry()
	f.Exec(`INSERT INTO geo_dataset_metadata (dataset_name, source_url, feature_count) VALUES ('water_surface_polygons:test', 'test', 1)`)
	f.Exec(`INSERT INTO water_surface_polygons (source, water_type, geom) VALUES ('test', 'lake', st_multi(st_makeenvelope(10, 49, 11, 50, 4326)))`)
	f.version = f.installed()
	f.user = f.boatUser("anna", true)
	return f
}

func (f *fixture) installed() string {
	version, err := f.Water.Version(f.t.Context(), f.DB)
	f.check(err)
	return version
}

// replace makes a new version of the map, as another import does.
func (f *fixture) replace() string {
	f.Exec(`UPDATE geo_dataset_metadata SET imported_at = imported_at + interval '1 day'`)
	return f.installed()
}

func (f *fixture) check(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) boatUser(name string, boats bool) *testkit.User {
	u := f.User(name)
	f.boats(u, boats)
	return u
}

func (f *fixture) boats(u *testkit.User, on bool) {
	f.Exec(`UPDATE users SET timeline_preferences = jsonb_build_object('boatEnabled', $2::boolean) WHERE id = $1`, u.ID, on)
}

const insert = `INSERT INTO gps_points (user_id, timestamp, coordinates) VALUES ($1, $2, st_setsrid(st_makepoint($3, 49.5), 4326)) RETURNING id`

func (f *fixture) point(at time.Time, longitude float64) int64 {
	f.t.Helper()
	return testkit.Value[int64](f.Backend, insert, f.user.ID, at, longitude)
}

// version of the evidence of a point, or "".
func (f *fixture) evidence(id int64) string {
	f.t.Helper()
	return testkit.Value[string](f.Backend, `SELECT coalesce((SELECT environment_dataset_version FROM gps_point_environment WHERE gps_point_id = $1), '')`, id)
}

func (f *fixture) onWater(id int64) *bool {
	f.t.Helper()
	return testkit.Value[*bool](f.Backend, `SELECT (SELECT on_water FROM gps_point_environment WHERE gps_point_id = $1)`, id)
}

func (f *fixture) wantEvidence(version string, ids ...int64) {
	f.t.Helper()
	for i, id := range ids {
		if got := f.evidence(id); got != version {
			f.t.Errorf("evidence of point %d is of version %q, want %q", i, got, version)
		}
	}
}

func (f *fixture) wantReady(version string, want bool) {
	f.t.Helper()
	got, err := f.Water.Ready(f.t.Context(), f.user.ID, version)
	f.check(err)
	if got != want {
		f.t.Errorf("ready = %v, want %v", got, want)
	}
}

func (f *fixture) repair(version string, size int, want water.Result) {
	f.t.Helper()
	got, err := f.Water.RepairNext(f.t.Context(), f.user.ID, version, size)
	f.check(err)
	if got != want {
		f.t.Errorf("repair = %+v, want %+v", got, want)
	}
}

// inTx runs work in a transaction.
func (f *fixture) inTx(work func(tx pg.DB)) {
	f.t.Helper()
	f.check(pg.InTx(f.t.Context(), f.DB, func(tx pg.DB) error { work(tx); return nil }))
}

func (f *fixture) classify(times ...time.Time) {
	f.inTx(func(tx pg.DB) { f.check(f.Water.ClassifyPoints(f.t.Context(), tx, f.user.ID, f.version, times...)) })
}

func (f *fixture) prepare(from, until time.Time) {
	f.t.Helper()
	f.inTx(func(tx pg.DB) {
		version, err := f.Water.Prepare(f.t.Context(), tx, f.user.ID, from, until, nil)
		f.check(err)
		if version != f.version {
			f.t.Errorf("version = %q", version)
		}
	})
}

var forever = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

func (f *fixture) changes(u *testkit.User) int {
	return testkit.Value[int](f.Backend, `SELECT count(*) FROM boat_water_evidence_changes WHERE user_id = $1`, u.ID)
}

func TestRepairGoesOverPointsWithEvidenceAndEqualTimes(t *testing.T) {
	t.Parallel()
	f := begin(t)
	points := []int64{f.point(start, 1), f.point(start, 2), f.point(start, lake)}
	f.Exec(`INSERT INTO gps_point_environment (gps_point_id, environment_dataset_version, on_water) VALUES ($1, $3, false), ($2, $3, false)`, points[0], points[1], f.version)
	f.wantReady(f.version, false)
	if n, err := f.Water.CountPending(t.Context(), f.user.ID, f.version); err != nil || n != 3 {
		t.Errorf("%d points to look at, %v", n, err)
	}
	f.repair(f.version, 2, water.Result{Examined: 2})
	f.wantEvidence("", points[2])
	f.repair(f.version, 2, water.Result{Examined: 1, Ready: true})
	f.wantEvidence(f.version, points...)
	if on := f.onWater(points[2]); on == nil || !*on {
		t.Errorf("the point in the lake: %v", on)
	}
	f.wantReady(f.version, true)
	if users, err := f.Water.Unready(t.Context(), f.version); err != nil || len(users) != 0 {
		t.Errorf("not ready: %v, %v", users, err)
	}

	version := f.replace()
	if users, _ := f.Water.Unready(t.Context(), version); !slices.Contains(users, f.user.ID) {
		t.Error("the user is ready for a new map")
	}
	f.repair(version, 4, water.Result{Examined: 3, Ready: true})
	f.wantEvidence(version, points...)

	// A point that is moved loses its evidence
	f.Exec(`UPDATE gps_points SET coordinates = st_setsrid(st_makepoint(4, 49.5), 4326) WHERE id = $1`, points[2])
	f.wantEvidence("", points[2])
	f.wantReady(version, false)
	f.repair(version, 4, water.Result{Examined: 3, Ready: true})
	if on := f.onWater(points[2]); on == nil || *on {
		t.Errorf("the point that left the lake: %v", on)
	}
	f.wantReady(version, true)
}

func TestRepairGoesBackForAnOlderPoint(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, 1)
	f.point(after(10), 2)
	f.repair(f.version, 1, water.Result{Examined: 1})
	older := f.point(after(-10), 3)
	f.repair(f.version, 1, water.Result{Examined: 1})
	f.wantEvidence(f.version, older)
	f.repair(f.version, 10, water.Result{Examined: 2, Ready: true})
	f.wantReady(f.version, true)

	// A write that is rolled back is none
	tx, err := f.DB.Begin(t.Context())
	f.check(err)
	_, err = tx.Exec(t.Context(), insert, f.user.ID, after(-20), 4)
	f.check(err)
	f.check(tx.Rollback(t.Context()))
	f.wantReady(f.version, true)
}

func TestReaderFindsEvidenceOfItsPeriodOnly(t *testing.T) {
	t.Parallel()
	f := begin(t)
	before, first, second, atTheEnd := f.point(after(-60), 1), f.point(start, 2), f.point(after(60), lake), f.point(after(3600), 3)
	f.prepare(start, after(3600)) // before the first repair
	f.wantEvidence(f.version, first, second)
	f.wantEvidence("", before, atTheEnd)
	f.wantReady(f.version, false)

	f.repair(f.version, 10, water.Result{Examined: 4, Ready: true})
	older, newer := f.point(after(-3600), 4), f.point(after(120), 4)
	f.prepare(start, forever)
	f.wantEvidence(f.version, newer)
	f.wantEvidence("", older)
	f.wantReady(f.version, false) // the repair still has to do the older one
	f.repair(f.version, 10, water.Result{Examined: 5, Ready: true})
	f.wantEvidence(f.version, older)
	f.wantReady(f.version, true)
}

func TestReaderFindsEvidenceAfterManySeparateChanges(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, 1)
	f.repair(f.version, 10, water.Result{Examined: 1, Ready: true})
	var points []int64
	for hour := 1; hour <= 80; hour++ {
		points = append(points, f.point(after(hour*3600), 1))
	}
	f.prepare(start, forever)
	f.wantEvidence(f.version, points...)
}

func TestFirstRepairOfACompleteHistoryIsDoneAtOnce(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, 1)
	f.point(after(60), 2)
	f.classify(start, after(60))
	f.Exec(`DELETE FROM boat_water_evidence_state`) // as after an upgrade
	f.repair(f.version, 1, water.Result{Ready: true})
	f.wantReady(f.version, true)

	missing := f.point(after(120), 3)
	f.Exec(`DELETE FROM boat_water_evidence_state`)
	for range 3 {
		f.repair(f.version, 1, water.Result{Examined: 1})
	}
	f.repair(f.version, 1, water.Result{Ready: true})
	f.wantEvidence(f.version, missing)
}

// Somebody who asked for the version before a new import must not save answers with the old name.
func TestReplacedMapCannotOverwriteNewEvidence(t *testing.T) {
	t.Parallel()
	f := begin(t)
	point := f.point(start, 1)
	version := f.replace()
	f.repair(version, 10, water.Result{Examined: 1, Ready: true})
	f.classify(start) // with the old version
	f.wantEvidence(version, point)
	if replaced, err := f.Water.ClassifyWith(t.Context(), f.DB, f.user.ID, f.version, start, forever); err != nil || !replaced {
		t.Errorf("replaced = %v, %v", replaced, err)
	}
	f.repair(f.version, 10, water.Result{Replaced: true})
	f.wantEvidence(version, point)
	f.wantReady(version, true)
}

func TestUsersWithoutBoatsAreForgotten(t *testing.T) {
	t.Parallel()
	f := begin(t)
	first := f.point(start, 1)
	f.repair(f.version, 10, water.Result{Examined: 1, Ready: true})
	f.point(after(30), 1)
	f.check(f.Water.Forget(t.Context()))
	if f.changes(f.user) != 1 {
		t.Error("the changes of a user with boats were dropped")
	}
	f.boats(f.user, false)
	meanwhile := f.point(after(60), 2)
	f.check(f.Water.Forget(t.Context()))
	if n := f.changes(f.user); n != 0 {
		t.Errorf("%d changes are left", n)
	}
	f.wantEvidence(f.version, first)

	f.boats(f.user, true)
	f.wantReady(f.version, false)
	f.repair(f.version, 10, water.Result{Examined: 3, Ready: true})
	f.wantEvidence(f.version, meanwhile)
	f.wantReady(f.version, true)
}

func TestNothingIsNotedWithoutAMap(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.Exec(`DELETE FROM geo_dataset_metadata`)
	f.point(start, 1)
	if n := f.changes(f.user); n != 0 {
		t.Errorf("%d changes", n)
	}
	if err := f.Water.AddPoints(t.Context(), f.DB, f.user.ID, []time.Time{start}); err != nil {
		t.Error(err)
	}
	if err := f.Water.Maintain(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestInterruptedRepairComesFirst(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, 1)
	f.point(after(60), 1)
	f.repair(f.version, 1, water.Result{Examined: 1})
	interrupted := f.user
	f.user = f.boatUser("ben", true)
	f.point(start, 1)
	users, err := f.Water.Unready(t.Context(), f.version)
	if err != nil || !slices.Equal(users, []uuid.UUID{interrupted.ID, f.user.ID}) {
		t.Errorf("users = %v, %v", users, err)
	}
	f.check(f.Water.Maintain(t.Context()))
	if users, _ := f.Water.Unready(t.Context(), f.version); len(users) != 0 {
		t.Errorf("not ready after the regular job: %v", users)
	}
}

func TestBoatsMayBeTheDefault(t *testing.T) {
	t.Parallel()
	f := begin(t, testkit.Env{"GEOPULSE_TIMELINE_BOAT_ENABLED": "true"})
	f.boats(f.user, false)
	inherits := f.User("ben")
	users, err := f.Water.Unready(t.Context(), f.version)
	if err != nil || !slices.Equal(users, []uuid.UUID{inherits.ID}) {
		t.Errorf("users = %v, %v", users, err)
	}
}

func TestPointsThatArriveGetEvidenceAtOnce(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.repair(f.version, 10, water.Result{Ready: true})
	f.user.Deliver([]testkit.Message{{Lat: 49.5, Lon: lake, Time: start, Accuracy: 5}})
	id := testkit.Value[int64](f.Backend, `SELECT id FROM gps_points`)
	if on := f.onWater(id); on == nil || !*on {
		t.Errorf("on water: %v", on)
	}
	f.wantReady(f.version, true)

	// and when they are moved
	f.user.Put(fmt.Sprintf("/gps/points/%d", id), M{"coordinates": M{"lat": 49.5, "lng": land}, "velocity": 0}).Want(200)
	if on := f.onWater(id); on == nil || *on {
		t.Errorf("on water after it was moved: %v", on)
	}
	f.wantReady(f.version, true)

	// but not for users without boats
	f.user = f.boatUser("ben", false)
	f.user.Deliver([]testkit.Message{{Lat: 49.5, Lon: lake, Time: after(60), Accuracy: 5}})
	if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM gps_point_environment`); n != 1 {
		t.Errorf("evidence of %d points", n)
	}
}

// Nobody may wait for the evidence of others.

func (f *fixture) open() (tx pgx.Tx, end func()) {
	f.t.Helper()
	tx, err := f.DB.Begin(f.t.Context())
	f.check(err)
	f.t.Cleanup(func() { tx.Rollback(f.t.Context()) })
	return tx, func() { f.t.Helper(); f.check(tx.Commit(f.t.Context())) }
}

const (
	impatient = `SET LOCAL lock_timeout = '500ms'`
	move      = `UPDATE gps_points SET coordinates = st_setsrid(st_makepoint(10.5, 49.5), 4326) WHERE id = $1`
	lockState = `SELECT FROM boat_water_evidence_state FOR UPDATE`
)

func (f *fixture) execIn(tx pg.DB, sql string, args ...any) {
	f.t.Helper()
	_, err := tx.Exec(f.t.Context(), sql, args...)
	f.check(err)
}

func TestWritersDoNotWaitForEachOtherOrForTheRepair(t *testing.T) {
	t.Parallel()
	f := begin(t)
	id := f.point(start, land)
	f.repair(f.version, 10, water.Result{Examined: 1, Ready: true})
	importing, _ := f.open()
	f.execIn(importing, insert, f.user.ID, after(60), land)
	repairing, _ := f.open()
	f.execIn(repairing, lockState)
	f.inTx(func(tx pg.DB) {
		f.execIn(tx, impatient)
		f.execIn(tx, insert, f.user.ID, after(3600), land)
		f.execIn(tx, move, id)
	})
}

func TestMovingAPointDoesNotWaitForAReader(t *testing.T) {
	t.Parallel()
	f := begin(t)
	id := f.point(start, land)
	reading, _ := f.open()
	if _, err := f.Water.Prepare(t.Context(), reading, f.user.ID, start, forever, nil); err != nil {
		t.Fatal(err)
	}
	f.inTx(func(tx pg.DB) {
		f.execIn(tx, impatient)
		f.execIn(tx, move, id)
	})
	if on := f.onWater(id); on != nil {
		t.Error("the evidence of the old place is still there")
	}
}

func TestReaderCanReadPointsItsTransactionHasMoved(t *testing.T) {
	t.Parallel()
	f := begin(t)
	id := f.point(start, land)
	f.inTx(func(tx pg.DB) { // the short transactions of the reader cannot get this lock
		f.execIn(tx, move, id)
		_, err := f.Water.Prepare(t.Context(), tx, f.user.ID, start, forever, nil)
		f.check(err)
	})
	if on := f.onWater(id); on == nil || !*on {
		t.Errorf("on water: %v", on)
	}
}

func TestRepairLeavesBusyUsersForLater(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, land)
	f.repair(f.version, 10, water.Result{Examined: 1, Ready: true})
	f.point(after(-3600), land)
	repairing, end := f.open()
	f.execIn(repairing, lockState)
	if ready, err := f.Water.RepairInBackground(t.Context(), f.user.ID, f.version); err != nil || ready {
		t.Errorf("ready = %v, %v", ready, err)
	}
	f.boats(f.user, false)
	f.check(f.Water.Forget(t.Context()))
	if f.changes(f.user) == 0 {
		t.Error("the changes were dropped during a repair")
	}
	end()
	f.boats(f.user, true)
	if ready, err := f.Water.RepairInBackground(t.Context(), f.user.ID, f.version); err != nil || !ready {
		t.Errorf("afterwards: ready = %v, %v", ready, err)
	}
}

func TestEvidenceForTheOldMapIsRepeatedForTheNewOne(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, land)
	f.repair(f.version, 10, water.Result{Examined: 1, Ready: true})
	saving, end := f.open()
	f.execIn(saving, insert, f.user.ID, after(60), land)
	f.check(f.Water.ClassifyPoints(t.Context(), saving, f.user.ID, f.version, after(60)))
	version := f.replace()
	f.repair(version, 10, water.Result{Examined: 1, Ready: true})
	end()
	f.wantReady(version, false)
	f.repair(version, 10, water.Result{Examined: 1, Ready: true})
	f.wantEvidence(version, testkit.Value[int64](f.Backend, `SELECT max(id) FROM gps_points`))
}

func TestRepairSeesWhereAPointWasMovedMeanwhile(t *testing.T) {
	t.Parallel()
	f := begin(t)
	id := f.point(start, land)
	moving, end := f.open()
	f.execIn(moving, move, id)
	done := make(chan error, 1)
	go func() {
		_, err := f.Water.RepairNext(t.Context(), f.user.ID, f.version, 10)
		done <- err
	}()
	f.WaitUntilBlocked(moving)
	end()
	f.check(<-done)
	if on := f.onWater(id); on == nil || !*on {
		t.Errorf("on water: %v", on)
	}
}
