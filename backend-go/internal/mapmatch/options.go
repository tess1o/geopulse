package mapmatch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/javatext"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

const provider = "valhalla" // the only one so far

// options are the settings of the administrator at one moment.
type options struct{ settings.Values }

func (s *Service) options(ctx context.Context) (options, error) {
	v, err := s.settings.Get(ctx)
	return options{v}, err
}

func (o options) enabled() bool   { return o.Bool("map-matching.enabled") }
func (o options) automatic() bool { return o.Bool("map-matching.automatic.enabled") }
func (o options) backfill() bool  { return o.Bool("map-matching.backfill.enabled") }

func (o options) url() string { return strings.TrimSpace(o.String("map-matching.valhalla.base-url")) }

func (o options) provider() string {
	if p := strings.ToLower(strings.TrimSpace(o.String("map-matching.provider"))); p != "" {
		return p
	}
	return provider
}

func (o options) hasServer() bool { return o.provider() == provider && o.url() != "" }

func (o options) number(key string) int { return max(1, o.Int("map-matching."+key)) }

func (o options) quietPeriod() time.Duration {
	return time.Duration(o.number("automatic.quiet-period-minutes")) * time.Minute
}

func (o options) longest() int64 { return int64(o.number("max-trip-duration-hours")) * 3600 }

// hash stands for everything that results depend on. Those of other settings do not count any more. The Java backend makes the same.
func (o options) hash(profile string) string {
	text := fmt.Sprint("algorithm=v4|", o.provider(), "|", o.url())
	for _, key := range []string{"max-input-points", "max-trip-duration-hours", "quality.min-raw-distance-meters", "quality.min-distance-coverage-percent",
		"quality.max-discontinuity-percent", "quality.max-short-discontinuity-meters"} {
		text += fmt.Sprint("|", o.number(key))
	}
	return hash(text + "|" + profile)
}

func hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// hashOf stands for the points of a trip. It is the key to find a result again after the timeline was rebuilt, and that of the Java backend.
func hashOf(points []point, maxAccuracy *float64) string {
	optional := func(v *float64) string {
		if v == nil {
			return "null"
		}
		return javatext.Decimal(*v)
	}
	var text strings.Builder
	text.WriteString("maxAccuracy=" + optional(maxAccuracy) + "\n")
	for _, p := range points {
		text.WriteString(javatext.Instant(p.Time) + "|" + javatext.Decimal(p.Lat) + "|" + javatext.Decimal(p.Lon) + "|" + optional(p.Accuracy) + "\n")
	}
	return hash(text.String())
}

// profileOf is how Valhalla calls a movement type, or "" for one that is not on roads or paths.
func profileOf(movement string) string {
	switch strings.ToUpper(strings.TrimSpace(movement)) {
	case "WALK", "WALKING", "RUN", "RUNNING":
		return "pedestrian"
	case "BICYCLE", "CYCLING", "BIKE":
		return "bicycle"
	case "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT", "DRIVING":
		return "auto"
	}
	return ""
}
