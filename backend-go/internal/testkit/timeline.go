package testkit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Place is a coordinate.
type Place struct{ Lat, Lon float64 }

// Track is a recording to be made of stays and drives.
type Track struct {
	points []trackPoint
}

type trackPoint struct {
	Place
	at    time.Time
	speed float64
}

// Stay records a point every five minutes at a place.
func (t *Track) Stay(at Place, from, to time.Time) *Track { return t.StayEvery(5*minute, at, from, to) }

// StayEvery is like Stay with points at another interval.
func (t *Track) StayEvery(interval time.Duration, at Place, from, to time.Time) *Track {
	for time := from; !time.After(to); time = time.Add(interval) {
		t.points = append(t.points, trackPoint{at, time, 0})
	}
	return t
}

// Drive records a point every minute on the straight line between two places.
func (t *Track) Drive(from, to Place, start, end time.Time) *Track {
	for time := start; !time.After(end); time = time.Add(minute) {
		done := float64(time.Sub(start)) / float64(end.Sub(start))
		t.points = append(t.points, trackPoint{Place{from.Lat + (to.Lat-from.Lat)*done, from.Lon + (to.Lon-from.Lon)*done}, time, 45})
	}
	return t
}

const minute = time.Minute

// Record saves the points of a track, as if a phone had sent them.
func (u *User) Record(t *Track) {
	u.b.t.Helper()
	err := pg.InTx(u.b.t.Context(), u.b.DB, func(tx pg.DB) error {
		// All in one statement: waiting for the answer to each point takes longer than most tests
		var lons, lats, speeds []float64
		var times []time.Time
		for _, p := range t.points {
			lons, lats, speeds, times = append(lons, p.Lon), append(lats, p.Lat), append(speeds, p.speed), append(times, p.at)
		}
		if _, err := tx.Exec(u.b.t.Context(), `
			INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, battery, velocity, altitude, source_type, created_at)
			SELECT $1, 'track', st_setsrid(st_makepoint(lon, lat), 4326), at, 10, 80, speed, 280, 'OWNTRACKS', now()
			FROM unnest($2::float8[], $3::float8[], $4::timestamptz[], $5::float8[]) WITH ORDINALITY p(lon, lat, at, speed, n) ORDER BY n`,
			u.ID, lons, lats, times, speeds); err != nil {
			return err
		}
		return generation.Request(u.b.t.Context(), tx, u.ID, t.points[0].at)
	})
	if err != nil {
		u.b.t.Fatal(err)
	}
}

// Rebuild makes the whole timeline again.
func (u *User) Rebuild() {
	u.b.t.Helper()
	u.unlessBusy(func() error {
		_, err := u.b.Timelines.RebuildAll(u.b.t.Context(), u.ID)
		return err
	})
}

// unlessBusy tries again while a job in the background, such as the one that a new favorite starts, works on the timeline.
func (u *User) unlessBusy(work func() error) {
	u.b.t.Helper()
	u.b.Eventually("nobody else works on the timeline", func() bool {
		err := work()
		if err != nil && !errors.Is(err, generation.ErrBusy) {
			u.b.t.Fatal(err)
		}
		return err == nil
	})
}

// Update does what the regular job does for this user. It returns whether something was rebuilt.
func (u *User) Update() bool {
	u.b.t.Helper()
	var updated bool
	u.unlessBusy(func() error {
		result, err := u.b.Timelines.Update(u.b.t.Context(), u.ID)
		updated = result != nil
		return err
	})
	return updated
}

// WaitForRebuild waits until all timeline jobs of the user have ended, and nothing is left to do.
func (u *User) WaitForRebuild() {
	u.b.t.Helper()
	u.b.Eventually("the timeline is rebuilt", func() bool {
		return u.Get("/timeline/jobs/current").Status == 204 && u.PendingRebuild() == nil
	})
}

// PendingRebuild returns from when on the timeline is still to be rebuilt, or nil.
func (u *User) PendingRebuild() *time.Time {
	u.b.t.Helper()
	return Value[*time.Time](u.b, `SELECT min(rebuild_from) FROM timeline_rebuild_requests WHERE user_id = $1`, u.ID)
}

// Stay is a stay in the timeline.
type Stay struct {
	ID         int64
	Start      time.Time
	Duration   time.Duration
	Name       string
	FavoriteID *int64
}

// Stays returns the user's stays, the oldest first.
func (u *User) Stays() []Stay {
	u.b.t.Helper()
	stays, err := pg.List[Stay](u.b.t.Context(), u.b.DB, `SELECT id, timestamp AS start, stay_duration * 1000000000 AS duration,
		location_name AS name, favorite_id FROM timeline_stays WHERE user_id = @user ORDER BY timestamp`, pg.Args{"user": u.ID})
	if err != nil {
		u.b.t.Fatal(err)
	}
	return stays
}

// StayAt returns the stay that begins at a time.
func (u *User) StayAt(start time.Time) Stay {
	u.b.t.Helper()
	stays := u.Stays()
	i := slices.IndexFunc(stays, func(s Stay) bool { return s.Start.Equal(start) })
	if i < 0 {
		u.b.t.Fatalf("no stay begins at %v: %v", start, stays)
	}
	return stays[i]
}

// Timeline describes all events, one per line. The end of a data gap that goes on is left out, because it is now.
func (u *User) Timeline() string {
	u.b.t.Helper()
	return Value[string](u.b, `
		SELECT coalesce(string_agg(line, E'\n' ORDER BY start, line), '') FROM (
			SELECT timestamp AS start, concat_ws(' ', 'STAY', timestamp, stay_duration, location_name, visit_name, favorite_id, st_astext(location),
				explanation) AS line FROM timeline_stays WHERE user_id = $1
			UNION ALL
			SELECT timestamp, concat_ws(' ', 'TRIP', timestamp, trip_duration, movement_type, distance_meters, st_astext(start_point),
				st_astext(end_point), explanation) FROM timeline_trips WHERE user_id = $1
			UNION ALL
			SELECT start_time, concat_ws(' ', 'GAP', start_time, CASE WHEN end_time < now() - interval '1 hour' THEN end_time END, explanation)
			FROM timeline_data_gaps WHERE user_id = $1) events`, u.ID)
}

// WantAsRebuilt checks that nothing is pending and that the timeline is the same as a rebuild of everything makes.
func (u *User) WantAsRebuilt() {
	u.b.t.Helper()
	if from := u.PendingRebuild(); from != nil {
		u.b.t.Errorf("a rebuild from %v is pending", from)
	}
	before := u.Timeline()
	u.Rebuild()
	if after := u.Timeline(); before != after {
		u.b.t.Errorf("the timeline differs from a full rebuild\n%s", difference(before, after))
	}
}

func difference(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	var out strings.Builder
	for _, line := range a {
		if !slices.Contains(b, line) {
			fmt.Fprintf(&out, "- %s\n", line)
		}
	}
	for _, line := range b {
		if !slices.Contains(a, line) {
			fmt.Fprintf(&out, "+ %s\n", line)
		}
	}
	return out.String()
}

// Draw writes the timeline as "stay 08:00-09:00 Home (label), trip 09:00-09:20 CAR!, gap 09:20-12:00", where the mark is for a type the user has
// chosen. The data gap that goes on is left out.
func (u *User) Draw() string {
	u.b.t.Helper()
	return Value[string](u.b, `
		SELECT coalesce(string_agg(concat(kind, ' ', to_char(start AT TIME ZONE 'UTC', format), '-', to_char(stop AT TIME ZONE 'UTC', format), what), ', ' ORDER BY start, stop), '') FROM (
			SELECT *, CASE WHEN extract(second FROM start) + extract(second FROM stop) = 0 THEN 'HH24:MI' ELSE 'HH24:MI:SS' END AS format FROM (
				SELECT 'stay' AS kind, timestamp AS start, timestamp + stay_duration * interval '1 second' AS stop, concat(' ' || location_name, ' (' || visit_name || ')') AS what
				FROM timeline_stays WHERE user_id = $1
				UNION ALL
				SELECT 'trip', timestamp, timestamp + trip_duration * interval '1 second', concat(' ', movement_type, CASE WHEN movement_type_source = 'MANUAL' THEN '!' END)
				FROM timeline_trips WHERE user_id = $1
				UNION ALL
				SELECT 'gap', start_time, end_time, '' FROM timeline_data_gaps WHERE user_id = $1 AND end_time < now() - interval '1 hour') e) f`, u.ID)
}
