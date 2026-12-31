package campaign_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const path = "/admin/timeline-regeneration-campaigns"

type summary struct {
	ID                                                                  uuid.UUID
	CampaignKey, Source, Status                                         string
	TotalUsers, PendingUsers, RunningUsers, CompletedUsers, FailedUsers int
	CompletedAt                                                         *time.Time
}

type member struct {
	UserID    uuid.UUID
	Status    string
	Attempts  int
	LastError *string
	JobID     *uuid.UUID
}

type details struct {
	Campaign                     summary
	InProgressUsers, FailedUsers []member
}

func at(day, hour int) time.Time { return time.Date(2035, 7, day, hour, 0, 0, 0, time.UTC) }

var home = testkit.Place{Lat: 50.4501, Lon: 30.5234}

func start(t *testing.T) (b *testkit.Backend, admin, user *testkit.User) {
	b = testkit.Start(t)
	admin, user = b.User("admin"), b.User("user")
	b.Exec(`UPDATE users SET role = 'ADMIN' WHERE id = $1`, admin.ID)
	// The migrations bring campaigns for everybody who had points when they were introduced
	b.Exec(`UPDATE timeline_regeneration_campaigns SET status = 'CANCELLED'`)
	return b, admin, user
}

func TestCampaignIsForUsersWithPointsOfTheAffectedTime(t *testing.T) {
	t.Parallel()
	b, admin, user := start(t)
	other := b.User("other")
	user.Record(new(testkit.Track).Stay(home, at(12, 10), at(12, 12)))
	other.Record(new(testkit.Track).Stay(home, at(11, 10), at(11, 12)))
	campaigns := testkit.Value[int](b, `SELECT count(*) FROM timeline_regeneration_campaigns`)
	notifications := func() int { return testkit.Value[int](b, `SELECT count(*) FROM user_notifications`) }
	before := notifications()

	preview := testkit.JSON[struct {
		AffectedFrom  time.Time
		AffectedUsers int
	}](admin.Post(path+"/preview", M{"affectedFrom": at(12, 0)}).Want(200))
	if preview.AffectedUsers != 1 || !preview.AffectedFrom.Equal(at(12, 0)) {
		t.Errorf("preview = %+v", preview)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM timeline_regeneration_campaigns`); n != campaigns || notifications() != before {
		t.Error("the preview changes something")
	}

	c := testkit.JSON[summary](admin.Post(path, M{"campaignKey": " repair ", "affectedFrom": at(12, 0), "reason": " A timeline repair is required. "}).Want(201))
	if c.CampaignKey != "repair" || c.Source != "ADMIN" || c.Status != "ACTIVE" || c.TotalUsers != 1 || c.PendingUsers != 1 {
		t.Errorf("campaign = %+v", c)
	}
	if err := b.Campaigns.Update(t.Context()); err != nil { // tells nobody twice
		t.Fatal(err)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM user_notifications WHERE owner_user_id = $1 AND source = 'TIMELINE' AND type = 'TIMELINE_REGENERATION_REQUIRED'
		AND title = 'Timeline refresh scheduled' AND message = 'A timeline repair is required.' AND object_ref = $2
		AND dedupe_key = 'timeline-regeneration-campaign:' || $2 || ':user:' || $1::text`, user.ID, c.ID.String()); n != 1 || notifications() != before+1 {
		t.Errorf("%d notifications of the user, %d of all", n, notifications())
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM audit_log WHERE action_type = 'TIMELINE_REGENERATION_CAMPAIGN_CREATED' AND target_id = $1`, c.ID.String()); n != 1 {
		t.Errorf("%d entries in the audit log", n)
	}
	// The regular job leaves the user to the campaign, and rebuilds the other one
	if err := b.Jobs.UpdateAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if user.PendingRebuild() == nil || other.PendingRebuild() != nil {
		t.Errorf("pending: %v, other: %v", user.PendingRebuild(), other.PendingRebuild())
	}

	if err := b.Campaigns.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	d := testkit.JSON[details](admin.Get(path + "/" + c.ID.String()).Want(200))
	if d.Campaign.Status != "COMPLETED" || d.Campaign.CompletedUsers != 1 || d.Campaign.CompletedAt == nil || len(d.FailedUsers)+len(d.InProgressUsers) != 0 {
		t.Errorf("campaign = %+v", d)
	}
	if len(user.Stays()) != 1 || user.PendingRebuild() != nil {
		t.Errorf("stays = %v, pending = %v", user.Stays(), user.PendingRebuild())
	}
	type job struct {
		Type, Status string
		Details      M
		Steps        []struct{ Phase string }
	}
	if jobs := testkit.JSON[[]job](user.Get("/timeline/jobs/history").Want(200)); len(jobs) != 1 || jobs[0].Type != "CAMPAIGN" || jobs[0].Status != "COMPLETED" ||
		jobs[0].Details["campaignKey"] != "repair" || jobs[0].Steps[0].Phase != "queued" {
		t.Errorf("jobs = %+v", jobs)
	}
}

func TestCampaignForNobodyIsCompletedAtOnce(t *testing.T) {
	t.Parallel()
	_, admin, _ := start(t)
	c := testkit.JSON[summary](admin.Post(path, M{"campaignKey": "empty", "affectedFrom": at(12, 0), "reason": "x"}).Want(201))
	if c.TotalUsers != 0 || c.Status != "COMPLETED" || c.CompletedAt == nil {
		t.Errorf("campaign = %+v", c)
	}
}

func TestCampaignsAreForAdministrators(t *testing.T) {
	t.Parallel()
	b, admin, user := start(t)
	const invalid, unknown = "TIMELINE_REGENERATION_CAMPAIGN_INVALID", "/00000000-0000-0000-0000-000000000000"
	for _, body := range []M{{}, {"campaignKey": "a", "affectedFrom": at(1, 0), "reason": " "}, {"campaignKey": " ", "affectedFrom": at(1, 0), "reason": "x"},
		{"campaignKey": "a", "reason": "x"}} {
		admin.Post(path, body).WantProblem(400, invalid)
	}
	admin.Post(path+"/preview", M{}).WantProblem(400, invalid)
	admin.Post(path, M{"campaignKey": "a", "affectedFrom": at(1, 0), "reason": "x"}).Want(201)
	admin.Post(path, M{"campaignKey": "a", "affectedFrom": at(1, 0), "reason": "x"}).WantProblem(400, invalid)
	admin.Get(path+unknown).WantProblem(404, "TIMELINE_REGENERATION_CAMPAIGN_NOT_FOUND")
	admin.Post(path+unknown+"/retry-failed", nil).WantProblem(404, "TIMELINE_REGENERATION_CAMPAIGN_NOT_FOUND")

	user.Get(path).WantProblem(403, "ACCESS_DENIED")
	user.Post(path+"/preview", M{"affectedFrom": at(1, 0)}).WantProblem(403, "ACCESS_DENIED")
	b.Anonymous().Get(path).Want(401)
	admin.WithAPIToken("read,write").Get(path).WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
	admin.WithAPIToken("all").Get(path).Want(200)
}

// Users of campaigns must not stay without a way forward, because the regular job leaves them alone meanwhile (issue #635).

func (f *fixture) add(status string, attempts int, job *uuid.UUID, claimed *time.Time) {
	f.b.Exec(`INSERT INTO timeline_regeneration_campaign_users (campaign_id, user_id, status, attempts, job_id, claimed_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		f.id, f.user.ID, status, attempts, job, claimed)
}

type fixture struct {
	b           *testkit.Backend
	admin, user *testkit.User
	id          uuid.UUID
}

func (f *fixture) member() (m member) {
	f.b.DB.QueryRow(f.b.T().Context(), `SELECT status, attempts FROM timeline_regeneration_campaign_users WHERE campaign_id = $1`, f.id).Scan(&m.Status, &m.Attempts)
	return m
}

func (f *fixture) details() details {
	return testkit.JSON[details](f.admin.Get(path + "/" + f.id.String()).Want(200))
}

// next continues the campaign with its user, who is due.
func (f *fixture) next() {
	f.b.T().Helper()
	f.b.Exec(`UPDATE timeline_regeneration_campaign_users SET next_attempt_at = NULL`)
	if done, err := f.b.Campaigns.RebuildNext(f.b.T().Context()); !done || err != nil {
		f.b.T().Fatalf("next: %v, %v", done, err)
	}
}

func withCampaign(t *testing.T) *fixture {
	b, admin, user := start(t)
	return &fixture{b, admin, user, testkit.Value[uuid.UUID](b, `INSERT INTO timeline_regeneration_campaigns (campaign_key, affected_from, reason, source)
		VALUES ('stuck', '1970-01-01Z', 'test', 'ADMIN') RETURNING id`)}
}

const most = 5

func TestWaitingForAnotherJobIsNoAttempt(t *testing.T) {
	t.Parallel()
	f := withCampaign(t)
	f.user.Record(new(testkit.Track).Stay(home, at(12, 10), at(12, 12)))
	f.add("PENDING", 0, nil, nil)
	release := f.b.Geocoder.Hold() // the job of the user waits for an address
	f.user.Post("/timeline/jobs", nil).Want(200)
	for range most + 1 {
		f.next()
		if m := f.member(); m.Status != "PENDING" || m.Attempts != 0 {
			t.Fatalf("member = %+v", m)
		}
	}
	if d := f.details(); len(d.InProgressUsers) != 1 || d.InProgressUsers[0].UserID != f.user.ID || *d.InProgressUsers[0].LastError == "" {
		t.Errorf("details = %+v", d)
	}
	release()
	f.b.Eventually("the job ends", func() bool { return f.user.Get("/timeline/jobs/current").Status == 204 })
	f.next()
	if m := f.member(); m.Status != "COMPLETED" {
		t.Errorf("member = %+v", m)
	}
}

func TestFailedRebuildIsRepeatedLaterUntilTheAttemptsAreUsedUp(t *testing.T) {
	t.Parallel()
	f := withCampaign(t)
	f.user.Record(new(testkit.Track).Stay(home, at(12, 10), at(12, 12)))
	f.add("PENDING", 0, nil, nil)
	f.b.Exec(`ALTER TABLE timeline_stays ADD CONSTRAINT refuse_all CHECK (false) NOT VALID`)
	for attempt := 1; attempt < most; attempt++ {
		f.next()
		if m := f.member(); m.Status != "PENDING" || m.Attempts != attempt {
			t.Fatalf("after attempt %d: %+v", attempt, m)
		}
		if done, err := f.b.Campaigns.RebuildNext(t.Context()); done || err != nil {
			t.Fatalf("the next attempt does not wait: %v, %v", done, err)
		}
	}
	f.next()
	d := f.details()
	if len(d.FailedUsers) != 1 || d.FailedUsers[0].Attempts != most || d.FailedUsers[0].LastError == nil || d.Campaign.Status != "ACTIVE" || d.Campaign.FailedUsers != 1 {
		t.Fatalf("details = %+v", d)
	}
	// Somebody who has failed waits for the administrator, and their new points must be shown meanwhile
	f.b.Exec(`ALTER TABLE timeline_stays DROP CONSTRAINT refuse_all`)
	f.b.Exec(`UPDATE timeline_rebuild_requests SET failed_attempts = 0`)
	if err := f.b.Jobs.UpdateAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.user.Stays()) != 1 {
		t.Error("the regular job still leaves the user alone")
	}

	c := testkit.JSON[summary](f.admin.Post(path+"/"+f.id.String()+"/retry-failed", nil).Want(200))
	if m := f.member(); m.Status != "PENDING" || m.Attempts != 0 || c.PendingUsers != 1 || c.FailedUsers != 0 {
		t.Errorf("member = %+v, campaign = %+v", m, c)
	}
	f.next()
	if d := f.details(); d.Campaign.Status != "COMPLETED" {
		t.Errorf("details = %+v", d)
	}
}

func TestMembersWithoutAWayForward(t *testing.T) {
	t.Parallel()
	long := time.Now().Add(-3 * time.Hour)
	for name, c := range map[string]struct {
		status   string
		attempts int
		claimed  *time.Time
		want     string
	}{
		"waits without attempts left":          {"PENDING", most, nil, "FAILED"},
		"interrupted in the last attempt":      {"RUNNING", most, &long, "FAILED"},
		"interrupted with attempts left":       {"RUNNING", 1, &long, "PENDING"},
		"claimed a moment ago, has no job yet": {"RUNNING", 1, new(time.Now()), "RUNNING"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := withCampaign(t)
			f.add(c.status, c.attempts, nil, c.claimed)
			if err := f.b.Campaigns.Update(t.Context()); err != nil {
				t.Fatal(err)
			}
			if m := f.member(); m.Status != c.want || m.Attempts != c.attempts {
				t.Errorf("member = %+v, want %s", m, c.want)
			}
		})
	}
}

func TestLongRebuildIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	f := withCampaign(t)
	f.user.Record(new(testkit.Track).Stay(home, at(12, 10), at(12, 12)))
	release := f.b.Geocoder.Hold()
	defer release()
	job := testkit.JSON[struct{ JobID uuid.UUID }](f.user.Post("/timeline/jobs", nil).Want(200)).JobID
	f.add("RUNNING", 1, &job, new(time.Now().Add(-3*time.Hour)))
	if err := f.b.Campaigns.Update(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m := f.member(); m.Status != "RUNNING" {
		t.Errorf("member = %+v", m)
	}
}

// A campaign that starts later than what is requested must not lose the earlier request.
func TestCampaignCoversThePendingRebuild(t *testing.T) {
	t.Parallel()
	f := withCampaign(t)
	f.b.Exec(`UPDATE timeline_regeneration_campaigns SET affected_from = $2 WHERE id = $1`, f.id, at(12, 11))
	f.user.Record(new(testkit.Track).Stay(testkit.Place{Lat: 50.5, Lon: 30.6}, at(12, 10), at(12, 12)))
	f.user.Update()
	f.user.Record(new(testkit.Track).Stay(home, at(11, 6), at(11, 8)))
	f.add("PENDING", 0, nil, nil)
	f.next()
	f.user.WantAsRebuilt()
	if len(f.user.Stays()) != 2 {
		t.Errorf("stays = %v", f.user.Stays())
	}
}
