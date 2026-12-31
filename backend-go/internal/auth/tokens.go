package auth

import (
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// scopes are what a token can be limited to, in the order they are stored.
var scopes = []string{"all", "read", "write", "gps:ingest", "export", "import"}

func invalidToken(detail string) error { return problem.BadRequest("API_TOKEN_INVALID", detail) }

func parseScope(name string) (string, error) {
	if name = strings.ToLower(strings.TrimSpace(name)); slices.Contains(scopes, name) {
		return name, nil
	}
	return "", invalidToken("Unknown scope: " + name)
}

// formatScopes checks what somebody has chosen.
func formatScopes(chosen []string) (string, error) {
	wanted := map[string]bool{}
	for _, name := range chosen {
		scope, err := parseScope(name)
		if err != nil {
			return "", err
		}
		wanted[scope] = true
	}
	switch {
	case len(wanted) == 0:
		return "", invalidToken("Choose at least one scope")
	case wanted["all"] && len(wanted) > 1:
		return "", invalidToken("Scope 'all' cannot be combined with other scopes")
	}
	return strings.Join(slices.DeleteFunc(slices.Clone(scopes), func(s string) bool { return !wanted[s] }), ","), nil
}

// tokens returns the user's API tokens. With a scope only those that work and have it.
func (s *Service) tokens(ctx context.Context, userID uuid.UUID, scope string) ([]Token, error) {
	all, err := store{s.db}.tokens(ctx, userID)
	if err != nil || strings.TrimSpace(scope) == "" {
		return all, err
	}
	if scope, err = parseScope(scope); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(t Token) bool {
		return t.Status != "ACTIVE" || !slices.Contains(strings.Split(t.Scopes, ","), scope)
	}), nil
}

// token returns one of the user's tokens if it works.
func (s *Service) token(ctx context.Context, userID, id uuid.UUID) (*Token, error) {
	all, err := store{s.db}.tokens(ctx, userID)
	for _, t := range all {
		if t.ID == id && t.Status == "ACTIVE" {
			return &t, nil
		}
	}
	if err == nil {
		err = problem.NotFound("NOT_FOUND", "API token not found")
	}
	return nil, err
}

// CreateToken is for sources of points that use an API token. It returns the ID and the secret.
func (s *Service) CreateToken(ctx context.Context, tx pg.DB, userID uuid.UUID, name string, expires *time.Time, chosen []string, ip string) (uuid.UUID, string, error) {
	t, secret, err := createToken(ctx, tx, userID, name, expires, chosen, ip)
	if err != nil {
		return uuid.UUID{}, "", err
	}
	return t.ID, secret, nil
}

// RequireToken fails unless the user has this token, and it works and has the scope.
func (s *Service) RequireToken(ctx context.Context, tx pg.DB, userID, id uuid.UUID, scope string) error {
	t, err := store{tx}.lockToken(ctx, userID, id)
	switch {
	case err != nil:
		return err
	case t == nil:
		return invalidToken("API token not found")
	case t.Status != "ACTIVE":
		return invalidToken("API token is revoked or expired")
	}
	if has := strings.Split(t.Scopes, ","); !slices.Contains(has, scope) && !slices.Contains(has, "all") {
		return invalidToken("This API token cannot send locations; it needs the " + scope + " scope")
	}
	return nil
}

// RevokeToken does nothing when the token is revoked already.
func (s *Service) RevokeToken(ctx context.Context, tx pg.DB, userID, id uuid.UUID, ip string) error {
	if t, err := (store{tx}).lockToken(ctx, userID, id); err != nil || t == nil || t.RevokedAt != nil {
		return err
	}
	return revokeToken(ctx, tx, userID, id, ip)
}

// createToken returns the token and its secret, which is not stored and cannot be shown again.
func createToken(ctx context.Context, tx pg.DB, userID uuid.UUID, name string, expires *time.Time, chosen []string, ip string) (t *Token, secret string, err error) {
	if err := checkExpiry(expires); err != nil {
		return nil, "", err
	}
	scopes, err := formatScopes(chosen)
	if err != nil {
		return nil, "", err
	}
	id, secret := uuid.New(), newToken(apiPrefix, 48)
	t, err = changeToken(ctx, tx, userID, userID, id, "API_TOKEN_CREATED", ip, func(st store) error {
		return st.insertToken(ctx, &Token{ID: id, UserID: userID, Name: tokenName(name), ExpiresAt: expires, Scopes: scopes},
			hash(secret), apiPrefix, secret[len(secret)-8:])
	})
	return t, secret, err
}

func updateToken(ctx context.Context, tx pg.DB, userID, id uuid.UUID, name string, expires *time.Time, ip string) (*Token, error) {
	if err := checkExpiry(expires); err != nil {
		return nil, err
	}
	return changeToken(ctx, tx, userID, userID, id, "API_TOKEN_UPDATED", ip, func(st store) error {
		if err := st.requireUnrevoked(ctx, userID, id); err != nil {
			return err
		}
		return st.updateToken(ctx, id, tokenName(name), expires)
	})
}

func revokeToken(ctx context.Context, tx pg.DB, userID, id uuid.UUID, ip string) error {
	return revokeTokenAs(ctx, tx, userID, userID, id, "API_TOKEN_REVOKED", ip)
}

// revokeAnyToken is for administrators.
func revokeAnyToken(ctx context.Context, tx pg.DB, by, id uuid.UUID, ip string) error {
	owner, err := store{tx}.ownerOfToken(ctx, id)
	if err != nil {
		return err
	}
	if owner == nil {
		return invalidToken("API token not found")
	}
	return revokeTokenAs(ctx, tx, by, *owner, id, "API_TOKEN_ADMIN_REVOKED", ip)
}

func revokeTokenAs(ctx context.Context, tx pg.DB, by, userID, id uuid.UUID, action, ip string) error {
	_, err := changeToken(ctx, tx, by, userID, id, action, ip, func(st store) error {
		if err := st.requireUnrevoked(ctx, userID, id); err != nil {
			return err
		}
		return st.revokeToken(ctx, id, by)
	})
	return err
}

func (s store) requireUnrevoked(ctx context.Context, userID, id uuid.UUID) error {
	t, err := s.lockToken(ctx, userID, id)
	switch {
	case err != nil:
		return err
	case t == nil:
		return invalidToken("API token not found")
	case t.RevokedAt != nil:
		return invalidToken("API token is already revoked")
	}
	return nil
}

// changeToken changes a token of a user, records who did it and returns the token as it is then.
func changeToken(ctx context.Context, tx pg.DB, by, userID, id uuid.UUID, action, ip string, change func(store) error) (*Token, error) {
	if err := change(store{tx}); err != nil {
		return nil, err
	}
	t, err := store{tx}.lockToken(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	return t, audit.Log(ctx, tx, audit.Entry{Admin: &by, Action: action, Target: "API_TOKEN", TargetID: id.String(), IP: ip,
		Details: map[string]any{"tokenId": id, "userId": userID, "name": t.Name, "preview": t.Preview, "expiresAt": t.ExpiresAt,
			"status": t.Status, "scopes": t.Scopes}})
}

func checkExpiry(at *time.Time) error {
	if at != nil && !at.After(time.Now()) {
		return invalidToken("Expiration date must be in the future")
	}
	return nil
}

func tokenName(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return "API token"
	}
	return name
}
