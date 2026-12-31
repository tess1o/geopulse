package config

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

func TestDefaults(t *testing.T) {
	c, err := Load(Env{"GEOPULSE_POSTGRES_URL": "jdbc:postgresql://db:5432/geopulse?ApplicationName=x", "PORT": ""})
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8080" || !c.Migrate || c.Sessions.Idle != 7*24*time.Hour || c.TimelineInterval != 5*time.Minute || c.Database.ConnConfig.Host != "db" {
		t.Errorf("got %+v", c)
	}
}

func TestDatabasePoolSettings(t *testing.T) {
	c, err := Load(Env{
		"GEOPULSE_POSTGRES_URL":                         "jdbc:postgresql://db:5432/geopulse",
		"GEOPULSE_DB_POOL_ACQUISITION_TIMEOUT":          "250ms",
		"GEOPULSE_DB_POOL_IDLE_REMOVAL_INTERVAL":        "2s",
		"GEOPULSE_DB_POOL_MAX_LIFETIME":                 "45m",
		"GEOPULSE_DATABASE_TRANSACTION_TIMEOUT_MINUTES": "12",
	})
	if err != nil {
		t.Fatal(err)
	}
	db := c.Database
	if db.MinConns != 1 || db.MaxConns != 5 || db.MaxConnIdleTime != 2*time.Second || db.MaxConnLifetime != 45*time.Minute {
		t.Errorf("unexpected pool configuration: %+v", db)
	}
	if db.ConnConfig.Tracer != pg.AcquisitionTimeout(250*time.Millisecond) || db.ConnConfig.RuntimeParams["transaction_timeout"] != "12min" {
		t.Errorf("unexpected database timeout configuration: %+v", db.ConnConfig)
	}
}

func TestTheDomainOfCookiesMayBeWrittenInSeveralWays(t *testing.T) {
	for text, want := range map[string]string{"": "", "   ": "", `""`: "", "  .example.com  ": ".example.com"} {
		c, err := Load(Env{"GEOPULSE_POSTGRES_URL": "jdbc:postgresql://db:5432/geopulse", "GEOPULSE_COOKIE_DOMAIN": text})
		if err != nil || c.Cookies.Domain != want {
			t.Errorf("%q: got %q, %v", text, c.Cookies.Domain, err)
		}
	}
}

func TestAllMistakesAreReportedAtOnce(t *testing.T) {
	_, err := Load(Env{"GEOPULSE_AUTH_SESSION_IDLE_TIMEOUT": "soon", "GEOPULSE_TIMELINE_VIEW_ITEM_LIMIT": "many", "GEOPULSE_AUTH_SECURE_COOKIES": "maybe",
		"GEOPULSE_AUTH_MOBILE_DEEPLINK_CLEANUP_CRON": "0 3 * * *"})
	for _, name := range []string{"GEOPULSE_POSTGRES_URL", "GEOPULSE_AUTH_SESSION_IDLE_TIMEOUT", "GEOPULSE_TIMELINE_VIEW_ITEM_LIMIT", "GEOPULSE_AUTH_SECURE_COOKIES", "GEOPULSE_AUTH_MOBILE_DEEPLINK_CLEANUP_CRON"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s is missing in %v", name, err)
		}
	}
}

func TestDurations(t *testing.T) {
	for text, want := range map[string]time.Duration{"90": 90 * time.Second, "30m": 30 * time.Minute, "1M": time.Minute, "7d": 168 * time.Hour, "2H": 2 * time.Hour} {
		r := reader{env: Env{"X": text}}
		if got := r.duration("X", time.Second); got != want || r.problems != nil {
			t.Errorf("%s: got %v, %v", text, got, r.problems)
		}
	}
}

func TestOIDCProviders(t *testing.T) {
	r := reader{env: Env{
		"GEOPULSE_OIDC_PROVIDER_MYIDP_ENABLED": "TRUE", "GEOPULSE_OIDC_PROVIDER_MYIDP_NAME": "My IdP", "GEOPULSE_OIDC_PROVIDER_MYIDP_CLIENT_ID": "id",
		"GEOPULSE_OIDC_PROVIDER_MYIDP_CLIENT_SECRET": "a=b", "GEOPULSE_OIDC_PROVIDER_MYIDP_DISCOVERY_URL": "https://idp",
		"GEOPULSE_OIDC_PROVIDER_GOOGLE_ENABLED": "true", "GEOPULSE_OIDC_PROVIDER_GOOGLE_CLIENT_ID": "no secret",
		"GEOPULSE_OIDC_PROVIDER_OFF_ENABLED": "false", "GEOPULSE_OIDC_PROVIDER_OFF_CLIENT_ID": "id", "GEOPULSE_OIDC_PROVIDER_OFF_CLIENT_SECRET": "s",
		"GEOPULSE_OIDC_PROVIDER_OFF_DISCOVERY_URL": "https://off", "GEOPULSE_OIDC_PROVIDER_MYIDP_ICON": " ",
	}}
	want := []Provider{{"myidp", "My IdP", "id", "a=b", "https://idp", "openid profile email", ""}}
	if got := r.providers(); !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}

// Whoever replaces the image of the Java backend with this one must not have to know a new variable.
func TestRegularJobsRunUnlessTheyAreSwitchedOff(t *testing.T) {
	database := Env{"GEOPULSE_POSTGRES_URL": "jdbc:postgresql://localhost:5432/geopulse", "GEOPULSE_POSTGRES_USERNAME": "x", "GEOPULSE_POSTGRES_PASSWORD": "x"}
	for value, want := range map[string]bool{"": true, "true": true, "false": false} {
		env := maps.Clone(database)
		if value != "" {
			env["GEOPULSE_SCHEDULER_ENABLED"] = value
		}
		cfg, err := Load(env)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Scheduler != want {
			t.Errorf("%q: got %v", value, cfg.Scheduler)
		}
	}
}
