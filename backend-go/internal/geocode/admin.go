package geocode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Definition is a provider an administrator has added.
type Definition struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Type        string            `json:"type"`
	URL         string            `json:"url"`
	Enabled     bool              `json:"enabled"`
	Language    *string           `json:"language"`
	Headers     map[string]string `json:"headers"` // nil to keep those there are
	DelayMS     *int              `json:"delayMs"`
}

func errProvider(detail string) error {
	return problem.BadRequest("INVALID_CUSTOM_GEOCODING_PROVIDER", detail)
}

func errNoProvider() error {
	return problem.NotFound("NOT_FOUND", "Custom geocoding provider not found")
}

// clean returns the definition as it is stored, or why it cannot be.
func (d Definition) clean() (Definition, error) {
	d.Name, d.DisplayName, d.Type = strings.ToLower(strings.TrimSpace(d.Name)), strings.TrimSpace(d.DisplayName), strings.ToLower(strings.TrimSpace(d.Type))
	d.URL = strings.TrimRight(strings.TrimSpace(d.URL), "/")
	u, err := url.Parse(d.URL)
	switch {
	case d.Name == "" || d.DisplayName == "" || d.URL == "" || !providerType.MatchString(d.Type): // requests are checked before
		return d, errProvider("Custom geocoding provider needs a name, a display name, a type and a URL")
	case builtInIndex(d.Name) >= 0:
		return d, errProvider("Custom provider name cannot match a built-in provider: " + d.Name)
	case err != nil:
		return d, errProvider("Provider URL is invalid")
	case u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https":
		return d, errProvider("Provider URL must be an http(s) URL")
	case d.DelayMS != nil && *d.DelayMS < 0:
		return d, errProvider("Delay must be zero or greater")
	}
	if d.Language != nil {
		if d.Language = new(strings.TrimSpace(*d.Language)); *d.Language == "" {
			d.Language = nil
		}
	}
	if d.Headers != nil {
		headers := map[string]string{}
		for name, value := range d.Headers {
			if name, value = strings.TrimSpace(name), strings.TrimSpace(value); name != "" && value != "" {
				headers[name] = value
			}
		}
		d.Headers = headers
	}
	return d, nil
}

// custom returns what is stored for a definition. Headers often have a password in them, so they are encrypted.
func (g *Geocoder) custom(d Definition) (*Custom, error) {
	c := &Custom{Name: d.Name, DisplayName: d.DisplayName, Type: d.Type, URL: d.URL, Enabled: d.Enabled, Language: d.Language, DelayMS: d.DelayMS}
	if len(d.Headers) == 0 {
		return c, nil
	}
	text, err := json.Marshal(d.Headers)
	if err != nil {
		return nil, err
	}
	sealed, err := g.cipher.Encrypt(string(text))
	c.HeadersJSON, c.HeadersKeyID = &sealed, new(secret.KeyID)
	return c, err
}

func (g *Geocoder) customProviders(ctx context.Context) ([]*Custom, error) {
	return store{g.db}.customByDisplayName(ctx)
}

func (g *Geocoder) addProvider(ctx context.Context, d Definition) (*Custom, error) {
	d, err := d.clean()
	if err != nil {
		return nil, err
	}
	c, err := g.custom(d)
	if err != nil {
		return nil, err
	}
	added, err := store{g.db}.insertCustom(ctx, c)
	if err == nil && added == nil {
		err = errProvider("Custom geocoding provider already exists: " + d.Name)
	}
	return added, err
}

// changeProvider may give the provider another name.
func (g *Geocoder) changeProvider(ctx context.Context, name string, d Definition) (*Custom, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	st := store{g.db}
	before, err := st.customByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, errNoProvider()
	}
	if d, err = d.clean(); err != nil {
		return nil, err
	}
	action := ""
	if !d.Enabled {
		action = "disable"
	} else if d.Name != name {
		action = "rename"
	}
	if action != "" {
		if err := g.requireUnused(ctx, name, action); err != nil {
			return nil, err
		}
	}
	c, err := g.custom(d)
	if err != nil {
		return nil, err
	}
	if d.Headers == nil {
		c.HeadersJSON, c.HeadersKeyID = before.HeadersJSON, before.HeadersKeyID
	}
	changed, err := st.updateCustom(ctx, name, c)
	if err == nil && changed == nil {
		err = errProvider("Custom geocoding provider already exists: " + d.Name)
	}
	return changed, err
}

func (g *Geocoder) deleteProvider(ctx context.Context, name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if c, err := (store{g.db}).customByName(ctx, name); err != nil {
		return err
	} else if c == nil {
		return errNoProvider()
	}
	if err := g.requireUnused(ctx, name, "delete"); err != nil {
		return err
	}
	return store{g.db}.deleteCustom(ctx, name)
}

// requireUnused fails when addresses are looked up with this provider.
func (g *Geocoder) requireUnused(ctx context.Context, name, action string) error {
	v, err := g.settings.Get(ctx)
	if err != nil {
		return err
	}
	for _, role := range []string{"primary", "fallback"} {
		if strings.EqualFold(name, v.String("geocoding."+role+"-provider")) {
			return errProvider(fmt.Sprintf("Cannot %s custom provider '%s' while it is the %s provider", action, name, role))
		}
	}
	return nil
}

// Definitions returns the providers of the administrators with their headers, for a backup.
func (g *Geocoder) Definitions(ctx context.Context) ([]Definition, error) {
	all, err := g.customProviders(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]Definition, len(all))
	for i, c := range all {
		headers, err := g.headersOf(c)
		if err != nil {
			return nil, err
		}
		if headers == nil {
			headers = map[string]string{}
		}
		list[i] = Definition{c.Name, c.DisplayName, c.Type, c.URL, c.Enabled, c.Language, headers, c.DelayMS}
	}
	return list, nil
}

// ReplaceProviders makes the providers the same as in a backup. It returns how many are gone.
func (g *Geocoder) ReplaceProviders(ctx context.Context, tx pg.DB, list []Definition) (removed int64, err error) {
	names := make([]string, len(list))
	for i, d := range list {
		if d, err = d.clean(); err != nil {
			return 0, err
		}
		if slices.Contains(names[:i], d.Name) {
			return 0, errProvider("Duplicate custom geocoding provider in backup: " + d.Name)
		}
		names[i] = d.Name
		c, err := g.custom(d)
		if err != nil {
			return 0, err
		}
		if changed, err := (store{tx}).updateCustom(ctx, d.Name, c); err != nil {
			return 0, err
		} else if changed != nil {
			continue
		}
		if _, err := (store{tx}).insertCustom(ctx, c); err != nil {
			return 0, err
		}
	}
	return store{tx}.deleteCustomExcept(ctx, names)
}

// CheckSettings tells an administrator why settings do not fit together: every provider that is used must be on and complete.
func (g *Geocoder) CheckSettings(ctx context.Context, tx pg.DB, v settings.Values, changes []settings.Change) error {
	invalid := func(format string, a ...any) error { return settings.InvalidError(fmt.Sprintf(format, a...)) }
	enabled, err := g.enabledNames(ctx, tx, v)
	if err != nil {
		return err
	}
	primary, fallback := v.String("geocoding.primary-provider"), v.String("geocoding.fallback-provider")
	for _, c := range changes {
		switch parts := strings.Split(c.Key, "."); {
		case parts[1] == "proxy":
			if _, err := readProxy(v); err != nil {
				return invalid("%s", err)
			}
		case parts[len(parts)-1] == "enabled" && !strings.EqualFold(c.Value, "true"):
			name := parts[1]
			rest := slices.DeleteFunc(slices.Clone(enabled), func(other string) bool { return other == name })
			switch {
			case len(rest) == 0:
				return invalid("Cannot disable the last enabled geocoding provider. Please enable another provider first.")
			case strings.EqualFold(name, primary):
				return invalid("Cannot disable the current primary geocoding provider ('%s'). Please change the primary provider to one of: %s", name, strings.Join(rest, ", "))
			case strings.EqualFold(name, fallback):
				return invalid("Cannot disable the current fallback geocoding provider ('%s'). Please change or clear the fallback provider first.", name)
			}
		case c.Key == "geocoding.primary-provider" && strings.TrimSpace(c.Value) == "":
			return invalid("Primary provider cannot be empty")
		case c.Key == "geocoding.fallback-provider" && strings.TrimSpace(c.Value) == "":
		case c.Key == "geocoding.fallback-provider" && strings.EqualFold(c.Value, primary):
			return invalid("Fallback provider cannot be the same as primary provider ('%s')", primary)
		case c.Key == "geocoding.primary-provider" || c.Key == "geocoding.fallback-provider":
			if !slices.Contains(enabled, strings.ToLower(c.Value)) {
				return invalid("Cannot set %s provider to '%s': provider is not enabled or missing required credentials (e.g., API key). Available providers: %s",
					strings.TrimSuffix(parts[1], "-provider"), c.Value, strings.Join(enabled, ", "))
			}
		case c.Key == "geocoding.photon.language" || c.Key == "geocoding.chibigeo.language":
			language := strings.ToLower(strings.TrimSpace(c.Value))
			if language == "" || slices.Contains(photonLanguages, language) {
				continue
			}
			hint := ""
			if before, _, _ := strings.Cut(strings.ReplaceAll(language, "_", "-"), "-"); slices.Contains(photonLanguages, before) {
				hint = " Try '" + before + "'."
			}
			return invalid("Invalid Photon language '%s'. Use a simple language code (for example: %s) or leave empty for provider default.%s",
				strings.TrimSpace(c.Value), strings.Join(photonLanguages, ", "), hint)
		}
	}
	return nil
}

// enabledNames returns the providers that can be used, as they are called in the settings.
func (g *Geocoder) enabledNames(ctx context.Context, db pg.DB, v settings.Values) (names []string, err error) {
	for _, b := range builtIn {
		p, err := g.builtInProvider(v, b)
		if err != nil {
			return nil, err
		}
		if p.enabled && p.apiKey != "********" { // what administrators see instead of the key
			names = append(names, p.key)
		}
	}
	custom, err := store{db}.custom(ctx)
	for _, c := range custom {
		if c.Enabled {
			names = append(names, c.Name)
		}
	}
	return names, err
}

// Health tells whether the providers that are used answer.
//
//openapi:schema GeocodingHealthResponse
type Health struct {
	Status    overallStatus    `json:"status"` // HEALTHY, DEGRADED, CIRCUIT_OPEN, UNKNOWN or NOT_CONFIGURED
	Providers []providerHealth `json:"providers"`
}

//openapi:schema GeocodingProviderHealthResponse
type providerHealth struct {
	Name          string         `json:"name"`
	DisplayName   string         `json:"displayName"`
	Primary       bool           `json:"primary"`
	Fallback      bool           `json:"fallback"`
	Status        providerStatus `json:"status"`
	LastSuccessAt *time.Time     `json:"lastSuccessAt"`
	LastFailureAt *time.Time     `json:"lastFailureAt"`
	LastError     *string        `json:"lastErrorMessage"`
	CircuitOpenAt *time.Time     `json:"circuitBreakerObservedOpenAt"`
}

func (g *Geocoder) Health(ctx context.Context) (*Health, error) {

	v, err := g.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	all, err := g.enabled(ctx, v)
	if err != nil {
		return nil, err
	}
	h := &Health{Status: overallNotConfigured, Providers: []providerHealth{}}
	is := func(p *provider, setting string) bool {
		return strings.EqualFold(p.key, strings.TrimSpace(v.String(setting)))
	}
	var states []providerStatus // that of the primary provider first
	for _, p := range all {
		one := providerHealth{Name: p.id(), DisplayName: p.name, Primary: is(p, primaryKey), Fallback: is(p, fallbackKey), Status: providerUnknown}
		if !one.Primary && !one.Fallback {
			continue
		}
		state, err := g.health.Of(ctx, health.Geocoding, p.key)
		if err != nil {
			return nil, err
		}
		if state != nil {
			one.LastSuccessAt, one.LastFailureAt, one.LastError = state.LastSuccessAt, state.LastFailureAt, state.LastErrorMessage
			switch state.Status {
			case health.Healthy:
				one.Status = providerHealthy
			case health.CircuitOpen:
				one.Status, one.CircuitOpenAt = providerCircuitOpen, state.LastFailureAt
			default:
				one.Status = providerDegraded
			}
		}
		h.Providers = append(h.Providers, one)
		if one.Primary {
			states = append([]providerStatus{one.Status}, states...)
		} else {
			states = append(states, one.Status)
		}
	}
	if len(states) > 0 {
		h.Status = overallStatus(states[0])
		if (h.Status == overallDegraded || h.Status == overallCircuitOpen) && len(states) > 1 && states[1] == providerHealthy { // the fallback does the work
			h.Status = overallDegraded
		}
	}
	return h, nil
}

// PurgeUnused deletes addresses that no timeline has any more, a part at a time.
func (g *Geocoder) PurgeUnused(ctx context.Context, by uuid.UUID, ip string) (deleted int64, err error) {
	const batch = 1000
	for n := int64(batch); n == batch; deleted += n {
		err := pg.InTx(ctx, g.db, func(tx pg.DB) (err error) {
			if err = (store{tx}).lockCache(ctx); err == nil {
				n, err = store{tx}.deleteUnused(ctx, batch)
			}
			return err
		})
		if err != nil {
			return deleted, err
		}
	}
	return deleted, audit.Log(ctx, g.db, audit.Entry{Admin: &by, Action: "GEOCODING_CACHE_PURGED", Target: "SETTING", TargetID: "geocoding.cache", IP: ip,
		Details: map[string]any{"deletedCount": deleted}})
}

// customResponse shows the names of headers, but not their values.
//
//openapi:schema CustomGeocodingProviderResponse
type customResponse struct {
	ID          int64             `json:"id"`
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Type        string            `json:"type"`
	URL         string            `json:"url"`
	Enabled     bool              `json:"enabled"`
	Language    *string           `json:"language"`
	Headers     map[string]string `json:"headers"`
	DelayMS     *int              `json:"delayMs"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

func (g *Geocoder) response(c *Custom) (*customResponse, error) {
	headers, err := g.headersOf(c)
	if err != nil {
		return nil, err
	}
	hidden := map[string]string{}
	for name := range headers {
		hidden[name] = "********"
	}
	return &customResponse{c.ID, c.Name, c.DisplayName, c.Type, c.URL, c.Enabled, c.Language, hidden, c.DelayMS, c.CreatedAt, c.UpdatedAt}, nil
}

//openapi:schema Status1
type overallStatus string

const (
	overallHealthy       overallStatus = "HEALTHY"
	overallDegraded      overallStatus = "DEGRADED"
	overallCircuitOpen   overallStatus = "CIRCUIT_OPEN"
	overallUnknown       overallStatus = "UNKNOWN"
	overallNotConfigured overallStatus = "NOT_CONFIGURED"
)

//openapi:schema Status2
type providerStatus string

const (
	providerHealthy     providerStatus = "HEALTHY"
	providerDegraded    providerStatus = "DEGRADED"
	providerCircuitOpen providerStatus = "CIRCUIT_OPEN"
	providerUnknown     providerStatus = "UNKNOWN"
)
