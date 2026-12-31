package assistant_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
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

// model is a fake server. It gives the answers it was told to give, and says "All done" after that.
type model struct {
	url string

	mu      sync.Mutex
	answers []answer
	asked   []request
}

type answer struct {
	status int
	body   string
}

type request struct {
	Key      string
	HasModel bool

	Model           string
	Messages        []message
	Tools           []M
	ReasoningEffort *string `json:"reasoning_effort"`
}

type message struct {
	Role, Content string
	ToolCallID    string `json:"tool_call_id"`
}

func startModel(t *testing.T) *model {
	m := &model{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			if r.Header.Get("Authorization") == "Bearer wrong" {
				w.WriteHeader(http.StatusUnauthorized)
			}
			fmt.Fprintf(w, `{"data": [{"id": "small"}, {"id": "key:%s"}]}`, r.Header.Get("Authorization"))
			return
		}
		body, _ := io.ReadAll(r.Body)
		asked := request{Key: r.Header.Get("Authorization"), HasModel: strings.Contains(string(body), `"model"`)}
		if err := json.Unmarshal(body, &asked, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Error(err)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.asked = append(m.asked, asked)
		next := says("All done")
		if len(m.answers) > 0 {
			next, m.answers = m.answers[0], m.answers[1:]
		}
		w.WriteHeader(next.status)
		io.WriteString(w, next.body)
	}))
	t.Cleanup(server.Close)
	m.url = server.URL + "/v1"
	return m
}

func says(text string) answer {
	return answer{200, fmt.Sprintf(`{"choices": [{"message": {"role": "assistant", "content": %q}, "finish_reason": "stop"}]}`, text)}
}

func uses(tool, arguments string) answer {
	return answer{200, fmt.Sprintf(`{"choices": [{"message": {"role": "assistant", "content": null, "tool_calls": [{"id": "call-1", "type": "function", "function": {"name": %q, "arguments": %q}}]}, "finish_reason": "tool_calls"}]}`, tool, arguments)}
}

func (m *model) will(answers ...answer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers, m.asked = answers, nil
}

func (m *model) settings() M {
	return M{"enabled": true, "openaiApiUrl": m.url, "openaiModel": "large", "openaiApiKey": "secret", "apiKeyRequired": true}
}

func ask(u *testkit.User, text string) string {
	return testkit.JSON[struct{ Response string }](u.Post("/ai/chat-completions", M{"message": text}).Want(200)).Response
}

func TestSettings(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	show := func() M { return testkit.JSON[M](anna.Get("/integrations/ai").Want(200)) }

	if s := show(); s["enabled"] != false || s["openaiApiUrl"] != "https://api.openai.com/v1" || s["apiKeyRequired"] != true || s["openaiApiKeyConfigured"] != false || s["openaiModel"] != nil {
		t.Errorf("without settings: %v", s)
	}
	anna.Put("/integrations/ai", m.settings()).Want(204)
	response := anna.Get("/integrations/ai").Want(200)
	if s := show(); s["openaiApiKeyConfigured"] != true || s["openaiModel"] != "large" || strings.Contains(string(response.Body), "secret") {
		t.Errorf("got %s", response.Body)
	}
	var stored string
	if err := b.DB.QueryRow(t.Context(), `SELECT ai_settings_encrypted FROM users WHERE id = $1`, anna.ID).Scan(&stored); err != nil || strings.Contains(stored, "large") {
		t.Errorf("stored as %s, %v", stored, err)
	}

	// without a new key the old one stays
	anna.Put("/integrations/ai", M{"enabled": true, "openaiApiUrl": m.url, "apiKeyRequired": true, "reasoningEffort": " low ", "customSystemMessage": "Be short"}).Want(204)
	if s := show(); s["openaiApiKeyConfigured"] != true || s["openaiModel"] != nil || s["reasoningEffort"] != "low" {
		t.Errorf("got %v", s)
	}
	if ask(anna, "hi"); m.asked[0].Key != "Bearer secret" || m.asked[0].HasModel || *m.asked[0].ReasoningEffort != "low" || m.asked[0].Messages[0].Content != "Be short" {
		t.Errorf("asked %+v", m.asked[0])
	}
	anna.Put("/integrations/ai", M{"openaiApiUrl": "http://169.254.169.254/v1"}).WantProblem(400, "INVALID_AI_REQUEST")
	anna.Put("/integrations/ai", M{"enabled": true, "openaiApiUrl": "http://192.168.1.20:11434/v1", "apiKeyRequired": false}).Want(204)
	b.Anonymous().Get("/integrations/ai").WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestSettingsThatCannotBeReadCanBeEnteredAgain(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	b.Exec(`UPDATE users SET ai_settings_encrypted = 'bm90IGVuY3J5cHRlZCBhdCBhbGwgYnV0IGxvbmc=', ai_settings_key_id = 'v1' WHERE id = $1`, anna.ID)
	anna.Get("/integrations/ai").Want(200)
	anna.Post("/ai/chat-completions", M{"message": "hi"}).WantProblem(409, "AI_DISABLED")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	if got := ask(anna, "hi"); got != "All done" {
		t.Error(got)
	}
}

func TestConnectionTest(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	test := func(body M) *testkit.Response { return anna.Post("/integrations/ai/connection-tests", body) }
	test(M{"openaiApiUrl": m.url, "isApiKeyNeeded": true}).WantProblem(400, "INVALID_AI_REQUEST")
	test(M{"openaiApiUrl": m.url, "isApiKeyNeeded": true, "openaiApiKey": "wrong"}).WantProblem(400, "AI_CONNECTION_FAILED")
	test(M{"openaiApiUrl": "http://127.0.0.1:1", "isApiKeyNeeded": false}).WantProblem(400, "AI_CONNECTION_FAILED")
	test(M{"openaiApiUrl": " "}).WantProblem(400, "VALIDATION_FAILED")
	if r := test(M{"openaiApiUrl": "http://169.254.169.254/v1", "isApiKeyNeeded": false}).Want(400); !strings.Contains(string(r.Body), "not allowed") {
		t.Errorf("got %s", r.Body)
	}
	anna.Put("/integrations/ai", m.settings()).Want(204)
	for needed, want := range map[bool]string{true: "key:Bearer secret", false: "key:"} { // the stored key, or none
		if got := testkit.JSON[[]string](test(M{"openaiApiUrl": m.url, "isApiKeyNeeded": needed}).Want(200)); !slices.Equal(got, []string{"small", want}) {
			t.Errorf("got %q", got)
		}
	}
}

func TestChatUsesToolsAndRemembersTheConversation(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna, ben := b.User("anna"), b.User("ben")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	ben.Put("/integrations/ai", m.settings()).Want(204)

	m.will(uses("getTodayDate", "{}"), uses("nope", ""), says("It is Wednesday"))
	if got := ask(anna, "Which day is it?"); got != "It is Wednesday" {
		t.Fatal(got)
	}
	last := m.asked[2].Messages
	if len(m.asked) != 3 || len(last) != 6 || last[0].Role != "system" || !strings.HasPrefix(last[0].Content, "You are a location data analysis assistant") ||
		last[3].Role != "tool" || last[3].ToolCallID != "call-1" || !strings.HasPrefix(last[3].Content, `"Today's date is: `) || !strings.Contains(last[5].Content, "UNKNOWN_TOOL") {
		t.Fatalf("got %+v", last)
	}
	if len(m.asked[0].Tools) != 33 || m.asked[0].Model != "large" {
		t.Errorf("%d tools for %s", len(m.asked[0].Tools), m.asked[0].Model)
	}

	roles := func(u *testkit.User) string {
		m.will()
		ask(u, "And now?")
		var all []string
		for _, message := range m.asked[0].Messages[1:] {
			all = append(all, message.Role+" "+message.Content)
		}
		return strings.Join(all, ", ")
	}
	if got := roles(anna); got != "user Which day is it?, assistant It is Wednesday, user And now?" {
		t.Error(got)
	}
	if got := roles(ben); got != "user And now?" {
		t.Errorf("ben sees %s", got)
	}
	b.Set("ai.chat-memory.max-messages", "2")
	roles(anna)
	if got := roles(anna); got != "user And now?, assistant All done, user And now?" {
		t.Error(got)
	}
}

func TestAQuestionThatFailsIsForgotten(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	m.will(answer{400, `{"error": {"code": "context_length_exceeded"}}`})
	anna.Post("/ai/chat-completions", M{"message": "too much"}).WantProblem(413, "AI_CONTEXT_TOO_LARGE")
	if ask(anna, "hi"); len(m.asked[1].Messages) != 2 {
		t.Errorf("got %+v", m.asked[1].Messages)
	}
}

func TestLongResultsAreCut(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	b.Set("ai.tool-result.max-length", "10")
	m.will(uses("getTodayDate", ""), says("ok"))
	ask(anna, "hi")
	if got := m.asked[1].Messages[3].Content; !strings.HasPrefix(got, "\"Today's d\n\n[TRUNCATED - Result too large. ") {
		t.Error(got)
	}
}

func TestChatEndsWhenTheModelDoesNot(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	m.will(slices.Repeat([]answer{uses("getTodayDate", "")}, 20)...)
	if got := ask(anna, "hi"); !strings.HasPrefix(got, "Query too complex") || len(m.asked) != 10 {
		t.Errorf("%s after %d requests", got, len(m.asked))
	}
}

func TestWhatTheProviderRefuses(t *testing.T) {
	t.Parallel()
	b, m := testkit.Start(t), startModel(t)
	anna := b.User("anna")
	fails := func(a answer, status int, code string) M {
		t.Helper()
		m.will(a)
		return anna.Post("/ai/chat-completions", M{"message": "hi"}).WantProblem(status, code)
	}
	fails(answer{}, 409, "AI_DISABLED")
	anna.Put("/integrations/ai", M{"enabled": true, "apiKeyRequired": true, "openaiApiKey": "  ", "openaiApiUrl": m.url}).Want(204)
	fails(answer{}, 409, "AI_API_KEY_REQUIRED")
	anna.Put("/integrations/ai", M{"enabled": true, "openaiApiUrl": m.url}).Want(204)
	fails(answer{400, `{"error": {"message": "you must provide a model"}}`}, 400, "AI_MODEL_NOT_SELECTED")
	anna.Put("/integrations/ai", m.settings()).Want(204)
	if p := fails(answer{404, `{"error": {"code": "model_not_found"}}`}, 400, "AI_MODEL_UNAVAILABLE"); p["parameters"].(M)["model"] != "large" {
		t.Errorf("got %v", p)
	}
	fails(answer{400, "Bad Request"}, 400, "INVALID_AI_REQUEST")
	fails(answer{401, `{"error": {"code": "invalid_api_key"}}`}, 422, "AI_PROVIDER_AUTHENTICATION_FAILED")
	fails(answer{429, `{"error": {"code": 429}}`}, 429, "AI_RATE_LIMITED")
	fails(answer{503, `busy`}, 502, "AI_CONNECTION_FAILED")
	fails(answer{200, `{"choices": []}`}, 502, "AI_CONNECTION_FAILED")
	fails(answer{200, `<html>`}, 502, "AI_CONNECTION_FAILED")
	anna.Post("/ai/chat-completions", M{"message": " "}).WantProblem(400, "VALIDATION_FAILED")
}

func TestSystemMessages(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	b.Set("ai.default-system-message", "Be kind")
	for name, want := range map[string]string{"default": "Be kind", "builtin": "You are a location"} {
		if got := testkit.JSON[struct{ Message string }](anna.Get("/ai/system-messages/" + name).Want(200)).Message; !strings.HasPrefix(got, want) {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

type mcpAnswer struct {
	ID     any
	Result struct {
		ProtocolVersion string
		Instructions    string
		IsError         bool
		Content         []struct{ Type, Text string }
		Tools           []struct {
			Name        string
			Annotations struct {
				ReadOnlyHint    bool
				DestructiveHint *bool
			}
			InputSchema M
		}
	}
	Error *struct {
		Code    int
		Message string
	}
}

func mcp(u *testkit.User, method string, params any) mcpAnswer {
	return testkit.JSON[mcpAnswer](u.Post("/mcp", M{"jsonrpc": "2.0", "id": 7, "method": method, "params": params}).Want(200))
}

// use returns the texts of the result.
func use(t *testing.T, u *testkit.User, tool string, arguments M) (texts []string, failed bool) {
	t.Helper()
	a := mcp(u, "tools/call", M{"name": tool, "arguments": arguments})
	if a.Error != nil {
		t.Fatalf("%s: %+v", tool, a.Error)
	}
	for _, c := range a.Result.Content {
		texts = append(texts, c.Text)
	}
	return texts, a.Result.IsError
}

func value[T any](t *testing.T, u *testkit.User, tool string, arguments M) (v T) {
	t.Helper()
	texts, failed := use(t, u, tool, arguments)
	if failed || len(texts) != 1 {
		t.Fatalf("%s: %q", tool, texts)
	}
	if err := json.Unmarshal([]byte(texts[0]), &v, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%s: %v in %s", tool, err, texts[0])
	}
	return v
}

func wantFailure(t *testing.T, u *testkit.User, tool string, arguments M, code string) {
	t.Helper()
	if texts, failed := use(t, u, tool, arguments); !failed || !strings.HasPrefix(texts[0], code+": ") {
		t.Errorf("%s %v: got %q, want %s", tool, arguments, texts, code)
	}
}

func TestMCPProtocol(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	if a := mcp(anna, "initialize", M{"protocolVersion": "2025-06-18"}); a.Result.ProtocolVersion != "2025-06-18" || a.Result.Instructions == "" || a.ID != 7.0 {
		t.Errorf("got %+v", a)
	}
	if a := mcp(anna, "initialize", M{"protocolVersion": "1999-01-01"}); a.Result.ProtocolVersion != "2025-11-25" {
		t.Errorf("got %+v", a)
	}
	if r := anna.Post("/mcp", M{"jsonrpc": "2.0", "method": "notifications/initialized"}).Want(202); len(r.Body) != 0 {
		t.Errorf("got %s", r.Body)
	}
	if a := mcp(anna, "ping", nil); a.Error != nil {
		t.Errorf("got %+v", a.Error)
	}
	list := mcp(anna, "tools/list", nil).Result.Tools
	if len(list) != 33 {
		t.Errorf("%d tools", len(list))
	}
	for _, tool := range list {
		if !tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint || tool.InputSchema["type"] != "object" {
			t.Errorf("got %+v", tool)
		}
	}
	for name, c := range map[string]struct {
		body M
		code int
	}{
		"unknown method":  {M{"jsonrpc": "2.0", "id": "a", "method": "resources/list"}, -32601},
		"unknown tool":    {M{"jsonrpc": "2.0", "id": "a", "method": "tools/call", "params": M{"name": "x"}}, -32602},
		"without version": {M{"id": "a", "method": "ping"}, -32600},
		"id is an object": {M{"jsonrpc": "2.0", "id": M{}, "method": "ping"}, -32600},
	} {
		if a := testkit.JSON[mcpAnswer](anna.Post("/mcp", c.body).Want(200)); a.Error == nil || a.Error.Code != c.code {
			t.Errorf("%s: got %+v", name, a)
		}
	}
	if a := testkit.JSON[mcpAnswer](anna.Post("/mcp", []M{{}}).Want(200)); a.Error == nil || a.Error.Code != -32700 {
		t.Errorf("got %+v", a)
	}
	anna.Get("/mcp").WantProblem(405, "METHOD_NOT_ALLOWED") // there are no messages from the server
}

func TestWhoMayUseMCP(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, body := b.User("anna"), M{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": M{"name": "searchTimeline", "arguments": M{"query": M{}}}}
	b.Anonymous().Post("/mcp", body).WantProblem(401, "AUTHENTICATION_REQUIRED")
	anna.WithAPIToken("write").Post("/mcp", body).WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
	for _, scope := range []string{"read", "all"} {
		if a := testkit.JSON[mcpAnswer](anna.WithAPIToken(scope).Post("/mcp", body).Want(200)); a.Error != nil || a.Result.IsError {
			t.Errorf("%s: got %+v", scope, a)
		}
	}
	if status := anna.PostBody("/mcp", "text/plain", []byte(`{}`)).Status; status != 415 { // other sites can send that
		t.Errorf("got %d", status)
	}
}

var (
	home = testkit.Place{Lat: 50.4501, Lon: 30.5234}
	work = testkit.Place{Lat: 50.40, Lon: 30.60}
)

// live gives a user a day with two stays and a trip, in the time zone of Kyiv.
func live(b *testkit.Backend, u *testkit.User, homeName string) {
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, u.ID)
	u.Post("/favorites/points", M{"name": homeName, "lat": home.Lat, "lon": home.Lon}).Want(201)
	u.WaitForRebuild()
	begin := time.Date(2026, 3, 2, 6, 0, 0, 0, time.UTC)
	track := (&testkit.Track{}).Stay(home, begin, begin.Add(2*time.Hour))
	track.Drive(home, work, begin.Add(121*time.Minute), begin.Add(149*time.Minute)).Stay(work, begin.Add(150*time.Minute), begin.Add(5*time.Hour))
	u.Record(track)
	u.Rebuild()
}

func TestToolsAnswerForTheirUserOnly(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	live(b, anna, "Home")
	live(b, ben, "Secret Base")
	day := M{"startDate": "2026-03-02", "endDate": "2026-03-02"}

	type timeline struct {
		Stays []struct {
			ID           int64
			LocationName string
		}
		Trips []struct {
			ID                                       int64
			OriginLocationName                       string
			TripDuration, DistanceMeters, StaysCount int64
		}
		StaysCount int
	}
	annas := value[timeline](t, anna, "queryTimeline", day)
	if len(annas.Stays) != 2 || len(annas.Trips) != 1 || annas.Stays[0].LocationName != "Home" || annas.Trips[0].OriginLocationName != "Home" || annas.StaysCount != 2 {
		t.Fatalf("got %+v", annas)
	}
	if texts, _ := use(t, ben, "getVisitedLocations", day); len(texts) != 2 || !strings.Contains(texts[0], "Secret Base") {
		t.Errorf("got %q", texts)
	}
	if texts, failed := use(t, anna, "getVisitedLocations", M{"startDate": "2026-03-04", "endDate": "2026-03-05"}); failed || len(texts) != 0 {
		t.Errorf("a day without data: %q", texts)
	}

	stay := annas.Stays[0].ID
	if e := value[M](t, anna, "explainTimelineEvent", M{"kind": "stay", "id": stay}); e["kind"] != "STAY" {
		t.Errorf("got %v", e)
	}
	wantFailure(t, ben, "explainTimelineEvent", M{"kind": "STAY", "id": stay}, "TIMELINE_EVENT_NOT_FOUND")

	favorites := value[struct {
		Points []struct {
			ID   int64
			Name string
		}
	}](t, anna, "listFavoritePlaces", nil)
	if len(favorites.Points) != 1 || favorites.Points[0].Name != "Home" {
		t.Fatalf("got %+v", favorites)
	}
	if d := value[M](t, anna, "getPlaceDetails", M{"type": "favorite", "id": favorites.Points[0].ID}); d["locationName"] != "Home" {
		t.Errorf("got %v", d)
	}
	wantFailure(t, ben, "getPlaceDetails", M{"type": "favorite", "id": favorites.Points[0].ID}, "PLACE_NOT_FOUND")
	if visits := value[struct{ TotalElements int }](t, ben, "getPlaceVisits", M{"type": "favorite", "id": favorites.Points[0].ID}); visits.TotalElements != 0 { // no error, as in Java
		t.Errorf("ben sees %d visits of anna", visits.TotalElements)
	}

	if s := value[M](t, anna, "getStatistics", day); s["timeMovingSeconds"] == 0.0 || s["totalDistanceMeters"] == 0.0 || s["distanceChartsByTripType"] != nil {
		t.Errorf("got %v", s)
	}
	digest := value[M](t, anna, "getPeriodDigest", M{"year": 2026, "month": "3"})
	if digest["metrics"].(M)["stayCount"] != 2.0 || digest["activityChart"] != nil {
		t.Errorf("got %v", digest)
	}
	for _, tool := range []string{"getCurrentStatus", "getJourneyInsights", "getGpsStatus", "listVisitedCities", "listVisitedCountries", "getRoutePatterns", "searchNotes", "listGeofenceEvents"} {
		value[M](t, anna, tool, day)
	}
}

func TestGroupsOfStaysAndTrips(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	for _, s := range []struct {
		at, place string
		seconds   int
	}{{"2025-12-30 10:00", "Home", 100}, {"2025-12-30 12:00", "Work", 300}, {"2026-01-01 10:00", "Home", 200}, {"2026-01-02 10:00", "Home", 600}} {
		b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, created_at, last_updated) VALUES ($1, $2::text::timestamp, $3, st_setsrid(st_makepoint(1, 2), 4326), $4, now(), now())`, anna.ID, s.at, s.seconds, s.place)
		b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
			VALUES ($1, $2::text::timestamp + interval '20 minutes', $3, 1000, 'WALK', st_setsrid(st_makepoint(1, 2), 4326), st_setsrid(st_makepoint(1, 2), 4326), now(), now())`, anna.ID, s.at, s.seconds)
	}
	type group struct {
		GroupKey, GroupType, DominantLocation                           string
		StayCount, TripCount, TotalDurationSeconds, UniqueLocationCount int
		AvgSpeedKmh                                                     float64
	}
	groups := func(tool, by string) string {
		t.Helper()
		texts, failed := use(t, anna, tool, M{"startDate": "2025-12-01", "endDate": "2026-01-31", "groupBy": by})
		if failed {
			t.Fatal(texts)
		}
		var all []string
		for _, text := range texts {
			var g group
			if err := json.Unmarshal([]byte(text), &g, json.MatchCaseInsensitiveNames(true)); err != nil {
				t.Fatal(err)
			}
			all = append(all, strings.TrimSpace(fmt.Sprintf("%s %s %d %d %s", g.GroupType, g.GroupKey, g.StayCount+g.TripCount, g.TotalDurationSeconds, g.DominantLocation)))
		}
		return strings.Join(all, ", ")
	}
	for _, c := range [][3]string{
		{"getStayStats", "LOCATION_NAME", "locationName Home 3 900 Home, locationName Work 1 300 Work"},
		{"getStayStats", "DAY", "day 2026-01-02 1 600 Home, day 2026-01-01 1 200 Home, day 2025-12-30 2 400 Work"},
		{"getStayStats", "WEEK", "week 2026-W01 4 1200 Home"},
		{"getStayStats", "MONTH", "month 2026-01 2 800 Home, month 2025-12 2 400 Work"}, // the year of the calendar, not of the week
		{"getStayStats", "city", ""},
		{"getTripStats", "MOVEMENT_TYPE", "movementType WALK 4 1200"},
		{"getTripStats", "MONTH", "month 2026-01 2 800, month 2025-12 2 400"},
		{"getTripStats", "DESTINATION_LOCATION_NAME", "destinationLocationName Home 2 500, destinationLocationName Unknown Destination 1 600, destinationLocationName Work 1 100"},
	} {
		if got := groups(c[0], c[1]); got != c[2] {
			t.Errorf("%s by %s:\n got %s\nwant %s", c[0], c[1], got, c[2])
		}
	}

	// 14 hours ahead of UTC all of them begin on the next day.
	b.Exec(`UPDATE users SET timezone = 'Pacific/Kiritimati' WHERE id = $1`, anna.ID)
	for _, c := range [][3]string{
		{"getStayStats", "DAY", "day 2026-01-03 1 600 Home, day 2026-01-02 1 200 Home, day 2025-12-31 2 400 Work"},
		{"getTripStats", "DAY", "day 2026-01-03 1 600, day 2026-01-02 1 200, day 2025-12-31 2 400"},
	} {
		if got := groups(c[0], c[1]); got != c[2] {
			t.Errorf("%s by %s on Kiritimati:\n got %s\nwant %s", c[0], c[1], got, c[2])
		}
	}
}

func TestFriends(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben, bella, carl, dora := b.User("anna"), b.User("ben"), b.User("bella"), b.User("carl"), b.User("dora")
	live(b, ben, "Secret Base")
	share := func(friend *testkit.User, timeline, location bool) {
		b.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now()) ON CONFLICT DO NOTHING`, anna.ID, friend.ID)
		b.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location) VALUES ($1, $2, $3, $4)`, friend.ID, anna.ID, timeline, location)
	}
	about := func(friend string) M {
		return M{"startDate": "2026-03-02", "endDate": "2026-03-02", "targetScope": "FRIEND", "targetUser": friend}
	}
	wantFailure(t, anna, "queryTimeline", about(""), "NO_FRIEND_TIMELINE_ACCESS")
	wantFailure(t, anna, "getFriendLiveLocation", nil, "NO_FRIEND_LIVE_ACCESS")
	wantFailure(t, anna, "queryTimeline", about(ben.Email), "NOT_FRIEND")

	share(ben, true, true)
	share(carl, false, false)
	for _, name := range []string{"", ben.Email, strings.ToUpper(ben.Email), " en@"} {
		if texts, failed := use(t, anna, "getVisitedLocations", about(name)); failed || len(texts) != 2 || !strings.Contains(texts[0], "Secret Base") {
			t.Errorf("%q: got %q", name, texts)
		}
	}
	wantFailure(t, anna, "getTripStats", about(carl.Email), "INVALID_ARGUMENT")
	wantFailure(t, anna, "getRoutePatterns", about(carl.Email), "TIMELINE_PERMISSION_DENIED")
	wantFailure(t, anna, "getFriendLiveLocation", M{"targetUser": carl.Email}, "LIVE_PERMISSION_DENIED")
	wantFailure(t, anna, "getTripMovements", about("zoe"), "FRIEND_NOT_FOUND")
	wantFailure(t, anna, "getTripMovements", about("ben and carl"), "MULTI_USER_NOT_SUPPORTED")
	wantFailure(t, anna, "getTripMovements", M{"startDate": "2026-03-02", "endDate": "2026-03-02", "targetScope": "ALL"}, "INVALID_ARGUMENT")
	wantFailure(t, dora, "getVisitedLocations", about(ben.Email), "NOT_FRIEND")

	where := value[M](t, anna, "getFriendLiveLocation", nil)
	if where["stale"] != true || where["liveNow"] != false || where["latitude"] != work.Lat {
		t.Errorf("got %v", where)
	}
	b.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, created_at) VALUES ($1, 'x', st_setsrid(st_makepoint(1, 2), 4326), now(), now())`, ben.ID)
	if where = value[M](t, anna, "getFriendLiveLocation", nil); where["liveNow"] != true || where["latitude"] != 2.0 {
		t.Errorf("got %v", where)
	}

	share(bella, true, true)
	wantFailure(t, anna, "getStayStats", M{"startDate": "2026-03-02", "endDate": "2026-03-02", "targetScope": "FRIEND", "groupBy": "DAY"}, "FRIEND_SELECTION_REQUIRED")
	wantFailure(t, anna, "getFriendLiveLocation", nil, "LIVE_FRIEND_SELECTION_REQUIRED")
	wantFailure(t, anna, "getFriendLiveLocation", M{"targetUser": "be"}, "AMBIGUOUS_FRIEND")
	for _, tool := range []string{"listAccessibleTimelineFriends", "listAccessibleLiveFriends"} {
		if texts, _ := use(t, anna, tool, nil); len(texts) != 2 || strings.Contains(strings.Join(texts, ""), carl.Email) {
			t.Errorf("%s: got %q", tool, texts)
		}
	}
}

func TestWrongArguments(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	days := func(more M) M {
		all := M{"startDate": "2026-03-01", "endDate": "2026-03-02"}
		for k, v := range more {
			all[k] = v
		}
		return all
	}
	for _, c := range []struct {
		tool      string
		arguments M
		code      string
	}{
		{"queryTimeline", M{"startDate": "2026-03-01"}, "INVALID_ARGUMENT"},
		{"queryTimeline", M{"startDate": "yesterday", "endDate": "2026-03-02"}, "INVALID_ARGUMENT"},
		{"getStatistics", M{"startDate": "2026-03-03", "endDate": "2026-03-02"}, "INVALID_ARGUMENT"},
		{"getStayStats", days(M{"groupBy": "YEAR"}), "INVALID_ARGUMENT"},
		{"getStayStats", days(nil), "INVALID_ARGUMENT"},
		{"listTimelineLabels", M{"startDate": "2026-03-01"}, "INVALID_ARGUMENT"},
		{"searchNotes", M{"latitude": 50}, "INVALID_ARGUMENT"},
		{"searchNotes", M{"latitude": 91, "longitude": 1, "radiusMeters": 1}, "INVALID_ARGUMENT"},
		{"getWeather", days(M{"radiusKm": "NaN", "latitude": 1, "longitude": 1}), "INVALID_ARGUMENT"},
		{"getWeather", days(M{"limit": "many"}), "INVALID_ARGUMENT"},
		{"getPlaceDetails", M{"type": "favorite", "id": "Home"}, "INVALID_ARGUMENT"},
		{"getPlaceDetails", M{"type": "city", "id": 1}, "INVALID_ARGUMENT"},
		{"getPlaceVisits", M{"type": "favorite", "id": 1, "page": -1}, "INVALID_ARGUMENT"},
		{"searchVisitedPlaces", M{"query": "x"}, "INVALID_ARGUMENT"},
		{"getCityDetails", M{"name": M{"a": 1}}, "INVALID_ARGUMENT"},
		{"getCityDetails", M{"name": "Atlantis/x"}, "CITY_NOT_FOUND"},
		{"getCountryDetails", M{"name": ".."}, "COUNTRY_NOT_FOUND"},
		{"getPeriodDigest", M{"year": 1999}, "INVALID_ARGUMENT"},
		{"getPeriodDigest", M{"year": 2026, "month": 13}, "INVALID_ARGUMENT"},
		{"getTripDetails", M{"tripId": 1}, "TRIP_NOT_FOUND"},
		{"listTrips", M{"status": "LATER"}, "INVALID_ARGUMENT"},
		{"searchTimeline", nil, "INVALID_TIMELINE_REQUEST"},
		{"searchTimeline", M{"query": M{}, "limit": 21}, "INVALID_TIMELINE_REQUEST"},
		{"searchTimeline", M{"query": M{}, "targetUser": "ben"}, "INVALID_TIMELINE_REQUEST"},
		{"searchTimeline", M{"query": M{"weather": M{"rain": true}}}, "INVALID_TIMELINE_REQUEST"},
		{"getCoverageSummary", nil, "COVERAGE_DISABLED"},
		{"searchPhotos", days(nil), "IMMICH_NOT_CONFIGURED"},
	} {
		wantFailure(t, anna, c.tool, c.arguments, c.code)
	}
	b.Exec(`UPDATE users SET coverage_enabled = true WHERE id = $1`, anna.ID)
	wantFailure(t, anna, "getCoverageSummary", M{"gridMeters": 7}, "INVALID_ARGUMENT")
	b.Set("weather.enabled", "false")
	wantFailure(t, anna, "getWeather", days(nil), "WEATHER_NOT_CONFIGURED")
}

func TestDaysAreThoseOfTheUser(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna := b.User("anna")
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, anna.ID) // UTC+2
	b.Set("weather.enabled", "true")
	for i, at := range []string{"2026-03-01 21:59:59", "2026-03-01 22:00", "2026-03-02 21:59:59", "2026-03-02 22:00"} {
		b.Exec(`INSERT INTO timeline_notes (user_id, title, content_markdown, event_time) VALUES ($1, $2, 'x', $3::text::timestamp AT TIME ZONE 'UTC')`, anna.ID, fmt.Sprint("note ", i), at)
		b.Exec(`INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, temperature)
			VALUES ($1, 'OPEN_METEO', 'ONGOING', 50, $2, 50, $2, $3::text::timestamp AT TIME ZONE 'UTC', $2)`, anna.ID, i, at)
	}
	day := M{"startDate": "2026-03-02", "endDate": "2026-03-02"}
	notes := value[struct{ Notes []struct{ Title string } }](t, anna, "searchNotes", day)
	if got := fmt.Sprint(notes.Notes); got != "[{note 1} {note 2}]" && got != "[{note 2} {note 1}]" {
		t.Errorf("got %s", got)
	}
	type weather struct {
		Samples      []struct{ Temperature float64 }
		TotalSamples int
		Thinned      bool
	}
	if w := value[weather](t, anna, "getWeather", day); fmt.Sprint(w) != "{[{1} {2}] 2 false}" {
		t.Errorf("got %v", w)
	}
	if w := value[weather](t, anna, "getWeather", M{"startDate": "2026-03-01", "endDate": "2026-03-03", "limit": 2}); fmt.Sprint(w) != "{[{0} {3}] 4 true}" {
		t.Errorf("got %v", w)
	}
	if w := value[weather](t, anna, "getWeather", M{"startDate": "2026-03-01", "endDate": "2026-03-03", "latitude": 50, "longitude": 3, "radiusKm": 10}); fmt.Sprint(w) != "{[{3}] 1 false}" {
		t.Errorf("got %v", w)
	}
}
