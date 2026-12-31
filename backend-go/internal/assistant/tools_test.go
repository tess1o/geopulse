package assistant_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type data struct {
	*testkit.Backend
	*testkit.User
	home, office, trip int64
}

// kyiv gives anna, who lives at UTC+2, rows around midnight whose numbers can be worked out by hand.
func kyiv(t *testing.T) *data {
	b := testkit.Start(t)
	d := &data{Backend: b, User: b.User("anna")}
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, d.ID)
	favorite := func(name string) int64 {
		return testkit.Value[int64](b, `INSERT INTO favorite_locations (user_id, name, city, country, type, geometry)
			VALUES ($1, $2, 'Kyiv', 'Homeland', 'POINT', st_setsrid(st_makepoint(30.5, 50.4), 4326)) RETURNING id`, d.ID, name)
	}
	d.home, d.office = favorite("Home"), favorite("Office")
	hotel := testkit.Value[int64](b, `INSERT INTO reverse_geocoding_location (id, user_id, display_name, city, country, provider_name, request_coordinates, result_coordinates, created_at, last_accessed_at)
		VALUES (777, $1, 'Hotel', 'Lviv', 'Awayland', 'x', st_setsrid(st_makepoint(24, 49.8), 4326), st_setsrid(st_makepoint(24, 49.8), 4326), now(), now()) RETURNING id`, d.ID)
	stay := func(column string, id int64, name, at string, seconds int) {
		b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, `+column+`, location_source, created_at, last_updated)
			VALUES ($1, $2::text::timestamptz, $3, st_setsrid(st_makepoint(30.5, 50.4), 4326), $4, $5, $6, now(), now())`,
			d.ID, at, seconds, name, id, map[string]string{"favorite_id": "FAVORITE", "geocoding_id": "GEOCODING"}[column])
	}
	stay("favorite_id", d.home, "Home", "2026-03-02T06:00Z", 3600)
	stay("favorite_id", d.home, "Home", "2026-03-05T06:00Z", 7200)
	stay("favorite_id", d.office, "Office", "2026-03-02T08:00Z", 1800)
	stay("geocoding_id", hotel, "Hotel", "2026-02-28T22:30Z", 300)
	stay("geocoding_id", hotel, "Hotel", "2026-03-10T10:00Z", 600)
	for _, trip := range []struct {
		at, kind         string
		meters, duration int
	}{{"2026-03-01T22:30Z", "WALK", 1000, 600}, {"2026-03-02T22:30Z", "CAR", 5000, 900}} {
		b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
			VALUES ($1, $2::text::timestamptz, $3, $4, $5, st_setsrid(st_makepoint(1, 2), 4326), st_setsrid(st_makepoint(1, 3), 4326), now(), now())`, d.ID, trip.at, trip.duration, trip.meters, trip.kind)
	}
	for title, at := range map[string]string{"Early": "2026-03-01T21:30Z", "Midnight": "2026-03-01T22:30Z", "Late": "2026-03-02T21:30Z", "Next": "2026-03-02T22:30Z"} {
		b.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location) VALUES ($1, $2, 'x', 'x', $3::text::timestamptz, st_setsrid(st_makepoint(30.5, 50.4), 4326))`, d.ID, title, at)
	}
	return d
}

var secondOfMarch = M{"startDate": "2026-03-02", "endDate": "2026-03-02"}

type found struct {
	Days []struct {
		Date     string
		Counts   struct{ Stays, Trips, Notes, Photos int }
		Evidence []M
	}
	NextCursor string
	Complete   bool
}

func TestSearchFindsDaysOfTheUser(t *testing.T) {
	t.Parallel()
	d := kyiv(t)
	ben := d.Backend.User("ben")
	live(d.Backend, ben, "Secret Base")
	texts, _ := use(t, d.User, "searchTimeline", M{"query": M{"fromDate": "2026-03-02", "toDate": "2026-03-02", "hasNote": true, "trip": M{"types": []string{"WALK"}, "minDistanceMeters": 900}}})
	var result found
	if err := json.Unmarshal([]byte(texts[0]), &result, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	if len(result.Days) != 1 || !result.Complete || strings.Contains(texts[0], "latitude") || strings.Contains(texts[0], `"query"`) || strings.Contains(texts[0], "nextCursor") {
		t.Fatalf("got %s", texts[0])
	}
	day := result.Days[0]
	if day.Date != "2026-03-02" || day.Counts.Trips != 1 || day.Counts.Notes != 2 || day.Counts.Stays != 2 {
		t.Errorf("got %+v", day)
	}
	kinds := map[any]int{}
	for _, e := range day.Evidence {
		kinds[e["kind"]]++
		switch e["kind"] {
		case "TRIP":
			if _, number := e["id"].(float64); !number || e["startUtc"] != "2026-03-01T22:30:00Z" || e["endUtc"] != "2026-03-01T22:40:00Z" || fmt.Sprint(e["matched"]) != "[trip]" || e["metrics"].(M)["distanceMeters"] != 1000.0 {
				t.Errorf("got %v", e)
			}
		case "NOTE":
			if fmt.Sprint(e["matched"]) != "[hasNote]" || e["endUtc"] != nil {
				t.Errorf("got %v", e)
			}
		case "STAY":
			if e["matched"] != nil {
				t.Errorf("got %v", e)
			}
		}
	}
	if kinds["TRIP"] != 1 || kinds["NOTE"] != 2 || kinds["STAY"] != 2 {
		t.Errorf("got %v", kinds)
	}

	first := value[found](t, d.User, "searchTimeline", M{"query": M{}, "limit": 1})
	second := value[found](t, d.User, "searchTimeline", M{"query": M{}, "limit": 1, "cursor": first.NextCursor})
	if first.Days[0].Date != "2026-03-10" || len(second.Days) != 1 || second.Days[0].Date != "2026-03-05" {
		t.Errorf("got %v, then %v", first, second)
	}
	long := M{"query": M{"stay": M{"minDurationSeconds": 7000}}}
	for u, want := range map[*testkit.User]string{d.User: "2026-03-05 Home", ben: "2026-03-02 Secret Base"} {
		if got := value[found](t, u, "searchTimeline", long); len(got.Days) != 1 || got.Days[0].Date+" "+fmt.Sprint(got.Days[0].Evidence[0]["title"]) != want {
			t.Errorf("got %+v, want %s", got, want)
		}
	}
}

func TestSearchSaysWhichFieldIsWrong(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	for arguments, field := range map[string]string{
		`{"query":{"weather":{"conditions":["HAIL"]}}}`:     "query.weather.conditions",
		`{"query":{"weather":{"rain":true}}}`:               "query.weather.rain",
		`{"query":{"trip":{"distance":1000}}}`:              "query.trip.distance",
		`{"query":{"trip":{"minDistanceMeters":"1000"}}}`:   "query.trip.minDistanceMeters",
		`{"query":{"photos":{"text":42}}}`:                  "query.photos.text",
		`{"query":{},"targetUser":"friend@example.com"}`:    "targetUser",
		`{"query":{},"limit":"10"}`:                         "limit",
		`{"query":{"weather":{"minTempC":5,"maxTempC":4}}}`: "weather.minTempC",
		`{"query":{"places":[{"type":"FAVORITE","id":5}]}}`: "places.id",
	} {
		m.will(uses("searchTimeline", arguments))
		ask(anna, "hi")
		e := toolError(t, m)
		if e["code"] != "INVALID_TIMELINE_REQUEST" || e["field"] != field || !strings.Contains(e["message"].(string), field) {
			t.Errorf("%s: got %v, want %s", arguments, e, field)
		}
		var body M
		if err := json.Unmarshal([]byte(arguments), &body); err != nil {
			t.Fatal(err)
		}
		if texts, failed := use(t, anna, "searchTimeline", body); !failed || !strings.HasPrefix(texts[0], "INVALID_TIMELINE_REQUEST: ") || !strings.Contains(texts[0], field) {
			t.Errorf("%s: MCP says %q", arguments, texts)
		}
	}
	if p := anna.Post("/timeline/search", M{"query": M{"weather": M{"drizzle": true}}}).WantProblem(400, "INVALID_TIMELINE_REQUEST"); p["detail"] != "query.weather.drizzle has an invalid value" {
		t.Errorf("got %v", p)
	}
}

// toolError is what the model was told about the tool it has used last.
func toolError(t *testing.T, m *model) M {
	t.Helper()
	messages := m.asked[len(m.asked)-1].Messages
	var said struct{ Error M }
	if err := json.Unmarshal([]byte(messages[len(messages)-1].Content), &said, json.MatchCaseInsensitiveNames(true)); err != nil || said.Error == nil {
		t.Fatalf("got %s, %v", messages[len(messages)-1].Content, err)
	}
	return said.Error
}

func TestTheModelIsToldWhatIsWrong(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna, ben, bella := b.User("anna"), b.User("ben"), b.User("bella")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	for _, friend := range []*testkit.User{ben, bella} {
		b.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, anna.ID, friend.ID)
		b.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location) VALUES ($1, $2, true, true)`, friend.ID, anna.ID)
	}
	fails := func(tool, arguments string) M {
		m.will(uses(tool, arguments))
		ask(anna, "hi")
		return toolError(t, m)
	}
	if e := fails("queryTimeline", `{"startDate":"2026-01-01","endDate":"2026-01-02","targetScope":"FRIEND"}`); e["code"] != "FRIEND_SELECTION_REQUIRED" || len(e["candidates"].([]any)) != 2 {
		t.Errorf("got %v", e)
	}
	if e := fails("getTripDetails", `{"tripId":"abc"}`); e["code"] != "INVALID_ARGUMENT" || e["argument"] != "tripId" {
		t.Errorf("got %v", e)
	}
	if e := fails("getTripDetails", `{"tripId":5}`); e["code"] != "TRIP_NOT_FOUND" || !strings.Contains(e["message"].(string), "listTrips") {
		t.Errorf("got %v", e)
	}
	if e := fails("getCoverageSummary", `{}`); e["code"] != "COVERAGE_DISABLED" {
		t.Errorf("got %v", e)
	}
	b.Exec(`UPDATE users SET coverage_enabled = true WHERE id = $1`, anna.ID)
	b.Exec(`INSERT INTO coverage_state (user_id, tracking, rollup_rebuild_needed) VALUES ($1, true, true) ON CONFLICT (user_id) DO UPDATE SET tracking = true, rollup_rebuild_needed = true`, anna.ID)
	if e := fails("getCoverageSummary", `{}`); e["code"] != "COVERAGE_REBUILDING" || !strings.Contains(e["message"].(string), "try again") {
		t.Errorf("got %v", e)
	}
	b.Exec(`UPDATE coverage_state SET rollup_rebuild_needed = false, full_build_requested = false WHERE user_id = $1`, anna.ID)
	if s := value[M](t, anna, "getCoverageSummary", nil); s["gridMeters"] != 50.0 {
		t.Errorf("got %v", s)
	}
}

func TestToolsUseTheDaysOfTheUser(t *testing.T) {
	t.Parallel()
	d := kyiv(t)
	titles := func(tool, list, name string, arguments M) string {
		t.Helper()
		var all []string
		for _, item := range value[M](t, d.User, tool, arguments)[list].([]any) {
			all = append(all, fmt.Sprint(item.(M)[name]))
		}
		return strings.Join(all, " ")
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %s, want %s", what, got, want)
		}
	}
	want("notes", titles("searchNotes", "notes", "title", secondOfMarch), "Midnight Late")
	if s := value[M](t, d.User, "getStatistics", secondOfMarch); s["totalDistanceMeters"] != 1000.0 || s["timeMovingSeconds"] != 600.0 { // only the walk at 00:30
		t.Errorf("got %v", s)
	}

	b := d.Backend
	rule := testkit.Value[int64](b, `INSERT INTO geofence_rules (owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon, monitor_enter, monitor_leave, cooldown_seconds, status)
		VALUES ($1, 'Work', 50.5, 30.6, 50.4, 30.5, true, true, 0, 'ACTIVE') RETURNING id`, d.ID)
	for _, e := range [][3]string{{"ENTER", "Arrived", "2026-03-02T07:00Z"}, {"LEAVE", "Left", "2026-03-02T16:00Z"}, {"ENTER", "Again", "2026-03-03T07:00Z"}} {
		b.Exec(`INSERT INTO geofence_events (owner_user_id, rule_id, subject_user_id, subject_display_name, event_type, occurred_at, title, message, delivery_status)
			VALUES ($1, $2, $1, 'S', $3, $4::text::timestamptz, $5, 'x', 'SENT')`, d.ID, rule, e[0], e[2], e[1])
	}
	want("events of a day", titles("listGeofenceEvents", "items", "title", secondOfMarch), "Left Arrived")
	want("arrivals", titles("listGeofenceEvents", "items", "title", M{"eventType": "ENTER"}), "Again Arrived")

	d.Post("/timeline-labels", M{"name": "Spring", "startTime": "2026-03-09T22:00:00Z", "endTime": "2026-03-12T21:59:59Z"}).Want(201)
	for day, count := range map[string]int{"2026-03-12": 1, "2026-03-13": 0} {
		if texts, failed := use(t, d.User, "listTimelineLabels", M{"startDate": day, "endDate": day}); failed || len(texts) != count {
			t.Errorf("labels of %s: %q", day, texts)
		}
	}

	trip := testkit.JSON[struct{ ID int64 }](d.Post("/trips", M{"name": "Rome", "startTime": "2030-04-01T00:00:00Z", "endTime": "2030-04-05T00:00:00Z"}).Want(201))
	d.Post(fmt.Sprintf("/trips/%d/plan-items", trip.ID), M{"title": "Colosseum", "latitude": 41.89, "longitude": 12.49, "plannedDay": "2030-04-02"}).Want(201)
	for status, count := range map[string]int{"UPCOMING": 1, "COMPLETED": 0} {
		if texts, failed := use(t, d.User, "listTrips", M{"status": status}); failed || len(texts) != count {
			t.Errorf("trips %s: %q", status, texts)
		}
	}
	want("stops", titles("getTripDetails", "planItems", "title", M{"tripId": trip.ID}), "Colosseum")
	details := value[struct {
		Trip    struct{ Name string }
		Summary struct{ PlanItemsTotal, PlanItemsVisited int }
	}](t, d.User, "getTripDetails", M{"tripId": trip.ID})
	if details.Trip.Name != "Rome" || details.Summary.PlanItemsTotal != 1 || details.Summary.PlanItemsVisited != 0 {
		t.Errorf("got %+v", details)
	}

	for month, counts := range map[int]string{2: "0 0", 3: "5 2"} { // the first night in the hotel is in March where anna lives
		metrics := value[M](t, d.User, "getPeriodDigest", M{"year": 2026, "month": month})["metrics"].(M)
		want(fmt.Sprint("digest of month ", month), fmt.Sprint(metrics["stayCount"], " ", metrics["tripCount"]), counts)
	}
	if year := value[M](t, d.User, "getPeriodDigest", M{"year": 2026}); year["metrics"].(M)["totalDistance"] != 6000.0 || year["period"].(M)["month"] != nil {
		t.Errorf("got %v", year)
	}
	distance := value[M](t, d.User, "getJourneyInsights", nil)["distanceTraveled"].(M)
	want("kilometers", fmt.Sprint(distance["byCar"], " ", distance["byWalk"]), "5 1")
}

func TestToolsAboutPlaces(t *testing.T) {
	t.Parallel()
	d := kyiv(t)
	ben := d.Backend.User("ben")
	home := M{"type": "favorite", "id": d.home}
	if p := value[M](t, d.User, "getPlaceDetails", home); p["locationName"] != "Home" || p["statistics"].(M)["totalVisits"] != 2.0 {
		t.Errorf("got %v", p)
	}
	type visits struct {
		Items []struct {
			StayDuration int
			Timestamp    string
		}
		TotalElements int
	}
	if v := value[visits](t, d.User, "getPlaceVisits", M{"type": "favorite", "id": d.home, "sortBy": "STAYDURATION", "sortDirection": "ASC"}); len(v.Items) != 2 || v.Items[0].StayDuration != 3600 || v.Items[1].StayDuration != 7200 {
		t.Errorf("got %+v", v)
	}
	if v := value[visits](t, d.User, "getPlaceVisits", M{"type": "favorite", "id": d.home, "page": "0", "size": 1}); len(v.Items) != 1 || v.TotalElements != 2 || v.Items[0].Timestamp != "2026-03-05T06:00:00Z" {
		t.Errorf("got %+v", v)
	}
	d.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, location_source, created_at, last_updated)
		SELECT $1, '2026-04-01'::timestamp + n * interval '1 hour', 60, st_setsrid(st_makepoint(30.5, 50.4), 4326), 'Office', $2, 'FAVORITE', now(), now() FROM generate_series(1, 120) n`, d.ID, d.office)
	for size, want := range map[any]int{nil: 20, 1000: 100} {
		if v := value[visits](t, d.User, "getPlaceVisits", M{"type": "favorite", "id": d.office, "size": size}); len(v.Items) != want || v.TotalElements != 121 {
			t.Errorf("size %v: got %d of %d", size, len(v.Items), v.TotalElements)
		}
	}
	d.Exec(`DELETE FROM timeline_stays WHERE user_id = $1 AND stay_duration = 60`, d.ID)

	if texts, _ := use(t, d.User, "searchVisitedPlaces", M{"query": " Kyi ", "type": "City"}); len(texts) != 1 || !strings.Contains(texts[0], `"Kyiv"`) {
		t.Errorf("got %q", texts)
	}
	if c := value[M](t, d.User, "getCityDetails", M{"name": "Kyiv"}); c["cityName"] != "Kyiv" {
		t.Errorf("got %v", c)
	}
	wantFailure(t, ben, "getCityDetails", M{"name": "Kyiv"}, "CITY_NOT_FOUND")
	type list struct {
		Items []struct {
			CountryName, CityName string
			TotalDuration         int
		}
		TotalCount int
		Truncated  bool
	}
	if got := fmt.Sprint(value[list](t, d.User, "listVisitedCountries", nil)); got != "{[{Homeland  12600} {Awayland  900}] 2 false}" {
		t.Error(got)
	}
	if got := fmt.Sprint(value[list](t, d.User, "listVisitedCountries", M{"limit": 1})); got != "{[{Homeland  12600}] 2 true}" {
		t.Error(got)
	}
	if got := value[list](t, d.User, "listVisitedCities", M{"limit": 1}); len(got.Items) != 1 || got.Items[0].CityName != "Kyiv" || !got.Truncated || got.TotalCount != 2 {
		t.Errorf("got %+v", got)
	}
	if c := value[M](t, d.User, "getCountryDetails", M{"name": "Homeland"}); c["statistics"].(M)["totalVisits"] != 3.0 {
		t.Errorf("got %v", c)
	}
}

func TestExplanationsAreOfTheEventThatWasListed(t *testing.T) {
	t.Parallel()
	d := kyiv(t)
	for _, c := range []struct{ tool, name, value, kind, start, end string }{
		{"getVisitedLocations", "locationName", "Office", "STAY", "2026-03-02T08:00:00Z", "2026-03-02T08:30:00Z"},
		{"getTripMovements", "movementType", "CAR", "TRIP", "2026-03-02T22:30:00Z", "2026-03-02T22:45:00Z"},
	} {
		texts, _ := use(t, d.User, c.tool, M{"startDate": "2026-03-02", "endDate": "2026-03-03"})
		seen := false
		for _, text := range texts {
			var event M
			if err := json.Unmarshal([]byte(text), &event); err != nil {
				t.Fatal(err)
			}
			if event[c.name] != c.value {
				continue
			}
			seen = true
			if e := value[M](t, d.User, "explainTimelineEvent", M{"kind": c.kind, "id": event["id"]}); e["kind"] != c.kind || e["id"] != event["id"] || e["startTime"] != c.start || e["endTime"] != c.end {
				t.Errorf("got %v", e)
			}
		}
		if !seen {
			t.Errorf("%s: got %q", c.tool, texts)
		}
	}
	wantFailure(t, d.User, "explainTimelineEvent", M{"kind": "trip", "id": 9999}, "TIMELINE_EVENT_NOT_FOUND")
}

func TestSearchPhotos(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, anna.ID)
	var asked string
	broken := false
	immich := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"id": "me"}`)
			return
		}
		if broken {
			w.WriteHeader(500)
			return
		}
		body, _ := io.ReadAll(r.Body)
		asked = string(body)
		io.WriteString(w, `{"assets": {"total": 1, "count": 1, "items": [{"id": "p1", "ownerId": "me", "originalFileName": "a.jpg", "fileCreatedAt": "2026-03-01T12:00:00Z", "type": "IMAGE"}]}}`)
	}))
	t.Cleanup(immich.Close)
	days := M{"startDate": "2026-03-01", "endDate": "2026-03-02"}
	wantFailure(t, anna, "searchPhotos", days, "IMMICH_NOT_CONFIGURED")
	anna.Put("/integrations/immich", M{"serverUrl": immich.URL, "apiKey": "k", "enabled": true}).Want(204)
	texts, failed := use(t, anna, "searchPhotos", days)
	if failed || !strings.Contains(texts[0], `"p1"`) || strings.Contains(texts[0], "Url") || !strings.Contains(asked, "2026-02-28T22:00:00") || !strings.Contains(asked, "2026-03-02T21:59:59") {
		t.Errorf("got %q for %s", texts, asked)
	}
	wantFailure(t, anna, "searchPhotos", M{"startDate": "2026-03-01", "endDate": "2026-03-02", "latitude": 50}, "INVALID_ARGUMENT")
	broken = true
	if texts, failed := use(t, anna, "searchPhotos", M{"startDate": "2026-04-01", "endDate": "2026-04-02"}); !failed || strings.HasPrefix(texts[0], "TOOL_EXECUTION_ERROR") {
		t.Errorf("got %q", texts)
	}
}

// Settings that earlier versions have stored: the key as "" when there is none, and the flag about it always false.
func TestSettingsOfEarlierVersions(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	cipher := secret.WithKey([]byte("01234567890123456789012345678901"))
	seal := func(text string) string {
		sealed, err := cipher.Encrypt(text)
		if err != nil {
			t.Fatal(err)
		}
		return sealed
	}
	store := func(more string) {
		b.Exec(`UPDATE users SET ai_settings_encrypted = $1, ai_settings_key_id = 'v1' WHERE id = $2`,
			seal(fmt.Sprintf(`{"enabled": true, "openaiApiUrl": %q, "openaiApiKeyConfigured": false, %s}`, m.url, more)), anna.ID)
		m.will()
	}
	store(fmt.Sprintf(`"openaiModel": "gpt-4o", "apiKeyRequired": true, "openaiApiKey": %q`, seal("sk-saved")))
	if s := testkit.JSON[M](anna.Get("/integrations/ai").Want(200)); s["openaiModel"] != "gpt-4o" || s["openaiApiKeyConfigured"] != true {
		t.Errorf("got %v", s)
	}
	if ask(anna, "hi"); m.asked[0].Model != "gpt-4o" || m.asked[0].Key != "Bearer sk-saved" || m.asked[0].ReasoningEffort != nil || len(m.asked[0].Tools) == 0 {
		t.Errorf("asked %+v", m.asked[0])
	}
	store(`"apiKeyRequired": false, "openaiApiKey": ""`)
	if s := testkit.JSON[M](anna.Get("/integrations/ai").Want(200)); s["openaiModel"] != nil || s["openaiApiKeyConfigured"] != false {
		t.Errorf("got %v", s)
	}
	if ask(anna, "hi"); m.asked[0].HasModel || m.asked[0].Key != "" || m.asked[0].ReasoningEffort != nil {
		t.Errorf("asked %+v", m.asked[0])
	}
	store(`"apiKeyRequired": true, "openaiApiKey": ""`)
	anna.Post("/ai/chat-completions", M{"message": "hi"}).WantProblem(409, "AI_API_KEY_REQUIRED")

	m.url = "http://169.254.169.254/v1" // the address where servers of a cloud find their passwords
	store(`"apiKeyRequired": false`)
	begun := time.Now()
	if r := anna.Post("/ai/chat-completions", M{"message": "hi"}); r.Status != 400 && r.Status != 502 || time.Since(begun) > 2*time.Second {
		t.Errorf("got %d after %v: %s", r.Status, time.Since(begun), r.Body)
	} else {
		t.Logf("%d %s", r.Status, r.Body)
	}
}

func TestChangingTheSettings(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	save := func(more M) {
		body := m.settings()
		for name, v := range more {
			body[name] = v
		}
		anna.Put("/integrations/ai", body).Want(204)
		m.will()
	}
	save(M{"reasoningEffort": "none"})
	m.will(uses("getTodayDate", "{}"))
	if ask(anna, "hi"); len(m.asked) != 2 || slices.ContainsFunc(m.asked, func(r request) bool {
		return r.ReasoningEffort == nil || *r.ReasoningEffort != "none" || r.Model != "large"
	}) {
		t.Errorf("asked %+v", m.asked)
	}
	save(M{"openaiApiKey": "new", "reasoningEffort": " "})
	if ask(anna, "hi"); m.asked[0].Key != "Bearer new" || m.asked[0].ReasoningEffort != nil {
		t.Errorf("asked %+v", m.asked[0])
	}
	save(M{"openaiApiKey": nil, "openaiModel": "llama", "apiKeyRequired": false}) // a server at home must not see the key of the other one
	if ask(anna, "hi"); m.asked[0].Key != "" || m.asked[0].Model != "llama" {
		t.Errorf("asked %+v", m.asked[0])
	}
	save(M{"enabled": false})
	anna.Post("/ai/chat-completions", M{"message": "hi"}).WantProblem(409, "AI_DISABLED")
	for _, key := range []any{nil, "", "  "} {
		ben := b.User(fmt.Sprintf("ben%q", key))
		ben.Put("/integrations/ai", M{"enabled": true, "openaiApiUrl": m.url, "apiKeyRequired": false, "openaiApiKey": key}).Want(204)
		if s := testkit.JSON[M](ben.Get("/integrations/ai").Want(200)); s["openaiApiKeyConfigured"] != false || s["apiKeyRequired"] != false {
			t.Errorf("%q: got %v", key, s)
		}
		if got := ask(ben, "hi"); got != "All done" {
			t.Errorf("%q: got %s", key, got)
		}
	}
}

func TestAFriendWhoWasSeenLongAgo(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, alex := b.User("anna"), b.User("alex")
	b.Exec(`UPDATE users SET full_name = 'Alex Johnson' WHERE id = $1`, alex.ID)
	b.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, anna.ID, alex.ID)
	b.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location) VALUES ($1, $2, false, true)`, alex.ID, anna.ID)
	wantFailure(t, anna, "getFriendLiveLocation", M{"targetUser": "alex johnson"}, "LIVE_LOCATION_NOT_FOUND")
	b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, created_at) VALUES ($1, 'x', st_setsrid(st_makepoint(1, 2), 4326), now() - interval '10 days', now())`, alex.ID)
	where := value[M](t, anna, "getFriendLiveLocation", M{"targetUser": "alex johnson"})
	if where["liveNow"] != false || where["stale"] != true || where["secondsAgo"].(float64) < (10*24*time.Hour-time.Minute).Seconds() || where["email"] != alex.Email {
		t.Errorf("got %v", where)
	}
}

func TestTheSearchIsDescribedInDetail(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	ask(anna, "hi")
	var described []M
	for _, tool := range m.asked[0].Tools {
		if f := tool["function"].(M); f["name"] == "searchTimeline" {
			described = append(described, f["parameters"].(M))
		}
	}
	for _, tool := range mcp(anna, "tools/list", nil).Result.Tools {
		if tool.Name == "searchTimeline" {
			described = append(described, tool.InputSchema)
		}
	}
	if len(described) != 2 {
		t.Fatalf("got %v", described)
	}
	for i, schema := range described {
		at := func(path string) any {
			var v any = schema
			for _, name := range strings.Fields(path) {
				inner, _ := v.(M)
				v = inner[name]
			}
			return v
		}
		if fmt.Sprint(at("required")) != "[query]" || at("properties targetUser") != nil || at("properties query type") != "object" || at("properties query properties stay properties minDurationSeconds type") != "integer" || at("properties query properties photos properties text type") != "string" {
			t.Errorf("%d: got %v", i, schema)
		}
		for path, one := range map[string]string{"places properties": "FAVORITE", "trip": "WALK", "weather": "SUNNY"} {
			list := map[string]string{"places properties": "places items properties type enum", "trip": "trip properties types items enum", "weather": "weather properties conditions items enum"}[path]
			if values, _ := at("properties query properties " + list).([]any); !slices.Contains(values, any(one)) {
				t.Errorf("%d: %s has %v", i, path, values)
			}
		}
	}
	limit := described[0]["properties"].(M)["limit"].(M)
	if limit["default"] != 10.0 || limit["maximum"] != 20.0 {
		t.Errorf("got %v", limit)
	}
}
