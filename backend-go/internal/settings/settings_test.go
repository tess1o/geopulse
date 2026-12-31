package settings_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

const number = "geocoding.delay-ms" // 1000 by default

type fixture struct {
	*settings.Store
	t *testing.T
	b *testkit.Backend
}

func start(t *testing.T, keep time.Duration) fixture {
	t.Parallel()
	b := testkit.Start(t)
	key := t.TempDir() + "/key"
	if err := os.WriteFile(key, []byte("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{SettingsCache: keep}
	return fixture{settings.NewStore(b.DB, cfg, secret.NewCipher("file:"+key)), t, b}
}

func (f fixture) values() settings.Values {
	f.t.Helper()
	v, err := f.Get(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f fixture) want(n int, isDefault bool) {
	f.t.Helper()
	if v := f.values(); v.Int(number) != n || v.IsDefault(number) != isDefault {
		f.t.Errorf("got %d, default %v; want %d, %v", v.Int(number), v.IsDefault(number), n, isDefault)
	}
}

func (f fixture) set(key, value string) {
	f.t.Helper()
	if err := f.Set(f.t.Context(), key, value, nil); err != nil {
		f.t.Fatal(err)
	}
}

func TestChangesAreSeenAtOnceAndRowsAfterAWhile(t *testing.T) {
	f := start(t, time.Hour)
	f.want(1000, true)
	f.set(number, "5000")
	f.want(5000, false)
	f.set(number, "7000")
	f.want(7000, false)
	f.b.Exec(`UPDATE system_settings SET value = '6000'`)
	f.want(7000, false)
	if err := f.Reset(t.Context(), number); err != nil {
		t.Fatal(err)
	}
	f.want(1000, true)
}

func TestWithoutCacheRowsAreSeenAtOnce(t *testing.T) {
	f := start(t, 0)
	f.set(number, "5000")
	f.want(5000, false)
	f.b.Exec(`UPDATE system_settings SET value = '6000'`)
	f.want(6000, false)
	f.b.Exec(`UPDATE system_settings SET value = 'many'`)
	f.want(1000, false)
}

func TestSecretsAreEncryptedAndOneThatCannotBeReadDoesNotMatterToOthers(t *testing.T) {
	const key = "geocoding.mapbox.access-token"
	f := start(t, 0)
	if text, err := f.values().Secret(key); text != "" || err != nil {
		t.Errorf("got %q, %v", text, err)
	}
	f.set(key, "token")
	if text, err := f.values().Secret(key); text != "token" || err != nil {
		t.Errorf("got %q, %v", text, err)
	}
	if stored := testkit.Value[string](f.b, `SELECT value FROM system_settings`); strings.Contains(stored, "token") {
		t.Errorf("stored as %s", stored)
	}
	f.b.Exec(`UPDATE system_settings SET value = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'`)
	if _, err := f.values().Secret(key); err == nil {
		t.Error("no error")
	}
	f.want(1000, true)
}

func TestValuesThatAreNotAllowed(t *testing.T) {
	f := start(t, time.Hour)
	for key, values := range map[string][]string{
		"no.such.setting":                                     {"x"},
		"auth.login.enabled":                                  {"yes", ""},
		number:                                                {"many", "1.5", ""},
		"weather.ongoing.interval-minutes":                    {"29"},
		"weather.coordinate-precision":                        {"-1", "6"},
		"weather.quota.daily-request-limit":                   {"-1"},
		"weather.primary-provider":                            {"rain"},
		"map-matching.quality.max-discontinuity-percent":      {"0", "101"},
		"map-matching.provider":                               {"osrm"},
		"system.logging.application-level":                    {"inherit"},
		"system.version-check.release-url":                    {"", "ftp://x"},
		"system.water-dataset.sha256":                         {"abc"},
		"system.notifications.geofence-events.retention-days": {"0"},
		"auth.oidc.tls.ca-cert-path":                          {"/no/such/file", os.Args[0]},
	} {
		for _, value := range values {
			if err := f.Set(t.Context(), key, value, nil); !errors.As(err, new(settings.InvalidError)) {
				t.Errorf("%s = %q: got %v", key, value, err)
			}
		}
	}
	for key, values := range map[string][]string{
		"auth.login.enabled": {"TRUE"}, "weather.quota.daily-request-limit": {"0"}, "weather.primary-provider": {"", "open-meteo"},
		"system.user.default-distance-unit": {" miles "}, "auth.oidc.tls.ca-cert-path": {""}, "panoramax.endpoint": {"", "https://x"},
	} {
		for _, value := range values {
			f.set(key, value)
		}
	}
	if got := f.values().String("system.user.default-distance-unit"); got != "MILES" {
		t.Errorf("got %q", got)
	}
}

func TestDefaultsFromTheEnvironment(t *testing.T) {
	for _, c := range []struct{ expression, value, want string }{
		{"${X:photon}", "", "photon"}, {"${X:photon}", "nominatim", "nominatim"}, {"${X:}", "", ""}, {`${X:"photon"}`, "", "photon"},
		{"${X:a}", `""`, ""}, {"${X:https://x:1/y}", "", "https://x:1/y"}, {"plain", "", "plain"},
	} {
		if got := settings.Default(c.expression, config.Env{"X": c.value}); got != c.want {
			t.Errorf("%s with %q: got %q, want %q", c.expression, c.value, got, c.want)
		}
	}
}

func TestUnitsInTheEnvironmentMustExist(t *testing.T) {
	for value, want := range map[string]string{"": "KILOMETERS", "MILES": "MILES", "yards": "KILOMETERS"} {
		s := settings.NewStore(nil, &config.Config{Env: config.Env{"GEOPULSE_USER_DEFAULT_DISTANCE_UNIT": value}}, nil)
		i := slices.IndexFunc(s.Definitions(), func(d *settings.Definition) bool { return d.Key == "system.user.default-distance-unit" })
		if got := s.Definitions()[i].Default; got != want {
			t.Errorf("%q: got %s", value, got)
		}
	}
}

func TestEverySettingHasATypeAndADescription(t *testing.T) {
	s := settings.NewStore(nil, &config.Config{}, nil)
	if len(s.Definitions()) != 187 {
		t.Errorf("%d settings", len(s.Definitions()))
	}
	for _, d := range s.Definitions() {
		if d.Description == "" || d.Type != settings.Text && d.Type != settings.Integer && d.Type != settings.Boolean && d.Type != settings.Secret {
			t.Errorf("%+v", d)
		}
	}
}

func TestADefaultCanBeThatOfAnotherVariable(t *testing.T) {
	const expression = "${GEOPULSE_A:${GEOPULSE_B:1000}}"
	for want, env := range map[string]config.Env{"1": {"GEOPULSE_A": "1", "GEOPULSE_B": "2"}, "2": {"GEOPULSE_B": "2"}, "1000": nil} {
		if got := settings.Default(expression, env); got != want {
			t.Errorf("%v: got %q, want %q", env, got, want)
		}
	}
}
