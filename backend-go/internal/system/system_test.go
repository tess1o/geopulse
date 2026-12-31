package system_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

func get(u *testkit.User, path string) M { return testkit.JSON[M](u.Get(path).Want(200)) }

func addPoints(b *testkit.Backend, u *testkit.User, age string, n int) {
	b.Exec(`INSERT INTO gps_points (user_id, timestamp, coordinates, device_id, source_type, created_at)
		SELECT $1, now() - $2::interval - make_interval(secs => n), ST_SetSRID(ST_MakePoint(24, 49), 4326), 'phone', 'OWNTRACKS', now() FROM generate_series(1, $3::int) n`, u.ID, age, n)
}

func TestDashboard(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin, anna := b.Admin("root"), b.User("anna")
	addPoints(b, anna, "1 hour", 3)
	addPoints(b, anna, "3 days", 2)
	anna.Get("/admin/dashboard").WantProblem(403, "ACCESS_DENIED")
	d := get(admin, "/admin/dashboard")
	health := d["health"].(M)
	if d["totalUsers"] != 2.0 || d["activeUsers24h"] != 1.0 || d["totalGpsPoints"] != 5.0 || d["gpsActivity24h"] != 3.0 || d["weatherStatus"].(M)["targetsByStatus"] == nil {
		t.Errorf("got %v", d)
	}
	backup, geocoding := health["backup"].(M), health["geocoding"].(M)
	if backup["scheduled"] != false || backup["latestBackupAt"] != nil || health["security"].(M)["warnings"].([]any)[0] != "SCHEDULED_BACKUPS_DISABLED" {
		t.Errorf("got %v", health)
	}
	if geocoding["status"] != "UNKNOWN" || len(geocoding["providers"].([]any)) != 1 || geocoding["providers"].([]any)[0].(M)["name"] != "Nominatim" || health["mapMatching"].(M)["provider"] != "valhalla" || health["timeline"].(M)["totalJobs"] != 0.0 {
		t.Errorf("got %v", health)
	}

	b.Exec(`INSERT INTO external_integration_health (integration_type, provider_key, status, last_failure_at, last_error_message, created_at, updated_at) VALUES ('GEOCODING', 'nominatim', 'CIRCUIT_OPEN', now(), 'x', now(), now())`)
	directory := t.TempDir()
	b.Set("backup.local.path", directory)
	b.Set("backup.scheduled.enabled", "true")
	file := filepath.Join(directory, "geopulse-full-backup-1798574642000-0b9ff0e2-5a6b-4f6c-8f1a-2f3e4d5c6b7a.gpb")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	health = get(admin, "/admin/dashboard")["health"].(M)
	if backup := health["backup"].(M); backup["stale"] != true || health["geocoding"].(M)["status"] != "CIRCUIT_OPEN" || len(health["security"].(M)["warnings"].([]any)) != 0 {
		t.Errorf("got %v", health)
	}
}

func TestMetrics(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_PROMETHEUS_ENABLED": "true", "GEOPULSE_PROMETHEUS_FAVORITES_ENABLED": "false"})
	anna := b.User("anna")
	b.User("ben")
	addPoints(b, anna, "1 hour", 4)
	if err := b.System.Count(t.Context()); err != nil {
		t.Fatal(err)
	}
	anna.Get("/users/me")
	anna.Get("/nothing/here")
	for _, path := range []string{"/system/metrics", "/api/prometheus/metrics"} {
		text := string(b.Anonymous().Get(path).Want(200).Body)
		for _, want := range []string{"\nusers_total 2\n", "\nusers_with_gps_data 1\n", "\ngps_points_total 4\n", `gps_points_per_user_total{user="anna@example.com"} 4`, "\ngps_avg_points_per_user 4\n", "\nagroal_idle_count ",
			`http_server_requests_seconds_count{method="GET",outcome="SUCCESS",status="200",uri="/api/v1/users/me"} 1`} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q is missing in\n%s", path, want, text)
			}
		}
		if strings.Contains(text, "favorite_locations") || strings.Contains(text, "nothing/here") {
			t.Errorf("%s has too much", path)
		}
	}
	quiet := testkit.Start(t)
	if text := string(quiet.Anonymous().Get("/system/metrics").Want(200).Body); strings.Contains(text, "users_total") {
		t.Error("the numbers are shown although they are switched off")
	}
	if got := get(quiet.Anonymous(), "/api/health"); got["status"] != "UP" {
		t.Errorf("got %v", got)
	}
}

func TestLogLevel(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	want := func(configured, effective, source string) {
		t.Helper()
		if s := get(admin, "/admin/settings/logging-status"); s["configuredLevel"] != configured || s["effectiveLevel"] != effective || s["source"] != source {
			t.Errorf("got %v", s)
		}
	}
	const path = "/admin/settings/keys/system.logging.application-level"
	want("INHERIT", "INFO", "DEFAULT")
	admin.Put(path, M{"value": " warn "}).Want(204)
	want("WARN", "WARN", "ADMIN")
	admin.Put(path, M{"value": "LOUD"}).WantProblem(400, "INVALID_ADMIN_SETTINGS")
	b.Exec(`UPDATE system_settings SET value = 'LOUD'`)
	b.Settings.Set(t.Context(), "gps.unused", "", nil) // forget what was read
	if err := b.Level.Update(t.Context()); err != nil {
		t.Fatal(err)
	}
	want("WARN", "WARN", "ADMIN") // stays as it was
	admin.Delete(path).Want(200)
	want("INHERIT", "INFO", "DEFAULT")
}

func TestALogLevelInTheEnvironmentThatDoesNotExist(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_LOG_LEVEL": "verbose"})
	if s := get(b.Admin("root"), "/admin/settings/logging-status"); s["effectiveLevel"] != "INFO" { // as if there were none
		t.Errorf("got %v", s)
	}
}

func TestServersAreTested(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	answer := `{"links": [{"rel": "self"}, {"rel": "xyz"}]}`
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
		}
		io.WriteString(w, answer)
	}))
	defer server.Close()
	const panoramax, apprise = "/admin/settings/panoramax/connection-tests", "/admin/settings/system-notifications/apprise/connection-tests"
	test := func(path string, body any) M { return testkit.JSON[M](admin.Post(path, body).Want(200)) }
	b.Set("panoramax.endpoint", server.URL)
	if got := test(panoramax, nil); got["success"] != true || got["endpoint"] != server.URL || got["detail"] != nil {
		t.Errorf("got %v", got)
	}
	answer = `{"links": [{"rel": "self"}]}`
	if got := test(panoramax, nil); got["success"] != false || got["detail"] != "No Panoramax vector-tile link found" {
		t.Errorf("got %v", got)
	}
	b.Set("panoramax.endpoint", "http://127.0.0.1:1")
	if got := test(panoramax, nil); got["success"] != false || !strings.HasPrefix(got["detail"].(string), "Could not reach") {
		t.Errorf("got %v", got)
	}
	if got := test(apprise, M{}); got["success"] != false || got["detail"] != "Apprise notifications are disabled" {
		t.Errorf("got %v", got)
	}
	b.Set("system.notifications.apprise.enabled", "true")
	b.Set("system.notifications.apprise.api-url", server.URL)
	if got := test(apprise, M{}); got["success"] != true || sent != "" {
		t.Errorf("got %v, sent %s", got, sent)
	}
	if got := test(apprise, M{"destination": "json://x"}); got["success"] != true || !strings.Contains(sent, "GeoPulse Apprise Test") {
		t.Errorf("got %v, sent %s", got, sent)
	}
	admin.Post(apprise, M{"externalRoutingMode": "PIGEON"}).Want(400)
}

// The name in the settings and the one users see are written differently. The dashboard must find what the lookups have told all the same.
func TestTheDashboardKnowsThatAProviderIsDown(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_RETRY_DELAY_MS": "0", "GEOPULSE_GEOCODING_RETRY_JITTER_MS": "0"})
	admin, anna := b.Admin("root"), b.User("anna")
	status := func() any {
		return get(admin, "/admin/dashboard")["health"].(M)["geocoding"].(M)["providers"].([]any)[0].(M)["status"]
	}
	anna.Post("/favorites/points", M{"name": "Home", "lat": 50, "lon": 30}).Want(201)
	if got := status(); got != "HEALTHY" {
		t.Errorf("after an answer: %v", got)
	}
	b.Geocoder.Break()
	anna.Post("/favorites/points", M{"name": "Work", "lat": 51, "lon": 31}).Want(201)
	if got := status(); got != "DEGRADED" && got != "CIRCUIT_OPEN" {
		t.Errorf("after a failure: %v", got)
	}
}
