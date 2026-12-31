package correction_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

const path = "/timeline/corrections"

var pharmacy = testkit.Place{Lat: 49.8366, Lon: 24.064}

// clock is a time on the day of the tests.
func clock(text string) time.Time { return at("2026-09-15T" + text + ":00Z") }

type (
	correction struct {
		ID, Seq           int64
		GroupID           uuid.UUID
		Op, Status        string
		Applied           bool
		Effects           []struct{ Type string }
		BeforeValues      *struct{ PrerequisiteSequences []int64 }
		ReplacedByGroupID *uuid.UUID
		AffectedFrom      time.Time
	}
	answer struct {
		GroupID           uuid.UUID
		Edits             []correction
		TimelineJobID     *uuid.UUID
		TimelineJobQueued bool
	}
	preview struct {
		Events []struct {
			Type, Label string
			Start, End  time.Time
		}
		Warnings []struct{ Code, Severity string }
		Token    string
	}
)

func (p *preview) warns(code string) bool {
	return slices.ContainsFunc(p.Warnings, func(w struct{ Code, Severity string }) bool { return w.Code == code })
}

func (p *preview) types() (types []string) {
	for _, e := range p.Events {
		types = append(types, e.Type)
	}
	return types
}

type fixture struct {
	*testkit.Backend
	t *testing.T
	u *testkit.User
}

// commute is a user who goes from home to the office with two short stops, and back at noon. The first way there is one trip, because the stops are too
// short.
func commute(t *testing.T) *fixture {
	f := empty(t)
	f.recordCommute()
	return f
}

func (f *fixture) recordCommute() {
	f.u.Record(new(testkit.Track).
		StayEvery(2*time.Minute, home, clock("06:00"), clock("08:00")).
		Drive(home, bakery, clock("08:01"), clock("08:15")).
		StayEvery(time.Minute, bakery, clock("08:16"), clock("08:20")).
		Drive(bakery, pharmacy, clock("08:21"), clock("08:26")).
		StayEvery(time.Minute, pharmacy, clock("08:27"), clock("08:31")).
		Drive(pharmacy, office, clock("08:32"), clock("08:45")).
		StayEvery(2*time.Minute, office, clock("08:46"), clock("12:00")).
		Drive(office, home, clock("12:01"), clock("12:45")).
		StayEvery(2*time.Minute, home, clock("12:46"), clock("18:00")))
	f.u.Rebuild()
}

// day is the timeline of the commute.
const day = "stay 06:00-08:01 Home, trip 08:02-08:46 CAR, stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home"

func empty(t *testing.T) *fixture {
	b := testkit.Start(t)
	f := &fixture{b, t, b.User("anna")}
	for name, p := range map[string]testkit.Place{"Home": home, "Office": office} {
		b.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, $2, 'POINT', st_setsrid(st_makepoint($3, $4), 4326))`, f.u.ID, name, p.Lon, p.Lat)
	}
	return f
}

func (f *fixture) want(timeline string) {
	f.t.Helper()
	if got := f.u.Draw(); got != timeline {
		f.t.Fatalf("timeline\ngot  %s\nwant %s", got, timeline)
	}
}

// check compares the timeline as it is with one, and with a complete rebuild.
func (f *fixture) check(timeline string) {
	f.t.Helper()
	f.want(timeline)
	f.u.WantAsRebuilt()
}

func (f *fixture) send(path string, body M) answer {
	f.t.Helper()
	a := testkit.JSON[answer](f.u.Post(path, body).Want(200))
	f.u.WaitForRebuild()
	return a
}

func (f *fixture) save(body M) answer { f.t.Helper(); return f.send(path, body) }

func (f *fixture) undo(a answer) {
	f.t.Helper()
	f.send(fmt.Sprintf("%s/%s/undo", path, a.GroupID), nil)
}
func (f *fixture) undoWithLater(a answer) {
	f.t.Helper()
	f.send(fmt.Sprintf("%s/%s/undo?cascade=true", path, a.GroupID), nil)
}
func (f *fixture) restore(a answer) {
	f.t.Helper()
	f.send(fmt.Sprintf("%s/%s/restore", path, a.GroupID), nil)
}

func (f *fixture) preview(body M) preview {
	f.t.Helper()
	return testkit.JSON[preview](f.u.Post(path+"/preview", body).Want(200))
}

// refused wants an error, and that nothing is saved.
func (f *fixture) refused(body M, status int, code string) M {
	f.t.Helper()
	before := len(f.all())
	p := f.u.Post(path, body).WantProblem(status, code)
	if n := len(f.all()); n != before {
		f.t.Fatalf("%d corrections were saved", n-before)
	}
	parameters, _ := p["parameters"].(M)
	return parameters
}

func (f *fixture) all() []correction {
	f.t.Helper()
	return testkit.JSON[[]correction](f.u.Get(path).Want(200))
}

// of returns the first correction of an answer as it is now.
func (f *fixture) of(a answer) correction {
	f.t.Helper()
	all := f.all()
	i := slices.IndexFunc(all, func(c correction) bool { return c.GroupID == a.GroupID })
	if i < 0 {
		f.t.Fatal("the correction is gone")
	}
	return all[i]
}

func (f *fixture) wantStatus(a answer, status string, applied bool) {
	f.t.Helper()
	if c := f.of(a); c.Status != status || c.Applied != applied {
		f.t.Fatalf("%s is %s, applied %v; want %s, %v", c.Op, c.Status, c.Applied, status, applied)
	}
}

func edit(op, start, end string, payload M) M {
	return M{"op": op, "anchorStart": clock(start), "anchorEnd": clock(end), "payload": payload}
}

func fill(activities ...M) M { return M{"activities": activities} }

func stayed(from, to, name string) M {
	return M{"segmentType": "STAY", "startTime": clock(from), "endTime": clock(to), "latitude": bakery.Lat, "longitude": bakery.Lon, "locationName": name}
}

func walked(from, to string) M {
	return M{"segmentType": "TRIP", "startTime": clock(from), "endTime": clock(to), "movementType": "WALK",
		"startPlace": M{"latitude": 49.82, "longitude": 24.01, "locationName": "Start"}, "endPlace": M{"latitude": 49.83, "longitude": 24.03, "locationName": "End"},
		"waypoints": []M{{"latitude": 49.825, "longitude": 24.025}}}
}

// Each kind of correction does what it says and what its preview showed, also after a complete rebuild. Undoing it brings the old timeline back, and
// restoring it the new one.
func TestEveryCorrectionCanBeUndoneAndRestored(t *testing.T) {
	t.Parallel()
	const (
		morning = "stay 06:00-08:01 Home, trip 08:02-08:46 CAR, "
		evening = ", trip 12:02-12:46 CAR, stay 12:46-18:00 Home"
	)
	route := []M{{"latitude": home.Lat, "longitude": home.Lon}, {"latitude": 49.9, "longitude": 24.2}, {"latitude": office.Lat, "longitude": office.Lon}}
	cabin := M{"locationName": "Cabin", "locationNameCustom": true, "latitude": bakery.Lat, "longitude": bakery.Lon}
	for name, c := range map[string]struct {
		body M
		want string
	}{
		"type":                  {edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}), strings.Replace(day, "08:46 CAR", "08:46 TRAIN!", 1)},
		"place":                 {edit("SET_PLACE", "08:46", "12:01", cabin), strings.Replace(day, "Office", "Cabin", 1)},
		"label":                 {edit("SET_LABEL", "08:46", "12:01", M{"visitName": " Planning day "}), strings.Replace(day, "Office", "Office (Planning day)", 1)},
		"route":                 {edit("SET_ROUTE", "08:02", "08:46", M{"waypoints": route}), day},
		"stop":                  {edit("PLACE_STAY", "08:16", "08:20", cabin), "stay 06:00-08:01 Home, trip 08:02-08:16 CAR, stay 08:16-08:20 Cabin, trip 08:20-08:46 CAR, stay 08:46-12:01 Office" + evening},
		"stay during a stay":    {edit("PLACE_STAY", "09:00", "10:00", cabin), morning + "stay 08:46-09:00 Office, stay 09:00-10:00 Cabin, stay 10:00-12:01 Office" + evening},
		"trip during a stay":    {fill(walked("09:00", "09:20")), morning + "stay 08:46-09:00 Office, trip 09:00-09:20 WALK!, stay 09:20-12:01 Office" + evening},
		"shorter":               {edit("RESIZE", "08:46", "12:01", M{"start": clock("08:50"), "end": clock("12:01")}), "stay 06:00-08:01 Home, trip 08:02-08:50 CAR, stay 08:50-12:01 Office, trip 12:01-12:46 CAR, stay 12:46-18:00 Home"},
		"longer":                {edit("RESIZE", "08:46", "12:01", M{"start": clock("08:30"), "end": clock("12:20")}), "stay 06:00-08:01 Home, trip 08:02-08:30 CAR, stay 08:30-12:20 Office, trip 12:20-12:46 CAR, stay 12:46-18:00 Home"},
		"merge with next":       {edit("MERGE", "08:02", "08:46", M{"direction": "NEXT"}), "stay 06:00-08:01 Home, trip 08:02-12:46 CAR, stay 12:46-18:00 Home"},
		"merge with previous":   {edit("MERGE", "12:02", "12:46", M{"direction": "PREVIOUS"}), "stay 06:00-08:01 Home, trip 08:02-12:46 CAR, stay 12:46-18:00 Home"},
		"remove":                {edit("CLEAR", "08:46", "12:01", M{"resolution": "GAP"}), morning + "gap 08:46-12:01" + evening},
		"remove, longer before": {edit("CLEAR", "08:46", "12:01", M{"resolution": "EXTEND_PREVIOUS"}), "stay 06:00-08:01 Home, trip 08:02-12:01 CAR" + evening},
		"remove, longer after":  {edit("CLEAR", "08:46", "12:01", M{"resolution": "EXTEND_NEXT"}), "stay 06:00-08:01 Home, trip 08:02-08:46 CAR, trip 08:46-12:46 CAR, stay 12:46-18:00 Home"},
		"remove, one trip":      {edit("CLEAR", "08:46", "12:01", M{"resolution": "MERGE"}), "stay 06:00-08:01 Home, trip 08:02-12:46 CAR, stay 12:46-18:00 Home"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			f.want(day)
			before := f.u.Timeline()
			p := f.preview(c.body)
			if len(p.Events) == 0 || len(f.all()) != 0 {
				t.Fatalf("preview = %+v", p)
			}
			c.body["previewToken"] = p.Token
			a := f.save(c.body)
			f.check(c.want)
			after := f.u.Timeline()
			for _, e := range p.Events { // what was shown is there
				if text := fmt.Sprintf("%s-%s", e.Start.UTC().Format("15:04"), e.End.UTC().Format("15:04")); e.Type != "DATA_GAP" && !strings.Contains(c.want, text) {
					t.Errorf("the preview shows %s %s %s", e.Type, text, e.Label)
				}
			}
			f.wantStatus(a, "IN_EFFECT", true)
			if after == before {
				t.Error("nothing has changed")
			}
			if name == "route" {
				if n := testkit.Value[int](f.Backend, `SELECT jsonb_array_length(manual_route) FROM timeline_trips WHERE timestamp = $1 AND distance_meters > 25000`, clock("08:02")); n != 3 {
					t.Errorf("the route has %d points", n)
				}
			}

			f.undo(a)
			f.wantStatus(a, "UNDONE", false)
			if got := f.u.Timeline(); got != before {
				t.Fatalf("after undoing\n%s\nwant\n%s", got, before)
			}
			f.u.WantAsRebuilt()
			f.restore(a)
			f.wantStatus(a, "IN_EFFECT", true)
			if got := f.u.Timeline(); got != after {
				t.Fatalf("after restoring\n%s\nwant\n%s", got, after)
			}
			// New points later do not take it away
			f.u.Replay(testkit.Uploads(new(testkit.Track).Drive(home, office, clock("18:01"), clock("18:30")).Stay(office, clock("18:31"), clock("20:00")).Messages(), 20*time.Minute))
			f.wantStatus(a, "IN_EFFECT", true)
			if got := f.u.Draw(); !strings.HasPrefix(got, strings.TrimSuffix(c.want, "18:00 Home")) || !strings.Contains(got, "stay 18:31-19:56 Office") {
				t.Errorf("after more points: %s", got)
			}
			f.u.WantAsRebuilt()
		})
	}
}

func TestActivitiesWithoutAnyPoints(t *testing.T) {
	t.Parallel()
	f := empty(t)
	p := f.preview(M{"activities": []M{stayed("14:24", "14:27", "Shop")}, "contextStart": clock("14:00"), "contextEnd": clock("15:00")})
	if !slices.Equal(p.types(), []string{"DATA_GAP", "STAY", "DATA_GAP"}) {
		t.Errorf("preview = %+v", p)
	}
	a := f.save(fill(stayed("14:24", "14:27", "Shop"), walked("14:30", "15:00")))
	if len(a.Edits) != 2 || a.Edits[0].GroupID != a.GroupID || a.Edits[1].GroupID != a.GroupID {
		t.Errorf("answer = %+v", a)
	}
	const want = "stay 14:24-14:27 Shop, gap 14:27-14:30, trip 14:30-15:00 WALK!"
	f.check(want)
	f.undo(a)
	f.check("")
	f.restore(a)
	f.check(want)

	ben := f.User("ben")
	ben.Post(fmt.Sprintf("%s/%s/undo", path, a.GroupID), nil).WantProblem(404, "TIMELINE_EDIT_NOT_FOUND")
	ben.Post(path+"/x/undo", nil).WantProblem(404, "NOT_FOUND")
	f.Anonymous().Get(path).Want(401)
}

func TestActivitiesMustNotOverlap(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.refused(fill(stayed("14:24", "14:27", "A"), stayed("14:25", "14:28", "B")), 400, "INVALID_TIMELINE_REQUEST")
	f.refused(fill(), 400, "INVALID_TIMELINE_REQUEST")
	first := f.save(fill(stayed("14:24", "14:27", "A")))
	if p := f.refused(fill(stayed("14:24", "14:27", "B")), 409, "TIMELINE_EDIT_CONFLICT"); p["replacesGroupId"] != first.GroupID.String() {
		t.Errorf("parameters = %v", p)
	}
}

func TestActivityAfterTheLastPointEndsTheGapThatGoesOn(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.u.Record(new(testkit.Track).Stay(home, clock("10:00"), clock("11:00")))
	f.u.Rebuild()
	f.save(fill(stayed("14:24", "14:27", "Shop"), walked("14:30", "15:00")))
	f.check("stay 10:00-11:00 Home, gap 11:00-14:24, stay 14:24-14:27 Shop, gap 14:27-14:30, trip 14:30-15:00 WALK!")
	if from := testkit.Value[time.Time](f.Backend, `SELECT max(start_time) FROM timeline_data_gaps`); !from.Equal(clock("15:00")) {
		t.Errorf("the gap goes on from %v", from)
	}
	// The regular job only makes that gap longer
	ids := func() string {
		return testkit.Value[string](f.Backend, `SELECT string_agg(id::text, ' ' ORDER BY id) FROM timeline_stays`)
	}
	before := ids()
	if f.u.Update() || f.u.Update() || ids() != before {
		t.Error("the timeline was rebuilt without a reason")
	}
}

func TestFillsInEachOther(t *testing.T) {
	t.Parallel()
	f := commute(t)
	outer := f.save(fill(stayed("09:00", "10:00", "Outer")))
	p := f.preview(fill(stayed("09:20", "09:30", "Inner")))
	if !p.warns("CARVES_CORRECTION") {
		t.Errorf("warnings = %+v", p.Warnings)
	}
	inner := f.save(fill(stayed("09:20", "09:30", "Inner")))
	const both = "stay 09:00-09:20 Outer, stay 09:20-09:30 Inner, stay 09:30-10:00 Outer"
	if got := f.u.Draw(); !strings.Contains(got, both) {
		t.Fatalf("timeline = %s", got)
	}
	if c := f.of(outer); len(c.Effects) != 4 || !c.Applied { // its two parts, and those of the stay at the office
		t.Errorf("the outer one has the effects %+v", c.Effects)
	}
	timeline := f.u.Timeline()
	f.undo(outer) // the inner one needs it not
	if got := f.u.Draw(); !strings.Contains(got, "stay 08:46-09:20 Office, stay 09:20-09:30 Inner, stay 09:30-12:01 Office") {
		t.Errorf("without the outer one: %s", got)
	}
	f.restore(outer)
	if f.u.Timeline() != timeline {
		t.Errorf("after restoring: %s", f.u.Draw())
	}
	f.wantStatus(inner, "IN_EFFECT", true)

	// The table of effects is only for showing
	f.Exec(`DELETE FROM timeline_correction_effects`)
	f.u.Rebuild()
	if f.u.Timeline() != timeline || !f.of(outer).Applied || !f.of(inner).Applied {
		t.Error("the timeline depends on the effects")
	}
}

func TestFillThatCutsAnother(t *testing.T) {
	t.Parallel()
	f := commute(t)
	first := f.save(fill(walked("09:00", "10:00")))
	for _, body := range []M{fill(stayed("09:50", "10:30", "Cut")), edit("PLACE_STAY", "09:50", "10:30", M{"locationName": "Cut", "locationNameCustom": true, "latitude": 49.8, "longitude": 24.1})} {
		if p := f.preview(body); !p.warns("PARTIAL_OVERLAP") {
			t.Errorf("warnings = %+v", p.Warnings)
		}
		if p := f.refused(body, 409, "TIMELINE_EDIT_CONFLICT"); p["conflictingGroupId"] != first.GroupID.String() {
			t.Errorf("parameters = %v", p)
		}
		body["replacesGroupId"] = first.GroupID
		body["previewToken"] = f.preview(body).Token
		second := f.save(body)
		if got := f.u.Draw(); !strings.Contains(got, "stay 08:46-09:50 Office, stay 09:50-10:30 Cut, stay 10:30-12:01 Office") {
			t.Errorf("timeline = %s", got)
		}
		f.undo(second)
		f.wantStatus(first, "IN_EFFECT", true)
	}
	if c := f.preview(fill(stayed("08:10", "08:20", "Stop"))); !c.warns("CARVES_EVENT") {
		t.Errorf("warnings = %+v", c.Warnings)
	}
}

func TestReplacingAGroup(t *testing.T) {
	t.Parallel()
	f := empty(t)
	old := f.save(fill(stayed("08:00", "08:20", "Old"), stayed("08:40", "09:00", "Gone")))
	const before = "stay 08:00-08:20 Old, gap 08:20-08:40, stay 08:40-09:00 Gone"
	f.check(before)
	body := fill(stayed("08:00", "08:20", "New"))
	body["contextStart"], body["contextEnd"] = clock("08:00"), clock("09:00")
	if p := f.preview(body); !p.warns("REPLACES_CORRECTION") {
		t.Errorf("warnings = %+v", p.Warnings)
	}
	if p := f.refused(body, 409, "TIMELINE_EDIT_CONFLICT"); p["replacesGroupId"] != old.GroupID.String() {
		t.Errorf("parameters = %v", p)
	}
	body["replacesGroupId"] = old.GroupID
	p := f.preview(body)
	if slices.ContainsFunc(p.Events, func(e struct {
		Type, Label string
		Start, End  time.Time
	}) bool {
		return e.Label == "Gone"
	}) {
		t.Errorf("preview = %+v", p)
	}
	body["previewToken"] = p.Token
	replacement := f.save(body)
	for range 2 {
		f.check("stay 08:00-08:20 New")
		if c := f.of(old); c.Status != "REPLACED" || c.ReplacedByGroupID == nil || *c.ReplacedByGroupID != replacement.GroupID {
			t.Errorf("the old one = %+v", c)
		}
		f.undo(replacement)
		f.check(before)
		f.wantStatus(old, "IN_EFFECT", true)
		f.restore(replacement)
	}
}

func TestLabelsReplaceEachOther(t *testing.T) {
	t.Parallel()
	f := empty(t)
	visit := stayed("08:00", "09:00", "Visit")
	visit["visitName"] = "Original"
	f.save(fill(visit))
	f.want("stay 08:00-09:00 Visit (Original)")
	cleared := f.save(edit("SET_LABEL", "08:00", "09:00", M{"visitName": ""}))
	f.want("stay 08:00-09:00 Visit")
	f.undo(cleared)
	f.want("stay 08:00-09:00 Visit (Original)")

	first := f.save(edit("SET_LABEL", "08:00", "09:00", M{"visitName": "First"}))
	second := f.save(edit("SET_LABEL", "08:00", "08:10", M{"visitName": "Second"})) // an anchor that fits badly still means the same stay
	f.check("stay 08:00-09:00 Visit (Second)")
	if c := f.of(first); c.Status != "REPLACED" || *c.ReplacedByGroupID != second.GroupID {
		t.Errorf("the first one = %+v", c)
	}
	f.undo(second)
	f.want("stay 08:00-09:00 Visit (First)")
	f.wantStatus(first, "IN_EFFECT", true)
	f.restore(second)
	f.want("stay 08:00-09:00 Visit (Second)")
	f.wantStatus(first, "REPLACED", false)
	f.refused(edit("SET_LABEL", "08:00", "09:00", M{"visitName": strings.Repeat("x", 501)}), 400, "INVALID_TIMELINE_REQUEST")
}

func TestLaterCorrectionsDependOnEarlierOnes(t *testing.T) {
	t.Parallel()
	f := commute(t)
	split := f.save(fill(stayed("08:16", "08:20", "Bakery")))
	kind := f.save(edit("SET_TRIP_TYPE", "08:20", "08:46", M{"movementType": "BICYCLE"})) // of the second part, which only exists because of the stop
	const both = "stay 06:00-08:01 Home, trip 08:02-08:16 CAR, stay 08:16-08:20 Bakery, trip 08:20-08:46 BICYCLE!, stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home"
	f.check(both)
	if c := f.of(kind); c.BeforeValues == nil || !slices.Equal(c.BeforeValues.PrerequisiteSequences, []int64{f.of(split).Seq}) {
		t.Errorf("before = %+v", c.BeforeValues)
	}
	p := f.u.Post(fmt.Sprintf("%s/%s/undo", path, split.GroupID), nil).WantProblem(409, "TIMELINE_EDIT_CONFLICT")
	if p["detail"] != "Undo the later correction first" {
		t.Errorf("detail = %v", p["detail"])
	}
	f.undoWithLater(split)
	f.check(day) // the type of a part must not become the type of the whole trip
	f.wantStatus(kind, "UNDONE", false)
	f.restore(split)
	f.check(both)

	// One that the user had undone before stays undone
	f.undo(kind)
	f.undoWithLater(split)
	f.restore(split)
	f.wantStatus(kind, "UNDONE", false)
	f.check(strings.Replace(both, "BICYCLE!", "CAR", 1))
}

func TestSplittingATripKeepsItsType(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.save(edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}))
	split := f.save(fill(stayed("08:16", "08:20", "Bakery")))
	f.check("stay 06:00-08:01 Home, trip 08:02-08:16 TRAIN!, stay 08:16-08:20 Bakery, trip 08:20-08:46 TRAIN!, stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home")
	f.undo(split)
	f.check(strings.Replace(day, "08:46 CAR", "08:46 TRAIN!", 1))
}

func TestStopsInPartsOfATrip(t *testing.T) {
	t.Parallel()
	f := commute(t)
	pharmacyStop := f.save(fill(stayed("08:27", "08:31", "Pharmacy")))
	f.save(fill(stayed("08:16", "08:20", "Bakery")))
	const both = "stay 06:00-08:01 Home, trip 08:02-08:16 CAR, stay 08:16-08:20 Bakery, trip 08:20-08:27 CAR, stay 08:27-08:31 Pharmacy, trip 08:31-08:46 CAR, stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home"
	f.check(both)
	f.undo(pharmacyStop)
	f.check("stay 06:00-08:01 Home, trip 08:02-08:16 CAR, stay 08:16-08:20 Bakery, trip 08:20-08:46 CAR, stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home")
	f.restore(pharmacyStop)
	f.check(both)

	// A point of the trip is corrected later
	id := testkit.Value[int64](f.Backend, `SELECT id FROM gps_points WHERE timestamp = $1`, clock("08:36"))
	f.u.Put(fmt.Sprintf("/gps/points/%d", id), M{"coordinates": M{"lat": 49.836, "lng": 24.068}, "velocity": 45, "accuracy": 8}).Want(200)
	f.u.WaitForRebuild()
	f.check(both)
}

func TestMergesOfTripsInARow(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.u.Record(new(testkit.Track).Drive(home, office, clock("18:01"), clock("18:45")).StayEvery(2*time.Minute, office, clock("18:46"), clock("20:00")))
	f.u.Rebuild()
	first := f.save(edit("MERGE", "08:02", "08:46", M{"direction": "NEXT"}))
	const one = "stay 06:00-08:01 Home, trip 08:02-12:46 CAR, stay 12:46-18:01 Home, trip 18:02-18:46 CAR, stay 18:46-20:00 Office"
	f.check(one)
	second := f.save(edit("MERGE", "08:02", "12:46", M{"direction": "NEXT"}))
	const two = "stay 06:00-08:01 Home, trip 08:02-18:46 CAR, stay 18:46-20:00 Office"
	f.check(two)
	f.wantStatus(first, "IN_EFFECT", true)
	f.u.Post(fmt.Sprintf("%s/%s/undo", path, first.GroupID), nil).WantProblem(409, "TIMELINE_EDIT_CONFLICT")
	f.undo(second)
	f.check(one)
	f.restore(second)
	f.check(two)
}

func TestRemovingAStayWithOtherTimes(t *testing.T) {
	t.Parallel()
	for resolution, want := range map[string]string{
		"GAP":   "stay 06:00-08:01 Home, trip 08:02-08:50 CAR, gap 08:50-12:01, trip 12:01-12:46 CAR, stay 12:46-18:00 Home",
		"MERGE": "stay 06:00-08:01 Home, trip 08:02-12:46 CAR, stay 12:46-18:00 Home",
	} {
		t.Run(resolution, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			resized := f.save(edit("RESIZE", "08:46", "12:01", M{"start": clock("08:50"), "end": clock("12:01")}))
			const before = "stay 06:00-08:01 Home, trip 08:02-08:50 CAR, stay 08:50-12:01 Office, trip 12:01-12:46 CAR, stay 12:46-18:00 Home"
			f.check(before)
			removed := f.save(edit("CLEAR", "08:50", "12:01", M{"resolution": resolution}))
			f.check(want)
			f.wantStatus(resized, "IN_EFFECT", resolution == "GAP") // the trip before is still longer, unless both trips are one now
			f.undo(removed)
			f.check(before)
			f.wantStatus(resized, "IN_EFFECT", true)
			f.restore(removed)
			f.check(want)
		})
	}
}

func TestFillOfARemovedTime(t *testing.T) {
	t.Parallel()
	f := commute(t)
	removed := f.save(edit("CLEAR", "08:02", "08:46", M{"resolution": "GAP"}))
	if c := f.of(removed); !c.AffectedFrom.Before(clock("08:02")) { // the server knows the neighbors
		t.Errorf("affected from %v", c.AffectedFrom)
	}
	f.save(fill(walked("08:10", "08:20")))
	f.check("stay 06:00-08:01 Home, gap 08:02-08:10, trip 08:10-08:20 WALK!, gap 08:20-08:46, stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home")
}

func TestResizeDoesNotDependOnAnotherChangeNearby(t *testing.T) {
	t.Parallel()
	f := commute(t)
	removed := f.save(edit("CLEAR", "08:02", "08:46", M{"resolution": "GAP"}))
	resized := f.save(edit("RESIZE", "08:46", "12:01", M{"start": clock("08:50"), "end": clock("12:01")}))
	if c := f.of(resized); c.BeforeValues != nil && len(c.BeforeValues.PrerequisiteSequences) > 0 {
		t.Errorf("it depends on %v", c.BeforeValues.PrerequisiteSequences)
	}
	f.undo(removed)
	f.wantStatus(resized, "IN_EFFECT", true)
	f.check("stay 06:00-08:01 Home, trip 08:02-08:50 CAR, stay 08:50-12:01 Office, trip 12:01-12:46 CAR, stay 12:46-18:00 Home")
}

func TestRestoringDoesNotMakeAnOverlap(t *testing.T) {
	t.Parallel()
	f := empty(t)
	older := f.save(fill(stayed("10:00", "12:00", "Older")))
	f.undo(older)
	newer := f.save(fill(stayed("11:00", "13:00", "Newer")))
	f.undo(newer)
	f.restore(older)
	f.u.Post(fmt.Sprintf("%s/%s/restore", path, newer.GroupID), nil).WantProblem(409, "TIMELINE_EDIT_CONFLICT")
	f.wantStatus(newer, "UNDONE", false)
	f.check("stay 10:00-12:00 Older")

	// A group is restored completely or not at all
	group := f.save(fill(stayed("14:24", "14:27", "Shop"), walked("14:30", "15:00")))
	f.undo(group)
	f.save(fill(stayed("14:40", "15:15", "Between")))
	f.u.Post(fmt.Sprintf("%s/%s/restore", path, group.GroupID), nil).WantProblem(409, "TIMELINE_EDIT_CONFLICT")
	for _, c := range f.all() {
		if c.GroupID == group.GroupID && c.Status != "UNDONE" {
			t.Errorf("%s is %s", c.Op, c.Status)
		}
	}
}

func TestStopDividesADrawnRoute(t *testing.T) {
	t.Parallel()
	f := empty(t)
	outer := f.save(fill(M{"segmentType": "TRIP", "startTime": clock("08:00"), "endTime": clock("09:00"), "movementType": "WALK",
		"startPlace": M{"latitude": 49.8, "longitude": 24.0}, "endPlace": M{"latitude": 49.8, "longitude": 24.12}}))
	whole := testkit.Value[int64](f.Backend, `SELECT distance_meters FROM timeline_trips`)
	f.save(fill(stayed("08:20", "08:40", "Stop")))
	f.check("trip 08:00-08:20 WALK!, stay 08:20-08:40 Stop, trip 08:40-09:00 WALK!")
	if ok := testkit.Value[bool](f.Backend, `SELECT count(*) = 2 AND bool_and(jsonb_array_length(manual_route) = 2 AND abs(distance_meters - $1 / 3) <= 3)
		AND abs(min(st_x(end_point)) - 24.04) < 0.00001 AND abs(max(st_x(start_point)) - 24.08) < 0.00001 FROM timeline_trips`, whole); !ok {
		t.Error("the parts of the route do not fit to the stop")
	}
	if n := len(f.of(outer).Effects); n != 2 {
		t.Errorf("the trip has %d effects", n)
	}
}

func TestLastStayMadeLongerIsNotCutByTheGap(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.save(edit("RESIZE", "12:46", "18:00", M{"start": clock("12:46"), "end": clock("19:00")}))
	f.u.Update()
	f.check(strings.Replace(day, "12:46-18:00", "12:46-19:00", 1))
	if from := testkit.Value[time.Time](f.Backend, `SELECT max(start_time) FROM timeline_data_gaps`); from.Before(clock("19:00")) {
		t.Errorf("the gap begins at %v", from)
	}
}

// A preview is a promise. When something has changed since, the user must see it again.
func TestOldPreviews(t *testing.T) {
	t.Parallel()
	for change, make := range map[string]func(*fixture, answer){
		"undo":    func(f *fixture, a answer) { f.undo(a) },
		"restore": func(f *fixture, a answer) { f.restore(a) },
		"points": func(f *fixture, _ answer) {
			f.u.Deliver([]testkit.Message{{Lat: bakery.Lat, Lon: bakery.Lon, Time: clock("16:30"), Accuracy: 5}})
		},
		"options": func(f *fixture, _ answer) {
			f.Exec(`UPDATE users SET timeline_preferences = '{"staypointRadiusMeters": 70}'`)
		},
		"new edit": func(f *fixture, _ answer) { f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Meanwhile"})) },
	} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			other := f.save(fill(stayed("14:00", "15:00", "Other")))
			if change == "restore" {
				f.undo(other)
			}
			bodies := []M{fill(stayed("16:00", "17:00", "New")), edit("SET_LABEL", "12:46", "18:00", M{"visitName": "Reviewed"})}
			if change == "restore" || change == "undo" {
				bodies = bodies[:1]
			}
			for _, body := range bodies {
				body["previewToken"] = f.preview(body).Token
			}
			make(f, other)
			for _, body := range bodies {
				f.refused(body, 409, "TIMELINE_PREVIEW_STALE")
			}
		})
	}
}

// What is left of a gap may be shorter than the second the database counts in. It is dropped, or no rebuild of this timeline would ever work again.
func TestLessThanASecondOfAGapIsDropped(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.save(edit("CLEAR", "08:46", "12:01", M{"resolution": "GAP"}))
	begin := clock("08:46").Add(400 * time.Millisecond)
	f.save(M{"op": "FILL", "activities": []M{{"segmentType": "STAY", "startTime": begin, "endTime": clock("12:01"), "latitude": office.Lat, "longitude": office.Lon, "locationName": "Desk"}}})
	for range 2 {
		if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM timeline_data_gaps WHERE user_id = $1 AND start_time < $2`, f.u.ID, clock("12:46")); n != 0 {
			t.Errorf("%d gaps are left: %s", n, f.u.Draw())
		}
		f.u.Rebuild()
	}
	if !strings.Contains(f.u.Draw(), "Desk") {
		t.Errorf("got %s", f.u.Draw())
	}
}

// A route of one point is a mistake of the request, in the preview as well.
func TestARouteNeedsTwoPoints(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.unchanged("one point", f.u, edit("SET_ROUTE", "08:02", "08:46", M{"waypoints": []M{at0(home)}}), invalidRequest, "")
}
