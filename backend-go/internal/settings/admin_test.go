package settings_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

func set(admin *testkit.User, key, value string) *testkit.Response {
	return admin.Put("/admin/settings/keys/"+key, M{"value": value})
}

// setting returns one as administrators see it.
func setting(admin *testkit.User, key string) M {
	category, _, _ := strings.Cut(key, ".")
	for _, s := range testkit.JSON[[]M](admin.Get("/admin/settings/categories/" + category).Want(200)) {
		if s["key"] == key {
			return s
		}
	}
	return nil
}

func TestAdministratorsChangeSettings(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	b.User("anna").Get("/admin/settings").WantProblem(403, "ACCESS_DENIED")
	all := testkit.JSON[map[string][]M](admin.Get("/admin/settings").Want(200))
	if len(all) != 11 || len(all["weather"]) < 20 || all["backup"] != nil {
		t.Errorf("got %d categories", len(all))
	}
	if got := setting(admin, "import.drop-folder.runtime-identity"); !strings.HasPrefix(fmt.Sprint(got["value"]), "user=") {
		t.Errorf("got %v", got)
	}
	const url = "auth.oidc.callback-base-url"
	set(admin, url, "ftp://x").WantProblem(400, "INVALID_ADMIN_SETTINGS")
	set(admin, "no.such.key", "1").WantProblem(400, "INVALID_ADMIN_SETTINGS")
	admin.Put("/admin/settings/keys/"+url, M{}).WantProblem(400, "VALIDATION_FAILED")
	set(admin, url, "https://a.example.com").Want(204)
	if got := setting(admin, url); got["value"] != "https://a.example.com" || got["isDefault"] != false || got["defaultValue"] != "" || got["valueType"] != "STRING" {
		t.Errorf("got %v", got)
	}
	if got := testkit.JSON[M](admin.Delete("/admin/settings/keys/" + url).Want(200)); got["defaultValue"] != "" {
		t.Errorf("got %v", got)
	}
	if got := setting(admin, url); got["isDefault"] != true {
		t.Errorf("got %v", got)
	}
}

func TestSecretsAreNeitherShownNorLogged(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	const key = "weather.pirate.api-key"
	if got := setting(admin, key); got["value"] != "" {
		t.Errorf("got %v", got)
	}
	set(admin, key, "hunter2").Want(204)
	set(admin, "backup.health.apprise.destination", "mailto://me:hunter2@example.com").Want(204)
	set(admin, "system.logging.application-level", "warn").Want(204)
	set(admin, "geocoding.delay-ms", "700").Want(204)
	admin.Delete("/admin/settings/keys/" + key).Want(200)
	set(admin, key, "hunter2").Want(204)
	if got := setting(admin, key); got["value"] != "********" || got["valueType"] != "ENCRYPTED" {
		t.Errorf("got %v", got)
	}
	logged := testkit.Value[string](b, `SELECT string_agg(target_id || ' ' || details::text, '; ' ORDER BY id) FROM audit_log`)
	want := `weather.pirate.api-key {"redacted": true}; backup.health.apprise.destination {"redacted": true}; system.logging.application-level {}; ` +
		`geocoding.delay-ms {"newValue": "700", "oldValue": "0"}; weather.pirate.api-key {"redacted": true}; weather.pirate.api-key {"redacted": true}`
	if logged != want {
		t.Errorf("got  %s\nwant %s", logged, want)
	}
	b.Exec(`UPDATE system_settings SET encryption_key_id = 'lost' WHERE key = $1`, key)
	b.Set("geocoding.delay-ms", "1") // read again
	if got := setting(admin, key); got["value"] != "********" {
		t.Errorf("a secret that cannot be decrypted: got %v", got)
	}
}

func TestSettingsThatAreChangedTogetherMustFit(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_FALLBACK_PROVIDER": ""})
	admin := b.Admin("root")
	b.Exec(`INSERT INTO geocoding_provider_configs (id, name, display_name, type, url) VALUES (1, 'mine', 'Mine', 'photon', 'http://x')`)
	bulk := func(pairs ...string) *testkit.Response {
		changes := []M{}
		for i := 0; i < len(pairs); i += 2 {
			changes = append(changes, M{"key": pairs[i], "value": pairs[i+1]})
		}
		return admin.Post("/admin/settings/bulk", M{"settings": changes})
	}
	const primary, fallback = "geocoding.primary-provider", "geocoding.fallback-provider"
	for _, c := range []struct {
		wrong   string // or "" when it is fine
		changes []string
	}{
		{"Cannot disable the current primary geocoding provider ('nominatim')", []string{"geocoding.nominatim.enabled", "false"}},
		{"provider is not enabled or missing required credentials", []string{primary, "mapbox", "geocoding.mapbox.enabled", "true"}},
		{"Primary provider cannot be empty", []string{primary, " "}},
		{"Fallback provider cannot be the same", []string{fallback, "nominatim"}},
		{"Cannot set fallback provider to 'nobody'", []string{fallback, "nobody"}},
		{"Try 'en'", []string{"geocoding.photon.language", "en-US"}},
		{"proxy host is required", []string{"geocoding.proxy.enabled", "true"}},
		{"Invalid integer value", []string{"geocoding.photon.language", "de", "geocoding.delay-ms", "many"}},
		{"", []string{fallback, "mine", "geocoding.mapbox.access-token", "t", "geocoding.mapbox.enabled", "true", primary, "Mapbox"}},
		{"current fallback", []string{"geocoding.mine.enabled", "false"}},
		{"", []string{"geocoding.nominatim.enabled", "false", "geocoding.photon.language", ""}},
		{"without providing an API key", []string{"weather.pirate.enabled", "true"}},
		{"Primary weather provider cannot be empty", []string{"weather.primary-provider", ""}},
		{"Unknown weather provider", []string{"weather.primary-provider", "RAIN"}},
		{"Primary weather provider 'PIRATE_WEATHER' is not enabled", []string{"weather.enabled", "true", "weather.primary-provider", "pirate-weather"}},
		{"cannot be the same as primary", []string{"weather.enabled", "true", "weather.secondary-provider", "OPEN_METEO"}},
		{"", []string{"weather.enabled", "true", "weather.pirate.enabled", "true", "weather.pirate.api-key", "k", "weather.secondary-provider", "PIRATE_WEATHER"}},
	} {
		before := testkit.Value[int](b, `SELECT count(*)::int FROM audit_log`)
		answer := bulk(c.changes...)
		if c.wrong == "" {
			answer.Want(204)
			continue
		}
		if p := answer.WantProblem(400, "INVALID_ADMIN_SETTINGS"); !strings.Contains(p["detail"].(string), c.wrong) {
			t.Errorf("%v: got %v, want %q", c.changes, p["detail"], c.wrong)
		}
		if n := testkit.Value[int](b, `SELECT count(*)::int FROM audit_log`); n != before {
			t.Errorf("%v: something was changed", c.changes)
		}
	}
	bulk(primary, "nominatim", primary, "photon").WantProblem(400, "VALIDATION_FAILED")
	if got := setting(admin, "geocoding.photon.language"); got["value"] != "" {
		t.Errorf("got %v", got)
	}
}

func TestFeaturesHearOfChanges(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	heard := make(chan string, 5)
	b.Settings.OnChange("weather.", func(_ context.Context, key string) error { heard <- key; return nil })
	set(admin, "geocoding.delay-ms", "1").Want(204)
	set(admin, "weather.enabled", "true").Want(204)
	admin.Delete("/admin/settings/keys/weather.enabled").Want(200)
	set(admin, "weather.enabled", "perhaps").Want(400)
	for range 2 {
		select {
		case key := <-heard:
			if key != "weather.enabled" {
				t.Errorf("heard of %s", key)
			}
		case <-time.After(time.Second):
			t.Fatal("heard of nothing")
		}
	}
	if len(heard) != 0 {
		t.Errorf("heard of %s as well", <-heard)
	}
}

// A default from the environment is as secret as a value an administrator has entered.
func TestKeysFromTheEnvironmentAreMasked(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_GEOCODING_GEOAPIFY_API_KEY": "from-the-environment", "GEOPULSE_GEOCODING_GOOGLE_MAPS_LANGUAGE": "uk"})
	admin := b.Admin("root")
	body := string(admin.Get("/admin/settings/categories/geocoding").Want(200).Body)
	if strings.Contains(body, "from-the-environment") {
		t.Error("the key is shown")
	}
	shown := map[string]M{}
	for _, s := range testkit.JSON[[]M](admin.Get("/admin/settings/categories/geocoding").Want(200)) {
		shown[s["key"].(string)] = s
	}
	if s := shown["geocoding.geoapify.api-key"]; s["value"] != "********" {
		t.Errorf("got %v", s)
	}
	if s := shown["geocoding.googlemaps.language"]; s["value"] != "uk" {
		t.Errorf("got %v", s)
	}
	if s := shown["geocoding.chibigeo.api-key"]; s["value"] != "" || s["defaultValue"] != "" {
		t.Errorf("a key nobody has entered: %v", s)
	}
}

// One wrong value among several, and nothing is saved.
func TestAWrongLogLevelAmongOtherChanges(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	admin := b.Admin("root")
	admin.Post("/admin/settings/bulk", M{"settings": []M{{"key": "geocoding.delay-ms", "value": "5"}, {"key": "system.logging.application-level", "value": "VERBOSE"}}}).WantProblem(400, "INVALID_ADMIN_SETTINGS")
	if n := testkit.Value[int](b, `SELECT count(*)::int FROM system_settings WHERE key IN ('geocoding.delay-ms', 'system.logging.application-level')`); n != 0 {
		t.Errorf("%d settings are saved", n)
	}
}
