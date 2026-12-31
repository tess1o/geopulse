package oidc

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// providers returns what administrators have added.
func (s store) providers(ctx context.Context) ([]*provider, error) {
	return pg.Refs[provider](ctx, s.db, `
		SELECT name, display_name, enabled, client_id, client_secret_encrypted AS secret, coalesce(client_secret_key_id, '') AS key_id,
			discovery_url, coalesce(icon, '') AS icon, coalesce(scopes, 'openid profile email') AS scopes,
			coalesce(authorization_endpoint, '') AS authorization, coalesce(token_endpoint, '') AS token, coalesce(userinfo_endpoint, '') AS userinfo,
			coalesce(jwks_uri, '') AS keys, coalesce(issuer, '') AS issuer, coalesce(end_session_endpoint, '') AS end_session,
			metadata_cached_at AS cached_at, coalesce(metadata_valid, false) AS valid
		FROM oidc_providers ORDER BY created_at, name`, nil)
}

func (s store) saveEndpoints(ctx context.Context, name string, e endpoints) error {
	_, err := s.db.Exec(ctx, `
		UPDATE oidc_providers SET authorization_endpoint = @authorization, token_endpoint = @token, userinfo_endpoint = nullif(@userinfo, ''),
			jwks_uri = @keys, issuer = @issuer, end_session_endpoint = nullif(@endSession, ''), metadata_cached_at = now(), metadata_valid = true
		WHERE name = @name`, pg.Args{"name": name, "authorization": e.Authorization, "token": e.Token, "userinfo": e.Userinfo, "keys": e.Keys,
		"issuer": e.Issuer, "endSession": e.EndSession})
	return err
}

// attempt is somebody who is at the provider to sign in there.
type attempt struct {
	Provider    string
	Nonce       string
	RedirectURI *string    // where to go afterwards
	LinkTo      *uuid.UUID // the account to be linked with the provider, or nil to sign in
	LinkToken   string     // of the link this sign-in confirms, see links, or ""
}

func (s store) insertAttempt(ctx context.Context, state string, a attempt, expires time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO oidc_session_states (id, state_token, nonce, provider_name, redirect_uri, linking_user_id, linking_token, created_at, expires_at)
		VALUES (@id, @state, @nonce, @provider, @redirect, @user, nullif(@link, ''), now(), @expires)`,
		pg.Args{"id": uuid.New(), "state": state, "nonce": a.Nonce, "provider": a.Provider, "redirect": a.RedirectURI, "user": a.LinkTo,
			"link": a.LinkToken, "expires": expires})
	return err
}

// takeAttempt returns nil when the state is unknown or too old. A state works once.
func (s store) takeAttempt(ctx context.Context, state string) (*attempt, error) {
	type row struct {
		attempt
		InTime bool
	}
	r, err := pg.One[row](ctx, s.db, `DELETE FROM oidc_session_states WHERE state_token = @state
		RETURNING provider_name AS provider, coalesce(nonce, '') AS nonce, redirect_uri, linking_user_id AS link_to,
			coalesce(linking_token, '') AS link_token, expires_at > now() AS in_time`, pg.Args{"state": state})
	if err != nil || r == nil || !r.InTime {
		return nil, err
	}
	return &r.attempt, nil
}

func (s store) deleteOldAttempts(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM oidc_session_states WHERE expires_at < now() OR created_at < now() - interval '24 hours'`)
	return err
}

// Connection lets a user sign in with a provider.
type connection struct {
	Provider    string
	DisplayName *string // the name of the user there
	Email       string  // of the user here
	AvatarURL   *string
	LinkedAt    *time.Time
}

func (s store) connections(ctx context.Context, userID uuid.UUID) ([]connection, error) {
	return pg.List[connection](ctx, s.db, `
		SELECT c.provider_name AS provider, c.display_name, u.email, c.avatar_url, c.linked_at
		FROM user_oidc_connections c JOIN users u ON u.id = c.user_id WHERE c.user_id = @user ORDER BY c.linked_at, c.provider_name`,
		pg.Args{"user": userID})
}

// lockConnections lets nobody else remove a connection of the user until the transaction ends.
func (s store) lockConnections(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `SELECT 1 FROM user_oidc_connections WHERE user_id = @user ORDER BY provider_name FOR UPDATE`, pg.Args{"user": userID})
	return err
}

func (s store) deleteConnection(ctx context.Context, userID uuid.UUID, provider string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM user_oidc_connections WHERE user_id = @user AND provider_name = @provider`,
		pg.Args{"user": userID, "provider": provider})
	return err
}

// owner returns the user an identity belongs to, or nil.
func (s store) owner(ctx context.Context, provider, subject string) (*uuid.UUID, error) {
	type row struct{ UserID uuid.UUID }
	r, err := pg.One[row](ctx, s.db, `SELECT user_id FROM user_oidc_connections WHERE provider_name = @provider AND external_user_id = @subject`,
		pg.Args{"provider": provider, "subject": subject})
	if err != nil || r == nil {
		return nil, err
	}
	return &r.UserID, nil
}

func (s store) touchConnection(ctx context.Context, provider, subject string) error {
	_, err := s.db.Exec(ctx, `UPDATE user_oidc_connections SET last_login_at = now() WHERE provider_name = @provider AND external_user_id = @subject`,
		pg.Args{"provider": provider, "subject": subject})
	return err
}

// connect links an identity to a user, instead of the one they had at this provider. It returns errTaken when the identity
// belongs to somebody else.
func (s store) connect(ctx context.Context, userID uuid.UUID, i identity) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_oidc_connections (user_id, provider_name, external_user_id, display_name, avatar_url, linked_at, last_login_at)
		VALUES (@user, @provider, @subject, left(nullif(@name, ''), 255), CASE WHEN length(@picture) BETWEEN 1 AND 500 THEN @picture END, now(), now())
		ON CONFLICT (user_id, provider_name) DO UPDATE SET external_user_id = excluded.external_user_id, display_name = excluded.display_name,
			avatar_url = excluded.avatar_url, last_login_at = excluded.last_login_at`,
		pg.Args{"user": userID, "provider": i.Provider, "subject": i.Subject, "name": i.Name, "picture": i.Picture})
	const uniqueViolation = "23505"
	if e, ok := errors.AsType[*pgconn.PgError](err); ok && e.Code == uniqueViolation {
		return errTaken
	}
	return err
}

// saveProvider adds a provider or changes the one with this name. Its secret must be encrypted.
func (s store) saveProvider(ctx context.Context, p *provider, by uuid.UUID) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO oidc_providers (name, display_name, enabled, client_id, client_secret_encrypted, client_secret_key_id, discovery_url, icon, scopes,
			authorization_endpoint, token_endpoint, userinfo_endpoint, jwks_uri, issuer, end_session_endpoint, metadata_cached_at, metadata_valid, created_at, created_by)
		VALUES (@name, @display, @enabled, @client, @secret, @keyID, @discovery, nullif(@icon, ''), @scopes, nullif(@authorization, ''), nullif(@token, ''),
			nullif(@userinfo, ''), nullif(@keys, ''), nullif(@issuer, ''), nullif(@endSession, ''), @cachedAt, @valid, now(), @by)
		ON CONFLICT (name) DO UPDATE SET display_name = excluded.display_name, enabled = excluded.enabled, client_id = excluded.client_id,
			client_secret_encrypted = excluded.client_secret_encrypted, client_secret_key_id = excluded.client_secret_key_id,
			discovery_url = excluded.discovery_url, icon = excluded.icon, scopes = excluded.scopes, authorization_endpoint = excluded.authorization_endpoint,
			token_endpoint = excluded.token_endpoint, userinfo_endpoint = excluded.userinfo_endpoint, jwks_uri = excluded.jwks_uri, issuer = excluded.issuer,
			end_session_endpoint = excluded.end_session_endpoint, metadata_cached_at = excluded.metadata_cached_at, metadata_valid = excluded.metadata_valid,
			updated_at = now(), updated_by = excluded.created_by`,
		pg.Args{"name": p.Name, "display": p.DisplayName, "enabled": p.Enabled, "client": p.ClientID, "secret": p.Secret, "keyID": p.KeyID, "discovery": p.DiscoveryURL,
			"icon": p.Icon, "scopes": p.Scopes, "authorization": p.Authorization, "token": p.Token, "userinfo": p.Userinfo, "keys": p.Keys, "issuer": p.Issuer,
			"endSession": p.EndSession, "cachedAt": p.CachedAt, "valid": p.Valid, "by": by})
	return err
}

func (s store) deleteProvider(ctx context.Context, name string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM oidc_providers WHERE name = @name`, pg.Args{"name": name})
	return err
}
