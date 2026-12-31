package oidc

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// provider is where people can sign in. It comes from the environment or, which counts more, from the database.
type provider struct {
	Name         string // in addresses and in the database
	DisplayName  string
	Enabled      bool
	ClientID     string
	Secret       string
	KeyID        string // of the encrypted secret, or "" when it is from the environment and not encrypted
	DiscoveryURL string
	Icon         string
	Scopes       string
	CachedAt     *time.Time // when the endpoints were asked for
	Valid        bool       // whether the endpoints are those of the provider
	endpoints
}

// endpoints are what a provider publishes about itself.
type endpoints struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	Userinfo      string `json:"userinfo_endpoint"`
	Keys          string `json:"jwks_uri"`
	EndSession    string `json:"end_session_endpoint"` // to sign out there, or ""
}

func (e endpoints) known() bool { return e.Authorization != "" && e.Token != "" }

// providers returns all of them, also those that are not enabled.
func (s *Service) providers(ctx context.Context) ([]*provider, error) {
	stored, err := store{s.db}.providers(ctx)
	if err != nil {
		return nil, err
	}
	var all []*provider
	for _, p := range s.cfg.OIDC.Providers {
		if !slices.ContainsFunc(stored, func(other *provider) bool { return other.Name == p.Name }) {
			all = append(all, &provider{Name: p.Name, DisplayName: p.DisplayName, Enabled: true, ClientID: p.ClientID, Secret: p.ClientSecret,
				DiscoveryURL: p.DiscoveryURL, Icon: p.Icon, Scopes: p.Scopes})
		}
	}
	return append(all, stored...), nil
}

// enabled returns the providers people can use.
func (s *Service) enabled(ctx context.Context) ([]*provider, error) {
	all, err := s.providers(ctx)
	return slices.DeleteFunc(all, func(p *provider) bool { return !p.Enabled }), err
}

// provider returns an enabled provider with its endpoints.
func (s *Service) provider(ctx context.Context, name string) (*provider, error) {
	all, err := s.enabled(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(p *provider) bool { return p.Name == name })
	if i < 0 {
		return nil, problem.BadRequest("OIDC_PROVIDER_INVALID", "This provider is not available")
	}
	return all[i], s.discover(ctx, all[i])
}

const keepEndpoints = 24 * time.Hour

// discovered remembers the endpoints of providers from the environment. Those of the others are in the database.
type discovered struct {
	mu    sync.Mutex
	byURL map[string]discovery
}

type discovery struct {
	endpoints
	at time.Time
}

func (d *discovered) get(url string) endpoints {
	d.mu.Lock()
	defer d.mu.Unlock()
	if found, ok := d.byURL[url]; ok && time.Since(found.at) < keepEndpoints {
		return found.endpoints
	}
	return endpoints{}
}

func (d *discovered) put(url string, e endpoints) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.byURL[url] = discovery{e, time.Now()}
}

// discover asks the provider for its endpoints, unless they are known.
func (s *Service) discover(ctx context.Context, p *provider) error {
	if p.known() {
		return nil
	}
	if p.endpoints = s.discovered.get(p.DiscoveryURL); p.known() {
		return nil
	}
	var found endpoints
	err := s.client.get(ctx, p.DiscoveryURL, &found)
	if err == nil && (!found.known() || found.Keys == "" || found.Issuer == "") {
		err = fmt.Errorf("%s does not have all endpoints", p.DiscoveryURL)
	}
	if err != nil {
		slog.Error("OIDC provider cannot be reached", "provider", p.Name, "error", err)
		return problem.BadGateway("OIDC_PROVIDER_CONNECTION_FAILED", "The sign-in provider cannot be reached")
	}
	p.endpoints = found
	s.discovered.put(p.DiscoveryURL, found)
	if p.KeyID != "" {
		return store{s.db}.saveEndpoints(ctx, p.Name, found)
	}
	return nil
}

func (s *Service) secret(p *provider) (string, error) {
	if p.KeyID == "" {
		return p.Secret, nil
	}
	return s.cipher.Decrypt(p.Secret, p.KeyID)
}
