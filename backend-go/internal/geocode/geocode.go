// Package geocode finds the addresses of coordinates with the providers an administrator has chosen, keeps them, and lets
// users correct them.
//
// An address in the database is shared by all users. A user who changes one gets a copy of their own, which is then used
// instead of the shared one, also for new stays at that place.
package geocode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/reconcile"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Geocoder asks the providers.
type Geocoder struct {
	db        *pg.Pool
	settings  *settings.Store
	cipher    *secret.Cipher
	health    *health.Store
	cfg       config.Geocoding
	client    *client
	limits    map[string]*limit // of the built-in providers
	timeline  Timeline
	favorites Favorites
	jobs      *reconcile.Jobs
	previews  sync.Map
}

// limit keeps requests to one provider within bounds.
type limit struct {
	slots   chan struct{} // as many as requests may run at once
	circuit circuit
}

func New(db *pg.Pool, settings *settings.Store, cipher *secret.Cipher, health *health.Store, cfg config.Geocoding, version string) *Geocoder {
	g := &Geocoder{db: db, settings: settings, cipher: cipher, health: health, cfg: cfg, client: newClient(version), limits: map[string]*limit{}}
	for _, b := range builtIn {
		g.limits[b.key] = &limit{slots: make(chan struct{}, b.atOnce), circuit: circuit{cfg: cfg}}
	}
	return g
}

func (g *Geocoder) Manage(timeline Timeline, favorites Favorites, background *background.Group) {
	g.timeline, g.favorites, g.jobs = timeline, favorites, reconcile.NewJobs(background)
}

// failure is a reason users may see. What exactly went wrong with the server is only for the log.
type failure struct {
	message string
	cause   error

	settings     bool // an administrator can repair it
	publicServer bool // that must not be used to search
}

func (f failure) Error() string { return f.message }
func (f failure) Unwrap() error { return f.cause }

// Unusable tells whether a search failed because of the settings: asking again does not help, but an administrator can.
func Unusable(err error) (unusable, onPublicServer bool) {
	f, ok := errors.AsType[failure](err)
	return ok && f.settings, ok && f.publicServer
}

// Paused tells whether a provider was not asked, because it has failed too often.
func Paused(err error) bool { return errors.Is(err, errCircuitOpen) }

// Primary is the provider that is asked first.
func (g *Geocoder) Primary(ctx context.Context) (string, error) {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return "", err
	}
	return v.String(primaryKey), nil
}

var errCircuitOpen = errors.New("the provider failed too often and is not asked for a while")

// Check fails when no provider can be used, so that the server does not start with settings that cannot work.
func (g *Geocoder) Check(ctx context.Context) error {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return err
	}
	if _, err := g.provider(ctx, v, v.String(primaryKey)); err != nil {
		return fmt.Errorf("primary geocoding provider %q cannot be used: %w", v.String(primaryKey), err)
	}
	if name := v.String(fallbackKey); name != "" {
		if _, err := g.provider(ctx, v, name); err != nil {
			slog.Warn("the fallback geocoding provider cannot be used", "provider", name, "error", err)
		}
	}
	if p, err := readProxy(v); err != nil {
		slog.Error("the geocoding proxy is on but its settings are wrong; there will be no addresses until that is repaired", "error", err)
	} else if p.url != nil {
		slog.Info("geocoding goes through a proxy", "proxy", p.url.Redacted(), "except", p.bypass)
	}
	return nil
}

const (
	primaryKey  = "geocoding.primary-provider"
	fallbackKey = "geocoding.fallback-provider"
)

// anyone asks the primary provider, and the fallback one when that fails.
func anyone[T any](ctx context.Context, g *Geocoder, ask func(provider string) (T, error)) (result T, err error) {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return result, err
	}
	primary, fallback := v.String(primaryKey), v.String(fallbackKey)
	result, err = ask(primary)
	if err != nil && ctx.Err() == nil && fallback != "" && !strings.EqualFold(fallback, primary) {
		slog.Warn("geocoding failed, asking the fallback provider", "provider", primary, "error", err, "cause", errors.Unwrap(err))
		result, err = ask(fallback)
	}
	return result, err
}

// find returns the address of a coordinate from one provider.
func (g *Geocoder) find(ctx context.Context, provider string, lat, lon float64) (*Address, error) {
	candidates, err := g.reverse(ctx, provider, Position{lat, lon}, false)
	if err != nil {
		return nil, err
	}
	return &candidates[0].Address, nil
}

func (g *Geocoder) Lookup(ctx context.Context, _ uuid.UUID, lat, lon float64) (string, int64, error) {
	a, id, err := g.lookup(ctx, lat, lon)
	if a == nil {
		return "", 0, err
	}
	return a.Name, id, err
}

func (g *Geocoder) lookup(ctx context.Context, lat, lon float64) (*Address, int64, error) {
	if !valid(lat, lon) {
		return nil, 0, failure{message: "Invalid coordinates"}
	}
	a, err := anyone(ctx, g, func(provider string) (*Address, error) { return g.find(ctx, provider, lat, lon) })
	if err != nil {
		return nil, 0, err
	}
	return g.keep(ctx, a, lat, lon)
}

// keep stores an address for everybody.
func (g *Geocoder) keep(ctx context.Context, a *Address, lat, lon float64) (*Address, int64, error) {
	area, err := g.MaxBoxArea(ctx)
	if err != nil {
		return nil, 0, err
	}
	id, err := store{g.db}.save(ctx, a, geo.Round(lat), geo.Round(lon), area)
	if err != nil && ctx.Err() == nil {
		slog.Warn("address could not be cached", "error", err)
	}
	return a, id, ctx.Err()
}

func (g *Geocoder) City(ctx context.Context, userID uuid.UUID, lat, lon float64) (string, string, error) {
	a, _, err := g.lookup(ctx, lat, lon)
	if err != nil {
		return "", "", err
	}
	return g.region(ctx, userID, a)
}

// CityFrom is City with the answer of one provider, without another one when it fails.
func (g *Geocoder) CityFrom(ctx context.Context, userID uuid.UUID, provider string, lat, lon float64) (string, string, error) {
	a, err := g.find(ctx, provider, lat, lon)
	if err == nil {
		a, _, err = g.keep(ctx, a, lat, lon)
	}
	if err != nil {
		return "", "", err
	}
	return g.region(ctx, userID, a)
}

// HasProvider tells whether a provider can be asked.
func (g *Geocoder) HasProvider(ctx context.Context, name string) (bool, error) {
	list, err := g.providers(ctx)
	return slices.ContainsFunc(list, func(p providerInfo) bool { return strings.EqualFold(p.Name, name) }), err
}

// region is what the rules of the user make of the city and the country of an address.
func (g *Geocoder) region(ctx context.Context, userID uuid.UUID, a *Address) (string, string, error) {
	city, country := "", ""
	if a.City != nil {
		city = strings.TrimSpace(*a.City)
	}
	if a.Country != nil {
		country = strings.TrimSpace(*a.Country)
	}
	return store{g.db}.normalize(ctx, userID, city, country)
}

func (g *Geocoder) Pause(ctx context.Context) time.Duration {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return time.Second
	}
	provider := strings.ToLower(strings.TrimSpace(v.String(primaryKey)))
	delay := v.Int("geocoding.delay-ms")
	switch provider {
	case "geoapify", "chibigeo":
		delay = v.Int("geocoding." + provider + ".delay-ms")
	default:
		if builtInIndex(provider) < 0 {
			if custom, err := (store{g.db}).customByName(ctx, provider); err == nil && custom != nil && custom.DelayMS != nil {
				delay = *custom.DelayMS
			}
		}
	}
	return time.Duration(max(0, delay)) * time.Millisecond
}

func (g *Geocoder) MaxBoxArea(ctx context.Context) (float64, error) {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return 0, err
	}
	return float64(max(0, v.Int("geocoding.cache.max-bbox-area-km2"))), nil
}
