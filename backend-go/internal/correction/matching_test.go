package correction_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

var times = regexp.MustCompile(`\d\d:\d\d`)

// later moves every time in a timeline.
func later(timeline string, minutes int) string {
	return times.ReplaceAllStringFunc(timeline, func(text string) string {
		return clock(text).Add(time.Duration(minutes) * time.Minute).Format("15:04")
	})
}

// shift moves the recording, as if the clock of the phone had been wrong. It takes the way over another day, because points at one place must not have the
// same time.
func (f *fixture) shift(minutes int) {
	f.t.Helper()
	f.Exec(`UPDATE gps_points SET timestamp = timestamp + interval '2 days'`)
	f.Exec(`UPDATE gps_points SET timestamp = timestamp - interval '2 days' + $1 * interval '1 minute'`, minutes)
	f.u.Rebuild()
}

// take removes the points from a time on, and returns what brings them back.
func (f *fixture) take(from time.Time) (bringBack func()) {
	f.t.Helper()
	f.Exec(`CREATE TABLE taken AS SELECT * FROM gps_points WHERE timestamp >= '` + from.Format(time.RFC3339) + `'`)
	f.Exec(`DELETE FROM gps_points WHERE timestamp >= $1`, from)
	f.u.Rebuild()
	return func() {
		f.t.Helper()
		f.Exec(`INSERT INTO gps_points SELECT * FROM taken`)
		f.Exec(`DROP TABLE taken`)
		f.u.Rebuild()
	}
}

// shortestStay changes how long a stop must be to be a stay.
func (f *fixture) shortestStay(minutes int) {
	f.t.Helper()
	f.Exec(`UPDATE users SET timeline_preferences = coalesce(timeline_preferences, '{}') || jsonb_build_object('staypointMinDurationMinutes', $1::int, 'isMergeEnabled', false)`, minutes)
	f.u.Rebuild()
}

// oldSplit saves a correction that only older versions made.
func (f *fixture) oldSplit(start, end, at, name string) answer {
	f.t.Helper()
	var a answer
	err := f.DB.QueryRow(f.t.Context(), `INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, status, created_at, updated_at)
		VALUES ($1, gen_random_uuid(), (SELECT coalesce(max(seq), 0) + 1 FROM timeline_edits), 'SPLIT_STAY', $2, $3, $2, $3,
			jsonb_build_object('payloadType', 'SPLIT_STAY', 'splitAt', $4::text, 'rightLocationName', $5::text, 'rightLatitude', 49.8385, 'rightLongitude', 24.053), 'ACTIVE', now(), now()) RETURNING group_id`,
		f.u.ID, clock(start), clock(end), clock(at).Format(time.RFC3339), name).Scan(&a.GroupID)
	if err != nil {
		f.t.Fatal(err)
	}
	f.u.Rebuild()
	return a
}

// A correction belongs to a time. When a rebuild finds the events a little earlier or later, it still finds the one it was made for. Times the user has
// entered stay.
func TestCorrectionsFindEventsThatHaveMoved(t *testing.T) {
	t.Parallel()
	cabin := M{"locationName": "Cabin", "locationNameCustom": true, "latitude": bakery.Lat, "longitude": bakery.Lon}
	train := M{"segmentType": "TRIP", "startTime": clock("08:16"), "endTime": clock("08:20"), "movementType": "TRAIN",
		"startPlace": M{"latitude": bakery.Lat, "longitude": bakery.Lon}, "endPlace": M{"latitude": office.Lat, "longitude": office.Lon}}
	route := []M{{"latitude": home.Lat, "longitude": home.Lon}, {"latitude": 49.9, "longitude": 24.2}, {"latitude": office.Lat, "longitude": office.Lon}}
	parts := strings.Split(day, ", ") // five events
	// with puts events between those of the shifted day
	with := func(minutes int, before []string, between string, after ...string) string {
		var all []string
		for _, part := range before {
			all = append(all, later(part, minutes))
		}
		all = append(all, between)
		for _, part := range after {
			all = append(all, later(part, minutes))
		}
		return strings.Join(all, ", ")
	}
	clockAfter := func(text string, minutes int) string { return later(text, minutes) }

	for name, c := range map[string]struct {
		body M // or nil for a split of an older version
		want func(minutes int) string
	}{
		"type":  {edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}), func(m int) string { return later(strings.Replace(day, "08:46 CAR", "08:46 TRAIN!", 1), m) }},
		"place": {edit("SET_PLACE", "08:46", "12:01", cabin), func(m int) string { return later(strings.Replace(day, "Office", "Cabin", 1), m) }},
		"label": {edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Visit"}), func(m int) string { return later(strings.Replace(day, "Office", "Office (Visit)", 1), m) }},
		"route": {edit("SET_ROUTE", "08:02", "08:46", M{"waypoints": route}), func(m int) string { return later(day, m) }},
		"times": {edit("RESIZE", "08:46", "12:01", M{"start": clock("08:51"), "end": clock("11:56")}), func(m int) string {
			return with(m, parts[:1], "trip "+clockAfter("08:02", m)+"-08:51 CAR, stay 08:51-11:56 Office, trip 11:56-"+clockAfter("12:46", m)+" CAR", parts[4])
		}},
		"merge":  {edit("MERGE", "08:02", "08:46", M{"direction": "NEXT"}), func(m int) string { return later(parts[0]+", trip 08:02-12:46 CAR, "+parts[4], m) }},
		"remove": {edit("CLEAR", "08:46", "12:01", M{"resolution": "GAP"}), func(m int) string { return with(m, parts[:2], later("gap 08:46-12:01", m), parts[3:]...) }},
		"stop": {edit("PLACE_STAY", "08:16", "08:20", cabin), func(m int) string {
			if m > 14 { // everybody is still at home then
				return with(0, nil, "stay "+clockAfter("06:00", m)+"-08:16 Home, stay 08:16-08:20 Cabin, stay 08:20-"+clockAfter("08:01", m)+" Home", later(parts[1], m), later(parts[2], m), later(parts[3], m), later(parts[4], m))
			}
			return with(m, parts[:1], "trip "+clockAfter("08:02", m)+"-08:16 CAR, stay 08:16-08:20 Cabin, trip 08:20-"+clockAfter("08:46", m)+" CAR", parts[2:]...)
		}},
		"trip": {fill(train), func(m int) string {
			if m > 14 {
				return with(0, nil, "stay "+clockAfter("06:00", m)+"-08:16 Home, trip 08:16-08:20 TRAIN!, stay 08:20-"+clockAfter("08:01", m)+" Home", later(parts[1], m), later(parts[2], m), later(parts[3], m), later(parts[4], m))
			}
			return with(m, parts[:1], "trip "+clockAfter("08:02", m)+"-08:16 CAR, trip 08:16-08:20 TRAIN!, trip 08:20-"+clockAfter("08:46", m)+" CAR", parts[2:]...)
		}},
		"old split": {nil, func(m int) string {
			return with(m, parts[:2], "stay "+clockAfter("08:46", m)+"-10:00 Office, stay 10:00-"+clockAfter("12:01", m)+" Second", parts[3:]...)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			var a answer
			if c.body == nil {
				a = f.oldSplit("08:46", "12:01", "10:00", "Second")
			} else {
				a = f.save(c.body)
			}
			f.want(c.want(0))
			moved := 0
			for _, minutes := range []int{-20, -10, 10, 20} {
				f.shift(minutes - moved)
				moved = minutes
				f.want(c.want(minutes))
				f.wantStatus(a, "IN_EFFECT", true)
				if name == "route" {
					if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM timeline_trips WHERE jsonb_array_length(manual_route) = 3`); n != 1 {
						t.Errorf("%d trips have the route", n)
					}
				}
			}
			after := f.u.Timeline()
			f.undo(a)
			f.want(later(day, moved))
			f.wantStatus(a, "UNDONE", false)
			f.restore(a)
			if got := f.u.Timeline(); got != after {
				t.Fatalf("after restoring\n%s\nwant\n%s", got, after)
			}
		})
	}
}

// With other options a trip becomes two, or two become one. The type stays with the part that begins where the trip began for which it was chosen.
func TestTypeOfATripThatIsDividedDifferently(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stop, on      string
		before, after int // minutes
		want          string
	}{
		"the second part is longer": {"08:21", "08:31", 15, 5, "stay 06:00-08:01 Home, trip 08:02-08:21 TRAIN!, stay 08:21-08:33 Place, trip 08:34-10:01 CAR, stay 10:01-11:59 Office"},
		"both are as long":          {"08:55", "09:05", 15, 5, ""},
		"two become one":            {"08:21", "08:31", 5, 15, "stay 06:00-08:01 Home, trip 08:02-10:01 TRAIN!, stay 10:01-11:59 Office"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := empty(t)
			f.Exec(`INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Place', 'POINT', st_setsrid(st_makepoint($2, $3), 4326))`, f.u.ID, bakery.Lon, bakery.Lat)
			far := testkit.Place{Lat: 49.835, Lon: 24.101}
			f.Exec(`UPDATE favorite_locations SET geometry = st_setsrid(st_makepoint($1, $2), 4326) WHERE name = 'Office'`, far.Lon, far.Lat)
			f.u.Record(new(testkit.Track).
				StayEvery(2*time.Minute, home, clock("06:00"), clock("08:00")).
				Drive(home, bakery, clock("08:01"), clock(c.stop).Add(-time.Minute)).
				StayEvery(time.Minute, bakery, clock(c.stop), clock(c.on)).
				Drive(bakery, far, clock(c.on).Add(time.Minute), clock("10:00")).
				StayEvery(2*time.Minute, far, clock("10:01"), clock("12:00")))
			f.shortestStay(c.before)
			first := strings.Fields(strings.Split(f.u.Draw(), ", ")[1])[1] // the time of the first trip
			start, end, _ := strings.Cut(first, "-")
			a := f.save(edit("SET_TRIP_TYPE", start, end, M{"movementType": "TRAIN"}))
			before := f.u.Draw()
			f.wantStatus(a, "IN_EFFECT", true)
			f.shortestStay(c.after)
			f.wantStatus(a, "IN_EFFECT", true)
			got := f.u.Draw()
			if c.want != "" && got != c.want || strings.Count(got, "TRAIN!") != 1 || strings.Count(got, "trip") == strings.Count(before, "trip") {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			f.shortestStay(c.before)
			f.want(before)
		})
	}
}

func TestCorrectionsWaitForTheirStay(t *testing.T) {
	t.Parallel()
	for op, payload := range map[string]M{
		"SET_LABEL": {"visitName": "Coffee"},
		"SET_PLACE": {"locationName": "Coffee", "locationNameCustom": true, "latitude": bakery.Lat, "longitude": bakery.Lon},
	} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			f.shortestStay(3)
			f.save(edit(op, "08:16", "08:21", payload)) // near enough
			with := f.u.Draw()
			if !strings.Contains(with, "Coffee") {
				t.Fatalf("timeline = %s", with)
			}
			f.shortestStay(15) // the stop is no stay any more
			f.want(day)
			c := f.all()[0]
			if c.Status != "IN_EFFECT" || c.Applied || len(c.Effects) != 0 {
				t.Errorf("without a stay it is %+v", c)
			}
			f.shortestStay(3)
			f.want(with)
		})
	}
}

func TestSplitOutsideOfItsStayDoesNotHinderOthers(t *testing.T) {
	t.Parallel()
	f := commute(t)
	split := f.oldSplit("08:46", "12:01", "08:50", "Second")
	label := f.save(edit("SET_LABEL", "08:50", "12:01", M{"visitName": "Keep working"}))
	const both = "stay 06:00-08:01 Home, trip 08:02-08:46 CAR, stay 08:46-08:50 Office, stay 08:50-12:01 Second (Keep working), trip 12:02-12:46 CAR, stay 12:46-18:00 Home"
	f.want(both)
	f.shift(10)
	f.want(later(strings.Replace(day, "Office", "Office (Keep working)", 1), 10))
	f.wantStatus(split, "IN_EFFECT", false)
	f.wantStatus(label, "IN_EFFECT", true)
	f.shift(-10)
	f.want(both)
	f.wantStatus(split, "IN_EFFECT", true)
}

func TestCorrectionsWithoutTheirPoints(t *testing.T) {
	t.Parallel()
	t.Run("the end of the recording", func(t *testing.T) {
		t.Parallel()
		f := commute(t)
		a := f.save(edit("SET_LABEL", "12:46", "18:00", M{"visitName": "Remember me"}))
		bringBack := f.take(clock("12:46"))
		f.wantStatus(a, "IN_EFFECT", false)
		if n := len(f.of(a).Effects); n != 0 {
			t.Errorf("%d effects", n)
		}
		bringBack()
		f.want(day + " (Remember me)")
		f.wantStatus(a, "IN_EFFECT", true)
	})
	t.Run("everything", func(t *testing.T) {
		t.Parallel()
		f := commute(t)
		a := f.save(edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}))
		bringBack := f.take(clock("00:00"))
		f.want("")
		f.wantStatus(a, "IN_EFFECT", false)
		f.undo(a)
		f.wantStatus(a, "UNDONE", false)
		f.restore(a)
		f.wantStatus(a, "IN_EFFECT", false)
		bringBack()
		f.want(strings.Replace(day, "08:46 CAR", "08:46 TRAIN!", 1))
		f.wantStatus(a, "IN_EFFECT", true)
	})
	t.Run("what was entered", func(t *testing.T) { // only this needs no points
		t.Parallel()
		f := commute(t)
		stop := f.save(fill(stayed("08:16", "08:20", "Stop")))
		split := f.oldSplit("08:46", "12:01", "10:00", "Second")
		both := f.u.Draw()
		bringBack := f.take(clock("00:00"))
		const alone = "stay 08:16-08:20 Stop, gap 08:20-08:46" // it knows how long the trip was
		f.want(alone)
		f.wantStatus(stop, "IN_EFFECT", true)
		f.wantStatus(split, "IN_EFFECT", false)
		f.undo(stop)
		f.want("")
		f.restore(stop)
		f.want(alone)
		bringBack()
		f.want(both)
		f.wantStatus(split, "IN_EFFECT", true)
	})
}

// Only the time counts. The same journey may turn out to have been elsewhere.
func TestCorrectionsOfTripsThatWereElsewhere(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]M{
		"type":   edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}),
		"times":  edit("RESIZE", "08:02", "08:46", M{"start": clock("08:07"), "end": clock("08:41")}),
		"merge":  edit("MERGE", "08:02", "08:46", M{"direction": "NEXT"}),
		"remove": edit("CLEAR", "08:02", "08:46", M{"resolution": "GAP"}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			a := f.save(body)
			before := f.u.Timeline()
			f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, 1, 0)`)
			f.u.Rebuild()
			f.wantStatus(a, "IN_EFFECT", true)
			if name == "type" && !strings.Contains(f.u.Draw(), "TRAIN!") {
				t.Errorf("timeline = %s", f.u.Draw())
			}
			f.Exec(`UPDATE gps_points SET coordinates = st_translate(coordinates, -1, 0)`)
			f.u.Rebuild()
			f.wantStatus(a, "IN_EFFECT", true)
			if got := f.u.Timeline(); got != before {
				t.Errorf("got\n%s\nwant\n%s", got, before)
			}
		})
	}
}

func TestCorrectionOfAStayDoesNotChangeATrip(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]M{
		"times":  edit("RESIZE", "08:46", "12:01", M{"start": clock("08:51"), "end": clock("11:56")}),
		"remove": edit("CLEAR", "08:46", "12:01", M{"resolution": "GAP"}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			a := f.save(body)
			f.wantStatus(a, "IN_EFFECT", true)
			// The user was not at the office, but on a long way east
			f.Exec(`DELETE FROM gps_points WHERE timestamp > $1`, clock("12:00"))
			f.Exec(`UPDATE gps_points SET velocity = 45, coordinates = st_translate(coordinates, 0.01 * extract(epoch FROM timestamp - $1) / 600, 0) WHERE timestamp >= $1`, clock("08:46"))
			f.u.Rebuild()
			f.wantStatus(a, "IN_EFFECT", false)
			if !slices.ContainsFunc(strings.Split(f.u.Draw(), ", "), func(event string) bool {
				return strings.HasPrefix(event, "trip 08:02-1") && event[len("trip 08:02-"):] > "11:56"
			}) {
				t.Errorf("timeline = %s", f.u.Draw())
			}
		})
	}
}

// Effects of events that are gone are removed, but only those of the user.
func TestEffectsOfEventsThatAreGone(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]M{
		"label":  edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Gone"}),
		"type":   edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}),
		"remove": edit("CLEAR", "08:46", "12:01", M{"resolution": "GAP"}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			next := func(day int, text string) time.Time { return clock(text).AddDate(0, 0, day) }
			for day := range 3 { // so that a rebuild of the last day does not begin with the first
				f.u.Record(new(testkit.Track).Stay(home, next(day+1, "06:00"), next(day+1, "08:00")).Drive(home, office, next(day+1, "08:01"), next(day+1, "08:45")).Stay(office, next(day+1, "08:46"), next(day+1, "12:00")))
			}
			f.u.Rebuild()
			gone := f.save(body)
			kept := f.save(edit("SET_LABEL", "06:00", "08:01", M{"visitName": "Keep"}))
			ben := f.User("ben")
			ben.Record(new(testkit.Track).Stay(home, clock("06:00"), clock("08:00")))
			ben.Rebuild()
			ben.Post(path, edit("SET_LABEL", "06:00", "08:00", M{"visitName": "Of Ben"})).Want(200)
			ben.WaitForRebuild()

			f.Exec(`DELETE FROM timeline_stays WHERE visit_name IN ('Gone', 'Of Ben')`)
			f.Exec(`DELETE FROM timeline_trips WHERE movement_type_source = 'MANUAL'`)
			f.Exec(`DELETE FROM timeline_data_gaps WHERE start_time = $1`, clock("08:46"))
			f.u.Record(new(testkit.Track).Stay(office, next(3, "12:05"), next(3, "13:00")))
			f.u.Update()
			if got := f.u.Draw(); strings.Contains(got, "Gone") || strings.Contains(got, "TRAIN") {
				t.Fatalf("the rebuild was not only of the last day: %s", got)
			}
			f.wantStatus(gone, "IN_EFFECT", false)
			f.wantStatus(kept, "IN_EFFECT", true)
			if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM timeline_correction_effects c JOIN timeline_edits e ON e.id = c.correction_id WHERE e.user_id = $1`, ben.ID); n != 1 {
				t.Errorf("the other user has %d effects", n)
			}
		})
	}
}

func TestCorrectionsMadeWhileThePhoneSends(t *testing.T) {
	t.Parallel()
	for _, minutes := range []int{1, 5, 15} {
		t.Run(fmt.Sprint(minutes, " minutes"), func(t *testing.T) {
			t.Parallel()
			f := empty(t)
			f.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, status, created_at, updated_at)
				VALUES ($1, gen_random_uuid(), 1, 'SET_MOVEMENT_TYPE', $2, $3, $2, $3, '{"payloadType": "SET_TRIP_TYPE", "movementType": "TRAIN"}', 'ACTIVE', now(), now())`, f.u.ID, clock("08:01"), clock("08:46"))
			f.u.Replay(testkit.Uploads(new(testkit.Track).Stay(home, clock("06:00"), clock("08:00")).Drive(home, office, clock("08:01"), clock("08:45")).
				Stay(office, clock("08:46"), clock("12:00")).Messages(), time.Duration(minutes)*time.Minute))
			if got := f.u.Draw(); !strings.Contains(got, "TRAIN!") {
				t.Errorf("timeline = %s", got)
			}
			f.u.WantAsRebuilt()
		})
	}
}
