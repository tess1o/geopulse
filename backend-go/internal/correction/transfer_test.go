package correction_test

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"slices"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// Corrections in an archive: another account that imports it has the same timeline, and can take each correction back.

func (f *fixture) archive() []byte {
	f.t.Helper()
	id := testkit.JSON[M](f.u.Post("/exports", M{"startTime": clock("00:00"), "endTime": clock("23:59"), "dataTypes": []string{"rawgps", "timeline", "favorites", "userinfo", "timelineedits", "reversegeocodinglocation"}}).Want(200))["exportJobId"].(string)
	f.Eventually("the export has ended", func() bool {
		return testkit.JSON[M](f.u.Get("/exports/" + id).Want(200))["status"] == "completed"
	})
	defer f.u.Delete("/exports/" + id)
	return f.u.Get("/exports/" + id + "/content").Want(200).Body
}

// imported gives an archive to another user, who takes the place of the first one in the fixture that is returned.
func (f *fixture) imported(name string, archive []byte) (other *fixture, job M) {
	f.t.Helper()
	other = &fixture{f.Backend, f.t, f.User(name)}
	return other, other.importInto(archive)
}

func (f *fixture) importInto(archive []byte) (job M) {
	f.t.Helper()
	body, contentType := form(archive)
	started := testkit.JSON[M](f.u.PostBody("/imports", contentType, body).Want(200))
	if inner, ok := started["job"].(M); ok {
		started = inner
	}
	f.Eventually("the import has ended", func() bool {
		job = testkit.JSON[M](f.u.Get("/imports/" + started["importJobId"].(string)).Want(200))
		return job["status"] == "completed" || job["status"] == "failed"
	})
	f.u.WaitForRebuild() // clears the request
	return job
}

// rewrite changes the files of an archive.
func rewrite(t *testing.T, archive []byte, change func(files map[string][]byte)) []byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, file := range r.File {
		in, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name], _ = io.ReadAll(in)
		in.Close()
	}
	change(files)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		file.Write(files[name])
	}
	w.Close()
	return out.Bytes()
}

func (f *fixture) contents() string {
	return testkit.Value[string](f.Backend, `SELECT string_agg(line, E'\n' ORDER BY line) FROM (
		SELECT concat_ws(' ', timestamp, 'stay', stay_duration, location_name, visit_name, st_astext(location, 5)) AS line FROM timeline_stays WHERE user_id = $1
		UNION ALL SELECT concat_ws(' ', timestamp, 'trip', trip_duration, movement_type, movement_type_source, distance_meters, st_astext(start_point, 5), st_astext(end_point, 5), manual_route) FROM timeline_trips WHERE user_id = $1
		UNION ALL SELECT concat_ws(' ', start_time, 'gap', CASE WHEN end_time < now() - interval '1 hour' THEN end_time END) FROM timeline_data_gaps WHERE user_id = $1) l`, f.u.ID)
}

func TestEveryCorrectionMovesToAnotherAccount(t *testing.T) {
	t.Parallel()
	cabin := M{"locationName": "Cabin", "locationNameCustom": true, "latitude": bakery.Lat, "longitude": bakery.Lon}
	route := []M{{"latitude": home.Lat, "longitude": home.Lon}, {"latitude": 49.9, "longitude": 24.2}, {"latitude": office.Lat, "longitude": office.Lon}}
	for name, body := range map[string]M{
		"type": edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}), "place": edit("SET_PLACE", "08:46", "12:01", cabin), "label": edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Planning day"}),
		"route": edit("SET_ROUTE", "08:02", "08:46", M{"waypoints": route}), "stop": edit("PLACE_STAY", "08:16", "08:20", cabin), "trip during a stay": fill(walked("09:00", "09:20")),
		"times": edit("RESIZE", "08:46", "12:01", M{"start": clock("08:50"), "end": clock("12:01")}), "merge with next": edit("MERGE", "08:02", "08:46", M{"direction": "NEXT"}),
		"merge with previous": edit("MERGE", "12:02", "12:46", M{"direction": "PREVIOUS"}), "remove": edit("CLEAR", "08:46", "12:01", M{"resolution": "GAP"}),
		"remove, longer before": edit("CLEAR", "08:46", "12:01", M{"resolution": "EXTEND_PREVIOUS"}), "remove, longer after": edit("CLEAR", "08:46", "12:01", M{"resolution": "EXTEND_NEXT"}),
		"remove, one trip": edit("CLEAR", "08:46", "12:01", M{"resolution": "MERGE"}), "split of an old version": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			before := f.contents()
			if body == nil {
				f.Exec(`INSERT INTO timeline_edits (user_id, group_id, seq, kind, anchor_start, anchor_end, affected_from, affected_to, payload, status, created_at, updated_at)
					VALUES ($1, gen_random_uuid(), 1, 'SPLIT_STAY', $2, $3, $2, $3, jsonb_build_object('splitAt', '2026-09-15T10:00:00Z', 'rightLocationName', 'Right', 'rightLatitude', 49.83, 'rightLongitude', 24.08), 'ACTIVE', now(), now())`,
					f.u.ID, clock("08:46"), clock("12:01"))
				f.u.Rebuild()
			} else {
				f.save(body)
				f.u.WaitForRebuild()
			}
			want := f.contents()
			if want == before {
				t.Fatal("the correction has changed nothing")
			}
			other, _ := f.imported("ben", f.archive())
			for _, step := range []string{"imported", "rebuilt"} {
				if got := other.contents(); got != want {
					t.Fatalf("%s:\n%s\nwant\n%s", step, got, want)
				}
				other.u.Rebuild()
			}
			mine, theirs := f.all(), other.all()
			if len(theirs) != len(mine) || theirs[0].Op != mine[0].Op || !theirs[0].Applied || theirs[0].ID == mine[0].ID || theirs[0].GroupID != mine[0].GroupID {
				t.Fatalf("corrections %+v, want %+v", theirs, mine)
			}
			other.u.Post(fmt.Sprintf("%s/%s/undo", path, theirs[0].GroupID), nil).Want(200)
			other.u.WaitForRebuild()
			if got := other.contents(); got != before {
				t.Errorf("after undoing:\n%s\nwant\n%s", got, before)
			}
		})
	}
}

func TestSeveralCorrectionsMoveTogether(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.u.Record(new(testkit.Track).Stay(office, clock("21:00"), clock("22:00")))
	f.u.Rebuild()
	f.save(edit("SET_TRIP_TYPE", "08:02", "08:46", M{"movementType": "TRAIN"}))
	f.u.WaitForRebuild()
	f.save(fill(stayed("08:16", "08:20", "Bakery")))
	f.u.WaitForRebuild()
	f.save(edit("SET_LABEL", "08:16", "08:20", M{"visitName": "Breakfast"}))
	f.u.WaitForRebuild()
	want := f.contents()
	for _, part := range []string{"Bakery Breakfast", "TRAIN"} {
		if !strings.Contains(want, part) {
			t.Fatalf("%s is missing in\n%s", part, want)
		}
	}
	other, _ := f.imported("ben", f.archive())
	if got := other.contents(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, c := range other.all() {
		if !c.Applied {
			t.Errorf("%s has no effect", c.Op)
		}
	}
}

// A correction that refers to a favorite or an address refers to that of the new account afterwards.
func TestPlacesOfCorrectionsMoveAlong(t *testing.T) {
	t.Parallel()
	for name, geocoded := range map[string]bool{"favorite": false, "address": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			var id int64
			payload := M{}
			if geocoded {
				id = testkit.Value[int64](f.Backend, `INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, request_coordinates, created_at, last_accessed_at)
					VALUES (nextval('reverse_geocoding_location_seq'), $1, 'Chosen', 'test', st_setsrid(st_makepoint($2, $3), 4326), now(), now()) RETURNING id`, f.u.ID, bakery.Lon, bakery.Lat)
				payload["geocodingId"] = id
			} else {
				id = favorite(f.u, "Chosen", bakery)
				payload["favoriteId"] = id
			}
			f.u.WaitForRebuild()
			f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Label"}))
			f.u.WaitForRebuild()
			f.save(edit("SET_PLACE", "08:46", "12:01", payload))
			f.u.WaitForRebuild()
			other, _ := f.imported("ben", f.archive())
			got := testkit.Value[string](f.Backend, `SELECT concat_ws(' ', s.location_name, s.visit_name, coalesce(p.user_id, g.user_id) = $1, coalesce(p.id, g.id) <> $3)
				FROM timeline_stays s LEFT JOIN favorite_locations p ON p.id = s.favorite_id LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id WHERE s.user_id = $1 AND s.timestamp = $2`, other.u.ID, clock("08:46"), id)
			if got != "Chosen Label t t" {
				t.Errorf("got %s", got)
			}
			f.u.Post(fmt.Sprintf("%s/%s/undo", path, f.all()[0].GroupID), nil).Want(200) // nothing to do with the other one
			f.u.WaitForRebuild()
			if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM timeline_edits WHERE user_id = $1 AND status = 'ACTIVE'`, other.u.ID); n != 2 {
				t.Errorf("%d corrections of ben are active", n)
			}
		})
	}
}

// Archives from before version 2.3 have a file for each kind of correction, some of them within each other.
func TestCorrectionsOfOldArchives(t *testing.T) {
	t.Parallel()
	f := commute(t)
	split := func(from, to string, p testkit.Place, name string, seconds int64) M {
		return M{"stayStartTime": clock(from), "stayEndTime": clock(to), "stayLatitude": p.Lat, "stayLongitude": p.Lon, "stayLocationName": name, "stayLocationNameCustom": true,
			"sourceTripTimestamp": clock("08:02"), "sourceTripDurationSeconds": seconds}
	}
	inner, outer := split("08:12", "08:14", testkit.Place{Lat: 49.839, Lon: 24.05}, "Coffee", 14*60), split("08:16", "08:20", bakery, "Bakery", 44*60)
	outer["sourceTripMovementType"] = "CAR"
	text, err := json.Marshal(M{"dataType": "timelineoverrides", "tripMovementOverrides": []M{}, "dataGapStayOverrides": []M{}, "tripStaySplitOverrides": []M{inner, outer},
		"stayNameOverrides": []M{{"stayStartTime": clock("08:46"), "stayEndTime": clock("12:01"), "locationName": "Desk"}}})
	if err != nil {
		t.Fatal(err)
	}
	old := rewrite(t, f.archive(), func(files map[string][]byte) {
		delete(files, "timeline-edits.json")
		files["timeline-overrides.json"] = text
	})
	other, job := f.imported("ben", old)
	if job["status"] != "completed" {
		t.Fatalf("got %v", job)
	}
	other.u.Rebuild()
	other.want("stay 06:00-08:01 Home, trip 08:02-08:12 CAR!, stay 08:12-08:14 Coffee, trip 08:14-08:16 CAR, stay 08:16-08:20 Bakery, trip 08:20-08:46 CAR!, stay 08:46-12:01 Office (Desk), trip 12:02-12:46 CAR, stay 12:46-18:00 Home")
	ops := map[string]int{}
	for _, c := range other.all() {
		ops[c.Op]++
		if !c.Applied {
			t.Errorf("%s %d has no effect", c.Op, c.Seq)
		}
	}
	if ops["PLACE_STAY"] != 2 || ops["SET_TRIP_TYPE"] != 2 || ops["SET_LABEL"] != 1 {
		t.Errorf("got %v", ops)
	}
	count := len(other.all())
	other.importInto(old)
	if n := len(other.all()); n != count {
		t.Errorf("%d corrections after importing twice, before %d", n, count)
	}
	for _, c := range slices.Backward(other.all()) {
		if c.Op == "PLACE_STAY" {
			other.u.Post(fmt.Sprintf("%s/%s/undo?cascade=true", path, c.GroupID), nil).Want(200)
			other.u.WaitForRebuild()
		}
	}
	if got := other.u.Draw(); strings.Contains(got, "Bakery") || strings.Contains(got, "Coffee") {
		t.Errorf("after undoing: %s", got)
	}
}

// What somebody has written down about an afternoon keeps its name and types.
func TestReconstructionsMoveToAnotherAccount(t *testing.T) {
	t.Parallel()
	f := officeDay(t)
	f.reconstruct(visit("Lunch", "BICYCLE", "WALK"))
	f.u.WaitForRebuild()
	want := f.contents()
	if !strings.Contains(want, "Lunch") || !strings.Contains(want, "BICYCLE") {
		t.Fatalf("got\n%s", want)
	}
	other, _ := f.imported("ben", f.archive())
	other.u.Rebuild()
	if got := other.contents(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// When the rebuild after an import fails, the points are there and the regular job tries again.
func TestAFailedRebuildAfterAnImportIsTriedAgain(t *testing.T) {
	t.Parallel()
	f := commute(t)
	archive, want := f.archive(), f.contents()
	f.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$`)
	f.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON timeline_trips FOR EACH ROW EXECUTE FUNCTION refuse()`)
	ben := f.User("ben")
	other := &fixture{f.Backend, t, ben}
	body, contentType := form(archive)
	id := testkit.JSON[M](ben.PostBody("/imports", contentType, body).Want(200))
	if inner, ok := id["job"].(M); ok {
		id = inner
	}
	f.Eventually("the import has ended", func() bool {
		status := testkit.JSON[M](ben.Get("/imports/" + id["importJobId"].(string)).Want(200))["status"]
		return status == "completed" || status == "failed"
	})
	f.Eventually("the rebuild has failed", func() bool {
		return testkit.Value[int](f.Backend, `SELECT coalesce(max(failed_attempts), 0)::int FROM timeline_rebuild_requests WHERE user_id = $1`, ben.ID) > 0
	})
	if r := ben.PendingRebuild(); r == nil || r.After(clock("06:00")) {
		t.Errorf("to be rebuilt from %v", r)
	}
	f.Exec(`DROP TRIGGER refuse ON timeline_trips`)
	f.Exec(`UPDATE timeline_rebuild_requests SET last_failed_at = NULL, failed_attempts = 0`) // the job would wait some time after a failure
	ben.Update()
	if got := other.contents(); got != want || ben.PendingRebuild() != nil {
		t.Errorf("got\n%s\nwant\n%s\nstill to be rebuilt from %v", got, want, ben.PendingRebuild())
	}
}

func form(archive []byte) (body []byte, contentType string) {
	var out bytes.Buffer
	w := multipart.NewWriter(&out)
	w.WriteField("format", "geopulse")
	part, _ := w.CreateFormFile("file", "a.zip")
	part.Write(archive)
	w.Close()
	return out.Bytes(), w.FormDataContentType()
}
