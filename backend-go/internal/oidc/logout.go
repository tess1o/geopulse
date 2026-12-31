package oidc

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/auth"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

const (
	logoutEvent = "http://schemas.openid.net/event/backchannel-logout"

	// How old a logout token may be, and how much the clocks may differ.
	maxLogoutAge = 5 * time.Minute
	clockSkew    = 2 * time.Minute
)

// ProviderLogout ends the sessions of somebody who has signed out at the provider, which tells us with a signed token.
func (s *Service) ProviderLogout(ctx context.Context, providerName, token string) error {
	p, err := s.provider(ctx, providerName)
	if err == nil {
		var c *claims
		if c, err = s.keys.verify(ctx, token, p); err == nil {
			if err = c.checkLogout(time.Now()); err == nil {
				return s.sessions.RevokeOfProvider(ctx, p.Name, c.Subject, c.Session, c.IssuedAt.Time().Add(clockSkew))
			}
		}
	}
	slog.Warn("logout of an OIDC provider is refused", "provider", providerName, "error", err)
	return problem.BadRequest("OIDC_LOGOUT_TOKEN_INVALID", "Logout token is invalid")
}

// checkLogout checks the rules of OpenID Connect Back-Channel Logout.
func (c *claims) checkLogout(now time.Time) error {
	_, isLogout := c.Events[logoutEvent]
	switch {
	case c.IssuedAt == nil || c.IssuedAt.Time().After(now.Add(clockSkew)) || c.IssuedAt.Time().Before(now.Add(-maxLogoutAge)):
		return errors.New("iat is missing or not recent")
	case c.Expiry != nil && c.Expiry.Time().Add(clockSkew).Before(now):
		return errors.New("the token has expired")
	case strings.TrimSpace(c.ID) == "":
		return errors.New("jti is missing")
	case !isLogout:
		return errors.New("the token is not for logging out")
	case c.Nonce != nil:
		return errors.New("a logout token must not have a nonce")
	case c.Subject == "" && c.Session == "":
		return errors.New("neither sub nor sid")
	}
	return nil
}

// LogoutURL returns where to sign out at the provider too, or nil when that is not possible or not wanted.
func (s *Service) LogoutURL(ctx context.Context, ended *auth.Ended) *string {
	v, err := s.settings.Get(ctx)
	if err != nil || !v.Bool("auth.oidc.rp-logout.enabled") {
		return nil
	}
	p, err := s.provider(ctx, ended.Provider)
	if err != nil || p.EndSession == "" {
		return nil
	}
	target, err := url.Parse(p.EndSession)
	if err != nil {
		slog.Warn("OIDC provider has a logout address that is not valid", "provider", p.Name, "error", err)
		return nil
	}
	base, err := s.baseURL(ctx)
	if err != nil {
		return nil
	}
	query := target.Query()
	query.Set("client_id", p.ClientID)
	query.Set("post_logout_redirect_uri", base+"/login")
	if ended.IDToken != "" {
		query.Set("id_token_hint", ended.IDToken)
	}
	target.RawQuery = query.Encode()
	text := target.String()
	return &text
}
