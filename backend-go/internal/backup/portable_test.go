package backup_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func load(admin *testkit.User, file any) *testkit.Response {
	content, _ := json.Marshal(file)
	token := admin.Get("/users/me").Cookie("csrf-token")
	return admin.With("Cookie", "csrf-token="+token).With("X-CSRF-Token", token).Upload("POST", "/admin/backups/settings/imports", "file", "application/json", content)
}

func TestSettingsMoveToAnotherInstallation(t *testing.T) {
	t.Parallel()
	idp := testkit.StartIdentityProvider(t)
	usual := testkit.Env{"GEOPULSE_GEOCODING_DELAY_MS": "1"} // what the tests have otherwise is not allowed as a setting
	from, to := testkit.Start(t, usual), testkit.Start(t, usual, idp.Env("corp"))
	admin, other := from.Admin("root"), to.Admin("other")
	set := func(u *testkit.User, key, value string) {
		u.Put("/admin/settings/keys/"+key, M{"value": value}).Want(204)
	}
	set(admin, "weather.pirate.api-key", "hunter2")
	set(admin, "geocoding.delay-ms", "700")
	set(admin, "import.drop-folder.path", "/here")
	admin.Post("/admin/geocoding/providers", M{"name": "mine", "displayName": "Mine", "type": "photon", "url": "http://x", "headers": M{"X-Key": "k"}}).Want(201)
	admin.Post("/admin/oidc-providers", M{"name": "own", "displayName": "Own", "clientId": "c", "clientSecret": "s3cret", "discoveryUrl": "http://x"}).Want(201)
	set(admin, "geocoding.fallback-provider", "mine")
	answer := admin.Get("/admin/backups/settings/exports").Want(200)
	file := testkit.JSON[M](answer)
	if !strings.Contains(string(answer.Body), "hunter2") || strings.Contains(string(answer.Body), "/here") || !strings.HasPrefix(answer.Header.Get("Content-Disposition"), `attachment; filename="geopulse-admin-settings-`) {
		t.Errorf("got %s", answer.Body)
	}

	set(other, "import.drop-folder.path", "/there")
	other.Post("/admin/geocoding/providers", M{"name": "old", "displayName": "Old", "type": "photon", "url": "http://x"}).Want(201)
	file["settings"] = append(file["settings"].([]any), M{"key": "of.the.future", "value": "1"}, M{"key": "backup.password", "value": "x"})
	result := testkit.JSON[M](load(other, file).Want(200))
	if result["customGeocodingProvidersImported"] != 1.0 || result["customGeocodingProvidersRemoved"] != 1.0 || result["oidcProvidersImported"] != 1.0 || result["oidcEnvironmentOverridesCreated"] != 1.0 ||
		len(result["unsupportedSettings"].([]any)) != 2 || result["settingsImported"].(float64) < 150 {
		t.Errorf("got %v", result)
	}
	v, err := to.Settings.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if key, err := v.Secret("weather.pirate.api-key"); key != "hunter2" || err != nil || v.String("geocoding.fallback-provider") != "mine" || v.String("import.drop-folder.path") != "/there" {
		t.Errorf("got %q, %v, %s, %s", key, err, v.String("geocoding.fallback-provider"), v.String("import.drop-folder.path"))
	}
	providers := testkit.JSON[[]M](other.Get("/admin/oidc-providers").Want(200))
	if len(providers) != 2 || providers[0]["name"] != "corp" || providers[0]["enabled"] != false || providers[1]["name"] != "own" || providers[1]["enabled"] != true {
		t.Errorf("got %v", providers)
	}

	// All or nothing.
	entries := testkit.Value[int](to, `SELECT count(*)::int FROM audit_log`)
	for name, change := range map[string]M{
		"version":          {"schemaVersion": 2},
		"value":            {"settings": []M{{"key": "geocoding.delay-ms", "value": "many"}}},
		"type":             {"settings": []M{{"key": "geocoding.delay-ms", "value": "1", "valueType": "STRING"}}},
		"twice":            {"settings": []M{{"key": "geocoding.delay-ms", "value": "1"}, {"key": "geocoding.delay-ms", "value": "2"}}},
		"no key":           {"settings": []M{{"value": "1"}}},
		"unknown provider": {"settings": []M{{"key": "geocoding.primary-provider", "value": "nobody"}}},
		"no such weather":  {"settings": []M{{"key": "weather.enabled", "value": "true"}, {"key": "weather.open-meteo.enabled", "value": "false"}}},
		"built-in name":    {"customGeocodingProviders": []M{{"name": "photon", "displayName": "x", "type": "photon", "url": "http://x"}}},
		"no type":          {"customGeocodingProviders": []M{{"name": "x", "displayName": "x", "url": "http://x"}}},
		"provider twice":   {"customGeocodingProviders": []M{{"name": "x", "displayName": "x", "type": "photon", "url": "http://x"}, {"name": "X", "displayName": "x", "type": "photon", "url": "http://x"}}},
		"no secret":        {"oidcProviders": []M{{"name": "x", "displayName": "x", "clientId": "x", "discoveryUrl": "http://x"}}},
		"oidc twice":       {"oidcProviders": []M{{"name": "x", "displayName": "x", "clientId": "x", "clientSecret": "x", "discoveryUrl": "http://x"}, {"name": "x", "displayName": "x", "clientId": "x", "clientSecret": "x", "discoveryUrl": "http://x"}}},
		"oidc name":        {"oidcProviders": []M{{"name": "a b", "displayName": "x", "clientId": "x", "clientSecret": "x", "discoveryUrl": "http://x"}}},
		"no object":        nil,
	} {
		wrong := M{"schemaVersion": 1}
		for k, v := range change {
			wrong[k] = v
		}
		if change == nil {
			wrong = nil
		}
		if p := load(other, wrong).WantProblem(400, "INVALID_ADMIN_SETTINGS_BACKUP"); p["detail"] == "" {
			t.Errorf("%s: got %v", name, p)
		}
	}
	if n := testkit.Value[int](to, `SELECT count(*)::int FROM audit_log`); n != entries || len(testkit.JSON[[]M](other.Get("/admin/geocoding/providers").Want(200))) != 1 {
		t.Error("a file that is not valid has changed something")
	}
}
