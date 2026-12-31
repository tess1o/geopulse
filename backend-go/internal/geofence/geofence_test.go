package geofence_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geofence"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type fixture struct {
	*testkit.Backend
	t         *testing.T
	anna, ben *testkit.User
}

func start(t *testing.T) *fixture {
	t.Parallel()
	b := testkit.Start(t)
	f := &fixture{b, t, b.User("anna"), b.User("ben")}
	if err := geofence.CreateDefaultTemplates(t.Context(), b.DB, f.anna.ID); err != nil { // as every new user gets them
		t.Fatal(err)
	}
	return f
}

func (f *fixture) equal(what string, got, want any) {
	f.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		f.t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// share lets ben's friend anna see where he is.
func (f *fixture) share(live bool) {
	f.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now()) ON CONFLICT DO NOTHING`, f.anna.ID, f.ben.ID)
	f.Exec(`DELETE FROM user_friend_permissions`)
	f.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_live_location, share_timeline) VALUES ($1, $2, $3, false)`, f.ben.ID, f.anna.ID, live)
}

type rule struct {
	ID              int64
	Name, Status    string
	Subjects        []struct{ DisplayName string }
	NorthEastLat    float64
	EnterTemplateID *int64
	CooldownSeconds int
}

// office is a rule about 50 to 50.01 north and 30 to 30.01 east.
func office(changes M, subjects ...*testkit.User) M {
	ids := make([]any, len(subjects))
	for i, u := range subjects {
		ids[i] = u.ID
	}
	body := M{"name": " Office ", "subjectUserIds": ids, "northEastLat": 50.01, "northEastLon": 30.01, "southWestLat": 50, "southWestLon": 30, "monitorEnter": true, "monitorLeave": true, "cooldownSeconds": 0}
	for name, value := range changes {
		body[name] = value
	}
	return body
}

func (f *fixture) rule(changes M, subjects ...*testkit.User) rule {
	f.t.Helper()
	return testkit.JSON[rule](f.anna.Post("/geofences/rules", office(changes, subjects...)).Want(201))
}

func (r rule) path() string { return fmt.Sprintf("/geofences/rules/%d", r.ID) }

var noon = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// send lets the phone of a user send where they are, minutes after noon: "in" or "out" of the office.
func (f *fixture) send(u *testkit.User, minute float64, where ...string) {
	f.t.Helper()
	var messages []testkit.Message
	for i, w := range where {
		m := testkit.Message{Lat: 50.005, Lon: 30.005, Time: noon.Add(time.Duration((minute + float64(i)) * float64(time.Minute))), Accuracy: 5}
		if w == "out" {
			m.Lat = 50.5
		}
		messages = append(messages, m)
	}
	u.Deliver(messages)
}

type event struct {
	ID                                      int64
	EventType, SubjectDisplayName, RuleName string
	OccurredAt                              time.Time
	Title, LastDeliveryError                *string
	Message, DeliveryStatus                 string
	DeliveryAttempts                        int
	PointLat                                *float64
	Seen                                    bool
}

func (f *fixture) search(query string) (events []event, total int) {
	f.t.Helper()
	page := testkit.JSON[struct {
		Items         []event
		TotalElements int
	}](f.anna.Get("/geofences/events" + query).Want(200))
	return page.Items, page.TotalElements
}

// events writes them as "ENTER 0, LEAVE 5", the oldest first, with the minutes after noon.
func (f *fixture) events() string {
	f.t.Helper()
	events, _ := f.search("?sortDirection=asc")
	var parts []string
	for _, e := range events {
		parts = append(parts, fmt.Sprint(e.EventType, " ", e.OccurredAt.Sub(noon).Minutes()))
	}
	return strings.Join(parts, ", ")
}

func TestEnteringAndLeaving(t *testing.T) {
	f := start(t)
	f.rule(nil, f.anna)
	f.send(f.anna, 0, "out")
	f.equal("being outside is no news", f.events(), "")
	f.send(f.anna, 1, "in", "in", "in")
	f.send(f.anna, 5, "out", "out", "in", "out")
	f.equal("events", f.events(), "ENTER 1, LEAVE 5, ENTER 7, LEAVE 8")
	// A queue of the phone comes late. What it says is not news any more.
	f.send(f.anna, 2.5, "out", "in")
	f.equal("after late points", f.events(), "ENTER 1, LEAVE 5, ENTER 7, LEAVE 8")
	f.send(f.anna, 10, "in")
	f.equal("and then", f.events(), "ENTER 1, LEAVE 5, ENTER 7, LEAVE 8, ENTER 10")

	first, total := f.search("?size=1&sortDirection=asc")
	e := first[0]
	f.equal("event", fmt.Sprint(total, " ", *e.Title, " | ", e.Message, " | ", e.SubjectDisplayName, " ", e.DeliveryStatus, " ", *e.LastDeliveryError, " ", *e.PointLat, " ", e.Seen),
		"5 Geofence Alert: Office | anna entered Office at 03/01/2026 12:01:00 (50.005, 30.005) | anna SKIPPED No enabled template configured for external delivery 50.005 false")
	inbox := testkit.JSON[struct {
		Items []struct {
			Type, Message, Source string
			Metadata              M
		}
	}](f.anna.Get("/notifications").Want(200)).Items
	if len(inbox) != 5 || inbox[0].Type != "GEOFENCE_ENTER" || inbox[1].Type != "GEOFENCE_LEAVE" || inbox[1].Source != "GEOFENCE" || inbox[1].Metadata["eventVerb"] != "left" || inbox[1].Metadata["lat"] != 50.5 {
		t.Errorf("inbox: %+v", inbox)
	}
}

func TestTheFirstPointMayBeInside(t *testing.T) {
	f := start(t)
	f.rule(nil, f.anna)
	f.rule(M{"monitorEnter": false}, f.anna)
	f.send(f.anna, 0, "in", "out")
	f.equal("events", f.events(), "ENTER 0, LEAVE 1, LEAVE 1")
}

// In the cooldown nothing is told. When it is over, the state is told if it is still another one.
func TestCooldown(t *testing.T) {
	f := start(t)
	f.rule(M{"cooldownSeconds": 600}, f.anna)
	f.send(f.anna, 0, "in", "out", "in", "out")
	f.equal("in the cooldown", f.events(), "ENTER 0")
	f.send(f.anna, 9, "out", "out")
	f.equal("afterwards", f.events(), "ENTER 0, LEAVE 10")
	f.send(f.anna, 12, "in", "out")
	f.send(f.anna, 21, "out")
	f.equal("back again", f.events(), "ENTER 0, LEAVE 10")
}

// Two devices of the same user may send at the same moment.
func TestPointsAtTheSameMoment(t *testing.T) {
	f := start(t)
	f.rule(M{"cooldownSeconds": 360, "monitorLeave": false}, f.anna)
	f.send(f.anna, 0, "out")
	var both sync.WaitGroup
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		if _, err := tx.Exec(t.Context(), `SELECT FROM geofence_rule_subjects FOR UPDATE`); err != nil {
			return err
		}
		for i := range 2 {
			both.Go(func() { f.send(f.anna, 1+float64(i)/60, "in") })
		}
		f.Eventually("all wait", func() bool {
			return testkit.Value[int](f.Backend, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 2
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	both.Wait()
	if _, total := f.search(""); total != 1 {
		t.Errorf("%d events: %s", total, f.events())
	}
	f.equal("points", testkit.Value[int](f.Backend, `SELECT count(*) FROM gps_points`), 3)
}

func TestFriendsAreWatchedAsLongAsTheyWantThat(t *testing.T) {
	f := start(t)
	f.anna.Post("/geofences/rules", office(nil, f.ben)).WantProblem(400, "INVALID_GEOFENCE_RULE")
	f.share(false)
	f.anna.Post("/geofences/rules", office(nil, f.ben)).WantProblem(400, "INVALID_GEOFENCE_RULE")
	f.share(true)
	r := f.rule(nil, f.anna, f.ben)
	f.equal("who is watched", r.Subjects, "[{anna} {ben}]")
	f.send(f.ben, 0, "in")
	f.equal("ben", f.events(), "ENTER 0")
	f.share(false)
	f.send(f.ben, 1, "out")
	f.equal("without the permission", f.events(), "ENTER 0")
	// Those who are watched already may stay in the rule
	r = testkit.JSON[rule](f.anna.Patch(r.path(), M{"subjectUserIds": []any{f.ben.ID}, "name": "Ben"}).Want(200))
	f.equal("changed", fmt.Sprint(r.Name, r.Subjects), "Ben[{ben}]")
	f.anna.Patch(r.path(), M{"subjectUserIds": []any{f.User("carl").ID}}).WantProblem(400, "INVALID_GEOFENCE_RULE")
	if own := testkit.JSON[struct{ TotalElements int }](f.ben.Get("/geofences/events").Want(200)); own.TotalElements != 0 {
		t.Error("ben sees the events of anna")
	}
}

func TestRules(t *testing.T) {
	f := start(t)
	r := f.rule(nil, f.anna, f.anna)
	f.equal("rule", fmt.Sprint(r.Name, " ", r.Status, " ", len(r.Subjects)), "Office ACTIVE 1")
	for name, change := range map[string]M{
		"north and south":        {"northEastLat": 49},
		"east and west":          {"northEastLon": 29},
		"no event":               {"monitorEnter": false, "monitorLeave": false},
		"nobody":                 {"subjectUserIds": []any{}},
		"somebody else":          {"subjectUserIds": []any{f.ben.ID}},
		"a template of nobody":   {"enterTemplateId": 999999},
		"a template of ben":      {"leaveTemplateId": f.template(f.ben, M{}).ID},
		"nowhere on earth":       {"northEastLat": 91},
		"a cooldown in the past": {"cooldownSeconds": -1},
		"a long name":            {"name": strings.Repeat("x", 121)},
	} {
		if s := f.anna.Post("/geofences/rules", office(change, f.anna)).Status; s != 400 && name != "nobody" {
			t.Errorf("%s: a new rule: %d", name, s)
		}
		if s := f.anna.Patch(r.path(), change).Status; s != 400 {
			t.Errorf("%s: a change: %d", name, s)
		}
	}
	mine := f.template(f.anna, M{}).ID
	if got := testkit.JSON[rule](f.anna.Patch(r.path(), M{"enterTemplateId": mine, "status": "PAUSED"}).Want(200)); *got.EnterTemplateID != mine || got.Status != "PAUSED" || got.NorthEastLat != 50.01 {
		t.Errorf("changed: %+v", got)
	}
	f.send(f.anna, 0, "in", "out")
	f.equal("a rule that is paused", f.events(), "")
	if got := testkit.JSON[rule](f.anna.Patch(r.path(), M{"status": "ACTIVE"}).Want(200)); got.EnterTemplateID != nil {
		t.Errorf("the template is still there: %+v", got)
	}
	f.ben.Patch(r.path(), M{"name": "x"}).WantProblem(404, "GEOFENCE_RULE_NOT_FOUND")
	f.ben.Delete(r.path()).WantProblem(404, "GEOFENCE_RULE_NOT_FOUND")
	f.send(f.anna, 5, "in")
	f.anna.Delete(r.path()).Want(204)
	f.equal("events of a deleted rule", f.events(), "")
	f.Anonymous().Get("/geofences/rules").WantProblem(401, "AUTHENTICATION_REQUIRED")
}

type template struct {
	ID                                     int64
	Name, Destination, ExternalRoutingMode string
	AppriseConfigKey, AppriseTag           *string
	TitleTemplate                          *string
	DefaultForEnter, DefaultForLeave       bool
	Enabled, SendInApp                     bool
}

func (f *fixture) template(u *testkit.User, changes M) template {
	f.t.Helper()
	body := M{"name": "Alert", "defaultForEnter": false, "defaultForLeave": false, "enabled": true, "sendInApp": true}
	for name, value := range changes {
		body[name] = value
	}
	return testkit.JSON[template](u.Post("/geofences/templates", body).Want(201))
}

func TestTemplates(t *testing.T) {
	f := start(t)
	t1 := f.template(f.anna, M{"name": " First ", "destination": " tgram://a/b \r\n\n discord://c/d ", "titleTemplate": "  ", "defaultForEnter": true, "defaultForLeave": true})
	f.equal("first", fmt.Sprint(t1.Name, "|", t1.Destination, "|", t1.TitleTemplate == nil, t1.ExternalRoutingMode), "First|tgram://a/b\ndiscord://c/d|trueURLS")
	t2 := f.template(f.anna, M{"defaultForEnter": true, "sendInApp": false, "externalRoutingMode": "KEY_TAG", "appriseConfigKey": " key ", "appriseTag": " family ", "destination": "tgram://x"})
	f.equal("second", fmt.Sprint(t2.Destination, "|", *t2.AppriseConfigKey, *t2.AppriseTag), "|keyfamily")
	defaults := func() string {
		out := ""
		for _, x := range testkit.JSON[[]template](f.anna.Get("/geofences/templates").Want(200)) {
			out += fmt.Sprint(x.Name, x.DefaultForEnter, x.DefaultForLeave, " ")
		}
		return out
	}
	if got := defaults(); !strings.Contains(got, "Alerttrue false") || !strings.Contains(got, "Firstfalse true") {
		t.Errorf("defaults: %s", got)
	}
	path := func(x template) string { return fmt.Sprintf("/geofences/templates/%d", x.ID) }
	for name, change := range map[string]M{
		"an unknown macro":        {"titleTemplate": "{{password}}"},
		"half a macro":            {"bodyTemplate": "{{lat"},
		"two addresses in a line": {"destination": "tgram://a, tgram://b", "externalRoutingMode": "URLS"},
		"no address":              {"destination": "tgram", "externalRoutingMode": "URLS"},
		"no way to go":            {"sendInApp": false, "destination": "", "externalRoutingMode": "URLS"},
		"no key":                  {"sendInApp": false, "externalRoutingMode": "KEY_TAG", "appriseConfigKey": " "},
		"a long key":              {"externalRoutingMode": "KEY_TAG", "appriseConfigKey": strings.Repeat("k", 256)},
		"no name":                 {"name": " "},
	} {
		if r := f.anna.Patch(path(t2), change); r.Status != 400 {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	f.template(f.anna, M{"enabled": false, "sendInApp": false}) // one that is off needs no way to go
	if got := testkit.JSON[template](f.anna.Patch(path(t1), M{"enabled": false}).Want(200)); got.Enabled || got.Destination != t1.Destination || !got.DefaultForLeave {
		t.Errorf("changed: %+v", got)
	}
	f.ben.Patch(path(t1), M{}).WantProblem(404, "NOTIFICATION_TEMPLATE_NOT_FOUND")
	f.ben.Delete(path(t1)).WantProblem(404, "NOTIFICATION_TEMPLATE_NOT_FOUND")
	// Destinations can contain passwords
	for scope, want := range map[string]bool{"read": true, "all": false} {
		first := testkit.JSON[[]struct{ Destination *string }](f.anna.WithAPIToken(scope).Get("/geofences/templates").Want(200))[0]
		f.equal("hidden with the scope "+scope, first.Destination == nil, want)
	}
	// What used a template goes on without
	r := f.rule(M{"enterTemplateId": t2.ID}, f.anna)
	f.send(f.anna, 0, "in")
	f.anna.Delete(path(t2)).Want(204)
	f.equal("event", f.events(), "ENTER 0")
	if got := testkit.JSON[[]rule](f.anna.Get("/geofences/rules").Want(200)); got[0].ID != r.ID || got[0].EnterTemplateID != nil {
		t.Errorf("rule: %+v", got)
	}
}

func TestMessagesAsTheOwnerWantsThem(t *testing.T) {
	for name, c := range map[string]struct{ preferences, timezone, want string }{
		"nothing chosen":  {`{}`, "UTC", "03/01/2026 14:05:09"},
		"another place":   {`{"dateFormat":"YMD","timeFormat":"24h"}`, "Europe/Kyiv", "2026-03-01 16:05:09"},
		"with AM and PM":  {`{"dateFormat":"DMY","timeFormat":"12h"}`, "Europe/Kyiv", "01/03/2026 4:05:09 PM"},
		"with dots":       {`{"dateFormat":"DMY_DOT","timeFormat":"later"}`, "Nowhere/Land", "01.03.2026 14:05:09"},
		"an earlier name": {`{"dateFormat":"US"}`, "UTC", "03/01/2026 14:05:09"},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.Exec(`UPDATE users SET ui_preferences = $2::text::jsonb, timezone = $3 WHERE id = $1`, f.anna.ID, c.preferences, c.timezone)
			f.Exec(`UPDATE users SET full_name = ' ' WHERE id = $1`, f.anna.ID)
			f.rule(M{"enterTemplateId": f.template(f.anna, M{"titleTemplate": "{{ subjectName }} {{eventCode}} $1", "bodyTemplate": "{{timestamp}} {{timestampUtc}} {{lat}}"}).ID}, f.anna)
			f.anna.Deliver([]testkit.Message{{Lat: 50, Lon: 30, Time: time.Date(2026, 3, 1, 14, 5, 9, 0, time.UTC), Accuracy: 5}})
			events, _ := f.search("")
			f.equal("event", *events[0].Title+" | "+events[0].Message, "anna@example.com ENTER $1 | "+c.want+" 2026-03-01T14:05:09Z 50.0")
		})
	}
}

func TestTheInboxIsAChoice(t *testing.T) {
	f := start(t)
	quiet := f.template(f.anna, M{"sendInApp": false, "destination": "tgram://a/b"})
	f.rule(M{"enterTemplateId": quiet.ID}, f.anna)
	f.send(f.anna, 0, "in")
	events, _ := f.search("")
	inbox := func() int { return testkit.Value[int](f.Backend, `SELECT count(*) FROM user_notifications`) }
	f.equal("a template without the inbox", fmt.Sprint(events[0].DeliveryStatus, inbox()), "PENDING0")
	f.Exec(`UPDATE notification_templates SET enabled = false`)
	f.send(f.anna, 1, "out")
	events, _ = f.search("")
	f.equal("without any template", fmt.Sprint(events[0].Message, " ", events[0].DeliveryStatus, " ", inbox()), "anna left geofence 'Office' at 03/01/2026 12:01:00 SKIPPED 0")
}

func TestSearchAndSeen(t *testing.T) {
	f := start(t)
	f.share(true)
	f.rule(nil, f.anna, f.ben)
	f.send(f.anna, 0, "in", "out")
	f.send(f.ben, 5, "in", "out", "in")
	all, _ := f.search("?sortDirection=asc")
	list := func(query string) string {
		t.Helper()
		events, total := f.search(query)
		out := fmt.Sprint(total, ":")
		for _, e := range events {
			out += fmt.Sprint(" ", e.OccurredAt.Sub(noon).Minutes())
		}
		return out
	}
	for query, want := range map[string]string{
		"": "5: 7 6 5 1 0", "?size=2&page=1": "5: 5 1", "?size=2&page=9": "5:", "?size=0": "5: 7", "?page=-1&size=1000": "5: 7 6 5 1 0",
		"?eventTypes=enter": "3: 7 5 0", "?eventTypes=ENTER,leave": "5: 7 6 5 1 0", "?subjectUserIds=" + f.anna.ID.String(): "2: 1 0",
		"?from=2026-03-01T12:01:00Z&to=2026-03-01T12:06:00Z": "3: 6 5 1", "?sortBy=eventType&sortDirection=asc": "5: 7 5 0 6 1", "?sortBy=subject&sortDirection=asc": "5: 1 0 7 6 5",
		fmt.Sprintf("?afterId=%d&size=2", all[1].ID): "3: 5 6", fmt.Sprintf("?afterId=%d", all[4].ID): "0:",
	} {
		f.equal(query, list(query), want)
	}
	for _, query := range []string{"?from=x", "?to=x", "?from=2026-03-02T00:00:00Z&to=2026-03-01T00:00:00Z", "?subjectUserIds=x", "?eventTypes=STAY", "?sortBy=name"} {
		f.anna.Get("/geofences/events"+query).WantProblem(400, "INVALID_GEOFENCE_QUERY")
	}

	unread := func() string {
		return fmt.Sprint(testkit.JSON[struct{ Count int }](f.anna.Get("/geofences/events/unread-count").Want(200)).Count, " ",
			testkit.Value[int](f.Backend, `SELECT count(*) FROM user_notifications WHERE seen_at IS NULL`))
	}
	seen := fmt.Sprintf("/geofences/events/%d/read-status", all[0].ID)
	f.ben.Patch(seen, nil).WantProblem(404, "GEOFENCE_EVENT_NOT_FOUND")
	if e := testkit.JSON[event](f.anna.Patch(seen, nil).Want(200)); !e.Seen {
		t.Errorf("got %+v", e)
	}
	f.equal("one is seen", unread()+" "+list("?unreadOnly=true"), "4 4 4: 7 6 5 1")
	f.equal("all are seen", testkit.JSON[M](f.anna.Patch("/geofences/events/read-status", nil).Want(200))["updatedCount"], 4)
	f.equal("nothing is left", unread(), "0 0")
}

// apprise is the server that passes messages on.
func (f *fixture) apprise(answer func() int) (messages func() []M) {
	var mu sync.Mutex
	var got []M
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := M{}
		json.UnmarshalRead(r.Body, &m)
		mu.Lock()
		defer mu.Unlock()
		m["path"], m["key"] = r.Method+" "+r.URL.Path, r.Header.Get("X-Api-Key")
		got = append(got, m)
		w.WriteHeader(answer())
		fmt.Fprint(w, "the answer")
	}))
	f.t.Cleanup(server.Close)
	f.Set("system.notifications.apprise.enabled", "true")
	f.Set("system.notifications.apprise.api-url", server.URL)
	f.Set("system.notifications.apprise.auth-token", "token")
	return func() []M {
		mu.Lock()
		defer mu.Unlock()
		m := got
		got = nil
		return m
	}
}

func (f *fixture) deliver() string {
	f.t.Helper()
	if err := f.Geofences.Deliver(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	e, _ := f.search("")
	failure := "-"
	if e[0].LastDeliveryError != nil {
		failure = *e[0].LastDeliveryError
	}
	return fmt.Sprint(e[0].DeliveryStatus, " ", e[0].DeliveryAttempts, " ", failure, " ", testkit.Value[string](f.Backend, `SELECT delivery_status FROM user_notifications WHERE object_ref = $1::bigint::text`, e[0].ID))
}

func TestDelivery(t *testing.T) {
	f := start(t)
	status := 500
	messages := f.apprise(func() int { return status })
	f.rule(M{"enterTemplateId": f.template(f.anna, M{"destination": "tgram://a/b\ndiscord://c/d", "titleTemplate": "Hello"}).ID}, f.anna)
	f.send(f.anna, 0, "in")
	for i := 1; i <= 4; i++ {
		f.equal("it fails", f.deliver(), fmt.Sprintf("PENDING %d HTTP 500: the answer PENDING", i))
	}
	f.equal("the fifth time", f.deliver(), "FAILED 5 HTTP 500: the answer FAILED")
	if sent := messages(); len(sent) != 5 || fmt.Sprint(sent[0]["urls"]) != "[tgram://a/b discord://c/d]" || sent[0]["title"] != "Hello" || sent[0]["path"] != "POST /notify" || sent[0]["key"] != "token" {
		t.Errorf("sent %v", sent)
	}
	f.equal("no more", fmt.Sprint(f.deliver(), " ", len(messages())), "FAILED 5 HTTP 500: the answer FAILED 0")
	status = 200
	f.send(f.anna, 1, "out") // the default for leaving goes to the inbox only
	f.send(f.anna, 2, "in")
	f.equal("it works", f.deliver(), "SENT 1 - SENT")
	f.equal("once", len(messages()), 1)
	f.Set("system.notifications.apprise.enabled", "false")
	f.send(f.anna, 3, "out", "in")
	if got := f.deliver(); !strings.HasPrefix(got, "SKIPPED 0 Apprise delivery disabled or not configured") {
		t.Errorf("switched off: %s", got)
	}
}

func TestTryingAnAddress(t *testing.T) {
	f := start(t)
	try := func(body M) string {
		t.Helper()
		r := testkit.JSON[struct {
			Success    bool
			StatusCode int
			Detail     string
		}](f.anna.Post("/geofences/templates/connection-tests", body).Want(200))
		return fmt.Sprint(r.Success, r.StatusCode, " ", r.Detail)
	}
	f.equal("switched off", try(M{}), "false 0 Apprise notifications are disabled")
	status := 200
	messages := f.apprise(func() int { return status })
	f.equal("status", fmt.Sprint(testkit.JSON[M](f.anna.Get("/geofences/templates/capabilities").Want(200))), "map[appriseConfigured:true appriseEnabled:true]")
	f.equal("the server", try(M{}), "true 200 Apprise endpoint is reachable")
	f.equal("an address", try(M{"destination": "tgram://a/b"}), "true 200 Delivered")
	f.equal("a key", try(M{"externalRoutingMode": "KEY_TAG", "appriseConfigKey": "my key", "appriseTag": "x", "title": "T"}), "true 200 Delivered")
	f.equal("no key", try(M{"externalRoutingMode": "KEY_TAG"}), "false 0 Apprise config key is not configured")
	sent := messages()
	f.equal("requests", fmt.Sprint(sent[0]["path"], " ", sent[1]["title"], " ", sent[2]["path"], " ", sent[2]["title"], sent[2]["tag"]), "GET / GeoPulse Apprise Test POST /notify/my key Tx")
	status = 403
	f.equal("a wrong token", try(M{}), "false 403 Apprise test request failed with HTTP 403")
	status = 404
	f.equal("no page there", try(M{}), "true 404 Apprise endpoint is reachable")
}

func TestOldEventsAreDeleted(t *testing.T) {
	f := start(t)
	f.rule(nil, f.anna)
	f.send(f.anna, 0, "in", "out", "in")
	f.Exec(`UPDATE geofence_events SET occurred_at = now() - interval '89 days' WHERE id = (SELECT min(id) FROM geofence_events)`)
	f.Exec(`UPDATE geofence_events SET occurred_at = now() - interval '91 days' WHERE id = (SELECT max(id) FROM geofence_events)`)
	clean := func() int {
		if err := f.Geofences.DeleteOld(t.Context()); err != nil {
			t.Fatal(err)
		}
		_, total := f.search("")
		return total
	}
	f.Set("system.notifications.geofence-events.cleanup.enabled", "false")
	f.equal("switched off", clean(), 3)
	f.Set("system.notifications.geofence-events.cleanup.enabled", "true")
	f.Set("system.notifications.geofence-events.retention-days", "400")
	f.equal("later", clean(), 3)
	f.Set("system.notifications.geofence-events.retention-days", "90")
	f.equal("old ones", clean() < 3, true)
}
