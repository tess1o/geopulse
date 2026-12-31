package correction_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// between is the new time of an event.
func between(start, end string) M { return M{"start": clock(start), "end": clock(end)} }

// Corrections can be made on top of each other in the same period (issue #666).
func TestCorrectionsOnTopOfOthers(t *testing.T) {
	t.Parallel()
	const evening = ", stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home"
	for name, c := range map[string]struct {
		body M
		want string
	}{
		"other times of the next trip": {edit("RESIZE", "07:30", "08:46", between("07:30", "08:00")), "stay 06:00-07:30 Home, trip 07:30-08:00 CAR, stay 08:00-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home"},
		"a second place":               {edit("PLACE_STAY", "07:00", "07:30", M{"locationName": "Garden", "locationNameCustom": true, "latitude": bakery.Lat, "longitude": bakery.Lon}), "stay 06:00-07:00 Home, stay 07:00-07:30 Garden, trip 07:30-08:46 CAR" + evening},
		"without the next trip":        {edit("CLEAR", "07:30", "08:46", M{"resolution": "GAP"}), "stay 06:00-07:30 Home, gap 07:30-08:46" + evening},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			first := f.save(edit("RESIZE", "06:00", "08:01", between("06:00", "07:30")))
			const shorter = "stay 06:00-07:30 Home, trip 07:30-08:46 CAR" + evening
			f.want(shorter)
			second := f.save(c.body)
			f.check(c.want)
			f.wantStatus(first, "IN_EFFECT", true)
			f.wantStatus(second, "IN_EFFECT", true)
			// The regular job changes nothing
			f.u.Record(new(testkit.Track).Stay(home, clock("18:05"), clock("18:10")))
			f.u.Update()
			f.check(strings.Replace(c.want, "12:46-18:00", "12:46-18:10", 1))
			f.undo(second)
			f.check(strings.Replace(shorter, "12:46-18:00", "12:46-18:10", 1))
		})
	}
}

func TestUndoOfWhatOthersAreMadeOn(t *testing.T) {
	t.Parallel()
	undone := func(f *fixture, first, second answer, after string) {
		f.t.Helper()
		if p := f.u.Post(fmt.Sprintf("%s/%s/undo", path, first.GroupID), nil).WantProblem(409, "TIMELINE_EDIT_CONFLICT"); p["detail"] != "Undo the later correction first" {
			f.t.Errorf("detail = %v", p["detail"])
		}
		f.undoWithLater(first)
		f.wantStatus(first, "UNDONE", false)
		f.wantStatus(second, "UNDONE", false)
		f.check(after)
	}
	t.Run("times", func(t *testing.T) {
		t.Parallel()
		f := commute(t)
		first := f.save(edit("RESIZE", "06:00", "08:01", between("06:00", "07:30")))
		undone(f, first, f.save(edit("RESIZE", "07:30", "08:46", between("07:30", "08:00"))), day)
	})
	t.Run("an activity", func(t *testing.T) {
		t.Parallel()
		f := empty(t)
		first := f.save(fill(stayed("14:24", "14:27", "Short visit")))
		second := f.save(edit("RESIZE", "14:24", "14:27", between("14:24", "14:26")))
		if got := f.u.Draw(); !strings.HasPrefix(got, "stay 14:24-14:26 Short visit") {
			t.Errorf("timeline = %s", got)
		}
		undone(f, first, second, "")
	})
}

// A stay or a trip that was found can be filled with what really happened (issue #665). The rest of the time keeps what was found.
func TestActivitiesInsideOfAnEvent(t *testing.T) {
	t.Parallel()
	const evening = ", stay 08:46-12:01 Office, trip 12:02-12:46 CAR, stay 12:46-18:00 Home"
	for name, c := range map[string]struct {
		body M
		want string
	}{
		"stay": {fill(stayed("06:30", "06:45", "Stop"), walked("07:00", "07:10")),
			"stay 06:00-06:30 Home, stay 06:30-06:45 Stop, stay 06:45-07:00 Home, trip 07:00-07:10 WALK!, stay 07:10-08:01 Home, trip 08:02-08:46 CAR" + evening},
		"trip": {fill(stayed("08:10", "08:20", "Bakery"), walked("08:20", "08:30")),
			"stay 06:00-08:01 Home, trip 08:02-08:10 CAR, stay 08:10-08:20 Bakery, trip 08:20-08:30 WALK!, trip 08:30-08:46 CAR" + evening},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			a := f.save(c.body)
			f.check(c.want)
			f.undo(a)
			f.check(day)
			f.restore(a)
			f.check(c.want)
		})
	}
}

// The case of the reporter: a stay that was entered and then made shorter, with a walk in it.
func TestWalkDuringAnEnteredStayThatWasMadeShorter(t *testing.T) {
	t.Parallel()
	f := empty(t)
	original := f.save(fill(stayed("14:24", "15:24", "Knowle Lane")))
	f.save(edit("RESIZE", "14:24", "15:24", between("14:24", "14:44")))
	shorter := f.u.Draw()
	if !strings.HasPrefix(shorter, "stay 14:24-14:44 Knowle Lane") {
		t.Fatalf("timeline = %s", shorter)
	}
	// Corrections from old versions may have no effects stored
	f.Exec(`DELETE FROM timeline_correction_effects WHERE correction_id = $1`, f.of(original).ID)

	body := fill(walked("14:30", "14:34"))
	body["contextStart"], body["contextEnd"] = clock("14:24"), clock("14:44")
	if p := f.preview(body); !slices.Equal(p.types(), []string{"STAY", "TRIP", "STAY"}) {
		t.Errorf("preview = %v", p.types())
	}
	walk := f.save(body)
	if c := f.of(walk); c.BeforeValues != nil && len(c.BeforeValues.PrerequisiteSequences) > 0 {
		t.Errorf("the walk depends on %v", c.BeforeValues.PrerequisiteSequences)
	}
	with := strings.Replace(shorter, "stay 14:24-14:44 Knowle Lane", "stay 14:24-14:30 Knowle Lane, trip 14:30-14:34 WALK!, stay 14:34-14:44 Knowle Lane", 1)
	f.check(with)
	if n := testkit.Value[int](f.Backend, `SELECT jsonb_array_length(manual_route) FROM timeline_trips`); n != 3 {
		t.Errorf("the walk has %d points", n)
	}
	saved := f.u.Timeline()
	f.undo(walk)
	f.check(shorter)
	f.restore(walk)
	if got := f.u.Timeline(); got != saved {
		t.Errorf("after restoring\n%s\nwant\n%s", got, saved)
	}
}

func TestActivitiesInAnEnteredStay(t *testing.T) {
	t.Parallel()
	const original = "stay 14:24-15:24 Original"
	for _, how := range []string{"undo", "undo with later ones", "undo the stay around them"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := empty(t)
			around := f.save(fill(stayed("14:24", "15:24", "Original")))
			f.check(original)
			inside := f.save(fill(stayed("14:30", "14:35", "Inserted"), walked("14:40", "14:44")))
			const all = "stay 14:24-14:30 Original, stay 14:30-14:35 Inserted, stay 14:35-14:40 Original, trip 14:40-14:44 WALK!, stay 14:44-15:24 Original"
			f.check(all)
			switch how {
			case "undo":
				f.undo(inside)
			case "undo with later ones":
				f.undoWithLater(inside)
			default: // the others do not need it
				f.undo(around)
				f.check("stay 14:30-14:35 Inserted, gap 14:35-14:40, trip 14:40-14:44 WALK!, gap 14:44-15:24")
				f.wantStatus(around, "UNDONE", false)
				f.wantStatus(inside, "IN_EFFECT", true)
				return
			}
			f.check(original)
			f.wantStatus(around, "IN_EFFECT", true)
			f.wantStatus(inside, "UNDONE", false)
			f.restore(inside)
			f.check(all)
			for _, c := range f.all() {
				if c.Status != "IN_EFFECT" || !c.Applied {
					t.Errorf("%s %d is %s, applied %v", c.Op, c.Seq, c.Status, c.Applied)
				}
			}
		})
	}
}

func TestContextIsOnlyForThePreview(t *testing.T) {
	t.Parallel()
	f := empty(t)
	f.save(fill(stayed("14:24", "15:24", "Knowle Lane")))
	inContext := func(activities ...M) M {
		body := fill(activities...)
		body["contextStart"], body["contextEnd"] = clock("14:24"), clock("14:44")
		return body
	}
	f.save(inContext(walked("15:30", "15:40")))
	f.check("stay 14:24-15:24 Knowle Lane, gap 15:24-15:30, trip 15:30-15:40 WALK!")
	f.refused(inContext(stayed("15:30", "15:40", "One"), stayed("15:35", "15:44", "Two")), 400, "INVALID_TIMELINE_REQUEST")
}

// An entered stay may be shorter than any the server would find, and it keeps its times next to others at the same place.
func TestShortEnteredStays(t *testing.T) {
	t.Parallel()
	grandma := testkit.Place{Lat: 49.82, Lon: 24.01}
	visit := func(name any) M {
		return M{"segmentType": "STAY", "startTime": clock("14:24"), "endTime": clock("14:27"), "latitude": grandma.Lat, "longitude": grandma.Lon, "locationName": name}
	}
	exact := func(f *fixture) {
		f.t.Helper()
		if s := f.u.StayAt(clock("14:24")); s.Duration != 3*time.Minute {
			f.t.Errorf("it is %v long: %s", s.Duration, f.u.Draw())
		}
	}
	t.Run("without a name", func(t *testing.T) {
		t.Parallel()
		f := empty(t)
		f.Exec(`UPDATE users SET timeline_preferences = '{"staypointMinDurationMinutes": 7}'`)
		a := f.save(fill(visit(nil)))
		exact(f)
		f.u.WantAsRebuilt()
		f.undo(a)
		f.check("")
		f.restore(a)
		exact(f)
	})
	t.Run("over points", func(t *testing.T) {
		t.Parallel()
		f := empty(t)
		f.u.Record(new(testkit.Track).StayEvery(3*time.Minute, grandma, clock("14:24"), clock("14:30")))
		f.u.Rebuild()
		points := func() int { return testkit.Value[int](f.Backend, `SELECT count(*) FROM gps_points`) }
		before := points()
		body := fill(visit("Visit"))
		body["previewToken"] = f.preview(body).Token
		f.save(body)
		exact(f)
		if points() != before {
			t.Error("a correction must not change points")
		}
	})
	t.Run("between stays at the same place", func(t *testing.T) {
		t.Parallel()
		f := empty(t)
		f.u.Record(new(testkit.Track).StayEvery(3*time.Minute, grandma, clock("14:00"), clock("14:24")).StayEvery(3*time.Minute, grandma, clock("14:27"), clock("15:00")))
		f.u.Rebuild()
		f.save(fill(visit("Short visit")))
		exact(f)
		f.u.Record(new(testkit.Track).StayEvery(3*time.Minute, grandma, clock("15:03"), clock("15:30")))
		f.u.Update()
		exact(f)
		f.u.WantAsRebuilt()
	})
}

// A stay that is assumed for hours without points ends at the moment the next one begins. The trip between them takes no time (issue #660), and can be
// corrected too.
func TestTripThatTakesNoTime(t *testing.T) {
	t.Parallel()
	shop := home.Shift(500, 0) // so near that the hours without points were spent there or close by
	const at = "12:00"
	for name, c := range map[string]struct {
		op      string
		payload M
		want    string
	}{
		"type":   {"SET_TRIP_TYPE", M{"movementType": "WALK"}, "trip 12:00-12:00 WALK!, stay 12:00-14:00 Shop"},
		"remove": {"CLEAR", M{"resolution": "DISMISS"}, "-12:00 Kyiv, Ukraine, stay 12:00-14:00 Shop"},
		"times":  {"RESIZE", between("11:59", "12:01"), "-11:59 Kyiv, Ukraine, trip 11:59-12:01 "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := empty(t)
			f.Exec(`UPDATE users SET timeline_preferences = '{"gapStayInferenceEnabled": true}'`)
			favorite(f.u, "Shop", shop)
			f.u.WaitForRebuild()
			f.u.Record(new(testkit.Track).Stay(office, clock("06:00"), clock("07:00")).Drive(office, home, clock("07:01"), clock("07:40")).Stay(shop, clock(at), clock("14:00")))
			f.u.Rebuild()
			before := f.u.Draw()
			if !strings.Contains(before, "trip 12:00-12:00 UNKNOWN") {
				t.Fatalf("timeline = %s", before)
			}
			body := edit(c.op, at, at, c.payload)
			p := f.preview(body)
			if types := p.types(); slices.Contains(types, "DATA_GAP") || slices.Contains(types, "TRIP") == (name == "remove") {
				t.Errorf("preview = %+v", p.Events)
			}
			a := f.save(body)
			after := f.u.Draw()
			if !strings.Contains(after, c.want) || strings.Contains(after, "gap") {
				t.Errorf("got  %s\nwant %s", after, c.want)
			}
			f.wantStatus(a, "IN_EFFECT", true)
			f.u.WantAsRebuilt()
			f.undo(a)
			f.check(before)
			f.restore(a)
			f.check(after)
			if name == "type" {
				other := f.save(edit(c.op, at, at, M{"movementType": "BICYCLE"}))
				f.wantStatus(a, "REPLACED", false)
				f.wantStatus(other, "IN_EFFECT", true)
			}
			f.refused(edit("PLACE_TRIP", at, at, M{"movementType": "WALK"}), 400, "INVALID_TIMELINE_REQUEST")
			f.refused(edit("CLEAR", at, at, M{"resolution": "GAP"}), 400, "INVALID_TIMELINE_REQUEST")
		})
	}
}

// Everybody who may see a timeline sees it with the corrections, but only the owner sees that there are some.
func TestCorrectionsAreOnlyForTheOwner(t *testing.T) {
	t.Parallel()
	f := commute(t)
	a := f.save(fill(stayed("08:16", "08:20", "Bakery")))
	f.save(edit("SET_LABEL", "08:16", "08:20", M{"visitName": "Breakfast"}))
	ben := f.User("ben")
	f.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, f.u.ID, ben.ID)
	f.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location, created_at, updated_at) VALUES ($1, $2, true, false, now(), now())`, f.u.ID, ben.ID)
	const during = "?from=2026-09-15T00:00:00Z&to=2026-09-16T00:00:00Z"
	bakery := func(timeline any) M {
		for _, s := range timeline.(M)["stays"].([]any) {
			if s.(M)["locationName"] == "Bakery" {
				return s.(M)
			}
		}
		t.Fatal("no stay at the bakery")
		return nil
	}
	own := bakery(testkit.JSON[M](f.u.Get("/timeline" + during).Want(200)))
	if own["activeEditCount"].(float64) != 2 {
		t.Errorf("the owner sees %v", own)
	}
	shared := testkit.JSON[M](ben.Get(fmt.Sprintf("/timeline/multi-user%s&userIds=%s", during, f.u.ID)).Want(200))
	seen := bakery(shared["timelines"].([]any)[0].(M)["timeline"])
	if seen["visitName"] != "Breakfast" || seen["activeEditCount"].(float64) != 0 {
		t.Errorf("the friend sees %v", seen)
	}
	if n := len(testkit.JSON[[]correction](ben.Get(path).Want(200))); n != 0 {
		t.Errorf("the friend sees %d corrections", n)
	}
	ben.Post(fmt.Sprintf("%s/%s/undo", path, a.GroupID), nil).WantProblem(404, "TIMELINE_EDIT_NOT_FOUND")
	f.wantStatus(a, "IN_EFFECT", true)
}
