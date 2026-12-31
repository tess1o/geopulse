package correction_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// everything is all that a correction may change for a user.
func (f *fixture) everything(u *testkit.User) string {
	f.t.Helper()
	return testkit.Value[string](f.Backend, `SELECT jsonb_build_object(
		'edits', (SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM timeline_edits e WHERE user_id = $1),
		'effects', (SELECT jsonb_agg(to_jsonb(a) ORDER BY a.correction_id, a.target_id) FROM timeline_correction_effects a JOIN timeline_edits e ON e.id = a.correction_id WHERE e.user_id = $1),
		'stays', (SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM timeline_stays s WHERE user_id = $1),
		'trips', (SELECT jsonb_agg(to_jsonb(t) ORDER BY id) FROM timeline_trips t WHERE user_id = $1),
		'gaps', (SELECT jsonb_agg(to_jsonb(g) ORDER BY id) FROM timeline_data_gaps g WHERE user_id = $1),
		'rebuilds', (SELECT jsonb_agg(to_jsonb(r)) FROM timeline_rebuild_requests r WHERE user_id = $1))::text`, u.ID)
}

// unchanged wants both the preview and the correction to be refused without a trace.
func (f *fixture) unchanged(what string, u *testkit.User, body any, code, detail string) {
	f.t.Helper()
	before := f.everything(u)
	for _, end := range []string{"/preview", ""} {
		r := u.Post(path+end, body)
		if r.Status != 400 || !strings.Contains(string(r.Body), code) || !strings.Contains(string(r.Body), detail) {
			f.t.Errorf("%s%s: %d %s", what, end, r.Status, r.Body)
		}
	}
	if f.everything(u) != before {
		f.t.Errorf("%s: something was written", what)
	}
}

const invalidRequest = "INVALID_TIMELINE_REQUEST"

func TestRequestsThatAreRefusedWriteNothing(t *testing.T) {
	t.Parallel()
	f := commute(t)
	valid := edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Valid"})
	with := func(changes M) M {
		body := maps.Clone(valid)
		for name, value := range changes {
			if value == "missing" {
				delete(body, name)
			} else {
				body[name] = value
			}
		}
		return body
	}
	for _, field := range []string{"op", "anchorStart", "anchorEnd"} {
		f.unchanged("without "+field, f.u, with(M{field: "missing"}), invalidRequest, "")
		f.unchanged(field+" is null", f.u, with(M{field: nil}), invalidRequest, "")
	}
	for name, changes := range map[string]M{
		"no time":                   {"anchorEnd": clock("08:46")},
		"the end is before":         {"anchorEnd": clock("08:45")},
		"no affected time":          {"affectedFrom": clock("08:46"), "affectedTo": clock("08:46")},
		"affected end is before":    {"affectedFrom": clock("08:46"), "affectedTo": clock("08:45")},
		"no name":                   {"payload": M{}},
		"nothing at that time":      {"anchorStart": clock("20:00").AddDate(-1, 0, 0), "anchorEnd": clock("21:00").AddDate(-1, 0, 0)},
		"times in the wrong order":  {"op": "RESIZE", "payload": between("12:01", "08:46")},
		"a type that is not known":  {"op": "SET_TRIP_TYPE", "payload": M{"movementType": "INVALID"}},
		"no place":                  {"op": "SET_PLACE", "payload": M{}},
		"a place that is not there": {"op": "PLACE_STAY", "payload": M{"latitude": 91, "longitude": 30}},
		"half of a coordinate":      {"op": "SET_PLACE", "payload": M{"latitude": 50}},
		"a trip without ends":       {"op": "PLACE_TRIP", "payload": M{"movementType": "WALK"}},
	} {
		f.unchanged(name, f.u, with(changes), invalidRequest, "")
	}
	for _, prefix := range []string{"", "start", "end"} {
		op, favorite, address := "SET_PLACE", "favoriteId", "geocodingId"
		if prefix != "" {
			op, favorite, address = "PLACE_TRIP", prefix+"FavoriteId", prefix+"GeocodingId"
		}
		f.unchanged("two places in "+favorite, f.u, with(M{"op": op, "payload": M{favorite: 1, address: 2, "movementType": "WALK",
			"startLatitude": 50.0, "startLongitude": 30.0, "endLatitude": 51.0, "endLongitude": 31.0}}), invalidRequest, "cannot reference both")
	}
	f.unchanged("longer before the first event", f.u, edit("CLEAR", "06:00", "08:01", M{"resolution": "EXTEND_PREVIOUS"}), invalidRequest, "")
	f.unchanged("not a time", f.u, with(M{"op": "RESIZE", "payload": M{"start": "not-a-timestamp", "end": clock("12:01")}}), invalidRequest, "")
	f.unchanged("not an object", f.u, with(M{"payload": []string{"not-an-object"}}), invalidRequest, "")
	f.Anonymous().Post(path+"/preview", valid).WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestGapThatGoesOnCannotBeFilledCompletely(t *testing.T) {
	t.Parallel()
	for op, payload := range map[string]M{
		"PLACE_STAY": {"locationName": "Cafe", "locationNameCustom": true, "latitude": 50.0, "longitude": 30.0},
		"PLACE_TRIP": {"movementType": "WALK", "startLatitude": 50.0, "startLongitude": 30.0, "endLatitude": 50.1, "endLongitude": 30.1},
	} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			f := commute(t)
			end := testkit.Value[time.Time](f.Backend, `SELECT max(end_time) FROM timeline_data_gaps`)
			body := M{"op": op, "anchorStart": clock("18:00"), "anchorEnd": end, "payload": payload}
			if p := f.preview(body); !p.warns("ONGOING_GAP") {
				t.Errorf("warnings = %+v", p.Warnings)
			}
			f.refused(body, 409, "TIMELINE_EDIT_CONFLICT")
			body["anchorEnd"] = clock("19:00") // a part that is over
			f.save(body)
			f.u.Record(new(testkit.Track).Stay(home, clock("20:00"), clock("21:00")))
			f.u.Update()
			body["anchorStart"], body["anchorEnd"] = clock("19:00"), clock("20:00")
			f.save(body)
			if got := f.u.Draw(); strings.Contains(got, "gap") {
				t.Errorf("timeline = %s", got)
			}
		})
	}
}

func TestWhatACorrectionShowsAndRemembers(t *testing.T) {
	t.Parallel()
	f := commute(t)
	body := edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Quiet morning"})
	events := testkit.JSON[M](f.u.Post(path+"/preview", body).Want(200))["events"].([]any)
	if i := slices.IndexFunc(events, func(e any) bool { return e.(M)["label"] == "Quiet morning" }); i < 0 || events[i].(M)["locationName"] != "Office" {
		t.Errorf("preview = %v", events)
	}
	saved := testkit.JSON[M](f.u.Post(path, body).Want(200))
	before := saved["edits"].([]any)[0].(M)["beforeValues"].(M)
	if before["locationName"] != "Office" || before["start"] != "2026-09-15T08:46:00Z" || saved["timelineJobId"] == nil {
		t.Errorf("answer = %v", saved)
	}
	f.u.WaitForRebuild()
	first := testkit.JSON[answer](f.u.Post(path, edit("PLACE_STAY", "14:00", "14:30", M{"locationName": "Walk", "locationNameCustom": true, "latitude": 49.8, "longitude": 24.0})).Want(200))
	f.u.WaitForRebuild()
	for query, want := range map[string]int{"": 2, "?from=2026-09-15T00:00:00Z&to=2026-09-15T23:59:00Z": 2, "?from=2026-09-15T13:30:00Z&to=2026-09-15T15:00:00Z": 1, "?from=2026-09-16T00:00:00Z&to=2026-09-17T00:00:00Z": 0} {
		if n := len(testkit.JSON[[]correction](f.u.Get(path + query).Want(200))); n != want {
			t.Errorf("%s: %d corrections, want %d", query, n, want)
		}
	}
	undone := testkit.JSON[answer](f.u.Post(fmt.Sprintf("%s/%s/undo", path, first.GroupID), nil).Want(200))
	if undone.GroupID != first.GroupID || len(undone.Edits) != 1 || undone.Edits[0].Status != "UNDONE" {
		t.Errorf("undone = %+v", undone)
	}
	f.u.WaitForRebuild()

	ben := f.User("ben")
	ben.Post(fmt.Sprintf("%s/%s/restore", path, first.GroupID), nil).WantProblem(404, "TIMELINE_EDIT_NOT_FOUND")
	f.unchanged("the timeline of another user", ben, body, invalidRequest, "")
}

func TestWhichCorrectionsReplaceOthers(t *testing.T) {
	t.Parallel()
	f := commute(t)
	place := f.save(edit("SET_PLACE", "08:46", "12:01", M{"latitude": 49.8, "longitude": 24.1, "locationName": "Independent", "locationNameCustom": true}))
	first := f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "First"}))
	neighbor := edit("SET_LABEL", "12:46", "18:00", M{"visitName": "Neighbor"})
	neighbor["affectedFrom"], neighbor["affectedTo"] = clock("08:46"), clock("18:00")
	other := f.save(neighbor)
	for _, a := range []answer{place, first, other} {
		f.wantStatus(a, "IN_EFFECT", true)
	}
	second := f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Second"}))
	f.wantStatus(first, "REPLACED", false)
	f.wantStatus(place, "IN_EFFECT", true)
	f.wantStatus(other, "IN_EFFECT", true)

	f.undo(second)
	f.undo(first)
	f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Third"}))
	f.u.Post(fmt.Sprintf("%s/%s/restore", path, first.GroupID), nil).WantProblem(409, "TIMELINE_EDIT_CONFLICT")

	// A stop in a stay with other times needs neither of them
	resized := f.save(edit("RESIZE", "12:46", "18:00", between("12:46", "17:30")))
	stop := f.save(edit("PLACE_STAY", "13:00", "13:10", M{"latitude": 50.45, "longitude": 30.52, "locationName": "Lunch", "locationNameCustom": true}))
	if c := f.of(stop); c.BeforeValues != nil {
		t.Errorf("the stop was made on %+v", c.BeforeValues)
	}
	f.undo(resized)
	f.wantStatus(resized, "UNDONE", false)
	f.wantStatus(stop, "IN_EFFECT", true)
	f.undo(stop)
}

// Places are looked up by the server, and must be those of the user.
func TestPlacesInCorrections(t *testing.T) {
	t.Parallel()
	f := commute(t)
	ben := f.User("ben")
	cabin := testkit.Value[int64](f.Backend, `INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Cabin', 'POINT', st_setsrid(st_makepoint(31.2, 51.2), 4326)) RETURNING id`, f.u.ID)
	place := func(u *testkit.User, isFavorite bool) int64 {
		if isFavorite {
			return testkit.Value[int64](f.Backend, `INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Chosen', 'POINT', st_setsrid(st_makepoint(31, 51), 4326)) RETURNING id`, u.ID)
		}
		return testkit.Value[int64](f.Backend, `INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, request_coordinates, created_at)
			VALUES (nextval('reverse_geocoding_location_seq'), $1, 'Chosen', 'test', st_setsrid(st_makepoint(31, 51), 4326), now()) RETURNING id`, u.ID)
	}

	body := M{"op": "SET_PLACE", "anchorStart": clock("08:46"), "anchorEnd": clock("12:01"), "favoriteId": cabin}
	if p := f.preview(body); !slices.ContainsFunc(p.Events, func(e struct {
		Type, Label string
		Start, End  time.Time
	}) bool {
		return e.Label == "Cabin"
	}) {
		t.Errorf("preview = %+v", p.Events)
	}
	payload := testkit.JSON[M](f.u.Post(path, body).Want(200))["edits"].([]any)[0].(M)["payload"].(M)
	if payload["latitude"] != 51.2 || payload["longitude"] != 31.2 {
		t.Errorf("payload = %v", payload)
	}
	f.u.WaitForRebuild()

	trip := edit("PLACE_TRIP", "14:00", "14:30", M{"movementType": "WALK", "startFavoriteId": cabin, "endLatitude": 51.3, "endLongitude": 31.3})
	payload = testkit.JSON[M](f.u.Post(path, trip).Want(200))["edits"].([]any)[0].(M)["payload"].(M)
	if payload["startLatitude"] != 51.2 || payload["startLongitude"] != 31.2 {
		t.Errorf("payload = %v", payload)
	}
	f.u.WaitForRebuild()

	for i, key := range []string{"favoriteId", "startFavoriteId", "endFavoriteId", "geocodingId", "startGeocodingId", "endGeocodingId"} {
		isFavorite := strings.HasSuffix(key, "avoriteId")
		own, foreign := place(f.u, isFavorite), place(ben, isFavorite)
		op, start, end := "SET_PLACE", "08:46", "12:01"
		values := M{}
		if strings.HasPrefix(key, "start") || strings.HasPrefix(key, "end") {
			op, start, end = "PLACE_TRIP", fmt.Sprintf("15:%d0", i), fmt.Sprintf("15:%d5", i)
			values = M{"movementType": "WALK", "startLatitude": 50.0, "startLongitude": 30.0, "endLatitude": 51.0, "endLongitude": 31.0}
		}
		values[key] = foreign
		f.unchanged(key+" of another user", f.u, edit(op, start, end, values), invalidRequest, "not found or access denied")
		values[key] = own
		before := f.everything(f.u)
		f.preview(edit(op, start, end, values))
		if f.everything(f.u) != before {
			t.Errorf("%s: the preview has written something", key)
		}
		f.save(edit(op, start, end, values))
	}
}

func TestNoCorrectionDuringARebuild(t *testing.T) {
	t.Parallel()
	f := commute(t)
	a := f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Original"}))
	undone := f.save(edit("SET_LABEL", "12:46", "18:00", M{"visitName": "Undone"}))
	f.undo(undone)
	ben := f.User("ben")
	ben.Record(new(testkit.Track).Stay(home, clock("08:00"), clock("12:00")))
	ben.Rebuild()
	before := f.everything(f.u)

	tx, err := f.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, f.u.ID); err != nil {
		t.Fatal(err)
	}
	label := edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Rejected"})
	f.u.Post(path, label).WantProblem(409, "TIMELINE_REGENERATION_IN_PROGRESS")
	f.u.Post(fmt.Sprintf("%s/%s/undo", path, a.GroupID), nil).WantProblem(409, "TIMELINE_REGENERATION_IN_PROGRESS")
	f.u.Post(fmt.Sprintf("%s/%s/restore", path, undone.GroupID), nil).WantProblem(409, "TIMELINE_REGENERATION_IN_PROGRESS")
	ben.Post(path, edit("SET_LABEL", "08:00", "12:00", M{"visitName": "Independent"})).Want(200)
	if f.everything(f.u) != before {
		t.Error("something was written")
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.save(label)
}
