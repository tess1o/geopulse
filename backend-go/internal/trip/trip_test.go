package trip_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type trip struct {
	ID                       int64
	TimelineLabelID          *int64
	Name, Status, AccessRole string
	StartTime, EndTime       *time.Time
	Color, Notes             *string
	IsOwner                  bool
}

func (t trip) path() string { return fmt.Sprintf("/trips/%d", t.ID) }

func create(u *testkit.User, body M) trip {
	return testkit.JSON[trip](u.Post("/trips", body).Want(201))
}

// dated is a trip from one day to another, such as "2026-02-01".
func dated(name, from, to string) M {
	return M{"name": name, "startTime": from + "T00:00:00Z", "endTime": to + "T00:00:00Z"}
}

func names(r *testkit.Response) (names []string) {
	for _, t := range testkit.JSON[[]trip](r.Want(200)) {
		names = append(names, t.Name)
	}
	return names
}

func befriend(b *testkit.Backend, one, two *testkit.User) {
	b.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, one.ID, two.ID)
}

func TestTripsAndTheirLabels(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	label := func(tr trip) string {
		t.Helper()
		return testkit.Value[string](b, `SELECT coalesce((SELECT concat_ws(' ', name, start_time AT TIME ZONE 'UTC', end_time AT TIME ZONE 'UTC', source, color) FROM timeline_labels WHERE id = $1), 'none')`, tr.TimelineLabelID)
	}
	ideas := create(anna, M{"name": " Future ideas ", "color": "#FF6B6B", "notes": "Bucket list"})
	if ideas.Name != "Future ideas" || ideas.Status != "UNPLANNED" || ideas.StartTime != nil || ideas.TimelineLabelID != nil || !ideas.IsOwner || ideas.AccessRole != "OWNER" {
		t.Errorf("without dates: %+v", ideas)
	}
	berlin := create(anna, dated("Berlin", "2099-06-01", "2099-06-05"))
	if berlin.Status != "UPCOMING" || label(berlin) != "Berlin 2099-06-01 00:00:00 2099-06-05 00:00:00 trip" {
		t.Errorf("%+v with the label %s", berlin, label(berlin))
	}
	past := create(anna, dated("Past", "2020-01-01", "2020-01-05"))
	active := create(anna, M{"name": "Now", "startTime": time.Now().Add(-time.Hour), "endTime": time.Now().Add(time.Hour)})
	for status, want := range map[string]string{"": "Berlin Now Past Future ideas", "all": "Berlin Now Past Future ideas", "unplanned": "Future ideas", "UPCOMING": "Berlin", "ACTIVE": "Now", "COMPLETED": "Past", "CANCELLED": ""} {
		if got := strings.Join(names(anna.Get("/trips?status="+status)), " "); got != want {
			t.Errorf("status %q: %s", status, got)
		}
	}
	anna.Get("/trips?status=SOON").WantProblem(400, "INVALID_TRIP_REQUEST")

	change := func(tr trip, body M) trip { return testkit.JSON[trip](anna.Put(tr.path(), body).Want(200)) }
	// Dates can be added to a trip but not taken away
	ideas = change(ideas, dated("Planned", "2099-08-01", "2099-08-07"))
	if ideas.Status != "UPCOMING" || ideas.Notes != nil || label(ideas) != "Planned 2099-08-01 00:00:00 2099-08-07 00:00:00 trip" {
		t.Errorf("planned now: %+v with the label %s", ideas, label(ideas))
	}
	anna.Put(ideas.path(), M{"name": "Ideas"}).WantProblem(400, "INVALID_TRIP_REQUEST")
	cancelled := dated("Past", "2020-01-02", "2020-01-06")
	cancelled["status"] = "CANCELLED"
	if past = change(past, cancelled); past.Status != "CANCELLED" || label(past) != "Past 2020-01-02 00:00:00 2020-01-06 00:00:00 trip" {
		t.Errorf("cancelled: %+v with the label %s", past, label(past))
	}
	if past = change(past, dated("Past", "2099-01-02", "2099-01-06")); past.Status != "CANCELLED" {
		t.Errorf("a trip that was cancelled is %s again", past.Status)
	}
	// The other way round
	anna.Put(fmt.Sprintf("/timeline-labels/%d", *berlin.TimelineLabelID), dated("Berlin again", "2020-06-01", "2020-06-05")).Want(200)
	if got := testkit.JSON[trip](anna.Get(berlin.path()).Want(200)); got.Name != "Berlin again" || got.Status != "COMPLETED" {
		t.Errorf("after its label was changed: %+v", got)
	}

	id := testkit.JSON[struct{ ID int64 }](anna.Post("/timeline-labels", dated("Rome", "2021-01-01", "2021-01-02")).Want(201)).ID
	rome := testkit.JSON[trip](anna.Post(fmt.Sprintf("/trips/from-timeline-label/%d", id), nil).Want(201))
	if rome.Name != "Rome" || *rome.TimelineLabelID != id || rome.Status != "COMPLETED" {
		t.Errorf("from a label: %+v", rome)
	}
	anna.Post(fmt.Sprintf("/trips/from-timeline-label/%d", id), nil).WantProblem(400, "INVALID_TRIP_REQUEST")
	anna.Post("/trips/from-timeline-label/999999", nil).WantProblem(404, "TIMELINE_LABEL_NOT_FOUND")
	b.User("ben").Post(fmt.Sprintf("/trips/from-timeline-label/%d", id), nil).WantProblem(404, "TIMELINE_LABEL_NOT_FOUND")

	if got := testkit.JSON[trip](anna.Delete(rome.path() + "/timeline-label").Want(200)); got.TimelineLabelID != nil || label(rome) == "none" {
		t.Errorf("unlinked: %+v", got)
	}
	anna.Delete(active.path()+"?mode=everything").WantProblem(400, "INVALID_TRIP_REQUEST")
	anna.Delete(active.path() + "?mode=unlink_only").Want(204)
	anna.Delete(ideas.path() + "?mode=DELETE_BOTH").Want(204)
	if label(active) == "none" || label(ideas) != "none" {
		t.Errorf("after deleting: %s, %s", label(active), label(ideas))
	}
	anna.Get(active.path()).WantProblem(404, "TRIP_NOT_FOUND")
}

func TestInvalidTrips(t *testing.T) {
	t.Parallel()
	anna := testkit.Start(t).User("anna")
	for name, c := range map[string]struct {
		body any
		code string
	}{
		"no name":            {M{}, "VALIDATION_FAILED"},
		"a long name":        {M{"name": strings.Repeat("x", 151)}, "VALIDATION_FAILED"},
		"a color with words": {M{"name": "x", "color": "red"}, "VALIDATION_FAILED"},
		"only a start":       {M{"name": "x", "startTime": "2099-01-01T00:00:00Z"}, "INVALID_TRIP_REQUEST"},
		"only an end":        {M{"name": "x", "endTime": "2099-01-01T00:00:00Z"}, "INVALID_TRIP_REQUEST"},
		"no time at all":     {dated("x", "2099-01-01", "2099-01-01"), "INVALID_TRIP_REQUEST"},
		"the wrong order":    {dated("x", "2099-01-02", "2099-01-01"), "INVALID_TRIP_REQUEST"},
	} {
		if r := anna.Post("/trips", c.body); r.Status != 400 || !strings.Contains(string(r.Body), c.code) {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	if got := names(anna.Get("/trips")); len(got) != 0 {
		t.Errorf("there are trips: %v", got)
	}
}

// Friends see a trip that is shared with them, and may change its plan if the owner wants that. To everybody else it does not exist.
func TestSharedTrips(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	owner, friend, other := b.User("owner"), b.User("friend"), b.User("other")
	befriend(b, owner, friend)
	shared := create(owner, dated("Shared", "2026-05-01", "2026-05-05"))
	who := fmt.Sprintf("%s/collaborators/%s", shared.path(), friend.ID)
	refused := func(u *testkit.User, method, path string, body any) {
		t.Helper()
		u.Send(method, shared.path()+path, body).WantProblem(404, "TRIP_NOT_FOUND")
	}
	reads := []string{"", "/plan-items", "/plan-items/route", "/visit-suggestions", "/summary", "/timeline", "/path"}
	for _, path := range reads {
		refused(friend, "GET", path, nil)
	}
	owner.Put(fmt.Sprintf("%s/collaborators/%s", shared.path(), other.ID), M{"accessRole": "VIEW"}).WantProblem(400, "INVALID_TRIP_REQUEST")
	owner.Put(fmt.Sprintf("%s/collaborators/%s", shared.path(), owner.ID), M{"accessRole": "VIEW"}).WantProblem(400, "INVALID_TRIP_REQUEST")
	owner.Put(who, M{"accessRole": "VIEW"}).Want(200)
	for _, path := range reads {
		friend.Get(shared.path() + path).Want(200)
		refused(other, "GET", path, nil)
	}
	if got := testkit.JSON[trip](friend.Get(shared.path()).Want(200)); got.IsOwner || got.AccessRole != "VIEW" {
		t.Errorf("the friend sees %+v", got)
	}
	refused(friend, "POST", "/plan-items", M{"title": "Cannot edit"})
	owner.Put(who, M{"accessRole": "EDIT"}).Want(200)
	stop := testkit.JSON[stop](friend.Post(shared.path()+"/plan-items", M{"title": "Now editable"}).Want(201))
	friend.Put(fmt.Sprintf("%s/plan-items/%d/visit-override", shared.path(), stop.ID), M{"action": "CONFIRM_VISITED"}).Want(200)
	// The rest is for the owner
	refused(friend, "PUT", "", dated("Mine", "2026-05-01", "2026-05-05"))
	refused(friend, "DELETE", "", nil)
	refused(friend, "GET", "/collaborators", nil)
	refused(friend, "PUT", "/collaborators/"+friend.ID.String(), M{"accessRole": "EDIT"})
	refused(friend, "DELETE", "/timeline-label", nil)
	if got := names(friend.Get("/trips")); !slices.Equal(got, []string{"Shared"}) {
		t.Errorf("the friend has %v", got)
	}
	people := testkit.JSON[[]struct{ FullName, AccessRole string }](owner.Get(shared.path() + "/collaborators").Want(200))
	if len(people) != 1 || people[0].FullName != "friend" || people[0].AccessRole != "EDIT" {
		t.Errorf("shared with %+v", people)
	}

	b.Exec(`DELETE FROM user_friends`)
	refused(friend, "GET", "", nil)
	befriend(b, owner, friend)
	owner.Delete(who).Want(204)
	refused(friend, "GET", "", nil)
	if got := names(friend.Get("/trips")); len(got) != 0 {
		t.Errorf("the friend still has %v", got)
	}
}

func TestAPITokensOfTrips(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	reader := anna.WithAPIToken("read")
	reader.Get("/trips").Want(200)
	reader.Post("/trips", M{"name": "x"}).Want(403)
	reader.Post("/trip-planning/reconstructions/commit", M{}).Want(403)
	reader.Post("/trip-planning/reconstructions/preview", M{}).WantProblem(400, "VALIDATION_FAILED")
	b.Anonymous().Get("/trips").WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestSummaryTimelineAndPath(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	taken := create(anna, dated("Madrid", "2026-01-01", "2026-01-03"))
	b.Exec(`INSERT INTO trip_plan_items (trip_id, title, order_index, is_visited) VALUES ($1, 'a', 0, true), ($1, 'b', 1, true), ($1, 'c', 2, false)`, taken.ID)
	b.Exec(`INSERT INTO favorite_locations (id, user_id, name, type, geometry) VALUES (900, $1, 'Hotel', 'POINT', st_setsrid(st_makepoint(-3.7, 40.4), 4326)), (901, $1, 'Museum', 'POINT', st_setsrid(st_makepoint(-3.6, 40.4), 4326))`, anna.ID)
	// The first stay began before the trip, and the last one after it
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, created_at, last_updated)
		SELECT $1, v.at::timestamptz, 3600, st_setsrid(st_makepoint(-3.7, 40.4), 4326), 'x', v.favorite, now(), now()
		FROM (VALUES ('2025-12-31 23:30Z', 900), ('2026-01-01 08:00Z', 900), ('2026-01-01 13:00Z', 900), ('2026-01-02 11:00Z', 901), ('2026-01-03 11:00Z', 901)) v(at, favorite)`, anna.ID)
	b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
		SELECT $1, v.at::timestamptz, v.seconds, v.meters, st_setsrid(st_makepoint(-3.7, 40.4), 4326), st_setsrid(st_makepoint(-3.6, 40.4), 4326), 'CAR', now(), now()
		FROM (VALUES ('2026-01-01 09:30Z', 300, 1000), ('2026-01-02 10:30Z', 600, 2300), ('2026-01-04 10:30Z', 600, 2300)) v(at, seconds, meters)`, anna.ID)
	type summary struct {
		TripName, Status                                               string
		PlanItemsTotal, PlanItemsVisited, TimelineStays, TimelineTrips int
		PlanCompletionRate                                             float64
		TotalDistanceMeters, TotalTripDurationSeconds                  int
		ActualPlacesCount                                              int
	}
	if got := testkit.JSON[summary](anna.Get(taken.path() + "/summary").Want(200)); got != (summary{"Madrid", "COMPLETED", 3, 2, 4, 2, 66.66666666666667, 3300, 900, 2}) {
		t.Errorf("got %+v", got)
	}
	ideas := create(anna, M{"name": "Ideas"})
	b.Exec(`INSERT INTO trip_plan_items (trip_id, title, order_index, is_visited) VALUES ($1, 'a', 0, false)`, ideas.ID)
	if got := testkit.JSON[summary](anna.Get(ideas.path() + "/summary").Want(200)); got != (summary{TripName: "Ideas", Status: "UNPLANNED", PlanItemsTotal: 1}) {
		t.Errorf("without dates: %+v", got)
	}

	type timeline struct {
		Stays, Trips, DataGaps []struct{ Timestamp time.Time }
	}
	count := func(path string) string {
		t.Helper()
		got := testkit.JSON[timeline](anna.Get(path).Want(200))
		if got.Stays == nil || got.Trips == nil || got.DataGaps == nil {
			t.Errorf("%s: a list is null", path)
		}
		return fmt.Sprint(len(got.Stays), len(got.Trips))
	}
	for path, want := range map[string]string{taken.path() + "/timeline": "4 2", taken.path() + "/timeline?from=2026-01-02T00:00:00Z": "1 1", ideas.path() + "/timeline": "0 0"} {
		if got := count(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	path := testkit.JSON[struct {
		Points, Segments []any
		PointCount       int
	}](anna.Get(ideas.path() + "/path").Want(200))
	if path.Points == nil || path.Segments == nil || len(path.Points)+path.PointCount != 0 {
		t.Errorf("without dates: %+v", path)
	}
	for _, period := range []string{"from=2025-12-31T00:00:00Z", "to=2026-01-04T00:00:00Z", "from=2026-01-02T00:00:00Z&to=2026-01-01T12:00:00Z", "from=yesterday"} {
		anna.Get(taken.path()+"/timeline?"+period).WantProblem(400, "INVALID_TRIP_REQUEST")
		anna.Get(taken.path()+"/path?"+period).WantProblem(400, "INVALID_TRIP_REQUEST")
	}
}

// Two changes of a trip do not get in each other's way: the second one sees what the first has done.
func TestChangesOfATripWaitForEachOther(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	tr := create(anna, dated("Trip", "2026-02-01", "2026-02-03"))
	first := addStop(anna, tr, M{"title": "First"})
	done := make(chan *testkit.Response)
	err := pg.InTx(t.Context(), b.DB, func(tx pg.DB) error {
		if _, err := tx.Exec(t.Context(), `SELECT FROM trips WHERE id = $1 FOR NO KEY UPDATE`, tr.ID); err != nil {
			return err
		}
		go func() { done <- anna.Put(tr.path()+"/plan-items/order", M{"items": []M{{"id": first.ID}}}) }()
		b.WaitUntilBlocked(tx)
		_, err := tx.Exec(t.Context(), `INSERT INTO trip_plan_items (trip_id, title, order_index) VALUES ($1, 'Second', 1)`, tr.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	(<-done).WantProblem(400, "INVALID_TRIP_PLAN_ITEM") // the list does not have the second stop
}
