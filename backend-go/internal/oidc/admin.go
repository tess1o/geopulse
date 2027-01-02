package oidc

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

const usualScopes = "openid profile email"

func errNoProvider(name string) error {
	return problem.NotFound("OIDC_PROVIDER_NOT_FOUND", "Provider not found").With(map[string]any{"name": name})
}

// find returns a provider, also one that is switched off.
func (s *Service) find(ctx context.Context, name string) (*provider, error) {
	all, err := s.providers(ctx)
	if err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(all, func(p *provider) bool { return p.Name == name }); i >= 0 {
		return all[i], nil
	}
	return nil, errNoProvider(name)
}

// stored tells whether the provider is in the database, where administrators can change it.
func (p *provider) stored() bool { return p.KeyID != "" }

func (s *Service) fromEnvironment(name string) bool {
	return slices.ContainsFunc(s.cfg.OIDC.Providers, func(p config.Provider) bool { return p.Name == name })
}

// by is the administrator who changes something.
type by struct {
	id uuid.UUID
	ip string
}

func (b by) log(ctx context.Context, tx pg.DB, action, name string, details map[string]any) error {
	return audit.Log(ctx, tx, audit.Entry{Admin: &b.id, Action: action, Target: "OIDC_PROVIDER", TargetID: name, Details: details, IP: b.ip})
}

// save encrypts the secret and forgets the endpoints: the address may be another one now.
func (s *Service) save(ctx context.Context, tx pg.DB, b by, p *provider, plainSecret string) (err error) {
	if p.Secret, err = s.cipher.Encrypt(plainSecret); err != nil {
		return err
	}
	p.KeyID = secret.KeyID
	return store{tx}.saveProvider(ctx, p, b.id)
}

func (s *Service) add(ctx context.Context, b by, p *provider) (*provider, error) {
	if _, err := s.find(ctx, p.Name); err == nil {
		return nil, problem.Conflict("OIDC_PROVIDER_CONFLICT", "Provider with this name already exists").With(map[string]any{"name": p.Name})
	}
	return p, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := s.save(ctx, tx, b, p, p.Secret); err != nil {
			return err
		}
		return b.log(ctx, tx, "OIDC_PROVIDER_CREATED", p.Name, map[string]any{"displayName": p.DisplayName, "enabled": p.Enabled, "discoveryUrl": p.DiscoveryURL})
	})
}

// details are what the audit log shows of a provider.
func (p *provider) details() map[string]any {
	return map[string]any{"displayName": p.DisplayName, "enabled": p.Enabled, "clientId": p.ClientID, "discoveryUrl": p.DiscoveryURL}
}

// change keeps the secret when there is no new one. One of the environment is stored then, and what is there counts from now on.
func (s *Service) change(ctx context.Context, b by, p *provider) (*provider, error) {
	before, err := s.find(ctx, p.Name)
	if err != nil {
		return nil, err
	}
	if p.Secret == "" {
		if p.Secret, err = s.secret(before); err != nil {
			return nil, err
		}
	}
	return p, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := s.save(ctx, tx, b, p, p.Secret); err != nil {
			return err
		}
		return b.log(ctx, tx, "OIDC_PROVIDER_UPDATED", p.Name, map[string]any{"oldState": before.details(), "newState": p.details()})
	})
}

func (s *Service) remove(ctx context.Context, b by, name string) error {
	p, err := s.find(ctx, name)
	if err != nil && s.fromEnvironment(name) || err == nil && !p.stored() {
		return problem.BadRequest("OIDC_PROVIDER_ENVIRONMENT_ONLY", "Cannot delete environment-based provider; remove it from environment variables").
			With(map[string]any{"name": name})
	}
	if err != nil {
		return err
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).deleteProvider(ctx, name); err != nil {
			return err
		}
		return b.log(ctx, tx, "OIDC_PROVIDER_DELETED", name, p.details())
	})
}

// reset brings back what the environment says about a provider.
func (s *Service) reset(ctx context.Context, b by, name string) (*provider, error) {
	if !s.fromEnvironment(name) {
		return nil, problem.BadRequest("OIDC_PROVIDER_ENVIRONMENT_MISSING", "Provider does not exist in environment variables").With(map[string]any{"name": name})
	}
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).deleteProvider(ctx, name); err != nil {
			return err
		}
		return b.log(ctx, tx, "OIDC_PROVIDER_RESET", name, map[string]any{"action": "reset to environment defaults"})
	})
	if err != nil {
		return nil, err
	}
	return s.find(ctx, name)
}

// test asks a provider for its endpoints.
func (s *Service) test(ctx context.Context, name string) (*endpoints, error) {
	p, err := s.find(ctx, name)
	if err != nil {
		return nil, err
	}
	var found endpoints
	return &found, s.client.get(ctx, p.DiscoveryURL, &found)
}

// Definition is a provider in a backup of the settings, with its secret.
//
//openapi:schema OidcProviderBackupDto
type Definition struct {
	Name                  string     `json:"name"`
	DisplayName           string     `json:"displayName"`
	Enabled               bool       `json:"enabled"`
	ClientID              string     `json:"clientId"`
	ClientSecret          string     `json:"clientSecret"`
	DiscoveryURL          string     `json:"discoveryUrl"`
	Icon                  *string    `json:"icon"`
	Scopes                string     `json:"scopes"`
	AuthorizationEndpoint *string    `json:"authorizationEndpoint"`
	TokenEndpoint         *string    `json:"tokenEndpoint"`
	UserinfoEndpoint      *string    `json:"userinfoEndpoint"`
	JwksURI               *string    `json:"jwksUri"`
	Issuer                *string    `json:"issuer"`
	EndSessionEndpoint    *string    `json:"endSessionEndpoint"`
	MetadataCachedAt      *time.Time `json:"metadataCachedAt"`
	MetadataValid         bool       `json:"metadataValid"`
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// Definitions returns all providers for a backup.
func (s *Service) Definitions(ctx context.Context) ([]Definition, error) {
	all, err := s.providers(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]Definition, len(all))
	for i, p := range all {
		plain, err := s.secret(p)
		if err != nil {
			return nil, err
		}
		list[i] = Definition{p.Name, p.DisplayName, p.Enabled, p.ClientID, plain, p.DiscoveryURL, optional(p.Icon), p.Scopes, optional(p.Authorization), optional(p.Token),
			optional(p.Userinfo), optional(p.Keys), optional(p.Issuer), optional(p.EndSession), p.CachedAt, p.Valid}
	}
	return list, nil
}

var allowedName = regexp.MustCompile(`^[a-z0-9-]+$`)

func errBackup(detail string) error {
	return problem.BadRequest("INVALID_ADMIN_SETTINGS_BACKUP", detail)
}

func (d *Definition) provider() (*provider, error) {
	for _, required := range []struct{ value, name string }{{d.Name, "name"}, {d.DisplayName, "display name"}, {d.ClientID, "client ID"},
		{d.ClientSecret, "client secret"}, {d.DiscoveryURL, "discovery URL"}} {
		if strings.TrimSpace(required.value) == "" {
			return nil, errBackup("OIDC provider " + required.name + " is required")
		}
	}
	name := strings.ToLower(strings.TrimSpace(d.Name))
	if !allowedName.MatchString(name) {
		return nil, errBackup("OIDC provider name must be lowercase alphanumeric with hyphens: " + d.Name)
	}
	return &provider{Name: name, DisplayName: strings.TrimSpace(d.DisplayName), Enabled: d.Enabled, ClientID: strings.TrimSpace(d.ClientID),
		DiscoveryURL: strings.TrimSpace(d.DiscoveryURL), Icon: text(d.Icon), Scopes: cmp.Or(strings.TrimSpace(d.Scopes), usualScopes), CachedAt: d.MetadataCachedAt, Valid: d.MetadataValid,
		endpoints: endpoints{text(d.Issuer), text(d.AuthorizationEndpoint), text(d.TokenEndpoint), text(d.UserinfoEndpoint), text(d.JwksURI), text(d.EndSessionEndpoint)}}, nil
}

// ReplaceProviders makes the providers the same as in a backup. Those of the environment that are not in it are switched off, which needs a row in the
// database. It returns how many are gone and how many are switched off that way. Before is from Definitions, before the transaction.
func (s *Service) ReplaceProviders(ctx context.Context, tx pg.DB, admin uuid.UUID, before, list []Definition) (removed, switchedOff int, err error) {
	b := by{id: admin}
	names := map[string]bool{}
	for _, d := range list {
		p, err := d.provider()
		if err != nil {
			return 0, 0, err
		}
		if names[p.Name] {
			return 0, 0, errBackup("Duplicate OIDC provider in backup: " + d.Name)
		}
		names[p.Name] = true
		if err := s.save(ctx, tx, b, p, d.ClientSecret); err != nil {
			return 0, 0, err
		}
	}
	stored, err := store{tx}.providers(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, p := range stored {
		if names[p.Name] {
			continue
		}
		if err := (store{tx}).deleteProvider(ctx, p.Name); err != nil {
			return 0, 0, err
		}
		removed++
	}
	for _, d := range before {
		if names[d.Name] || !s.fromEnvironment(d.Name) {
			continue
		}
		p, err := d.provider()
		if err != nil {
			return 0, 0, err
		}
		p.Enabled, p.Valid, p.CachedAt = false, false, nil
		if err := s.save(ctx, tx, b, p, d.ClientSecret); err != nil {
			return 0, 0, err
		}
		switchedOff++
	}
	return removed, switchedOff, nil
}
