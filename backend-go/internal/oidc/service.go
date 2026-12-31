// Package oidc signs people in with OpenID Connect providers, such as Google or Keycloak.
package oidc

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/auth"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

type Service struct {
	db         *pg.Pool
	cfg        *config.Config
	settings   *settings.Store
	cipher     *secret.Cipher
	users      *user.Service
	sessions   *auth.Sessions
	client     *client
	keys       *keys
	links      *links
	discovered *discovered
}

func NewService(db *pg.Pool, cfg *config.Config, settings *settings.Store, cipher *secret.Cipher, users *user.Service, sessions *auth.Sessions) *Service {
	client := &client{settings: settings}
	return &Service{db, cfg, settings, cipher, users, sessions, client, &keys{client: client, settings: settings, byURL: map[string]keySet{}},
		&links{byToken: map[string]link{}}, &discovered{byURL: map[string]discovery{}}}
}

// identity is somebody at a provider.
type identity struct {
	Provider string
	Subject  string // the ID there
	Email    string
	Name     string
	Picture  string
	Session  string // there, or ""
}

func (i identity) origin(idToken string) auth.Origin {
	return auth.Origin{Method: "OIDC", Provider: i.Provider, Subject: i.Subject, ProviderSession: i.Session, IDToken: idToken}
}

// SignIn is somebody who has signed in at a provider.
type SignIn struct {
	User        *user.User
	Origin      auth.Origin
	RedirectURI *string // where they wanted to go, or nil
}

// Start is what a browser needs to go to the provider.
type Start struct {
	AuthorizationURL string  `json:"authorizationUrl"`
	State            string  `json:"state"`
	RedirectURI      *string `json:"redirectUri"`
}

// How long somebody may take at the provider.
const attemptLifetime = 10 * time.Minute

func (s *Service) start(ctx context.Context, a attempt) (*Start, error) {
	p, err := s.provider(ctx, a.Provider)
	if err != nil {
		return nil, err
	}
	target, err := url.Parse(p.Authorization)
	if err != nil {
		return nil, err
	}
	base, err := s.baseURL(ctx)
	if err != nil {
		return nil, err
	}
	state := rand.Text()
	a.Nonce = rand.Text()
	if err := (store{s.db}).insertAttempt(ctx, state, a, time.Now().Add(attemptLifetime)); err != nil {
		return nil, err
	}
	query := target.Query()
	for name, value := range map[string]string{"response_type": "code", "client_id": p.ClientID, "redirect_uri": base + callbackPath,
		"scope": p.Scopes, "state": state, "nonce": a.Nonce} {
		query.Set(name, value)
	}
	target.RawQuery = query.Encode()
	return &Start{target.String(), state, a.RedirectURI}, nil
}

const callbackPath = "/oidc/callback" // of the web application

// baseURL is where the web application is.
func (s *Service) baseURL(ctx context.Context) (string, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return "", err
	}
	for _, configured := range append([]string{v.String("auth.oidc.callback-base-url")}, s.cfg.OIDC.BaseURLs...) {
		first, _, _ := strings.Cut(configured, ",")
		if first = strings.TrimSpace(first); first != "" {
			return first, nil
		}
	}
	return "http://localhost:5555", nil
}

// ReportCallback writes the address into the log that must be entered at the providers.
func (s *Service) ReportCallback(ctx context.Context) {
	if !s.cfg.OIDC.Enabled {
		return
	}
	if base, err := s.baseURL(ctx); err == nil {
		slog.Info("OIDC is enabled; set GEOPULSE_OIDC_CALLBACK_BASE_URL if the address is wrong", "callback", base+callbackPath)
	}
}

// StartLogin begins to sign somebody in.
func (s *Service) StartLogin(ctx context.Context, provider, redirectURI string) (*Start, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if !loginEnabled(v) {
		return nil, errLoginDisabled
	}
	return s.start(ctx, attempt{Provider: provider, RedirectURI: &redirectURI})
}

func loginEnabled(v settings.Values) bool {
	return v.Bool("auth.login.enabled") && v.Bool("auth.oidc.login.enabled")
}

var errLoginDisabled = problem.Forbidden("OIDC_LOGIN_DISABLED", "OIDC login is currently disabled")

func errFailed(detail string) error { return problem.BadRequest("OIDC_AUTHENTICATION_FAILED", detail) }

// Finish signs somebody in, or links an account, when they are back from the provider.
func (s *Service) Finish(ctx context.Context, state, code string) (*SignIn, error) {
	a, err := store{s.db}.takeAttempt(ctx, state)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, errFailed("This sign-in took too long or was already finished. Please try again.")
	}
	p, err := s.provider(ctx, a.Provider)
	if err != nil {
		return nil, err
	}
	i, idToken, err := s.exchange(ctx, p, code, a.Nonce)
	if err != nil {
		slog.Warn("OIDC sign-in failed", "provider", p.Name, "error", err)
		return nil, errFailed("The provider did not confirm the sign-in. Please try again.")
	}
	u, err := s.userOf(ctx, a, i)
	if err != nil {
		return nil, err
	}
	return &SignIn{u, i.origin(idToken), a.RedirectURI}, nil
}

// userOf returns who signs in, after linking or creating the account if necessary.
func (s *Service) userOf(ctx context.Context, a *attempt, i identity) (*user.User, error) {
	owner, err := store{s.db}.owner(ctx, i.Provider, i.Subject)
	if err != nil {
		return nil, err
	}
	var known *user.User
	if owner != nil {
		if known, err = s.users.Find(ctx, *owner); err != nil {
			return nil, err
		}
	}
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	// Administrators must not be able to lock themselves out.
	bypass := known != nil && known.Role == "ADMIN" && v.Bool("auth.admin-login-bypass.enabled")
	switch {
	case !loginEnabled(v) && !bypass:
		return nil, errLoginDisabled
	case a.LinkToken != "":
		return s.confirmLink(ctx, a, owner)
	case i.Subject == "":
		return nil, errFailed("The provider did not say who you are.")
	case a.LinkTo != nil:
		if err := (store{s.db}).connect(ctx, *a.LinkTo, i); err != nil {
			return nil, err
		}
		return s.users.Find(ctx, *a.LinkTo)
	case known != nil:
		return known, store{s.db}.touchConnection(ctx, i.Provider, i.Subject)
	}
	existing, err := s.users.FindByEmail(ctx, i.Email)
	switch {
	case err != nil:
		return nil, err
	case existing == nil:
		return s.register(ctx, v, i)
	case v.Bool("auth.oidc.auto-link-accounts"):
		slog.Warn("OIDC account is linked because of its email address", "provider", i.Provider, "user", existing.ID)
		return existing, store{s.db}.connect(ctx, existing.ID, i)
	default:
		return nil, s.askToLink(ctx, existing, i)
	}
}

func (s *Service) register(ctx context.Context, v settings.Values, i identity) (*user.User, error) {
	if !v.Bool("auth.registration.enabled") || !v.Bool("auth.oidc.registration.enabled") {
		return nil, problem.Forbidden("OIDC_REGISTRATION_DISABLED", "Registration with a provider is disabled")
	}
	n := user.New{Email: i.Email, EmailVerified: true}
	if i.Name != "" {
		n.FullName = &i.Name
	}
	profile, err := s.users.CreateIn(ctx, n, func(tx pg.DB, userID uuid.UUID) error { return store{tx}.connect(ctx, userID, i) })
	if err != nil {
		return nil, err
	}
	return s.users.Find(ctx, profile.UserID)
}

// DeleteOldAttempts removes what is left of people who did not come back from the provider.
func (s *Service) DeleteOldAttempts(ctx context.Context) error {
	v, err := s.settings.Get(ctx)
	if err != nil || !v.Bool("auth.oidc.cleanup.session-states.enabled") {
		return err
	}
	return store{s.db}.deleteOldAttempts(ctx)
}
