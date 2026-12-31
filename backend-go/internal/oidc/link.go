package oidc

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

// When somebody signs in with a provider for the first time and there is already an account with the same address, they
// must prove that it is theirs: with its password, or by signing in with a provider it is linked with.

// link is an identity that waits for this proof.
type link struct {
	identity
	expires time.Time
}

// links are only in memory: after a restart people sign in again.
type links struct {
	mu      sync.Mutex
	byToken map[string]link
}

const linkLifetime = 10 * time.Minute

func (l *links) put(i identity) (token string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	maps.DeleteFunc(l.byToken, func(_ string, old link) bool { return time.Now().After(old.expires) })
	token = rand.Text()
	l.byToken[token] = link{i, time.Now().Add(linkLifetime)}
	return token
}

// take returns the identity of a token. A token works once, also when the proof then fails.
func (l *links) take(token string) (identity, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	found, ok := l.byToken[token]
	delete(l.byToken, token)
	if !ok || time.Now().After(found.expires) {
		return identity{}, errLinking("Invalid or expired linking token")
	}
	return found.identity, nil
}

func errLinking(detail string) error {
	return problem.BadRequest("OIDC_ACCOUNT_LINKING_FAILED", detail)
}

var errTaken = errLinking("This OIDC account is already linked to another user")

// askToLink returns the error that tells the client how the user can prove that the account is theirs.
func (s *Service) askToLink(ctx context.Context, u *user.User, i identity) error {
	connections, err := store{s.db}.connections(ctx, u.ID)
	if err != nil {
		return err
	}
	providers := []string{}
	for _, c := range connections {
		providers = append(providers, c.Provider)
	}
	return problem.Conflict("OIDC_ACCOUNT_LINKING_REQUIRED", "Account linking required").With(map[string]any{"linking": map[string]any{
		"email": i.Email, "newProvider": i.Provider, "linkingToken": s.links.put(i),
		"verificationMethods": map[string]any{"password": u.PasswordHash != "", "oidcProviders": providers},
	}})
}

// LinkWithPassword links an identity to the account with its address, whose password proves that it is the user's.
func (s *Service) LinkWithPassword(ctx context.Context, token, provider, email, text string) (*SignIn, error) {
	i, err := s.links.take(token)
	if err != nil {
		return nil, err
	}
	if i.Email != email || i.Provider != provider {
		return nil, errLinking("The linking token is for another account")
	}
	u, err := s.users.FindByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if u == nil || u.PasswordHash == "" {
		return nil, errLinking("The account has no password")
	}
	if ok, err := password.Matches(ctx, text, u.PasswordHash); err != nil {
		return nil, err
	} else if !ok {
		return nil, problem.BadRequest("INVALID_PASSWORD", "Invalid password")
	}
	return &SignIn{User: u, Origin: i.origin("")}, store{s.db}.connect(ctx, u.ID, i)
}

// StartLinkWithProvider lets the user prove it by signing in with a provider the account is linked with.
func (s *Service) StartLinkWithProvider(ctx context.Context, token, provider string) (*Start, error) {
	i, err := s.links.take(token)
	if err != nil {
		return nil, err
	}
	u, err := s.users.FindByEmail(ctx, i.Email)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errLinking("The account does not exist any more")
	}
	connections, err := store{s.db}.connections(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(connections, func(c connection) bool { return c.Provider == provider }) {
		return nil, errLinking("The account is not linked with " + provider)
	}
	return s.start(ctx, attempt{Provider: provider, LinkTo: &u.ID, LinkToken: s.links.put(i)})
}

// confirmLink links the identity that waits. It must be the owner of the account who has signed in now, not just anybody
// with an account at that provider.
func (s *Service) confirmLink(ctx context.Context, a *attempt, signedIn *uuid.UUID) (*user.User, error) {
	waiting, err := s.links.take(a.LinkToken)
	if err != nil {
		return nil, err
	}
	if signedIn == nil || *signedIn != *a.LinkTo {
		return nil, errLinking("Sign in with the " + a.Provider + " account already linked to this account")
	}
	if err := (store{s.db}).connect(ctx, *a.LinkTo, waiting); err != nil {
		return nil, err
	}
	return s.users.Find(ctx, *a.LinkTo)
}

// StartConnection lets a user who is signed in link a provider.
func (s *Service) StartConnection(ctx context.Context, userID uuid.UUID, provider, redirectURI string) (*Start, error) {
	return s.start(ctx, attempt{Provider: provider, LinkTo: &userID, RedirectURI: &redirectURI})
}

// Disconnect removes a provider from an account, unless the user could not sign in any more then.
func (s *Service) Disconnect(ctx context.Context, userID uuid.UUID, provider string) error {
	u, err := s.users.Find(ctx, userID)
	if err != nil {
		return err
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		if err := st.lockConnections(ctx, userID); err != nil {
			return err
		}
		connections, err := st.connections(ctx, userID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(connections, func(c connection) bool { return c.Provider == provider }) {
			return problem.BadRequest("OIDC_PROVIDER_INVALID", "The account is not linked with this provider")
		}
		if strings.TrimSpace(u.PasswordHash) == "" && len(connections) == 1 {
			return problem.BadRequest("OIDC_PROVIDER_INVALID", "Cannot unlink the only authentication method. Please set a password first.")
		}
		return st.deleteConnection(ctx, userID, provider)
	})
}
