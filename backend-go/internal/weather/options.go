package weather

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

const (
	openMeteo     = "OPEN_METEO"
	pirateWeather = "PIRATE_WEATHER"
)

// options are the settings of the administrator at one moment.
type options struct{ settings.Values }

func (o options) enabled() bool  { return o.Bool("weather.enabled") }
func (o options) ongoing() bool  { return o.enabled() && o.Bool("weather.ongoing.enabled") }
func (o options) backfill() bool { return o.enabled() && o.Bool("weather.backfill.enabled") }

func (o options) interval() time.Duration {
	return time.Duration(max(30, o.Int("weather.ongoing.interval-minutes"))) * time.Minute
}

func (o options) dailyLimit() int { return max(0, o.Int("weather.quota.daily-request-limit")) }
func (o options) reserve() int    { return max(0, o.Int("weather.quota.ongoing-reserve")) }

// limitFor is how many requests there may be on one day before another one is made. Part of them is kept for the current weather.
func (o options) limitFor(ongoing bool) int {
	if ongoing {
		return o.dailyLimit()
	}
	return max(0, o.dailyLimit()-o.reserve())
}

// buckets is how many squares there are in a degree. Places in the same one have the same weather.
func (o options) buckets() float64 {
	return math.Pow10(min(5, max(0, o.Int("weather.coordinate-precision"))))
}

func (o options) duration(key string, unit time.Duration) time.Duration {
	return time.Duration(max(1, o.Int(key))) * unit
}

// primary is the provider that is asked first.
func (o options) primary() string {
	if name(o.String("weather.primary-provider")) == pirateWeather {
		return pirateWeather
	}
	return openMeteo
}

func name(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "-", "_"))
}

// providers returns those that can be used, in the order they are asked. First comes the one a target was made for.
func (o options) providers(first string) (all []*provider, err error) {
	for _, key := range []string{first, o.primary(), name(o.String("weather.secondary-provider"))} {
		p, err := o.provider(key)
		if err != nil {
			return nil, err
		}
		known := p == nil || !p.usable()
		for _, other := range all {
			known = known || other.key == key
		}
		if !known {
			all = append(all, p)
		}
	}
	return all, nil
}

// provider returns nil when there is none with this name.
func (o options) provider(key string) (*provider, error) {
	address := func(key string) string { return strings.TrimRight(strings.TrimSpace(o.String(key)), "/") }
	switch key {
	case openMeteo:
		secret, err := o.Secret("weather.open-meteo.api-key")
		return &provider{service: meteo{}, key: key, name: "Open-Meteo", enabled: o.Bool("weather.open-meteo.enabled"), forecast: address("weather.open-meteo.forecast-url"),
			archive: address("weather.open-meteo.archive-url"), secret: strings.TrimSpace(secret),
			connect: o.duration("weather.open-meteo.connect-timeout-seconds", time.Second), read: o.duration("weather.open-meteo.read-timeout-seconds", time.Second)}, err
	case pirateWeather:
		secret, err := o.Secret("weather.pirate.api-key")
		return &provider{service: pirate{}, key: key, name: "Pirate Weather", enabled: o.Bool("weather.pirate.enabled"), forecast: address("weather.pirate.base-url"),
			archive: address("weather.pirate.time-machine-url"), secret: strings.TrimSpace(secret), needsSecret: true,
			connect: o.duration("weather.pirate.connect-timeout-seconds", time.Second), read: o.duration("weather.pirate.read-timeout-seconds", time.Second)}, err
	}
	return nil, nil
}

func attribution(provider string) string {
	if provider == pirateWeather {
		return "https://pirateweather.net/"
	}
	return "https://open-meteo.com/"
}

// CheckSettings tells an administrator why settings do not fit together.
func CheckSettings(_ context.Context, _ pg.DB, v settings.Values, changes []settings.Change) error {
	o := options{v}
	pirate, err := o.provider(pirateWeather)
	if err != nil {
		return err
	}
	for _, c := range changes {
		switch key := name(c.Value); {
		case c.Key == "weather.pirate.enabled" && strings.EqualFold(c.Value, "true") && pirate.secret == "":
			return settings.InvalidError("Cannot enable Pirate Weather without providing an API key")
		case c.Key == "weather.primary-provider" && key == "":
			return settings.InvalidError("Primary weather provider cannot be empty")
		case (c.Key == "weather.primary-provider" || c.Key == "weather.secondary-provider") && key != "" && key != openMeteo && key != pirateWeather:
			return settings.InvalidError("Unknown weather provider: " + c.Value)
		}
	}
	if !o.enabled() {
		return nil
	}
	usable := func(key string) (bool, error) {
		p, err := o.provider(key)
		return p != nil && p.usable(), err
	}
	first, second := name(o.String("weather.primary-provider")), name(o.String("weather.secondary-provider"))
	if first == "" {
		first = openMeteo
	}
	if ok, err := usable(first); err != nil {
		return err
	} else if !ok {
		return settings.InvalidError("Primary weather provider '" + first + "' is not enabled or configured")
	}
	if second == "" {
		return nil
	}
	if second == first {
		return settings.InvalidError("Secondary weather provider cannot be the same as primary provider")
	}
	if ok, err := usable(second); err != nil {
		return err
	} else if !ok {
		return settings.InvalidError("Secondary weather provider '" + second + "' is not enabled or configured")
	}
	return nil
}
