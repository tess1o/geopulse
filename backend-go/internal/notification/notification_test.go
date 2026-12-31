package notification_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/backup"
	"github.com/tess1o/geopulse/backend-go/internal/geofence"
	"github.com/tess1o/geopulse/backend-go/internal/notification"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type fixture struct {
	*testkit.Backend
	t            *testing.T
	owner, other *testkit.User
}

func start(t *testing.T, env ...testkit.Env) fixture {
	t.Helper()
	t.Parallel()
	b := testkit.Start(t, env...)
	return fixture{b, t, b.User("owner"), b.User("other")}
}

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-03-19T"+text+":00Z")
	if err != nil {
		panic(err)
	}
	return t
}

// add puts a notification into an inbox. Seen may be the zero time, and ref "".
func (f fixture) add(u *testkit.User, source, kind, title string, seen, occurred time.Time, ref string) int64 {
	f.t.Helper()
	return testkit.Value[int64](f.Backend, `INSERT INTO user_notifications (owner_user_id, source, type, title, message, occurred_at, seen_at, delivery_status, object_ref, metadata)
		VALUES ($1, $2, $3, $4, 'Message', $5, nullif($6, '0001-01-01T00:00:00Z'::timestamptz), 'PENDING', nullif($7, ''), '{"example": "value"}') RETURNING id`,
		u.ID, source, kind, title, occurred, seen, ref)
}

// event adds a geofence event of a user and its notification.
func (f fixture) event(u *testkit.User) (event, notification int64) {
	f.t.Helper()
	event = testkit.Value[int64](f.Backend, `
		WITH rule AS (INSERT INTO geofence_rules (owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave,
				cooldown_seconds, status, created_at, updated_at) VALUES ($1, 'Home', 50, 30, 49, 29, true, true, 120, 'ACTIVE', now(), now()) RETURNING id)
		INSERT INTO geofence_events (owner_user_id, subject_user_id, rule_id, event_type, occurred_at, title, message, subject_display_name)
		SELECT $1, $1, id, 'ENTER', now(), 'Title', 'Message', 'Somebody' FROM rule RETURNING id`, u.ID)
	return event, f.add(u, "GEOFENCE", "GEOFENCE_ENTER", "Home", time.Time{}, at("10:00"), fmt.Sprint(event))
}

func (f fixture) eventSeen(id int64) bool {
	f.t.Helper()
	return testkit.Value[bool](f.Backend, `SELECT seen_at IS NOT NULL FROM geofence_events WHERE id = $1`, id)
}

type inbox struct {
	Items []struct {
		ID                           int64
		Source, Type, Title, Message string
		OccurredAt                   time.Time
		SeenAt                       *time.Time
		Seen                         bool
		DeliveryStatus, ObjectRef    string
		Metadata                     M
	}
	Page, Size, TotalElements, TotalPages int
}

func list(u *testkit.User, query string) inbox {
	return testkit.JSON[inbox](u.Get("/notifications" + query).Want(200))
}

func (i inbox) titles() (titles []string) {
	for _, item := range i.Items {
		titles = append(titles, item.Title)
	}
	return titles
}

type unread struct {
	Count          int
	LatestUnreadID *int64
}

func countUnread(u *testkit.User) unread {
	return testkit.JSON[unread](u.Get("/notifications/unread-count").Want(200))
}

func TestInbox(t *testing.T) {
	f := start(t)
	f.add(f.owner, "GEOFENCE", "GEOFENCE_ENTER", "geofence", time.Time{}, at("10:00"), "")
	f.add(f.owner, "TIMELINE", "TIMELINE_REGENERATION_REQUIRED", "timeline", time.Time{}, at("11:00"), "")
	f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "import", at("12:00"), at("09:00"), "ref")
	f.add(f.other, "TIMELINE", "TIMELINE_REGENERATION_REQUIRED", "of somebody else", time.Time{}, at("12:00"), "")
	f.Exec(`UPDATE user_notifications SET in_app_enabled = false WHERE id = $1`, f.add(f.owner, "REWIND", "REWIND_READY", "only sent to a phone", time.Time{}, at("12:00"), ""))

	for query, want := range map[string]string{
		"": "timeline geofence import", "?page=0&size=50": "timeline geofence import", "?size=2": "timeline geofence", "?size=2&page=1": "import", "?page=9": "",
		"?seen=false": "timeline geofence", "?seen=true": "import", "?source=TIMELINE": "timeline", "?type=TIMELINE_REGENERATION_REQUIRED": "timeline",
		"?source=TIMELINE&type=IMPORT_COMPLETED": "",
	} {
		if got := strings.Join(list(f.owner, query).titles(), " "); got != want {
			t.Errorf("%s: got %s, want %s", query, got, want)
		}
	}
	if l := list(f.owner, "?size=2"); l.TotalElements != 3 || l.TotalPages != 2 || l.Page != 0 || l.Size != 2 {
		t.Errorf("got %+v", l)
	}
	item := list(f.owner, "?seen=true").Items[0]
	if !item.Seen || !item.SeenAt.Equal(at("12:00")) || !item.OccurredAt.Equal(at("09:00")) || item.Type != "IMPORT_COMPLETED" || item.Message != "Message" ||
		item.DeliveryStatus != "PENDING" || item.ObjectRef != "ref" || item.Metadata["example"] != "value" {
		t.Errorf("got %+v", item)
	}
	f.Anonymous().Get("/notifications").Want(401)
}

func TestInboxParametersThatAreNotAllowed(t *testing.T) {
	f := start(t)
	for query, code := range map[string]string{"?page=-1": "MIN", "?size=0": "MIN", "?size=101": "MAX"} {
		v := f.owner.Get("/notifications"+query).WantProblem(400, "VALIDATION_FAILED")["violations"].([]any)
		if len(v) != 1 || v[0].(M)["code"] != code || v[0].(M)["in"] != "query" {
			t.Errorf("%s: got %v", query, v)
		}
	}
	for _, query := range []string{"?page=x", "?size=99999999999", "?source=x", "?source=geofence", "?type=x"} {
		f.owner.Get("/notifications"+query).WantProblem(404, "NOT_FOUND")
	}
}

func TestUnreadCount(t *testing.T) {
	f := start(t)
	if u := countUnread(f.owner); u.Count != 0 || u.LatestUnreadID != nil {
		t.Errorf("got %+v", u)
	}
	f.add(f.owner, "GEOFENCE", "GEOFENCE_ENTER", "older", time.Time{}, at("07:00"), "")
	f.add(f.owner, "GEOFENCE", "GEOFENCE_LEAVE", "seen", at("11:00"), at("08:00"), "")
	newest := f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "newest", time.Time{}, at("09:00"), "")
	if u := countUnread(f.owner); u.Count != 2 || *u.LatestUnreadID != newest {
		t.Errorf("got %+v", u)
	}
}

func TestMarkSeen(t *testing.T) {
	f := start(t)
	event, id := f.event(f.owner)
	otherEvent, otherID := f.event(f.other)
	path := func(id int64) string { return fmt.Sprintf("/notifications/%d/read-status", id) }
	type item struct {
		ID     int64
		Seen   bool
		SeenAt time.Time
	}
	first := testkit.JSON[item](f.owner.Patch(path(id), nil).Want(200))
	if first.ID != id || !first.Seen || time.Since(first.SeenAt) > time.Minute || !f.eventSeen(event) {
		t.Errorf("got %+v", first)
	}
	if again := testkit.JSON[item](f.owner.Patch(path(id), nil).Want(200)); again != first {
		t.Errorf("seen again: %+v, before %+v", again, first)
	}
	f.owner.Patch(path(otherID), nil).WantProblem(404, "NOTIFICATION_NOT_FOUND")
	f.owner.Patch(path(999999), nil).WantProblem(404, "NOTIFICATION_NOT_FOUND")
	if f.eventSeen(otherEvent) || countUnread(f.other).Count != 1 {
		t.Error("the notification of somebody else was changed")
	}
}

func TestANotificationWithoutItsEventStaysNew(t *testing.T) {
	f := start(t)
	for _, ref := range []string{"not-a-number", ""} {
		id := f.add(f.owner, "GEOFENCE", "GEOFENCE_ENTER", "broken", time.Time{}, at("10:00"), ref)
		f.owner.Patch(fmt.Sprintf("/notifications/%d/read-status", id), nil).WantProblem(404, "NOTIFICATION_NOT_FOUND")
	}
	if n := countUnread(f.owner).Count; n != 2 {
		t.Errorf("%d are new", n)
	}
}

func TestMarkAllSeen(t *testing.T) {
	f := start(t)
	event, _ := f.event(f.owner)
	otherEvent, _ := f.event(f.other)
	f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "import", time.Time{}, at("09:00"), "")
	f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "seen", at("09:30"), at("09:00"), "")
	for _, want := range []int{2, 0} {
		if n := testkit.JSON[struct{ UpdatedCount int }](f.owner.Patch("/notifications/read-status", nil).Want(200)).UpdatedCount; n != want {
			t.Errorf("%d updated, want %d", n, want)
		}
	}
	if u := countUnread(f.owner); u.Count != 0 || u.LatestUnreadID != nil || !f.eventSeen(event) {
		t.Errorf("got %+v", u)
	}
	if countUnread(f.other).Count != 1 || f.eventSeen(otherEvent) {
		t.Error("the notifications of somebody else were changed")
	}
}

type channel struct {
	InAppEnabled, AppriseEnabled              bool
	RoutingMode                               string
	Destination, AppriseConfigKey, AppriseTag *string
}

type preferences struct {
	GpsHealthEnabled, RewindEnabled, MemoriesEnabled, WhatsNewEnabled bool
	GpsSilenceMinutes                                                 int
	GpsHealth, Rewind, Memories                                       channel
}

func TestPreferences(t *testing.T) {
	f := start(t)
	get := func() preferences {
		return testkit.JSON[preferences](f.owner.Get("/notifications/preferences").Want(200))
	}
	inbox := channel{InAppEnabled: true, RoutingMode: "URLS"}
	if p := get(); p != (preferences{WhatsNewEnabled: true, GpsSilenceMinutes: 60, GpsHealth: inbox, Rewind: inbox, Memories: inbox}) {
		t.Errorf("at first: %+v", p)
	}
	put := func(body M) *testkit.Response { return f.owner.Put("/notifications/preferences", body) }
	put(M{"gpsHealthEnabled": true, "gpsSilenceMinutes": 120, "whatsNewEnabled": true, "rewind": nil}).Want(200)
	if p := get(); p != (preferences{GpsHealthEnabled: true, WhatsNewEnabled: true, GpsSilenceMinutes: 120, GpsHealth: inbox, Rewind: inbox, Memories: inbox}) {
		t.Errorf("after a change: %+v", p)
	}
	put(M{"gpsSilenceMinutes": 60, "memoriesEnabled": true, "memories": M{"appriseEnabled": true, "destination": " tgram://bot/chat ", "appriseTag": " "},
		"rewind": M{"inAppEnabled": false, "appriseEnabled": true, "routingMode": "KEY_TAG", "appriseConfigKey": "geopulse"}}).Want(200)
	p := get()
	if m := p.Memories; !p.MemoriesEnabled || !m.InAppEnabled || !m.AppriseEnabled || *m.Destination != "tgram://bot/chat" || m.AppriseTag != nil {
		t.Errorf("got %+v", p)
	}
	if r := p.Rewind; p.RewindEnabled || r.InAppEnabled || r.RoutingMode != "KEY_TAG" || *r.AppriseConfigKey != "geopulse" || p.WhatsNewEnabled || p.GpsHealthEnabled {
		t.Errorf("got %+v", p)
	}
	for _, body := range []M{{}, {"gpsSilenceMinutes": 0}, {"gpsSilenceMinutes": 10081}, {"gpsSilenceMinutes": 60, "gpsHealthEnabled": true, "gpsHealth": M{"appriseEnabled": true}},
		{"gpsSilenceMinutes": 60, "memories": M{"appriseEnabled": true, "destination": " "}},
		{"gpsSilenceMinutes": 60, "rewind": M{"appriseEnabled": true, "destination": "a://b", "routingMode": "KEY_TAG"}}} {
		put(body).WantProblem(400, "INVALID_NOTIFICATION_PREFERENCES")
	}
	put(M{"gpsSilenceMinutes": 60, "rewind": M{"routingMode": "MAIL"}}).WantProblem(400, "BAD_REQUEST")
	if after := get(); after.GpsSilenceMinutes != p.GpsSilenceMinutes || *after.Rewind.AppriseConfigKey != "geopulse" {
		t.Errorf("a request that failed changed %+v", after)
	}
}

func TestReleaseWithoutHighlightsIsNotAnnounced(t *testing.T) {
	f := start(t) // the version of tests is no release
	a := testkit.JSON[M](f.owner.Post("/notifications/release/current", M{}).Want(200))
	if a["show"] != false || a["release"] != nil || a["notification"] != nil {
		t.Errorf("got %v", a)
	}
}

func TestReleaseIsAnnouncedOnce(t *testing.T) {
	f := start(t)
	service := notification.NewService(f.DB, f.Settings, geofence.Events{}, backup.Latest, "2.6.1")
	announce := func(u *testkit.User) *notification.Announcement {
		t.Helper()
		a, err := service.AnnounceRelease(t.Context(), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	first, again := announce(f.owner), announce(f.owner)
	if !first.Show || first.Release.Version != "2.6.1" || len(first.Release.Highlights) == 0 || again.Notification.ID != first.Notification.ID || !again.Show {
		t.Errorf("got %+v, then %+v", first, again)
	}
	f.owner.Patch("/notifications/read-status", nil).Want(200)
	if announce(f.owner).Show {
		t.Error("shown again after it was seen")
	}
	f.other.Put("/notifications/preferences", M{"gpsSilenceMinutes": 60, "whatsNewEnabled": false}).Want(200)
	if a := announce(f.other); a.Show || a.Notification != nil || countUnread(f.other).Count != 0 {
		t.Errorf("announced to somebody who does not want it: %+v", a)
	}
}

func (f fixture) checkTracking(now time.Time) {
	f.t.Helper()
	if err := f.Notifications.CheckTracking(f.t.Context(), now); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) received(u *testkit.User, at time.Time) {
	f.t.Helper()
	f.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, source_type, created_at)
		VALUES ($1, 'phone', st_setsrid(st_makepoint(24, 49), 4326), $2, 'OWNTRACKS', $2)`, u.ID, at)
}

func (f fixture) openIncidents() int {
	f.t.Helper()
	return testkit.Value[int](f.Backend, `SELECT count(*)::int FROM incidents WHERE opened_at IS NOT NULL`)
}

func TestMissingPoints(t *testing.T) {
	f := start(t)
	f.owner.Put("/notifications/preferences", M{"gpsHealthEnabled": true, "gpsSilenceMinutes": 30}).Want(200)
	f.other.Put("/notifications/preferences", M{"gpsSilenceMinutes": 30}).Want(200) // does not want to know
	now := time.Now()
	f.received(f.owner, now.Add(-time.Hour))

	f.checkTracking(now.Add(29 * time.Minute)) // since the user has asked for it
	if n := len(list(f.owner, "").Items); n != 0 {
		t.Fatalf("%d notifications too early", n)
	}
	opened := now.Add(31 * time.Minute)
	f.checkTracking(opened)
	f.checkTracking(opened.Add(time.Minute))
	items := list(f.owner, "").Items
	if len(items) != 1 || items[0].Type != "GPS_HEALTH_INCIDENT_OPENED" || items[0].Message != "GeoPulse has not received a GPS point for 30 minutes." ||
		items[0].Metadata["state"] != "opened" || items[0].Metadata["targetRoute"] != "/app/notifications" || f.openIncidents() != 1 {
		t.Fatalf("got %+v", items)
	}

	f.received(f.owner, opened.Add(2*time.Minute))
	f.checkTracking(opened.Add(3 * time.Minute))
	f.checkTracking(opened.Add(4 * time.Minute))
	items = list(f.owner, "").Items
	if len(items) != 2 || items[0].Type != "GPS_HEALTH_INCIDENT_RESOLVED" || items[0].Message != "GeoPulse is receiving GPS points again." || f.openIncidents() != 0 {
		t.Fatalf("got %+v", items)
	}
	f.checkTracking(opened.Add(time.Hour)) // the next incident
	if n := len(list(f.owner, "").Items); n != 3 || f.openIncidents() != 1 || len(list(f.other, "").Items) != 0 {
		t.Errorf("%d notifications", n)
	}
}

func TestAnIncidentEndsAlsoRightAfterMonitoringBeganAgain(t *testing.T) {
	f := start(t)
	now := time.Now()
	// As the Java backend stores it.
	f.Exec(`UPDATE users SET notification_preferences = jsonb_build_object('gpsHealthEnabled', true, 'gpsSilenceMinutes', 60, 'gpsHealth', null,
		'gpsMonitoringStartedAt', extract(epoch FROM $2::timestamptz)) WHERE id = $1`, f.owner.ID, now.Add(-time.Minute))
	f.Exec(`INSERT INTO incidents (id, type, user_id, opened_at) VALUES ('gps-health:' || $1::uuid, 'GPS_HEALTH', $1, $2)`, f.owner.ID, now.Add(-30*time.Minute))
	f.received(f.owner, now.Add(-10*time.Second))
	f.checkTracking(now)
	if got := list(f.owner, "").Items; len(got) != 1 || got[0].Type != "GPS_HEALTH_INCIDENT_RESOLVED" || f.openIncidents() != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestMonitoringBeginsWithTheFirstCheckWhenItsBeginIsNotKnown(t *testing.T) {
	f := start(t)
	f.Exec(`UPDATE users SET notification_preferences = '{"gpsHealthEnabled": true, "gpsSilenceMinutes": 30}' WHERE id = $1`, f.owner.ID)
	now := time.Now()
	f.checkTracking(now)
	f.checkTracking(now.Add(29 * time.Minute))
	if f.openIncidents() != 0 {
		t.Error("too early")
	}
	f.checkTracking(now.Add(31 * time.Minute))
	if f.openIncidents() != 1 {
		t.Error("no incident")
	}
}

func TestMissingBackups(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "backups")
	f := start(t, testkit.Env{"GEOPULSE_BACKUP_SCHEDULED_ENABLED": "true", "GEOPULSE_BACKUP_LOCAL_PATH": directory})
	f.Exec(`UPDATE users SET role = 'ADMIN' WHERE id = $1`, f.owner.ID)
	now := time.Now()
	check := func(now time.Time, want ...string) {
		t.Helper()
		if err := f.Notifications.CheckBackups(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range list(f.owner, "").Items {
			got = append(got, strings.TrimPrefix(item.Type, "BACKUP_HEALTH_INCIDENT_")+": "+item.Message)
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	const (
		none = "OPENED: No local full backup has been found. Configure or run a backup."
		good = "RESOLVED: A current local backup is available again."
		old  = "OPENED: The latest local backup is 3 day(s) old; the configured maximum is 2 day(s)."
	)
	check(now, none) // the directory does not exist
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notes.txt", "geopulse-full-backup-1798574642000-0b9ff0e2-5a6b-4f6c-8f1a-2f3e4d5c6b7a.gpb.tmp"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check(now, none) // these are no backups
	if err := os.WriteFile(filepath.Join(directory, "geopulse-full-backup-1798574642000-0b9ff0e2-5a6b-4f6c-8f1a-2f3e4d5c6b7a.gpb"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	check(now, good, none)
	check(now.Add(time.Hour), good, none)
	check(now.Add(73*time.Hour), old, good, none)
	if len(list(f.other, "").Items) != 0 {
		t.Error("somebody who is no administrator was told")
	}
	f.Set("backup.scheduled.enabled", "false")
	if err := os.RemoveAll(directory); err != nil {
		t.Fatal(err)
	}
	f.Exec(`DELETE FROM incidents`)
	check(now, old, good, none) // nobody is told when no backups are planned
}

func TestSummaryOfTheMonth(t *testing.T) {
	f := start(t)
	carl := f.User("carl")
	f.Exec(`UPDATE users SET timezone = 'Europe/Kyiv', notification_preferences = '{"rewindEnabled": true}' WHERE id <> $1`, f.other.ID)
	f.received(f.owner, time.Date(2026, 9, 30, 20, 59, 0, 0, time.UTC)) // in September also in Kyiv
	f.received(f.other, time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC))
	f.received(carl, time.Date(2026, 9, 30, 21, 0, 0, 0, time.UTC)) // in October
	for _, now := range []time.Time{
		time.Date(2026, 10, 1, 5, 59, 0, 0, time.UTC), time.Date(2026, 10, 1, 6, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 6, 45, 0, 0, time.UTC),
		time.Date(2026, 10, 1, 7, 0, 0, 0, time.UTC), time.Date(2026, 10, 2, 6, 0, 0, 0, time.UTC),
	} {
		if err := f.Notifications.AnnounceRewind(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		want := 1
		if now.Hour() == 5 {
			want = 0
		}
		if n := len(list(f.owner, "").Items); n != want {
			t.Errorf("%v: %d notifications", now, n)
		}
	}
	n := list(f.owner, "").Items[0]
	if n.Title != "Your September Rewind is ready" || n.Metadata["rewindPeriod"] != "2026-09" || n.Metadata["targetRoute"] != "/app/rewind?viewMode=monthly&year=2026&month=9" {
		t.Errorf("got %+v", n)
	}
	if len(list(f.other, "").Items)+len(list(carl, "").Items) != 0 {
		t.Error("somebody was told who did not ask for it or has no points")
	}
}

func TestDeleteOld(t *testing.T) {
	f := start(t)
	days := func(n int) time.Time { return time.Now().AddDate(0, 0, -n) }
	f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "91", time.Time{}, days(91), "")
	f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "89", time.Time{}, days(89), "")
	f.add(f.owner, "IMPORT", "IMPORT_COMPLETED", "0", time.Time{}, days(0), "")
	check := func(want ...string) {
		t.Helper()
		if err := f.Notifications.DeleteOld(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := list(f.owner, "").titles(); !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	f.Set("system.notifications.user-notifications.cleanup.enabled", "false")
	check("0", "89", "91")
	f.Set("system.notifications.user-notifications.cleanup.enabled", "true")
	check("0", "89")
	f.Exec(`INSERT INTO system_settings (key, value, value_type, category) VALUES ('system.notifications.user-notifications.retention-days', '0', 'INTEGER', 'system')
		ON CONFLICT (key) DO UPDATE SET value = '0'`)
	f.Set("system.notifications.user-notifications.cleanup.enabled", "true") // forgets what was read before
	check("0")                                                               // a day at least
}

// appriseServer remembers what it gets.
type appriseServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []M
	status   int
}

func startApprise(t *testing.T) *appriseServer {
	a := &appriseServer{status: 200}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		body := M{}
		json.UnmarshalRead(r.Body, &body)
		body["path"], body["key"] = r.URL.EscapedPath(), r.Header.Get("X-API-Key")
		a.requests = append(a.requests, body)
		w.WriteHeader(a.status)
	}))
	t.Cleanup(a.Close)
	return a
}

func TestDeliveryToAnotherService(t *testing.T) {
	server := startApprise(t)
	f := start(t, testkit.Env{"GEOPULSE_NOTIFICATIONS_APPRISE_ENABLED": "true", "GEOPULSE_NOTIFICATIONS_APPRISE_API_URL": server.URL + "/",
		"GEOPULSE_NOTIFICATIONS_APPRISE_AUTH_TOKEN": "secret"})
	now := time.Now().Add(time.Hour)
	body := M{"gpsHealthEnabled": true, "gpsSilenceMinutes": 30, "gpsHealth": M{"inAppEnabled": false, "appriseEnabled": true, "destination": "tgram://a\nmailto://b"}}
	f.owner.Put("/notifications/preferences", body).Want(200)
	body["gpsHealth"] = M{"appriseEnabled": true, "routingMode": "KEY_TAG", "appriseConfigKey": "my key", "appriseTag": "family"}
	f.other.Put("/notifications/preferences", body).Want(200)
	f.checkTracking(now)
	if len(server.requests) != 2 {
		t.Fatalf("got %v", server.requests)
	}
	byPath := map[any]M{}
	for _, r := range server.requests {
		byPath[r["path"]] = r
		if r["key"] != "secret" || r["title"] != "GPS tracking is quiet" || r["body"] != "GeoPulse has not received a GPS point for 30 minutes." || r["format"] != "text" {
			t.Errorf("got %v", r)
		}
	}
	if urls := byPath["/notify"]["urls"]; fmt.Sprint(urls) != "[tgram://a mailto://b]" || byPath["/notify/my%20key"]["tag"] != "family" {
		t.Errorf("got %v", server.requests)
	}
	if n := countUnread(f.owner).Count; n != 0 {
		t.Error("the inbox was not wanted")
	}
	if got := list(f.other, "").Items; len(got) != 1 || got[0].DeliveryStatus != "SENT" {
		t.Errorf("got %+v", got)
	}

	server.status = 500
	f.received(f.other, now)
	f.checkTracking(now.Add(time.Minute))
	if got := list(f.other, "").Items; len(got) != 2 || got[0].DeliveryStatus != "FAILED" {
		t.Errorf("got %+v", got)
	}
}

func TestDestinations(t *testing.T) {
	for text, want := range map[string]string{"": "[] <nil>", " \n ": "[] <nil>", " a://b \r\n\nc+d.e://f": "[a://b c+d.e://f] <nil>",
		"a://b,c://d": "[] Destination line 1 must contain exactly one URL. Use one destination per line.",
		"a://b\nc":    "[] Destination line 2 must be a valid URL in the format scheme://..."} {
		urls, err := apprise.ParseURLs(text)
		if got := fmt.Sprint(urls, " ", err); strings.Join(strings.Fields(got), " ") != want {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}
