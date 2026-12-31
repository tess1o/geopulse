package oidc

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/url"
	"strings"
	"time"
)

// exchange gets the ID token for a code and returns who it is about.
func (s *Service) exchange(ctx context.Context, p *provider, code, nonce string) (i identity, idToken string, err error) {
	secret, err := s.secret(p)
	if err != nil {
		return i, "", err
	}
	base, err := s.baseURL(ctx)
	if err != nil {
		return i, "", err
	}
	var answer struct {
		IDToken string `json:"id_token"`
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {base + callbackPath}, "client_id": {p.ClientID}, "client_secret": {secret}}
	if err := s.client.post(ctx, p.Token, form, &answer); err != nil {
		return i, "", err
	}
	c, err := s.keys.verify(ctx, answer.IDToken, p)
	switch {
	case err != nil:
		return i, "", err
	case c.Expiry == nil || time.Now().After(c.Expiry.Time()):
		return i, "", errors.New("the ID token has expired")
	case nonce == "" || c.Nonce == nil || subtle.ConstantTimeCompare([]byte(*c.Nonce), []byte(nonce)) != 1:
		return i, "", errors.New("the ID token is of another sign-in")
	case strings.TrimSpace(c.Email) == "":
		return i, "", errors.New("the ID token has no email address")
	}
	return identity{p.Name, c.Subject, c.Email, c.Name, c.Picture, c.Session}, answer.IDToken, nil
}
