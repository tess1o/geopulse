package settings

import (
	"crypto/x509"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// InvalidError tells an administrator why a value is not allowed.
type InvalidError string

func (e InvalidError) Error() string { return string(e) }

const maxInt = 1<<31 - 1

// ranges are the numbers that are allowed. The first pattern that matches the key decides; others may have any number.
var ranges = []struct {
	keys        string
	least, most int64
}{
	{"weather.quota.*", 0, maxInt},
	{"weather.coordinate-precision", 0, 5},
	{"weather.ongoing.interval-minutes", 30, maxInt},
	{"weather.*", 1, maxInt},
	{"map-matching.quality.min-distance-coverage-percent", 1, 100},
	{"map-matching.quality.max-discontinuity-percent", 1, 100},
	{"map-matching.*", 1, maxInt},
	{"system.notifications.*.retention-days", 1, maxInt},
	{"system.version-check.*", 1, maxInt},
	{"system.water-dataset.*", 1, maxInt},
	{"auth.oidc.jwks-cache.ttl-hours", 1, maxInt},
	{"geocoding.reconcile.*", 1, maxInt},
	{"geocoding.cache.max-bbox-area-km2", 1, maxInt},
	{"import.geonames.*", 1, maxInt},
	{"import.transaction-timeout-minutes", 1, maxInt},
	{"import.upload-cleanup-minutes", 1, maxInt},
}

// texts say what is wrong with a text, or "". Others may be anything.
var texts = []struct {
	keys  string
	wrong func(value string) string
}{
	{"weather.*-url", optionalURL},
	{"panoramax.endpoint", optionalURL},
	{"map-matching.valhalla.base-url", optionalURL},
	{"auth.oidc.*-url", optionalURL},
	{"import.geonames.*.url", requiredURL},
	{"system.version-check.*-url", requiredURL},
	{"system.water-dataset.url", requiredURL},
	{applicationLogLevel, oneOf("must be ERROR, WARN, INFO, or DEBUG; use reset to inherit", "ERROR", "WARN", "INFO", "DEBUG")},
	{distanceUnit, oneOf("must be KILOMETERS or MILES", "KILOMETERS", "MILES")},
	{temperatureUnit, oneOf("must be CELSIUS or FAHRENHEIT", "CELSIUS", "FAHRENHEIT")},
	{"weather.*ary-provider", oneOf("must be OPEN_METEO, PIRATE_WEATHER, or empty", "", "OPEN_METEO", "PIRATE_WEATHER", "OPEN-METEO", "PIRATE-WEATHER")},
	{"map-matching.provider", oneOf("must be valhalla", "VALHALLA")},
	{"system.water-dataset.sha256", checksum},
	{"auth.oidc.tls.ca-cert-path", certificates},
}

const (
	applicationLogLevel = "system.logging.application-level"
	distanceUnit        = "system.user.default-distance-unit"
	temperatureUnit     = "system.user.default-temperature-unit"
)

// check returns the value as it is to be stored.
func (d *Definition) check(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	switch d.Type {
	case Boolean:
		if !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
			return "", InvalidError("Invalid boolean value: " + value)
		}
	case Integer:
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil {
			return "", InvalidError("Invalid integer value: " + value)
		}
		for _, r := range ranges {
			if matches(r.keys, d.Key) {
				if n < r.least || n > r.most {
					return "", d.invalid(fmt.Sprintf("must be between %d and %d", r.least, r.most))
				}
				break
			}
		}
	case Text:
		switch d.Key {
		case applicationLogLevel, distanceUnit, temperatureUnit:
			value = strings.ToUpper(trimmed)
		}
		for _, r := range texts {
			if matches(r.keys, d.Key) {
				if wrong := r.wrong(trimmed); wrong != "" {
					return "", d.invalid(wrong)
				}
			}
		}
	}
	return value, nil
}

func (d *Definition) invalid(wrong string) error {
	return InvalidError("Setting " + d.Key + " " + wrong)
}

func matches(pattern, key string) bool {
	ok, err := path.Match(pattern, key)
	return ok && err == nil
}

func oneOf(wrong string, allowed ...string) func(string) string {
	return func(value string) string {
		if slices.Contains(allowed, strings.ToUpper(value)) {
			return ""
		}
		return wrong
	}
}

func requiredURL(value string) string {
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return ""
	}
	return "must start with http:// or https://"
}

func optionalURL(value string) string {
	if value == "" {
		return ""
	}
	return requiredURL(value)
}

var sha256 = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

func checksum(value string) string {
	if value == "" || sha256.MatchString(value) {
		return ""
	}
	return "must be a SHA-256 hex digest"
}

func certificates(file string) string {
	if file == "" {
		return ""
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return "must be a file the server can read"
	}
	if !x509.NewCertPool().AppendCertsFromPEM(text) {
		return "must be a PEM file with certificates"
	}
	return ""
}
