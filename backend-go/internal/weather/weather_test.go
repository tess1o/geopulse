package weather_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

// sky is a weather server of both kinds. It knows the temperature of each hour: 20 degrees and the hour.
type sky struct {
	mu     sync.Mutex
	asked  []string // "forecast 2026-02-01T10:00-2026-02-01T12:00", for each request
	answer func(w http.ResponseWriter, r *http.Request) (done bool)
	hold   chan struct{}
}

func (s *sky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	first, last := q.Get("start_hour"), q.Get("end_hour")
	if first == "" {
		first, last = q.Get("start_date"), q.Get("end_date")
	}
	kind := strings.TrimPrefix(r.URL.Path, "/v1/")
	if pirate, ok := strings.CutPrefix(r.URL.Path, "/forecast/secret/"); ok {
		kind, first, last = "pirate", pirate, ""
	}
	s.mu.Lock()
	s.asked = append(s.asked, strings.TrimSpace(kind+" "+first+" "+last))
	answer, hold := s.answer, s.hold
	s.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if answer != nil && answer(w, r) {
		return
	}
	if kind == "pirate" {
		var hours []M
		parts := strings.Split(first, ",")
		if len(parts) == 3 {
			var unix int64
			fmt.Sscan(parts[2], &unix)
			for h := time.Unix(unix, 0).UTC().Truncate(24 * time.Hour); len(hours) < 24; h = h.Add(time.Hour) {
				hours = append(hours, M{"time": h.Unix(), "temperature": 40 + h.Hour(), "icon": "clear-day"})
			}
		}
		json.MarshalWrite(w, M{"latitude": 1, "longitude": 2, "timezone": "UTC", "hourly": M{"data": hours}})
		return
	}
	var times []string
	var temperatures, codes []int
	layout := "2006-01-02T15:04"
	if len(first) == 10 {
		first, last = first+"T00:00", last+"T23:00"
	}
	from, _ := time.Parse(layout, first)
	to, _ := time.Parse(layout, last)
	for h := from; !h.After(to) && len(times) < 1000; h = h.Add(time.Hour) {
		times, temperatures, codes = append(times, h.Format(layout)), append(temperatures, 20+h.Hour()), append(codes, 3)
	}
	json.MarshalWrite(w, M{"latitude": 50.5, "longitude": 30.5, "timezone": "GMT", "hourly": M{"time": times, "temperature_2m": temperatures, "weather_code": codes}})
}

// answers lets the server answer all requests with this from now on, or as usual.
func (s *sky) answers(status int, body string, headers ...string) {
	s.does(func(w http.ResponseWriter, _ *http.Request) bool {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
		return true
	})
}

func (s *sky) does(answer func(w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = answer
}

// calls are the requests since the last time.
func (s *sky) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := s.asked
	s.asked = nil
	return calls
}

type fixture struct {
	*testkit.Backend
	t           *testing.T
	anna, admin *testkit.User
	sky         *sky
}

func start(t *testing.T, env ...testkit.Env) *fixture {
	t.Parallel()
	s := &sky{}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	b := testkit.Start(t, append([]testkit.Env{{
		"GEOPULSE_WEATHER_OPEN_METEO_FORECAST_URL": server.URL, "GEOPULSE_WEATHER_OPEN_METEO_ARCHIVE_URL": server.URL + "/", "GEOPULSE_WEATHER_ONGOING_ENABLED": "false",
		"GEOPULSE_WEATHER_PIRATE_BASE_URL": server.URL, "GEOPULSE_WEATHER_PIRATE_TIME_MACHINE_URL": server.URL, "GEOPULSE_WEATHER_PIRATE_API_KEY": "secret",
		"GEOPULSE_WEATHER_BACKFILL_ENABLED": "true",
	}}, env...)...)
	f := &fixture{b, t, b.User("anna"), b.User("admin"), s}
	b.Exec(`UPDATE users SET role = 'ADMIN' WHERE id = $1`, f.admin.ID)
	return f
}

type status struct {
	RequestsUsedToday, RequestsRemainingToday, ClaimablePendingTargets int
	TargetsByStatus                                                    map[string]int
	FetchBlockedReason                                                 *string
	Reconciliation                                                     struct{ PendingUserRanges int }
	Processing                                                         struct {
		Running bool
		Phase   string
	}
	ProviderHealth *struct {
		Status, LastErrorCode string
		CircuitOpenUntil      *time.Time
		FailureCount          int
	}
}

func (f *fixture) status() status {
	f.t.Helper()
	return testkit.JSON[status](f.admin.Get("/admin/weather/status").Want(200))
}

// work lets the worker do what is waiting.
func (f *fixture) work() status {
	f.t.Helper()
	f.admin.Post("/admin/weather/process-now", nil).Want(202)
	return f.rest()
}

func (f *fixture) rest() (s status) {
	f.t.Helper()
	f.Eventually("the worker rests", func() bool { s = f.status(); return !s.Processing.Running })
	return s
}

// target waits in the queue.
func (f *fixture) target(at, source string, lat float64) int64 {
	return testkit.Value[int64](f.Backend, `INSERT INTO weather_sample_targets (user_id, provider, latitude, longitude, latitude_bucket, longitude_bucket, target_at, source, priority)
		VALUES ($1, 'OPEN_METEO', $2::float8 + 0.001, 30.521, $2, 30.52, $3::text::timestamptz, $4::text, CASE $4::text WHEN 'ONGOING' THEN 100 ELSE 70 END) RETURNING id`, f.anna.ID, lat, at, source)
}

func (f *fixture) targets() string {
	return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(concat_ws(' ', to_char(target_at AT TIME ZONE 'UTC', 'DD HH24'), status, attempts), ', ' ORDER BY target_at, latitude), '') FROM weather_sample_targets`)
}

func (f *fixture) samples() string {
	return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(concat_ws(' ', to_char(observed_at AT TIME ZONE 'UTC', 'DD HH24'), temperature, provider), ', ' ORDER BY observed_at), '') FROM weather_samples`)
}

func (f *fixture) equal(what string, got, want any) {
	f.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		f.t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

const past = "HISTORICAL_BACKFILL"

func TestTargetsAreFetchedTogether(t *testing.T) {
	f := start(t)
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.target("2026-02-01 12:00Z", past, 50.45)
	f.target("2026-02-02 10:00Z", past, 50.45) // another day
	f.target("2026-02-01 10:00Z", past, 50.46) // another place
	s := f.work()
	f.equal("requests", f.sky.calls(), []string{"archive 2026-02-02 2026-02-02", "archive 2026-02-01 2026-02-01", "archive 2026-02-01 2026-02-01"})
	f.equal("samples", f.samples(), "01 10 30 OPEN_METEO, 01 10 30 OPEN_METEO, 01 12 32 OPEN_METEO, 02 10 30 OPEN_METEO")
	f.equal("status", fmt.Sprint(s.TargetsByStatus, s.RequestsUsedToday, " ", s.ProviderHealth.Status, " ", s.Processing.Phase), "map[COMPLETED:4 FAILED:0 IN_PROGRESS:0 PENDING:0 SKIPPED:0] 3 HEALTHY IDLE")
	list := testkit.JSON[struct {
		Enabled bool
		Samples []struct {
			Latitude, Temperature float64
			WeatherCode           int
		}
	}](f.anna.Get("/weather/samples?from=2026-02-01T11:00:00Z&to=2026-02-01T12:00:00Z&minLat=50&maxLat=51&minLon=31&maxLon=30").Want(200))
	if !list.Enabled || len(list.Samples) != 1 || list.Samples[0].Latitude != 50.451 || list.Samples[0].Temperature != 32 || list.Samples[0].WeatherCode != 3 {
		t.Errorf("got %+v", list) // the place that was asked for, not the square
	}
	f.equal("of somebody else", len(testkit.JSON[struct{ Samples []any }](f.admin.Get("/weather/samples").Want(200)).Samples), 0)
	// The same again is known
	f.Exec(`UPDATE weather_sample_targets SET status = 'PENDING'`)
	f.work()
	f.equal("again", f.status().TargetsByStatus["SKIPPED"], 4)
}

func TestWhatHappensAfterAFailure(t *testing.T) {
	const html = "<html>"
	in := func(d time.Duration) time.Time { return time.Now().Add(d) }
	tomorrow := time.Now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour + 10*time.Minute)
	for name, c := range map[string]struct {
		status  int
		body    string
		headers []string
		targets string
		health  string // status, code; "" when nothing is wrong with the server
		until   time.Time
	}{
		"quota with a time":     {429, "slow down", []string{"Retry-After", "3600"}, "01 10 PENDING 1, 01 12 PENDING 1", "PROVIDER_QUOTA_EXCEEDED HTTP_429", in(time.Hour)},
		"quota without a time":  {400, `{"reason":"Daily API request quota exceeded"}`, nil, "01 10 PENDING 1, 01 12 PENDING 1", "PROVIDER_QUOTA_EXCEEDED HTTP_400", tomorrow},
		"wrong key":             {401, "", nil, "01 10 PENDING 1, 01 12 PENDING 1", "CONFIG_ERROR CONFIG_ERROR", in(15 * time.Minute)},
		"server down":           {503, "", nil, "01 10 PENDING 1, 01 12 PENDING 1", "PROVIDER_UNAVAILABLE HTTP_503", in(5 * time.Minute)},
		"no such weather":       {418, "no data for this place", nil, "01 10 SKIPPED 1, 01 12 SKIPPED 1", "", time.Time{}},
		"an answer without any": {200, `{"hourly":{"time":["2026-02-01T09:00"]}}`, nil, "01 10 SKIPPED 1, 01 12 SKIPPED 1", "", time.Time{}},
		"not JSON":              {200, html, nil, "01 10 PENDING 1, 01 12 PENDING 1", "", in(10 * time.Minute)},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.target("2026-02-01 10:00Z", past, 50.45)
			f.target("2026-02-01 12:00Z", past, 50.45)
			f.sky.answers(c.status, c.body, c.headers...)
			s := f.work()
			f.equal("requests", len(f.sky.calls()), 1)
			f.equal("targets", f.targets(), c.targets)
			got := ""
			if s.ProviderHealth != nil && s.ProviderHealth.Status != "HEALTHY" {
				got = s.ProviderHealth.Status + " " + s.ProviderHealth.LastErrorCode
			}
			f.equal("health", got, c.health)
			f.equal("the reason is told", s.FetchBlockedReason != nil, c.health != "")
			if !c.until.IsZero() {
				next := testkit.Value[time.Time](f.Backend, `SELECT max(next_attempt_at) FROM weather_sample_targets`)
				if d := next.Sub(c.until).Abs(); d > time.Minute {
					t.Errorf("the next attempt is %v, want about %v", next, c.until)
				}
			}
			// Until then nobody is asked, also not for something else
			f.sky.does(nil)
			f.target("2026-03-01 10:00Z", past, 50.45)
			f.work()
			f.equal("later requests", len(f.sky.calls()) > 0, c.health == "")
		})
	}
}

func TestAServerThatStaysDownIsLeftAloneForLonger(t *testing.T) {
	f := start(t)
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.sky.answers(500, "")
	for i, minutes := range []int{5, 15, 60, 60} {
		s := f.work()
		if d := time.Until(*s.ProviderHealth.CircuitOpenUntil); (d-time.Duration(minutes)*time.Minute).Abs() > time.Minute || s.ProviderHealth.FailureCount != i+1 {
			t.Errorf("failure %d: %v, %+v", i+1, d, s.ProviderHealth)
		}
		f.Exec(`UPDATE external_integration_health SET circuit_open_until = now()`)
		f.Exec(`UPDATE weather_sample_targets SET next_attempt_at = now()`)
	}
	f.sky.does(nil)
	s := f.work()
	f.equal("afterwards", fmt.Sprint(s.ProviderHealth.Status, s.ProviderHealth.FailureCount, " ", f.targets()), "HEALTHY0 01 10 COMPLETED 5")
}

func TestTargetsAreGivenUpAfterFiveAnswersThatCannotBeRead(t *testing.T) {
	f := start(t)
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.sky.answers(200, "<html>")
	for _, want := range []string{"PENDING 1", "PENDING 2", "PENDING 3", "PENDING 4", "FAILED 5"} {
		f.work()
		f.equal("target", f.targets(), "01 10 "+want)
		f.Exec(`UPDATE weather_sample_targets SET next_attempt_at = now()`)
	}
	// A day later it is worth another attempt
	f.sky.does(nil)
	f.work()
	f.equal("at once", f.targets(), "01 10 FAILED 5")
	f.Exec(`UPDATE weather_sample_targets SET last_attempt_at = now() - interval '25 hours'`)
	f.work()
	f.equal("a day later", f.targets(), "01 10 COMPLETED 6")
}

func TestAnHourThatIsMissingIsAskedForAlone(t *testing.T) {
	f := start(t)
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.target("2026-02-01 12:00Z", past, 50.45)
	f.sky.answers(200, `{"hourly":{"time":["2026-02-01T10:00"],"temperature_2m":[5]}}`)
	f.work()
	f.equal("requests", len(f.sky.calls()), 2)
	f.equal("targets", f.targets(), "01 10 COMPLETED 1, 01 12 SKIPPED 2")
}

func TestMetrics(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_PROMETHEUS_ENABLED": "true", "GEOPULSE_WEATHER_PIRATE_ENABLED": "true", "GEOPULSE_WEATHER_SECONDARY_PROVIDER": "pirate-weather"})
	check := func() {
		t.Helper()
		if err := f.Weather.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.rest()
	}
	check()
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.sky.does(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			w.WriteHeader(500)
			return true
		}
		return false
	})
	check()
	f.sky.does(func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(429); return true })
	f.target("2026-02-02 10:00Z", past, 50.45)
	f.work()
	text := string(f.Anonymous().Get("/system/metrics").Want(200).Body)
	for _, want := range []string{
		`geopulse_weather_watchdog_duration_seconds_count{component="weather",result="idle"} 1`,
		`geopulse_weather_watchdog_duration_seconds_count{component="weather",result="wake"} 1`,
		`geopulse_weather_worker_duration_seconds_count{component="weather",result="success"} `,
		`geopulse_weather_provider_requests_total{component="weather",provider="OPEN_METEO",source="HISTORICAL_BACKFILL",result="PROVIDER_UNAVAILABLE"} 1`,
		`geopulse_weather_provider_requests_total{component="weather",provider="PIRATE_WEATHER",source="HISTORICAL_BACKFILL",result="success"} 1`,
		`geopulse_weather_quota_blocks_total{component="weather",type="provider",provider="PIRATE_WEATHER"} 1`,
		`geopulse_weather_queue_depth{queue="dirty_ranges",status="PENDING"} 0`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%s is missing", want)
		}
	}
	if t.Failed() {
		for line := range strings.Lines(text) {
			if strings.HasPrefix(line, "geopulse_weather") && !strings.Contains(line, "seconds_") {
				t.Log(strings.TrimSpace(line))
			}
		}
	}
}

func TestTheSecondProviderHelps(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_WEATHER_PIRATE_ENABLED": "true", "GEOPULSE_WEATHER_SECONDARY_PROVIDER": "pirate-weather"})
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.sky.does(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			w.WriteHeader(500)
			return true
		}
		return false
	})
	s := f.work()
	f.equal("samples", f.samples(), "01 10 50 PIRATE_WEATHER")
	f.equal("requests", f.sky.calls(), []string{"archive 2026-02-01 2026-02-01", "pirate 50.451,30.521,1769940000"})
	f.equal("the first one", fmt.Sprint(s.ProviderHealth.Status, " ", s.RequestsUsedToday, s.FetchBlockedReason == nil), "PROVIDER_UNAVAILABLE 2 true")
	f.target("2026-02-02 10:00Z", past, 50.45)
	f.work()
	f.equal("only the second one", len(f.sky.calls()), 1)
}

// The daily limit is for all requests. A part of it is kept for the weather where users are now.
func TestDailyLimit(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_PROMETHEUS_ENABLED": "true", "GEOPULSE_WEATHER_QUOTA_DAILY_REQUEST_LIMIT": "3", "GEOPULSE_WEATHER_QUOTA_ONGOING_RESERVE": "2"})
	recent := func(hoursAgo int) string {
		return time.Now().Add(-time.Duration(hoursAgo) * time.Hour).UTC().Format("2006-01-02 15:00Z")
	}
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.target("2026-02-02 10:00Z", past, 50.45)
	s := f.work()
	f.equal("the past", fmt.Sprint(len(f.sky.calls()), s.TargetsByStatus["PENDING"], " ", *s.FetchBlockedReason), "1 1 Daily weather backfill reserve exhausted")
	f.target(recent(1), "ONGOING", 1)
	f.target(recent(1), "ONGOING", 2)
	f.target(recent(1), "ONGOING", 3)
	s = f.work()
	f.equal("the present", fmt.Sprint(len(f.sky.calls()), s.TargetsByStatus["PENDING"], s.RequestsUsedToday, s.RequestsRemainingToday, " ", s.ProviderHealth.Status), "2 2 3 0 INTERNAL_QUOTA_EXCEEDED")
	notes := func() string {
		return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(type || ' ' || object_ref, ', ' ORDER BY id), '') FROM user_notifications WHERE owner_user_id = $1`, f.admin.ID)
	}
	if text := string(f.Anonymous().Get("/system/metrics").Want(200).Body); !strings.Contains(text, `geopulse_weather_quota_blocks_total{component="weather",type="internal",provider="OPEN_METEO"} 1`) {
		t.Error("the limit is missing in the metrics")
	}
	f.equal("the administrator is told", notes(), "WEATHER_QUOTA_REACHED WEATHER:OPEN_METEO")
	f.work() // but only once
	f.equal("still", notes(), "WEATHER_QUOTA_REACHED WEATHER:OPEN_METEO")
	f.equal("anna is not", testkit.Value[int](f.Backend, `SELECT count(*) FROM user_notifications WHERE owner_user_id = $1`, f.anna.ID), 0)
	// A higher limit helps at once
	f.Set("weather.quota.daily-request-limit", "10")
	f.Exec(`UPDATE weather_sample_targets SET next_attempt_at = now()`)
	s = f.work()
	f.equal("with a higher limit", fmt.Sprint(s.TargetsByStatus["PENDING"], s.ProviderHealth.Status), "0HEALTHY")
	f.equal("and told again", notes(), "WEATHER_QUOTA_REACHED WEATHER:OPEN_METEO, WEATHER_QUOTA_RESTORED WEATHER:OPEN_METEO")
}

func TestBackfillOfATimeline(t *testing.T) {
	f := start(t)
	f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated) VALUES
		($1, '2025-01-01 00:00Z', 28800, 'a', st_setsrid(st_makepoint(30.5234, 50.4501), 4326), now(), now()),
		($1, '2025-06-01 00:00Z', 3600, 'b', st_setsrid(st_makepoint(30.5234, 50.4501), 4326), now(), now())`, f.anna.ID)
	f.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
		VALUES ($1, '2025-01-02 00:00Z', 14400, 100000, st_setsrid(st_makepoint(30, 50), 4326), st_setsrid(st_makepoint(31, 51), 4326), 'CAR', now(), now())`, f.anna.ID)
	f.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, source_type, created_at) SELECT $1, 'x', st_setsrid(st_makepoint(30.8, 50.8), 4326), '2025-01-02 02:40Z', 'OWNTRACKS', now()`, f.anna.ID)
	backfill := func(body M) int {
		t.Helper()
		n := testkit.JSON[struct{ QueuedUserRanges int }](f.admin.Post("/admin/weather/backfill", body).Want(202)).QueuedUserRanges
		f.rest()
		return n
	}
	f.equal("users", backfill(M{"userId": f.anna.ID, "startTime": "2020-01-01T00:00:00Z", "endTime": "2026-01-01T00:00:00Z"}), 1)
	f.equal("samples", f.samples(), "01 01 21 OPEN_METEO, 01 03 23 OPEN_METEO, 01 05 25 OPEN_METEO, 01 07 27 OPEN_METEO, 02 01 21 OPEN_METEO, 02 03 23 OPEN_METEO, 01 00 20 OPEN_METEO")
	// On a trip the closest point counts; the other time is before the first point, which is still the closest
	f.equal("places on the trip", testkit.Value[string](f.Backend, `SELECT string_agg(requested_latitude::text, ' ' ORDER BY observed_at) FROM weather_samples WHERE observed_at BETWEEN '2025-01-02' AND '2025-01-03'`), "50.8 50.8")
	f.equal("nothing is left", f.status().Reconciliation.PendingUserRanges, 0)
	f.sky.calls()
	f.equal("for all users", backfill(M{"startTime": "2020-01-01T00:00:00Z", "endTime": "2026-01-01T00:00:00Z"}), 2)
	f.equal("known already", len(f.sky.calls()), 0)

	f.admin.Post("/admin/weather/backfill", M{}).WantProblem(400, "WEATHER_BACKFILL_INVALID")
	f.admin.Post("/admin/weather/backfill", M{"startTime": "2026-01-01T00:00:00Z", "endTime": "2026-01-01T00:00:00Z"}).WantProblem(400, "WEATHER_BACKFILL_INVALID")
	f.admin.Post("/admin/weather/backfill", M{"userId": "00000000-0000-0000-0000-000000000001", "startTime": "2020-01-01T00:00:00Z", "endTime": "2026-01-01T00:00:00Z"}).WantProblem(404, "WEATHER_TARGET_NOT_FOUND")
	f.anna.Post("/admin/weather/backfill", M{}).Want(403)
	f.anna.Get("/admin/weather/status").Want(403)
}

// Ranges of the same user grow together, and the work begins again where the new one starts.
func TestRangesGrow(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_WEATHER_QUOTA_DAILY_REQUEST_LIMIT": "0"})
	f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		VALUES ($1, '2024-01-01', 3600, 'a', st_setsrid(st_makepoint(30, 50), 4326), now(), now()), ($1, '2025-12-31', 3600, 'b', st_setsrid(st_makepoint(30, 50), 4326), now(), now())`, f.anna.ID)
	f.target("2026-02-01 10:00Z", past, 50.45) // nothing may be asked, so the past is not looked at
	queue := func(from, to string) string {
		f.admin.Post("/admin/weather/backfill", M{"userId": f.anna.ID, "startTime": from + "T00:00:00Z", "endTime": to + "T00:00:00Z"}).Want(202)
		f.rest()
		return testkit.Value[string](f.Backend, `SELECT concat_ws(' ', range_start::date, cursor_at::date, range_end::date) FROM weather_backfill_reconciliations`)
	}
	f.equal("one", queue("2025-01-01", "2025-12-31"), "2025-01-01 2025-01-01 2025-12-31")
	f.Exec(`UPDATE weather_backfill_reconciliations SET cursor_at = '2025-09-01'`)
	f.equal("later", queue("2025-10-01", "2025-11-01"), "2025-01-01 2025-09-01 2025-12-31")
	f.equal("earlier", queue("2024-06-01", "2025-01-01"), "2024-06-01 2024-06-01 2025-12-31")
	f.Exec(`DELETE FROM weather_sample_targets`)
	f.work()
	f.equal("worked off", f.status().Reconciliation.PendingUserRanges, 0)
	f.equal("targets", f.targets(), "31 00 PENDING 0")
}

func TestWeatherWhereUsersAreNow(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_WEATHER_ONGOING_ENABLED": "true", "GEOPULSE_WEATHER_BACKFILL_ENABLED": "false"})
	ben, away := f.User("ben"), f.User("away")
	stay := func(u *testkit.User, hoursAgo int, lat float64) {
		f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
			VALUES ($1, now() - $2 * interval '1 hour', 1800, 'x', st_setsrid(st_makepoint(30, $3), 4326), now(), now())`, u.ID, hoursAgo, lat)
	}
	stay(f.anna, 5, 10)
	stay(f.anna, 1, 50.123)
	stay(ben, 3, 60)
	f.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
		VALUES ($1, now() - interval '1 hour', 1800, 1, st_setsrid(st_makepoint(1, 1), 4326), st_setsrid(st_makepoint(2, 2), 4326), 'CAR', now(), now())`, ben.ID)
	f.Exec(`INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, source_type, created_at) VALUES ($1, 'x', st_setsrid(st_makepoint(1.5, 1.5), 4326), now() - interval '10 minutes', 'OWNTRACKS', now())`, ben.ID)
	stay(away, 4, 70)
	f.work()
	f.equal("places", testkit.Value[string](f.Backend, `SELECT string_agg(requested_latitude::text, ' ' ORDER BY requested_latitude) FROM weather_samples`), "1.5 50.123")
	f.equal("requests", len(f.sky.calls()), 2)
	f.work()
	f.equal("once in an hour", len(f.sky.calls()), 0)
}

func TestTheWorkerRunsOnce(t *testing.T) {
	f := start(t)
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.sky.hold = make(chan struct{})
	first := testkit.JSON[M](f.admin.Post("/admin/weather/process-now", nil).Want(202))
	f.Eventually("the server is asked", func() bool { f.sky.mu.Lock(); defer f.sky.mu.Unlock(); return len(f.sky.asked) == 1 })
	f.target("2026-02-02 10:00Z", past, 50.45)
	second := testkit.JSON[M](f.admin.Post("/admin/weather/process-now", nil).Want(202))
	f.equal("running already", fmt.Sprint(first["alreadyRunning"], second["alreadyRunning"], f.status().Processing), "false true {true FETCHING}")
	close(f.sky.hold)
	f.rest()
	f.equal("both", f.targets(), "01 10 COMPLETED 1, 02 10 COMPLETED 1")
}

func TestCheckFindsWork(t *testing.T) {
	f := start(t)
	check := func(what string, wakes bool) {
		t.Helper()
		if err := f.Weather.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.rest()
		f.equal(what, len(f.sky.calls()) > 0, wakes)
	}
	check("nothing to do", false)
	f.target("2026-02-01 10:00Z", past, 50.45)
	check("a target", true)
	id := f.target("2026-02-02 10:00Z", past, 50.45)
	f.Exec(`UPDATE weather_sample_targets SET status = 'IN_PROGRESS', locked_at = now() - interval '59 minutes' WHERE id = $1`, id)
	check("a target somebody works on", false)
	f.Exec(`UPDATE weather_sample_targets SET locked_at = now() - interval '61 minutes' WHERE id = $1`, id)
	check("a target nobody works on any more", true)
	f.Set("weather.enabled", "false")
	f.target("2026-02-03 10:00Z", past, 50.45)
	check("switched off", false)
}

func TestOldTargetsAreDeleted(t *testing.T) {
	f := start(t)
	for i, c := range []string{"COMPLETED", "SKIPPED", "FAILED", "PENDING"} {
		for _, days := range []int{6, 8, 31} {
			id := f.target(fmt.Sprintf("2026-02-%02d 10:00Z", i+1), past, float64(days))
			f.Exec(`UPDATE weather_sample_targets SET status = $2, completed_at = now() - $3 * interval '1 day', updated_at = now() - $3 * interval '1 day' WHERE id = $1`, id, c, days)
		}
	}
	f.Exec(`INSERT INTO weather_daily_request_usage (usage_date, request_count, ongoing_request_count, backfill_request_count, updated_at)
		SELECT (now() AT TIME ZONE 'UTC')::date - n, 1, 1, 0, now() FROM unnest(ARRAY[1, 14, 15]) n`)
	if err := f.Weather.DeleteOld(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.equal("left", testkit.Value[string](f.Backend, `SELECT string_agg(status || ' ' || latitude_bucket, ', ' ORDER BY status, latitude_bucket) FROM weather_sample_targets`),
		"COMPLETED 6, FAILED 6, FAILED 8, PENDING 6, PENDING 8, PENDING 31, SKIPPED 6")
	f.equal("days", testkit.Value[int](f.Backend, `SELECT count(*) FROM weather_daily_request_usage`), 2)
}

// A new timeline needs weather. That is looked for after the rebuild, and when an administrator changes what is wanted.
func TestRebuildsAndSettings(t *testing.T) {
	f := start(t)
	day := time.Date(2026, 9, 9, 6, 0, 0, 0, time.UTC)
	f.anna.Record(new(testkit.Track).Stay(testkit.Place{Lat: 49.842, Lon: 24.031}, day, day.Add(3*time.Hour)))
	f.anna.Update()
	f.rest()
	if f.samples() == "" {
		t.Error("there is no weather after a rebuild")
	}
	f.Exec(`DELETE FROM weather_samples`)
	f.Exec(`DELETE FROM weather_sample_targets`)
	if err := f.Weather.SettingChanged(t.Context(), "weather.open-meteo.api-key"); err != nil {
		t.Fatal(err)
	}
	f.rest()
	f.equal("a key", f.samples(), "")
	if err := f.Weather.SettingChanged(t.Context(), "weather.backfill.enabled"); err != nil {
		t.Fatal(err)
	}
	f.rest()
	if f.samples() == "" {
		t.Error("there is no weather after it was switched on")
	}
}

func TestConnectionTest(t *testing.T) {
	f := start(t)
	type result struct {
		Success           bool
		StatusCode        int
		Message, Provider string
		Forecast, Archive struct {
			Success    bool
			StatusCode int
			Message    string
		}
	}
	try := func() result {
		t.Helper()
		return testkit.JSON[result](f.admin.Post("/admin/settings/weather/connection-tests", nil).Want(200))
	}
	f.target("2026-02-01 10:00Z", past, 50.45)
	f.sky.answers(500, "")
	f.work()
	f.sky.does(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v1/archive" {
			w.WriteHeader(403)
			return true
		}
		return false
	})
	if got := try(); got.Success || got.StatusCode != 403 || got.Message != "Open-Meteo archive endpoint failed: Open-Meteo returned HTTP 403" || !got.Forecast.Success || got.Archive.Success {
		t.Errorf("got %+v", got)
	}
	f.equal("not repaired", f.status().ProviderHealth.Status, "PROVIDER_UNAVAILABLE")
	f.sky.does(nil)
	if got := try(); !got.Success || got.StatusCode != 200 || got.Message != "Open-Meteo forecast and archive endpoints are reachable" || got.Provider != "OPEN_METEO" {
		t.Errorf("got %+v", got)
	}
	f.equal("repaired", f.status().ProviderHealth.Status, "HEALTHY")
	f.Set("weather.quota.daily-request-limit", "1")
	if got := try(); got.Success || got.StatusCode != 429 {
		t.Errorf("got %+v", got)
	}
	f.anna.Post("/admin/settings/weather/connection-tests", nil).Want(403)
}

// The first handshakes fail, as they do now and then.
func TestAHandshakeThatFailsIsTriedAgain(t *testing.T) {
	f := start(t)
	server := httptest.NewUnstartedServer(f.sky)
	server.StartTLS() // with a certificate nobody knows
	t.Cleanup(server.Close)
	f.Set("weather.open-meteo.archive-url", server.URL)
	f.target("2026-02-01 10:00Z", past, 50.45)
	s := f.work()
	f.equal("attempts and health", fmt.Sprint(s.RequestsUsedToday, " ", s.ProviderHealth.Status), "3 PROVIDER_UNAVAILABLE")
}
