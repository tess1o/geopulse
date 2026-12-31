package friend_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const (
	friends     = "/friends"
	invitations = "/friend-invitations"
)

type fixture struct {
	*testkit.Backend
	t               *testing.T
	anna, ben, cleo *testkit.User
}

func start(t *testing.T) fixture {
	t.Parallel()
	b := testkit.Start(t)
	return fixture{b, t, b.User("anna"), b.User("ben"), b.User("cleo")}
}

type invitation struct {
	ID                                         int64
	SenderID, ReceiverID                       uuid.UUID
	SenderName, ReceiverName, InvitationStatus string
}

func (f fixture) invite(from, to *testkit.User) string {
	f.t.Helper()
	i := testkit.JSON[invitation](from.Post(invitations, M{"receiverEmail": strings.ToUpper(to.Email)}).Want(201))
	if i.SenderID != from.ID || i.ReceiverID != to.ID || i.InvitationStatus != "PENDING" || i.SenderName != from.Email || i.ReceiverName != to.Email {
		f.t.Fatalf("got %+v", i)
	}
	return fmt.Sprint(invitations, "/", i.ID)
}

func (f fixture) connect(a, b *testkit.User) {
	f.t.Helper()
	b.Post(f.invite(a, b)+"/accept", nil).Want(200)
}

func pending(u *testkit.User, side string) int {
	return len(testkit.JSON[[]invitation](u.Get(invitations + "/" + side).Want(200)))
}

type friend struct {
	FriendID                                       uuid.UUID
	FullName, Email, Avatar, LastLocation          string
	LastSeen                                       *time.Time
	LastLatitude, LastBattery, LastAccuracy        *float64
	LatestActivityType                             *string
	LatestActivityDurationSeconds                  int
	FriendSharesLiveLocation, FriendSharesTimeline bool
}

func list(u *testkit.User) []friend { return testkit.JSON[[]friend](u.Get(friends).Want(200)) }

func at(u *testkit.User) string { return friends + "/" + u.ID.String() }

func shareLocation(owner, viewer *testkit.User, on bool) {
	owner.Put(at(viewer)+"/permissions/live", M{"shareLiveLocation": on}).Want(200)
}

func (f fixture) point(u *testkit.User, at time.Time) {
	f.t.Helper()
	f.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, battery, velocity, altitude, source_type, created_at)
		VALUES ($1, 'x', st_setsrid(st_makepoint(30.52, 50.45), 4326), $2, 12.5, 81, 1, 100, 'OWNTRACKS', now())`, u.ID, at)
}

func TestInvitations(t *testing.T) {
	f := start(t)
	first := f.invite(f.anna, f.ben)
	if pending(f.anna, "sent") != 1 || pending(f.ben, "received") != 1 || pending(f.ben, "sent") != 0 || pending(f.cleo, "received") != 0 {
		t.Error("the invitation is not in the lists")
	}
	for _, c := range []struct {
		who    *testkit.User
		email  string
		status int
		code   string
	}{
		{f.anna, "nobody@example.com", 404, "FRIEND_INVITATION_RECIPIENT_NOT_FOUND"}, {f.anna, f.anna.Email, 400, "INVALID_FRIEND_INVITATION"},
		{f.anna, f.ben.Email, 400, "INVALID_FRIEND_INVITATION"}, {f.ben, f.anna.Email, 400, "INVALID_FRIEND_INVITATION"},
		{f.anna, "", 400, "VALIDATION_FAILED"}, {f.anna, "x", 400, "VALIDATION_FAILED"},
	} {
		c.who.Post(invitations, M{"receiverEmail": c.email}).WantProblem(c.status, c.code)
	}
	f.cleo.Post(first+"/accept", nil).WantProblem(403, "FRIEND_INVITATION_ACCESS_DENIED")
	f.anna.Post(first+"/accept", nil).WantProblem(403, "FRIEND_INVITATION_ACCESS_DENIED")
	f.ben.Delete(first).WantProblem(403, "FRIEND_INVITATION_ACCESS_DENIED")
	f.ben.Post(invitations+"/999/reject", nil).WantProblem(404, "FRIEND_INVITATION_NOT_FOUND")
	status := func(r *testkit.Response) string { return testkit.JSON[invitation](r.Want(200)).InvitationStatus }
	if got := status(f.ben.Post(first+"/reject", nil)); got != "REJECTED" {
		t.Errorf("got %s", got)
	}
	f.ben.Post(first+"/accept", nil).WantProblem(409, "FRIEND_INVITATION_WRONG_STATUS")
	if got := status(f.anna.Delete(f.invite(f.anna, f.ben))); got != "CANCELLED" {
		t.Errorf("got %s", got)
	}
	if got := status(f.anna.Post(f.invite(f.ben, f.anna)+"/accept", nil)); got != "ACCEPTED" {
		t.Errorf("got %s", got)
	}
	if a, b := list(f.anna), list(f.ben); len(a) != 1 || a[0].FriendID != f.ben.ID || len(b) != 1 || b[0].FriendID != f.anna.ID {
		t.Errorf("got %+v and %+v", a, b)
	}
	f.anna.Post(invitations, M{"receiverEmail": f.ben.Email}).WantProblem(400, "INVALID_FRIEND_INVITATION")
	if pending(f.anna, "received")+pending(f.anna, "sent") != 0 {
		t.Error("an invitation is left")
	}
}

func TestAnInvitationIsAnsweredOnce(t *testing.T) {
	f := start(t)
	path := f.invite(f.anna, f.ben)
	tx, err := f.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM friend_invitations FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 2)
	go func() { done <- f.ben.Post(path+"/accept", nil).Status }()
	go func() { done <- f.anna.Delete(path).Status }()
	f.WaitUntilBlocked(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := []int{<-done, <-done}; !slices.Contains(got, 200) || !slices.Contains(got, 409) {
		t.Errorf("got %v", got)
	}
}

func TestFriendsShowWhatTheyShare(t *testing.T) {
	f := start(t)
	f.connect(f.anna, f.ben)
	seen := time.Date(2026, 3, 6, 17, 5, 34, 0, time.UTC)
	f.point(f.ben, seen)
	f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
		VALUES ($1, $2, 300, st_setsrid(st_makepoint(30.52, 50.45), 4326), 'x', now(), now())`, f.ben.ID, seen.Add(-time.Hour))
	hidden := list(f.anna)[0]
	if hidden.FullName != "ben" || hidden.LastLocation != "N/A" || hidden.LastSeen != nil || hidden.LastBattery != nil || hidden.LastAccuracy != nil ||
		hidden.LatestActivityType != nil || hidden.FriendSharesLiveLocation {
		t.Errorf("got %+v", hidden)
	}
	f.anna.Get(at(f.ben)+"/location").WantProblem(403, "FRIEND_LOCATION_ACCESS_DENIED")
	f.anna.Get(at(f.cleo)+"/location").WantProblem(403, "FRIEND_LOCATION_ACCESS_DENIED")

	shareLocation(f.ben, f.anna, true)
	shown := list(f.anna)[0]
	if !shown.LastSeen.Equal(seen) || *shown.LastBattery != 81 || *shown.LastAccuracy != 12.5 || *shown.LastLatitude != 50.45 || *shown.LatestActivityType != "STAY" ||
		shown.LatestActivityDurationSeconds != 300 || !shown.FriendSharesLiveLocation || shown.FriendSharesTimeline || !strings.HasPrefix(shown.LastLocation, "Kyiv") {
		t.Errorf("got %+v", shown)
	}
	// The place has the name the viewer has given it.
	f.anna.Post("/favorites/points", M{"name": "Ben's home", "lat": 50.45, "lon": 30.52}).Want(201)
	if got := list(f.anna)[0].LastLocation; got != "Ben's home" {
		t.Errorf("got %s", got)
	}
	location := testkit.JSON[struct {
		UserID              uuid.UUID
		Latitude, Longitude float64
	}](f.anna.Get(at(f.ben) + "/location").Want(200))
	if location.UserID != f.ben.ID || location.Latitude != 50.45 || location.Longitude != 30.52 {
		t.Errorf("got %+v", location)
	}
	f.ben.Get(at(f.anna)+"/location").WantProblem(403, "FRIEND_LOCATION_ACCESS_DENIED")
	shareLocation(f.anna, f.ben, true)
	f.ben.Get(at(f.anna)+"/location").WantProblem(404, "FRIEND_LOCATION_NOT_FOUND")
}

func TestPermissions(t *testing.T) {
	f := start(t)
	f.connect(f.anna, f.ben)
	type permissions struct {
		UserID, FriendID                 uuid.UUID
		ShareTimeline, ShareLiveLocation bool
	}
	path := at(f.ben) + "/permissions"
	get := func(r *testkit.Response) permissions { return testkit.JSON[permissions](r.Want(200)) }
	if got := get(f.anna.Get(path)); got != (permissions{f.anna.ID, f.ben.ID, false, false}) {
		t.Errorf("got %+v", got)
	}
	if got := get(f.anna.Put(path, M{"shareTimeline": true})); got != (permissions{f.anna.ID, f.ben.ID, true, false}) {
		t.Errorf("got %+v", got)
	}
	if got := get(f.anna.Put(path+"/live", M{"shareLiveLocation": true})); got != (permissions{f.anna.ID, f.ben.ID, true, true}) {
		t.Errorf("got %+v", got)
	}
	if got := testkit.JSON[[]permissions](f.anna.Get(friends + "/permissions").Want(200)); len(got) != 1 || !got[0].ShareTimeline {
		t.Errorf("got %+v", got)
	}
	if got := list(f.ben)[0]; !got.FriendSharesTimeline || !got.FriendSharesLiveLocation {
		t.Errorf("got %+v", got)
	}
	f.anna.Put(path, M{}).WantProblem(400, "VALIDATION_FAILED")
	f.anna.Put(path+"/live", M{"shareTimeline": true}).WantProblem(400, "VALIDATION_FAILED")
	f.anna.Get(at(f.cleo)+"/permissions").WantProblem(404, "FRIEND_RELATIONSHIP_NOT_FOUND")
	f.anna.Put(at(f.cleo)+"/permissions", M{"shareTimeline": true}).WantProblem(404, "FRIEND_RELATIONSHIP_NOT_FOUND")
	f.anna.Get(friends+"/not-a-uuid/permissions").WantProblem(400, "INVALID_FRIEND_ID")

	// Who becomes friends again starts from nothing.
	f.ben.Delete(at(f.anna)).Want(204)
	f.ben.Delete(at(f.anna)).WantProblem(404, "FRIEND_RELATIONSHIP_NOT_FOUND")
	if len(list(f.anna))+len(list(f.ben)) != 0 {
		t.Error("still friends")
	}
	f.connect(f.ben, f.anna)
	if got := get(f.anna.Get(path)); got.ShareTimeline || got.ShareLiveLocation {
		t.Errorf("got %+v", got)
	}
}

func TestTrails(t *testing.T) {
	f := start(t)
	f.connect(f.anna, f.ben)
	f.connect(f.anna, f.cleo)
	shareLocation(f.ben, f.anna, true)
	latest := time.Now().UTC().Truncate(time.Second).Add(-10 * 24 * time.Hour)
	f.point(f.ben, latest.Add(-30*24*time.Hour))
	f.point(f.ben, latest.Add(-50*time.Minute))
	f.point(f.ben, latest)
	f.point(f.cleo, latest)
	type trail struct {
		FriendID uuid.UUID
		Points   []struct{ Timestamp time.Time }
	}
	trails := func(query string) []trail {
		return testkit.JSON[[]trail](f.anna.Get(friends + "/trails" + query).Want(200))
	}
	if got := trails(""); len(got) != 1 || got[0].FriendID != f.ben.ID || len(got[0].Points) != 2 || !got[0].Points[1].Timestamp.Equal(latest) {
		t.Errorf("got %+v", got)
	}
	if got := trails("?minutes=10"); len(got) != 1 || len(got[0].Points) != 1 {
		t.Errorf("got %+v", got)
	}
	for _, minutes := range []string{"0", "-1", "1441"} {
		f.anna.Get(friends+"/trails?minutes="+minutes).WantProblem(400, "INVALID_FRIEND_TRAIL_RANGE")
	}
	shareLocation(f.ben, f.anna, false)
	if got := trails("?minutes=1440"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestCandidates(t *testing.T) {
	f := start(t)
	find := func(text string) (names string) {
		for _, c := range testkit.JSON[[]struct{ FullName string }](f.anna.Get(friends + "/candidates?q=" + text).Want(200)) {
			names += c.FullName + " "
		}
		return names
	}
	if got := find("EXAMPLE.com"); got != "ben cleo " {
		t.Errorf("got %s", got)
	}
	f.invite(f.ben, f.anna)
	f.connect(f.anna, f.cleo)
	if got := find("e"); got != "" {
		t.Errorf("got %s", got)
	}
	f.User("dora")
	if got := find("%25"); got != "" {
		t.Errorf("got %s", got)
	}
	f.anna.Get(friends + "/candidates").Want(400)
}
