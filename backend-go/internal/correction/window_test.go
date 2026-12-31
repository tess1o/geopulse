package correction_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// A correction changes no point, so only its period is rebuilt. The timeline must still be what a complete rebuild makes: a twin gets the same
// points and corrections and is rebuilt completely each time.

var firstDay = time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC)

const days = 14

type twins struct {
	*testkit.Backend
	t               *testing.T
	windowed, whole *testkit.User
	recording       []testkit.Message
}

func newTwins(t *testing.T, seed int64) *twins {
	b := testkit.Start(t)
	b.Geocoder.Streets()
	w := &twins{b, t, b.User("windowed"), b.User("whole"), testkit.Days(seed, firstDay, days)}
	for _, u := range []*testkit.User{w.windowed, w.whole} {
		u.NamedAreas()
		u.Deliver(w.recording)
		u.Rebuild()
	}
	w.same("recorded")
	return w
}

func (w *twins) same(step string) {
	w.t.Helper()
	contents := func(u *testkit.User) string {
		return testkit.Value[string](w.Backend, `SELECT string_agg(line, E'\n' ORDER BY line) FROM (
			SELECT concat_ws(' ', timestamp, 'stay', stay_duration, location_name, visit_name, st_astext(location), explanation) AS line FROM timeline_stays WHERE user_id = $1
			UNION ALL SELECT concat_ws(' ', timestamp, 'trip', trip_duration, movement_type, movement_type_source, distance_meters, st_astext(start_point), st_astext(end_point), explanation)
				FROM timeline_trips WHERE user_id = $1
			UNION ALL SELECT concat_ws(' ', start_time, 'gap', CASE WHEN end_time < now() - interval '1 hour' THEN end_time END, explanation) FROM timeline_data_gaps WHERE user_id = $1) l`, u.ID)
	}
	got, want := strings.Split(contents(w.windowed), "\n"), strings.Split(contents(w.whole), "\n")
	for i := range min(len(got), len(want)) {
		if got[i] != want[i] {
			w.t.Fatalf("%s:\ngot  %s\nwant %s", step, got[i], want[i])
		}
	}
	if len(got) != len(want) {
		w.t.Fatalf("%s: %d events, want %d", step, len(got), len(want))
	}
}

// change does the same for both, and brings the timelines up to date in the two ways.
func (w *twins) change(step string, request func(u *testkit.User)) {
	w.t.Helper()
	request(w.windowed)
	w.windowed.WaitForRebuild()
	request(w.whole)
	w.whole.WaitForRebuild()
	w.whole.Rebuild()
	w.same(step)
}

type span struct{ start, end time.Time }

func (w *twins) stay(after time.Time) (s span) {
	w.t.Helper()
	if err := w.DB.QueryRow(w.t.Context(), `SELECT timestamp, timestamp + stay_duration * interval '1 second' FROM timeline_stays WHERE user_id = $1 AND timestamp >= $2 AND stay_duration > 3600
		ORDER BY timestamp LIMIT 1`, w.windowed.ID, after).Scan(&s.start, &s.end); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *twins) trip(after time.Time) (s span) {
	w.t.Helper()
	if err := w.DB.QueryRow(w.t.Context(), `SELECT timestamp, timestamp + trip_duration * interval '1 second' FROM timeline_trips WHERE user_id = $1 AND timestamp >= $2 AND trip_duration > 300
		ORDER BY timestamp LIMIT 1`, w.windowed.ID, after).Scan(&s.start, &s.end); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (s span) edit(op string, payload M) M {
	return M{"op": op, "anchorStart": s.start, "anchorEnd": s.end, "payload": payload}
}

// far are the IDs of the stays more than three days before and after the changed day.
func (w *twins) far() string {
	return testkit.Value[string](w.Backend, `SELECT string_agg(id::text, ' ' ORDER BY id) FROM timeline_stays WHERE user_id = $1 AND (timestamp < $2::timestamptz - interval '3 days' OR timestamp > $2::timestamptz + interval '4 days')`,
		w.windowed.ID, changedDay)
}

var changedDay = firstDay.AddDate(0, 0, 6)

func TestCorrectionRebuildsOnlyItsPeriod(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]func(stay, trip span) M{
		"label": func(stay, _ span) M { return stay.edit("SET_LABEL", M{"visitName": "Label"}) },
		"type":  func(_, trip span) M { return trip.edit("SET_TRIP_TYPE", M{"movementType": "TRAIN"}) },
		"resize": func(stay, _ span) M {
			return stay.edit("RESIZE", M{"start": stay.start.Add(10 * time.Minute), "end": stay.end.Add(-5 * time.Minute)})
		},
		"extend": func(_, trip span) M { return trip.edit("CLEAR", M{"resolution": "EXTEND_PREVIOUS"}) },
		"gap":    func(_, trip span) M { return trip.edit("CLEAR", M{"resolution": "GAP"}) },
		"merge":  func(_, trip span) M { return trip.edit("MERGE", M{"direction": "NEXT"}) },
		"stop": func(_, trip span) M {
			third := trip.end.Sub(trip.start) / 3
			return span{trip.start.Add(third).Truncate(time.Second), trip.end.Add(-third).Truncate(time.Second)}.edit("PLACE_STAY",
				M{"latitude": testkit.Park.Lat, "longitude": testkit.Park.Lon, "locationName": "Stop", "locationNameCustom": true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newTwins(t, 31)
			far := w.far()
			stay := w.stay(changedDay.Add(6 * time.Hour))
			request := body(stay, w.trip(stay.end))
			groups := map[*testkit.User]string{}
			w.change("saved", func(u *testkit.User) { groups[u] = testkit.JSON[saved](u.Post(path, request).Want(200)).GroupID })
			if w.far() != far {
				t.Error("stays far away have new rows")
			}
			w.change("undone", func(u *testkit.User) { u.Post(path+"/"+groups[u]+"/undo", nil).Want(200) })
			w.change("restored", func(u *testkit.User) { u.Post(path+"/"+groups[u]+"/restore", nil).Want(200) })
			if w.far() != far {
				t.Error("stays far away have new rows after undoing and restoring")
			}
		})
	}
}

func TestCorrectionsTogetherWithOtherChanges(t *testing.T) {
	t.Parallel()
	label := func(s span, name string) M { return s.edit("SET_LABEL", M{"visitName": name}) }
	t.Run("a point after the period", func(t *testing.T) {
		t.Parallel()
		w := newTwins(t, 32)
		last := w.recording[len(w.recording)-1]
		last.Time = last.Time.Add(5 * time.Minute)
		stay := w.stay(changedDay.Add(6 * time.Hour))
		w.change("", func(u *testkit.User) {
			u.Deliver([]testkit.Message{last})
			u.Post(path, label(stay, "Label")).Want(200)
			// The first run does the period, the second one the point
			w.Eventually("the timeline is rebuilt", func() bool {
				return u.Get("/timeline/jobs/current").Status == 204 && (u.PendingRebuild() == nil || u.Update())
			})
		})
	})
	t.Run("a point in the period", func(t *testing.T) {
		t.Parallel()
		w := newTwins(t, 33)
		stay := w.stay(changedDay.Add(6 * time.Hour))
		middle := stay.start.Add(stay.end.Sub(stay.start) / 2)
		i := slices.IndexFunc(w.recording, func(m testkit.Message) bool { return m.Time.After(middle) })
		late := w.recording[i-1]
		late.Time, late.Accuracy, late.Speed = middle.Add(time.Second).Truncate(time.Second), 5, 0
		w.change("", func(u *testkit.User) {
			u.Deliver([]testkit.Message{late})
			u.Post(path, label(stay, "Label")).Want(200)
		})
	})
	t.Run("the latest stay", func(t *testing.T) {
		t.Parallel()
		w := newTwins(t, 34)
		var last span
		if err := w.DB.QueryRow(t.Context(), `SELECT timestamp, timestamp + stay_duration * interval '1 second' FROM timeline_stays WHERE user_id = $1 ORDER BY timestamp DESC LIMIT 1`,
			w.windowed.ID).Scan(&last.start, &last.end); err != nil {
			t.Fatal(err)
		}
		w.change("", func(u *testkit.User) { u.Post(path, label(last, "Latest")).Want(200) })
	})
	t.Run("two corrections far apart", func(t *testing.T) {
		t.Parallel()
		w := newTwins(t, 35)
		early, late := w.stay(changedDay.AddDate(0, 0, -4)), w.stay(changedDay.AddDate(0, 0, 4))
		w.change("", func(u *testkit.User) {
			release := w.Geocoder.Hold() // nothing is rebuilt between the two, if an address is needed
			u.Post(path, label(early, "Early")).Want(200)
			release()
			w.Eventually("the second is saved", func() bool { return u.Post(path, label(late, "Late")).Status == 200 })
		})
	})
}

// A review of an old event must not read all points since then, although a phone that records all the time makes a rebuild pending.
func TestPreviewWhileThePhoneIsRecording(t *testing.T) {
	t.Parallel()
	w := newTwins(t, 21)
	u := w.windowed
	stay := w.stay(firstDay.AddDate(0, 0, 2))
	last := w.recording[len(w.recording)-1]
	live := func() {
		last.Time = last.Time.Add(2 * time.Minute)
		u.Deliver([]testkit.Message{last})
	}
	live()
	body := stay.edit("SET_LABEL", M{"visitName": "Reviewed"})
	w.Exec(`ALTER TABLE gps_points RENAME COLUMN velocity TO hidden`) // reading the points would fail
	p := testkit.JSON[preview](u.Post(path+"/preview", body).Want(200))
	w.Exec(`ALTER TABLE gps_points RENAME COLUMN hidden TO velocity`)
	if !slices.ContainsFunc(p.Events, func(e struct {
		Type, Label string
		Start, End  time.Time
	}) bool {
		return e.Label == "Reviewed"
	}) {
		t.Errorf("preview = %+v", p)
	}
	live() // and a point after the period does not make the preview old
	body["previewToken"] = p.Token
	u.Post(path, body).Want(200)
	w.Eventually("the correction is in the timeline", func() bool { return u.Get("/timeline/jobs/current").Status == 204 })
	u.Update() // the regular job does the new points
	if n := testkit.Value[int](w.Backend, `SELECT count(*) FROM timeline_stays WHERE visit_name = 'Reviewed'`); n != 1 {
		t.Errorf("%d stays have the label", n)
	}
}

// onlyNear makes the backend fail when it reads points more than a day and a half away from a period.
func (w *twins) onlyNear(s span) (end func()) {
	columns := testkit.Value[string](w.Backend, `SELECT string_agg(quote_ident(column_name), ', ') FROM information_schema.columns WHERE table_name = 'gps_points' AND column_name <> 'velocity'`)
	w.Exec(`CREATE FUNCTION too_far(at timestamptz) RETURNS float8 LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN RAISE EXCEPTION 'the point at % was read', at; END $$`)
	w.Exec(`ALTER TABLE gps_points RENAME TO all_points`)
	const day = 36 * time.Hour
	w.Exec(`CREATE VIEW gps_points AS SELECT ` + columns + `, CASE WHEN timestamp BETWEEN '` + s.start.Add(-day).Format(time.RFC3339) + `' AND '` + s.end.Add(day).Format(time.RFC3339) + `' THEN velocity ELSE too_far(timestamp) END AS velocity FROM all_points`)
	return func() {
		w.Exec(`DROP VIEW gps_points`)
		w.Exec(`ALTER TABLE all_points RENAME TO gps_points`)
	}
}

// Points in the period have changed, so it must be detected again, but not two weeks.
func TestAPeriodIsReadAndNotTheWholeRecording(t *testing.T) {
	t.Parallel()
	w := newTwins(t, 22)
	u := w.windowed
	stay := w.stay(changedDay.Add(6 * time.Hour))
	middle := stay.start.Add(stay.end.Sub(stay.start) / 2)
	i := slices.IndexFunc(w.recording, func(m testkit.Message) bool { return m.Time.After(middle) })
	late := w.recording[i-1]
	late.Time, late.Accuracy, late.Speed = middle.Add(time.Second).Truncate(time.Second), 5, 0
	body := stay.edit("SET_LABEL", M{"visitName": "Reviewed"})

	end := w.onlyNear(stay)
	u.Post(path, body).Want(200) // only a correction
	u.WaitForRebuild()
	end()
	if n := testkit.Value[int](w.Backend, `SELECT count(*)::int FROM timeline_stays WHERE visit_name = 'Reviewed'`); n != 1 {
		t.Errorf("%d stays have the label", n)
	}

	u.Deliver([]testkit.Message{late})
	w.Exec(`DROP FUNCTION too_far`)
	end = w.onlyNear(stay)
	body["payload"] = M{"visitName": "Reviewed again"}
	p := u.Post(path+"/preview", body).Want(200)
	end()
	if !strings.Contains(string(p.Body), "Reviewed again") {
		t.Errorf("got %s", p.Body)
	}
}

// A review is old when somebody has corrected the period meanwhile.
func TestAPreviewIsOldAfterAnotherCorrection(t *testing.T) {
	t.Parallel()
	w := newTwins(t, 24)
	stay := w.stay(firstDay.AddDate(0, 0, 2))
	body := stay.edit("SET_LABEL", M{"visitName": "First"})
	token := testkit.JSON[preview](w.windowed.Post(path+"/preview", body).Want(200)).Token
	w.windowed.Post(path, stay.edit("SET_LABEL", M{"visitName": "Meanwhile"})).Want(200)
	w.windowed.WaitForRebuild()
	body["previewToken"] = token
	w.windowed.Post(path, body).WantProblem(409, "TIMELINE_PREVIEW_STALE")
}

// While the regular job works on a timeline, nothing else begins with it: what arrives meanwhile is left to the next run.
func TestARebuildWhileAnotherIsRunning(t *testing.T) {
	t.Parallel()
	f := commute(t)
	label := edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Meeting"})
	if err := f.Timelines.Change(t.Context(), f.u.ID, func(*generation.Session) error {
		if status := f.u.Post(path, label).Status; status != 409 {
			t.Errorf("a correction meanwhile: %d", status)
		}
		f.u.Deliver(new(testkit.Track).Stay(home, clock("05:00"), clock("05:55")).Messages())
		if _, err := f.Timelines.Update(t.Context(), f.u.ID); err != generation.ErrBusy {
			t.Errorf("another run: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.save(label)
	f.u.WaitForRebuild()
	f.check(strings.Replace(strings.Replace(day, "Office", "Office (Meeting)", 1), "06:00", "05:00", 1))
}

// A rebuild that had to wait for another one must see what that has left.
func TestRebuildsOfTheSameUserAtTheSameTime(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.u.Deliver(new(testkit.Track).Stay(home, clock("05:00"), clock("05:55")).Messages()) // the stay before the period begins earlier now
	done := make(chan error, 8)
	for range cap(done) {
		go func() { _, err := f.Timelines.Update(t.Context(), f.u.ID); done <- err }()
	}
	f.Eventually("the correction is saved", func() bool {
		return f.u.Post(path, edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Meeting"})).Status == 200 // 409 while one of the others is running
	})
	for range cap(done) {
		if err := <-done; err != nil && err != generation.ErrBusy {
			t.Error(err)
		}
	}
	f.u.WaitForRebuild()
	f.check(strings.Replace(strings.Replace(day, "Office", "Office (Meeting)", 1), "06:00", "05:00", 1))
}

func TestUndoRunsInTheBackground(t *testing.T) {
	t.Parallel()
	f := commute(t)
	split := f.save(fill(stayed("08:16", "08:20", "Bakery")))
	if err := generation.Request(t.Context(), f.DB, f.u.ID, time.Unix(0, 0)); err != nil { // everything is to be rebuilt as well
		t.Fatal(err)
	}
	a := testkit.JSON[answer](f.u.Post(path+"/"+split.GroupID.String()+"/undo", nil).Want(200))
	if a.TimelineJobID == nil || a.TimelineJobQueued {
		t.Errorf("answer = %+v", a)
	}
	f.u.WaitForRebuild()
	f.check(day)
}
