// Package auth signs people and programs in, and finds out who sends a request.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Tokens begin with what they are.
const (
	browserPrefix = "gp_bs_" // in the session cookie
	accessPrefix  = "gp_at_" // of a program or the app
	refreshPrefix = "gp_rt_" // to get a new access token
	apiPrefix     = "gp_sa_" // see Token
)

const (
	browser = "BROWSER"
	program = "API"

	// How often it is written down that a session is in use.
	touchInterval = time.Minute

	// A program may refresh twice at the same moment. Only later it means that somebody else has the token.
	reuseGrace = 30 * time.Second
)

// Sessions are in the database, and are read for every request. So signing somebody out takes effect at once, whichever
// backend does it.
type Sessions struct {
	db  *pg.Pool
	cfg config.Sessions
}

func NewSessions(db *pg.Pool, cfg *config.Config) *Sessions { return &Sessions{db, cfg.Sessions} }

// Origin says how somebody signed in.
type Origin struct {
	UserID    uuid.UUID
	Method    string // PASSWORD, OIDC, DEMO or MOBILE_CODE
	UserAgent string
	IP        string

	// Of a sign-in with a provider
	Provider        string
	Subject         string // the user there
	ProviderSession string
	IDToken         string // to sign out there
}

func newToken(prefix string, bytes int) string {
	secret := make([]byte, bytes)
	rand.Read(secret)
	return prefix + base64.RawURLEncoding.EncodeToString(secret)
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (o Origin) printable() Origin {
	o.UserAgent, o.IP = strings.ToValidUTF8(o.UserAgent, ""), strings.ToValidUTF8(o.IP, "")
	return o
}

// Create starts a session of a browser and returns the token for its cookie.
func (s *Sessions) Create(ctx context.Context, o Origin) (string, error) {
	token, now := newToken(browserPrefix, 32), time.Now()
	absolute := now.Add(s.cfg.Absolute)
	return token, store{s.db}.insertSession(ctx, uuid.New(), hash(token), browser, o.printable(), now, earliest(now.Add(s.cfg.Idle), absolute), absolute)
}

// Tokens are what a program signs in with.
type Tokens struct {
	Access    string
	Refresh   string
	ExpiresIn time.Duration
}

// CreateAPI starts a session of a program.
func (s *Sessions) CreateAPI(ctx context.Context, o Origin) (Tokens, error) {
	var tokens Tokens
	err := pg.InTx(ctx, s.db, func(tx pg.DB) (err error) {
		id, now := uuid.New(), time.Now()
		absolute := now.Add(s.cfg.Absolute)
		if err := (store{tx}).insertSession(ctx, id, hash(newToken("", 32)), program, o.printable(), now, now, absolute); err != nil {
			return err
		}
		tokens, err = s.issue(ctx, tx, id, "", absolute)
		return err
	})
	return tokens, err
}

func (s *Sessions) issue(ctx context.Context, tx pg.DB, id uuid.UUID, replaced string, absolute time.Time) (Tokens, error) {
	t, now := Tokens{newToken(accessPrefix, 32), newToken(refreshPrefix, 32), s.cfg.AccessToken}, time.Now()
	return t, store{tx}.setTokens(ctx, id, hash(t.Access), hash(t.Refresh), replaced, now,
		earliest(now.Add(s.cfg.AccessToken), absolute), earliest(now.Add(s.cfg.Idle), absolute))
}

var errRefresh = problem.BadRequest("INVALID_REFRESH_TOKEN", "Invalid refresh token")

// Refresh replaces both tokens of a program. When somebody comes with a refresh token that was replaced before, it was
// probably stolen, and the session ends.
func (s *Sessions) Refresh(ctx context.Context, token string) (Tokens, error) {
	if !strings.HasPrefix(token, refreshPrefix) {
		return Tokens{}, errRefresh
	}
	var tokens Tokens
	found := false
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		session, err := store{tx}.lockRefreshed(ctx, hash(token))
		if err != nil || session == nil {
			return err
		}
		found = true
		tokens, err = s.issue(ctx, tx, session.ID, hash(token), session.AbsoluteExpiresAt)
		return err
	})
	if err != nil || found {
		return tokens, err
	}
	reused, err := store{s.db}.revokeReused(ctx, hash(token), reuseGrace)
	if err != nil {
		return Tokens{}, err
	}
	if reused {
		slog.Warn("a refresh token was used again; its session is ended")
	}
	return Tokens{}, errRefresh
}

// find returns the session of a browser or of a program, or nil.
func (s *Sessions) find(ctx context.Context, token string) (*session, error) {
	client := browser
	if strings.HasPrefix(token, accessPrefix) {
		client = program
	} else if !strings.HasPrefix(token, browserPrefix) {
		return nil, nil
	}
	found, err := store{s.db}.findSession(ctx, hash(token), client)
	if err != nil || found == nil {
		return nil, err
	}
	if now := time.Now(); now.Sub(found.LastSeenAt) >= touchInterval {
		err = store{s.db}.touchSession(ctx, found.ID, now, earliest(now.Add(s.cfg.Idle), found.AbsoluteExpiresAt))
	}
	return found, err
}

// Revoke ends the session of a token. It returns nil when there is none.
func (s *Sessions) Revoke(ctx context.Context, token, reason string) (*Ended, error) {
	if token == "" {
		return nil, nil
	}
	return store{s.db}.revokeSession(ctx, hash(token), reason)
}

// RevokeAll ends all sessions of a user but one, or all when keep is nil.
func (s *Sessions) RevokeAll(ctx context.Context, tx pg.DB, userID uuid.UUID, keep *uuid.UUID, reason string) error {
	return store{tx}.revokeSessions(ctx, userID, keep, reason)
}

// RevokeOfProvider ends sessions because somebody signed out at the provider: those of the provider's session sid, or
// without it those of the subject. Sessions that began after the given moment are not meant.
func (s *Sessions) RevokeOfProvider(ctx context.Context, provider, subject, sid string, before time.Time) error {
	return store{s.db}.revokeOfProvider(ctx, provider, subject, sid, before)
}

// DeleteEnded removes sessions that ended a while ago.
func (s *Sessions) DeleteEnded(ctx context.Context) error {
	n, err := store{s.db}.deleteEndedSessions(ctx, time.Now().Add(-s.cfg.Retention))
	if n > 0 {
		slog.Info("ended sessions deleted", "count", n)
	}
	return err
}
