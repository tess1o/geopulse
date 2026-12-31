package note_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

var (
	kyiv = testkit.Place{Lat: 50.4501, Lon: 30.5234}
	lviv = testkit.Place{Lat: 49.8397, Lon: 24.0297}
)

type note struct {
	ID                                                               int64
	Source, Title, ContentMarkdown, Snippet, ExternalID, ExternalURL string
	EventTime                                                        time.Time
	Latitude, Longitude                                              *float64
	LocationSource, AnchorType                                       string
	AnchorID                                                         *int64
	Editable, Truncated                                              bool
}

type found struct {
	Notes                                 []note
	TotalCount, GeopulseCount, MemosCount int
}

func search(u *testkit.User, query string) found {
	return testkit.JSON[found](u.Get("/notes/search" + query).Want(200))
}

func (f found) titles() string {
	var titles []string
	for _, n := range f.Notes {
		titles = append(titles, n.Title)
	}
	return strings.Join(titles, ", ")
}

func create(u *testkit.User, body M) note {
	if body["contentMarkdown"] == nil {
		body["contentMarkdown"] = "text"
	}
	return testkit.JSON[note](u.Post("/notes", body).Want(201))
}

func addStay(b *testkit.Backend, u *testkit.User, start string, seconds int, at testkit.Place) int64 {
	return testkit.Value[int64](b, `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated)
		VALUES ($1, $2::timestamptz, $3, st_setsrid(st_makepoint($5, $4), 4326), 'Home', now(), now()) RETURNING id`, u.ID, start, seconds, at.Lat, at.Lon)
}

func addTrip(b *testkit.Backend, u *testkit.User, start string, seconds int, from, to testkit.Place) int64 {
	return testkit.Value[int64](b, `INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
		VALUES ($1, $2::timestamptz, $3, 1000, st_setsrid(st_makepoint($5, $4), 4326), st_setsrid(st_makepoint($7, $6), 4326), 'CAR', now(), now()) RETURNING id`,
		u.ID, start, seconds, from.Lat, from.Lon, to.Lat, to.Lon)
}

// diary is what TimelineNoteSearchIntegrationTest of the Java backend has.
func diary(t *testing.T) (*testkit.Backend, *testkit.User, int64) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	add := func(u *testkit.User, title, at string, place *testkit.Place) {
		body := M{"title": title, "eventTime": at}
		if place != nil {
			body["latitude"], body["longitude"] = place.Lat, place.Lon
		}
		create(u, body)
	}
	add(anna, "Breakfast", "2026-03-01T08:00:00Z", &kyiv)
	add(anna, "Lunch", "2026-03-01T12:00:00Z", &testkit.Place{Lat: kyiv.Lat + 0.0027, Lon: kyiv.Lon})
	add(anna, "Museum", "2026-03-02T15:00:00Z", &lviv)
	add(anna, "Thoughts", "2026-03-03T10:00:00Z", nil)
	add(anna, "Old", "2026-02-01T09:00:00Z", &kyiv)
	add(ben, "Not yours", "2026-03-01T09:00:00Z", &kyiv)
	return b, anna, addStay(b, anna, "2026-03-03T09:00:00Z", 7200, kyiv)
}

const all = "?from=2026-01-01T00:00:00Z&to=2026-12-31T23:59:59Z"

func TestSearch(t *testing.T) {
	_, anna, stay := diary(t)
	march := search(anna, "?from=2026-03-01T00:00:00Z&to=2026-03-31T23:59:59Z")
	if march.titles() != "Breakfast, Lunch, Museum, Thoughts" || march.TotalCount != 4 || march.GeopulseCount != 4 || march.MemosCount != 0 || march.Notes[0].Source != "GEOPULSE" {
		t.Errorf("got %+v", march)
	}
	near := "&latitude=50.4501&longitude=30.5234&radiusMeters="
	for query, want := range map[string]string{
		"?from=2026-03-01T12:00:00Z&to=2026-03-02T15:00:00Z": "Lunch, Museum", // both ends count
		all + near + "100":  "Old, Breakfast, Thoughts",
		all + near + "1000": "Old, Breakfast, Lunch, Thoughts",
		all + near + "0":    "Old, Breakfast, Lunch, Museum, Thoughts",
		all + "&limit=2":    "Old, Breakfast",
	} {
		if got := search(anna, query).titles(); got != want {
			t.Errorf("%s: got %s", query, got)
		}
	}
	thoughts := march.Notes[3]
	if *thoughts.Latitude != kyiv.Lat || *thoughts.Longitude != kyiv.Lon || thoughts.LocationSource != "DERIVED_STAY" || thoughts.AnchorType != "STAY" || *thoughts.AnchorID != stay {
		t.Errorf("got %+v", thoughts)
	}
	anna.Get("/notes/search?from=&to=").Want(200)
	anna.Get("/notes/search?from=x").WantProblem(400, "INVALID_NOTE_RANGE")
	anna.Get("/notes/search?from=2026-03-02T00:00:00Z&to=2026-03-01T00:00:00Z").WantProblem(400, "INVALID_NOTE_RANGE")
}

func TestANoteInADataGapIsAtTheClosestEndOfAStayOrTrip(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	const day = "?from=2026-01-01T00:00:00Z&to=2026-01-02T00:00:00Z"
	place := func(at string) (testkit.Place, note) {
		create(anna, M{"eventTime": at})
		n := search(anna, day).Notes[0]
		b.Exec(`DELETE FROM timeline_notes`)
		if n.Latitude == nil {
			return testkit.Place{}, n
		}
		return testkit.Place{Lat: *n.Latitude, Lon: *n.Longitude}, n
	}
	if at, n := place("2026-01-01T09:00:00Z"); n.Latitude != nil || n.LocationSource != "NONE" || n.AnchorType != "TIMESTAMP" {
		t.Errorf("without a timeline: got %v, %+v", at, n)
	}
	addStay(b, anna, "2026-01-01T08:00:00Z", 600, kyiv)
	addStay(b, anna, "2026-01-01T12:00:00Z", 600, lviv)
	addTrip(b, anna, "2026-01-01T15:00:00Z", 600, testkit.Place{Lat: 1, Lon: 2}, testkit.Place{Lat: 3, Lon: 4})
	addStay(b, anna, "2026-01-02T00:30:00Z", 600, lviv) // not in the period
	for at, want := range map[string]testkit.Place{
		"2026-01-01T08:20:00Z": kyiv, "2026-01-01T11:55:00Z": lviv, "2026-01-01T07:00:00Z": kyiv, "2026-01-01T14:59:00Z": {Lat: 1, Lon: 2},
		"2026-01-01T16:00:00Z": {Lat: 3, Lon: 4}, "2026-01-01T23:59:00Z": {Lat: 3, Lon: 4},
	} {
		if got, n := place(at); got != want || n.LocationSource != "DERIVED_GAP_NEIGHBOR" || n.AnchorType != "TIMESTAMP" || n.AnchorID != nil {
			t.Errorf("%s: got %v, %+v", at, got, n)
		}
	}
}

func TestANoteOnATripIsWhereTheUserWas(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	trip := addTrip(b, anna, "2026-01-01T10:00:00Z", 7200, testkit.Place{Lat: 50, Lon: 30}, testkit.Place{Lat: 52, Lon: 32})
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	anna.Record(new(testkit.Track).StayEvery(time.Minute, testkit.Place{Lat: 50.7, Lon: 30.1}, at.Add(30*time.Minute), at.Add(31*time.Minute)))
	for _, c := range []struct {
		eventTime any
		lat       float64
		source    string
	}{
		{"2026-01-01T10:25:00Z", 50.7, "DERIVED_TRIP_GPS"}, {"2026-01-01T10:46:00Z", 50.7, "DERIVED_TRIP_GPS"},
		{"2026-01-01T11:00:00Z", 51, "DERIVED_TRIP_INTERPOLATED"}, {"2026-01-01T12:00:00Z", 52, "DERIVED_TRIP_INTERPOLATED"},
		{nil, 50, "DERIVED_TRIP_INTERPOLATED"}, // when the trip began
	} {
		n := create(anna, M{"eventTime": c.eventTime, "anchorType": "TRIP", "anchorId": trip})
		if *n.Latitude != c.lat || n.LocationSource != c.source || n.AnchorType != "TRIP" || *n.AnchorID != trip {
			t.Errorf("%v: got %v %s", c.eventTime, *n.Latitude, n.LocationSource)
		}
	}
	n := search(func() *testkit.User {
		create(anna, M{"title": "free", "eventTime": "2026-01-01T10:25:01Z"})
		return anna
	}(), "?from=2026-01-01T10:25:01Z&to=2026-01-01T10:25:01Z").Notes[0]
	if *n.Latitude != 50.7 || n.AnchorType != "TRIP" || *n.AnchorID != trip {
		t.Errorf("got %+v", n)
	}
}

func TestNotesAreCreatedChangedAndDeleted(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	stay := addStay(b, anna, "2026-03-03T09:00:00Z", 7200, kyiv)
	n := create(anna, M{"title": "  Trip  ", "contentMarkdown": " # Big *day*\n```go\ncode```\n[link](x) ", "anchorType": "STAY", "anchorId": stay})
	if n.Title != "Trip" || n.ContentMarkdown != "# Big *day*\n```go\ncode```\n[link](x)" || n.Snippet != "Big day link x" || !n.Editable ||
		n.LocationSource != "DERIVED_STAY" || !n.EventTime.Equal(time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("got %+v", n)
	}
	if kept := testkit.Value[bool](b, `SELECT stay_id = $1 AND source_item_start_time = event_time AND source_item_duration_seconds = 7200
		AND source_start_latitude = 50.4501 FROM timeline_notes`, stay); !kept {
		t.Error("what finds the stay again is not stored")
	}
	path := "/notes/" + testkit.Value[string](b, `SELECT id::text FROM timeline_notes`)
	changed := testkit.JSON[note](anna.Patch(path, M{"contentMarkdown": strings.Repeat("😀 ", 300), "latitude": 1, "longitude": 2}).Want(200))
	if changed.Title != "" || *changed.Latitude != 1 || changed.LocationSource != "EXPLICIT" || !changed.EventTime.Equal(n.EventTime) || *changed.AnchorID != stay ||
		!strings.HasSuffix(changed.Snippet, "😀…") || len(changed.Snippet) > 1000 {
		t.Errorf("got %+v", changed)
	}
	if again := testkit.JSON[note](anna.Patch(path, M{"title": "x", "contentMarkdown": "y", "latitude": 5}).Want(200)); *again.Latitude != 1 || again.Title != "x" {
		t.Errorf("got %+v", again)
	}
	for _, body := range []M{{}, {"contentMarkdown": " "}, {"contentMarkdown": "x", "title": strings.Repeat("x", 256)}} {
		anna.Post("/notes", body).WantProblem(400, "VALIDATION_FAILED")
		anna.Patch(path, body).WantProblem(400, "VALIDATION_FAILED")
	}
	ben.Patch(path, M{"contentMarkdown": "x"}).WantProblem(404, "NOTE_NOT_FOUND")
	ben.Delete(path).WantProblem(404, "NOTE_NOT_FOUND")
	ben.Post("/notes", M{"contentMarkdown": "x", "anchorType": "STAY", "anchorId": stay}).WantProblem(400, "INVALID_NOTE_REQUEST")
	anna.Delete(path).Want(204)
	anna.Delete(path).WantProblem(404, "NOTE_NOT_FOUND")
	anna.Patch(path, M{"contentMarkdown": "x"}).WantProblem(404, "NOTE_NOT_FOUND")
	if got := search(anna, all); got.TotalCount != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestMapMarkers(t *testing.T) {
	_, anna, _ := diary(t)
	type marker struct {
		Latitude, Longitude float64
		Count               int
		LocationSource      string
		LatestEventTime     time.Time
		SingleNote          *note
	}
	type answer struct {
		Markers                  []marker
		TotalNotes, LocatedNotes int
	}
	got := testkit.JSON[answer](anna.Get("/notes/map-markers" + all).Want(200))
	if got.TotalNotes != 5 || got.LocatedNotes != 5 || len(got.Markers) != 3 {
		t.Fatalf("got %+v", got)
	}
	// The latest first. A place with notes whose location is known in different ways has no source.
	first, last := got.Markers[0], got.Markers[2]
	if first.Count != 3 || first.Latitude != 50.4501 || first.LocationSource != "NONE" || first.SingleNote != nil || first.LatestEventTime.Day() != 3 {
		t.Errorf("got %+v", first)
	}
	if last.Count != 1 || last.SingleNote == nil || last.SingleNote.Title != "Lunch" || last.LocationSource != "EXPLICIT" {
		t.Errorf("got %+v", last)
	}
	if got := testkit.JSON[answer](anna.Get("/notes/map-markers" + all + "&coordinatePrecision=1").Want(200)); got.Markers[0].Latitude != 50.45 {
		t.Errorf("got %+v", got.Markers[0])
	}
}

// memosServer is a Memos server with two pages of notes.
type memosServer struct {
	url string

	mu       sync.Mutex
	current  int // status of the current API; old servers answer 404
	post     int
	requests []string
	filters  []string
	created  M
}

func startMemos(t *testing.T) *memosServer {
	m := &memosServer{current: 200, post: 200}
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	m.url = server.URL + "/nested"
	return m
}

func (m *memosServer) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
	m.requests, m.filters = nil, nil
}

func (m *memosServer) asked() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.requests, ", ")
}

func (m *memosServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/nested")
	m.requests = append(m.requests, r.Method+" "+path)
	m.filters = append(m.filters, r.URL.Query().Get("filter"))
	status := http.StatusOK
	var answer any
	switch {
	case r.Header.Get("Authorization") != "Bearer secret":
		status = http.StatusUnauthorized
	case r.Method == http.MethodPost:
		status = m.post
		json.UnmarshalRead(r.Body, &m.created)
		answer = M{"name": "memos/created", "uid": "abc", "content": m.created["content"], "createTime": m.created["createTime"]}
	case path == "/api/memos":
		status = m.current
	}
	if answer == nil && r.URL.Query().Get("pageToken") == "next" {
		answer = M{"memos": []M{{"name": "memos/2", "content": "second", "createTime": "2026-03-01T10:00:00Z", "tags": []string{"travel", "#private"}},
			{"name": "memos/3", "content": strings.Repeat("x", 5000), "createTime": "2026-03-01T09:00:00Z", "location": M{"latitude": 1, "longitude": 2}}}}
	} else if answer == nil {
		answer = M{"memos": []M{{"name": "memos/1", "content": "**first**", "createTime": "2026-03-03T10:00:00Z", "extra": 1}}, "nextPageToken": "next"}
	}
	w.WriteHeader(status)
	json.MarshalWrite(w, answer)
}

const config = "/integrations/memos"

func TestNotesFromMemos(t *testing.T) {
	b, anna, stay := diary(t)
	m := startMemos(t)
	anna.Get(config).Want(204)
	anna.Put(config, M{"enabled": true, "serverUrl": m.url + "/", "apiKey": "secret", "maxContentBytes": 1000, "searchCacheEnabled": false}).Want(204)
	got := search(anna, all)
	if got.TotalCount != 8 || got.GeopulseCount != 5 || got.MemosCount != 3 {
		t.Fatalf("got %+v", got)
	}
	long, first := got.Notes[2], got.Notes[7]
	if long.ExternalID != "memos/3" || !long.Truncated || len(long.ContentMarkdown) > 1002 || *long.Latitude != 1 || long.LocationSource != "EXPLICIT" || long.Editable {
		t.Errorf("got %+v", long)
	}
	if first.Snippet != "first" || first.ExternalURL != m.url+"/memos/1" || first.LocationSource != "DERIVED_STAY" || *first.AnchorID != stay {
		t.Errorf("got %+v", first)
	}
	if m.asked() != "GET /api/memos, GET /api/memos" || m.filters[1] != "created_ts >= timestamp(1767225600) && created_ts <= timestamp(1798761599)" {
		t.Errorf("asked %s with %q", m.asked(), m.filters)
	}
	if n := search(anna, all+"&includeExternal=false").MemosCount; n != 0 {
		t.Errorf("%d notes from Memos", n)
	}

	anna.Put(config, M{"enabled": true, "serverUrl": m.url, "apiKey": "********", "includeTags": []string{` #a"b `, "travel"}, "excludeTags": []string{"private"}, "maxNotesPerRequest": 2}).Want(204)
	m.set(func() { m.current = 404 })
	if got := search(anna, all); got.MemosCount != 1 { // of the two that were asked for, one is private
		t.Errorf("got %+v", got)
	}
	if m.asked() != "GET /api/memos, GET /api/v1/memos, GET /api/v1/memos" || !strings.HasSuffix(m.filters[0], ` && ("a\"b" in tags || "travel" in tags)`) {
		t.Errorf("asked %s with %q", m.asked(), m.filters)
	}
	for _, status := range []int{401, 403, 500} {
		m.set(func() { m.current = status })
		anna.Get("/notes/search"+all).WantProblem(502, "BAD_GATEWAY")
		if m.asked() != "GET /api/memos" {
			t.Errorf("%d: asked %s", status, m.asked())
		}
	}
	b.Exec(`UPDATE users SET memos_preferences = memos_preferences || '{"enabled": false}'`)
	if got := search(anna, all); got.TotalCount != 5 {
		t.Errorf("got %+v", got)
	}
}

func TestAnswersOfMemosAreRemembered(t *testing.T) {
	b, anna, _ := diary(t)
	m := startMemos(t)
	configure := func(more M) {
		body := M{"enabled": true, "serverUrl": m.url, "apiKey": "secret"}
		for name, value := range more {
			body[name] = value
		}
		anna.Put(config, body).Want(204)
		m.set(func() {})
	}
	configure(nil)
	first := search(anna, all)
	asked := m.asked()
	// Where notes are is found out again each time: the timeline may have changed.
	b.Exec(`UPDATE timeline_stays SET location = st_setsrid(st_makepoint(3, 4), 4326)`)
	second := search(anna, all)
	if m.asked() != asked || len(second.Notes) != len(first.Notes) || *second.Notes[7].Latitude != 4 {
		t.Errorf("asked %s, got %+v", m.asked(), second.Notes[7])
	}
	search(anna, "?from=2026-01-02T00:00:00Z&to=2026-12-31T23:59:59Z")
	if m.asked() == asked {
		t.Error("another period gets the same answer")
	}
	configure(M{"includeTags": []string{"travel"}})
	if search(anna, all); m.asked() == "" {
		t.Error("the old answer is still used")
	}
	configure(M{"searchCacheEnabled": false})
	if search(anna, all); m.asked() == "" {
		t.Error("the cache is off, but used")
	}
	n := len(m.asked())
	if search(anna, all); len(m.asked()) == n {
		t.Error("the cache is off, but used")
	}
}

func TestNotesAreSavedInMemos(t *testing.T) {
	b, anna, stay := diary(t)
	m := startMemos(t)
	anna.Post("/notes", M{"contentMarkdown": "x", "destination": "MEMOS"}).WantProblem(400, "INVALID_NOTE_REQUEST")
	anna.Put(config, M{"enabled": true, "serverUrl": m.url, "apiKey": "secret", "defaultSaveDestination": "MEMOS", "defaultVisibility": "PROTECTED"}).Want(204)
	m.set(func() {})
	n := create(anna, M{"contentMarkdown": " hello ", "anchorType": "STAY", "anchorId": stay})
	if n.Source != "MEMOS" || n.ExternalURL != m.url+"/m/abc" || n.Editable || *n.Latitude != kyiv.Lat || n.LocationSource != "DERIVED_STAY" {
		t.Errorf("got %+v", n)
	}
	if at := m.created["location"].(M); m.created["content"] != "hello" || m.created["visibility"] != "PROTECTED" || at["placeholder"] != "Home" || m.created["createTime"] != "2026-03-03T09:00:00Z" {
		t.Errorf("sent %v", m.created)
	}
	if m.asked() != "GET /api/memos, POST /api/memos" {
		t.Errorf("asked %s", m.asked())
	}
	if create(anna, M{"destination": "GEOPULSE", "title": "here"}).Source != "GEOPULSE" {
		t.Error("the destination is ignored")
	}
	for status, path := range map[int]string{404: "/api/v1/memos", 410: "/api/v1/memos"} {
		m.set(func() { m.current = status })
		create(anna, M{"visibility": "PUBLIC"})
		if !strings.HasSuffix(m.asked(), "GET "+path+", POST "+path) || m.created["visibility"] != "PUBLIC" {
			t.Errorf("%d: asked %s", status, m.asked())
		}
	}
	// It is not tried again: that could save the note twice.
	for _, status := range []int{404, 410, 500} {
		m.set(func() { m.current, m.post = 200, status })
		anna.Post("/notes", M{"contentMarkdown": "x"}).WantProblem(502, "BAD_GATEWAY")
		if m.asked() != "GET /api/memos, POST /api/memos" {
			t.Errorf("%d: asked %s", status, m.asked())
		}
	}
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM timeline_notes WHERE title = 'here' OR content_markdown = 'x'`); n != 1 {
		t.Errorf("%d notes are stored here", n)
	}
}

func TestMemosPreferences(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	b.Exec(`UPDATE users SET memos_preferences = '{"serverUrl": "http://x", "apiKey": "k", "includeTags": null}'`)
	old := testkit.JSON[M](anna.Get(config).Want(200))
	if old["searchCacheEnabled"] != true || old["defaultVisibility"] != "PRIVATE" || old["maxNotesPerRequest"] != 1000.0 || old["apiKey"] != "********" || len(old["includeTags"].([]any)) != 0 {
		t.Errorf("got %v", old)
	}
	anna.Put(config, M{"enabled": true, "serverUrl": " https://memos.example.com/ ", "searchCacheEnabled": false, "includeTags": []string{" #travel ", "travel", "##work", " ", "#", "Work"},
		"excludeTags": []string{"#private", "private", "archive"}, "maxNotesPerRequest": -1}).Want(204)
	type preferences struct {
		ServerURL                string
		SearchCacheEnabled       bool
		MaxNotesPerRequest       int
		IncludeTags, ExcludeTags []string
	}
	got := testkit.JSON[preferences](anna.Get(config).Want(200))
	if got.ServerURL != "https://memos.example.com" || got.SearchCacheEnabled || got.MaxNotesPerRequest != 1000 ||
		!slices.Equal(got.IncludeTags, []string{"travel", "work", "Work"}) || !slices.Equal(got.ExcludeTags, []string{"private", "archive"}) {
		t.Errorf("got %+v", got)
	}
	if key := testkit.Value[string](b, `SELECT memos_preferences->>'apiKey' FROM users`); key != "k" {
		t.Errorf("the key is %s", key)
	}
	for _, body := range []M{{"enabled": true}, {"enabled": false, "serverUrl": "ftp://x"}, {"enabled": false, "serverUrl": "http://169.254.169.254/x"}} {
		anna.Put(config, body).WantProblem(400, "INVALID_MEMOS_CONFIG")
	}
	anna.Put(config, M{}).WantProblem(400, "VALIDATION_FAILED")
	b.User("ben").Put(config, M{"enabled": true, "serverUrl": "http://x"}).WantProblem(400, "INVALID_MEMOS_CONFIG")
}

func TestConnectionTests(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, m := b.User("anna"), startMemos(t)
	test := func(body M) M { return testkit.JSON[M](anna.Post(config+"/connection-tests", body).Want(200)) }
	if got := test(M{"serverUrl": m.url}); got["status"] != "API_KEY_REQUIRED" || got["success"] != false {
		t.Errorf("got %v", got)
	}
	if got := test(M{"serverUrl": m.url, "apiKey": "wrong"}); got["status"] != "CONNECTION_FAILED" || got["details"] != "Memos API error: 401" {
		t.Errorf("got %v", got)
	}
	m.set(func() { m.current = 404 })
	if got := test(M{"serverUrl": m.url, "apiKey": "secret"}); got["status"] != "CONNECTED" || got["success"] != true || got["memoCount"] != 1.0 {
		t.Errorf("got %v", got)
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) }))
	defer page.Close()
	if got := test(M{"serverUrl": page.URL, "apiKey": "x"}); got["details"] != "The server did not return a Memos API response" {
		t.Errorf("got %v", got)
	}
	anna.Post(config+"/connection-tests", M{}).WantProblem(400, "VALIDATION_FAILED")
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("secret of the server"))
	}))
	defer broken.Close()
	if got := fmt.Sprint(test(M{"serverUrl": broken.URL, "apiKey": "x"})); !strings.Contains(got, "success:false") || !strings.Contains(got, "500") || strings.Contains(got, "secret of") {
		t.Errorf("got %v", got)
	}
	if got := test(M{"serverUrl": "http://169.254.169.254", "apiKey": "x"}); got["success"] != false || !strings.Contains(fmt.Sprint(got["details"]), "not allowed") {
		t.Errorf("got %v", got)
	}
}

// An address in the network at home may be used, and one of a cloud that was saved with an earlier version is not asked.
func TestAddressesOfMemos(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	settings := func(url string) M { return M{"serverUrl": url, "apiKey": "key", "enabled": true} }
	anna.Put(config, settings("http://192.168.1.30:5230")).Want(204)
	anna.Put(config, settings("http://169.254.169.254")).Want(400)
	b.Exec(`UPDATE users SET memos_preferences = jsonb_set(memos_preferences, '{serverUrl}', '"http://169.254.169.254"') WHERE id = $1`, anna.ID)
	begun := time.Now()
	if r := anna.Get("/notes?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z"); r.Status >= 500 && r.Status != 502 || time.Since(begun) > 2*time.Second {
		t.Errorf("got %d after %v: %s", r.Status, time.Since(begun), r.Body)
	}
	if got := testkit.JSON[M](anna.Post(config+"/connection-tests", M{"serverUrl": "http://169.254.169.254"}).Want(200)); !strings.Contains(fmt.Sprint(got["details"]), "not allowed") {
		t.Errorf("with the saved key: %v", got)
	}
}

// A rebuild makes new rows of all stays and trips. Every note finds its own again, also when it is not the only one.
func TestAllNotesOfAStayOrTripFindItAgain(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	at := time.Date(2026, 5, 15, 6, 0, 0, 0, time.UTC)
	anna.Record(new(testkit.Track).Stay(kyiv, at, at.Add(2*time.Hour)).Drive(kyiv, lviv, at.Add(121*time.Minute), at.Add(8*time.Hour)).Stay(lviv, at.Add(481*time.Minute), at.Add(10*time.Hour)))
	anna.Rebuild()
	for kind, table := range map[string]string{"STAY": "timeline_stays", "TRIP": "timeline_trips"} {
		id := testkit.Value[int64](b, `SELECT id FROM `+table+` WHERE user_id = $1 ORDER BY timestamp LIMIT 1`, anna.ID)
		for range 2 {
			create(anna, M{"title": kind, "eventTime": "2026-05-15T07:00:00Z", "anchorType": kind, "anchorId": id})
		}
	}
	const found = `SELECT string_agg(concat(n.title, ' ', coalesce(to_char(coalesce(s.timestamp, t.timestamp) AT TIME ZONE 'UTC', 'HH24'), 'lost')), ', ' ORDER BY n.title, n.id)
		FROM timeline_notes n LEFT JOIN timeline_stays s ON s.id = n.stay_id LEFT JOIN timeline_trips t ON t.id = n.trip_id WHERE n.user_id = $1`
	before := testkit.Value[string](b, found, anna.ID)
	anna.Rebuild()
	if after := testkit.Value[string](b, found, anna.ID); after != before || strings.Contains(before, "lost") {
		t.Errorf("before: %s\n after: %s", before, after)
	}
}
