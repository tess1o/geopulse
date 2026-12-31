package config

import (
	"cmp"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/background"
)

// reader reads variables and remembers what is wrong with them, so that all mistakes are reported at once. A variable
// that is empty counts as not set, because that is how Docker Compose passes on variables nobody has set.
type reader struct {
	env      Env
	problems []error
}

func (r *reader) problem(name, text string) {
	r.problems = append(r.problems, fmt.Errorf("%s: %s", name, text))
}

func (r *reader) text(name, fallback string) string {
	if v := r.env[name]; v != "" {
		return v
	}
	return fallback
}

func (r *reader) enabled(name string, fallback bool) bool {
	switch v := r.text(name, strconv.FormatBool(fallback)); strings.ToLower(v) {
	case "true", "yes", "on", "1", "y", "t":
		return true
	case "false", "no", "off", "0", "n", "f":
		return false
	default:
		r.problem(name, fmt.Sprintf("%q is not true or false", v))
		return fallback
	}
}

func (r *reader) number(name string, fallback int) int {
	v := r.text(name, strconv.Itoa(fallback))
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		r.problem(name, fmt.Sprintf("%q is not a number of 0 or more", v))
	}
	return n
}

func (r *reader) decimal(name string, fallback float64) float64 {
	v := r.text(name, strconv.FormatFloat(fallback, 'f', -1, 64))
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || !(n >= 0) {
		r.problem(name, fmt.Sprintf("%q is not a number of 0 or more", v))
	}
	return n
}

// duration reads a value like 90s, 30m, 12h or 7d. Upper case works too, and a number alone means seconds.
func (r *reader) duration(name string, fallback time.Duration) time.Duration {
	v := strings.ToLower(r.text(name, fallback.String()))
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if days, ok := strings.CutSuffix(v, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		r.problem(name, fmt.Sprintf("%q is not a duration like 30m, 12h or 7d", v))
	}
	return d
}

func (r *reader) durationOrZero(name string, fallback time.Duration) time.Duration {
	if v := strings.ToLower(r.text(name, fallback.String())); strings.HasPrefix(v, "0") && strings.Trim(v, "0smhd") == "" { // 0, 0s, 0m
		return 0
	}
	return r.duration(name, fallback)
}

// list reads values that are separated by commas.
func (r *reader) list(name, fallback string) []string {
	var values []string
	for value := range strings.SplitSeq(r.text(name, fallback), ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// providers reads GEOPULSE_OIDC_PROVIDER_<NAME>_<OPTION>, where the names are up to the user. Providers that are not
// enabled or not complete are left out.
func (r *reader) providers() []Provider {
	options := map[string]map[string]string{}
	for variable, value := range r.env {
		rest, ok := strings.CutPrefix(variable, "GEOPULSE_OIDC_PROVIDER_")
		name, option, complete := strings.Cut(strings.ToLower(rest), "_")
		if !ok || !complete || name == "" || strings.TrimSpace(value) == "" {
			continue
		}
		if options[name] == nil {
			options[name] = map[string]string{}
		}
		options[name][option] = value
	}
	var providers []Provider
	for _, name := range slices.Sorted(maps.Keys(options)) {
		o := options[name]
		p := Provider{name, cmp.Or(o["name"], name), o["client_id"], o["client_secret"], o["discovery_url"], cmp.Or(o["scopes"], "openid profile email"), o["icon"]}
		switch {
		case !strings.EqualFold(o["enabled"], "true"):
		case p.ClientID == "" || p.ClientSecret == "" || p.DiscoveryURL == "":
			slog.Warn("OIDC provider in the environment is not complete", "provider", name)
		default:
			providers = append(providers, p)
		}
	}
	return providers
}

// schedule reads a cron expression. It is nil when it is switched off.
func (r *reader) schedule(name, fallback string) *background.Schedule {
	s, err := background.ParseSchedule(r.text(name, fallback))
	if err != nil {
		r.problem(name, err.Error())
	}
	return s
}
