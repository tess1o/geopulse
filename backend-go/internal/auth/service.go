package auth

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

type Service struct {
	db       *pg.Pool
	cfg      *config.Config
	settings *settings.Store
	users    *user.Service
	sessions *Sessions
	demo     []persona
}

func NewService(db *pg.Pool, cfg *config.Config, settings *settings.Store, users *user.Service, sessions *Sessions) *Service {
	s := &Service{db: db, cfg: cfg, settings: settings, users: users, sessions: sessions}
	if cfg.Demo.Enabled {
		s.demo = personas()
	}
	return s
}

// verify returns the user with this password. It takes the same time whether or not the address is known.
func (s *Service) verify(ctx context.Context, email, text string) (*user.User, error) {
	u, err := s.users.FindByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	// Administrators must not be able to lock themselves out.
	bypass := u != nil && u.Role == "ADMIN" && v.Bool("auth.admin-login-bypass.enabled")
	if !bypass && !(v.Bool("auth.login.enabled") && v.Bool("auth.password-login.enabled")) {
		return nil, problem.Forbidden("PASSWORD_LOGIN_DISABLED", "Password login is currently disabled")
	}
	stored := ""
	if u != nil {
		stored = u.PasswordHash
	}
	if ok, err := password.Matches(ctx, text, stored); err != nil {
		return nil, err
	} else if !ok {
		return nil, problem.Unauthorized("INVALID_CREDENTIALS", "Invalid email or password")
	}
	return u, nil
}

// Admit checks that a user may sign in, however they did it, and returns their profile.
func (s *Service) Admit(ctx context.Context, u *user.User) (*user.Profile, error) {
	if !u.Active {
		return nil, problem.Forbidden("ACCESS_DENIED", "User account is disabled")
	}
	if err := s.users.PromoteConfigured(ctx, u); err != nil {
		return nil, err
	}
	return s.users.Profile(ctx, u.ID)
}

// SignIn starts a session of a browser. The one it had before, if any, ends.
func (s *Service) SignIn(ctx context.Context, u *user.User, o Origin, previous string) (profile *user.Profile, token string, err error) {
	if profile, err = s.Admit(ctx, u); err != nil {
		return nil, "", err
	}
	if _, err := s.sessions.Revoke(ctx, previous, "REPLACED"); err != nil {
		return nil, "", err
	}
	o.UserID = u.ID
	token, err = s.sessions.Create(ctx, o)
	return profile, token, err
}

func (s *Service) signInProgram(ctx context.Context, u *user.User, o Origin) (*user.Profile, Tokens, error) {
	profile, err := s.Admit(ctx, u)
	if err != nil {
		return nil, Tokens{}, err
	}
	o.UserID = u.ID
	tokens, err := s.sessions.CreateAPI(ctx, o)
	return profile, tokens, err
}

// newCode returns a code with which the app can sign in as the user, for a few seconds.
func (s *Service) newCode(ctx context.Context, userID uuid.UUID) (string, error) {
	if s.cfg.Mobile.DeepLink == "" {
		return "", nil
	}
	code, now := newToken("", 18), time.Now()
	return code, store{s.db}.insertCode(ctx, userID, code, now, now.Add(s.cfg.Mobile.CodeLifetime))
}

func (s *Service) exchangeCode(ctx context.Context, code string, o Origin) (*user.Profile, Tokens, error) {
	userID, err := store{s.db}.useCode(ctx, code)
	if err != nil {
		return nil, Tokens{}, err
	}
	if userID == nil {
		return nil, Tokens{}, problem.Gone("MOBILE_SESSION_CODE_INVALID", "Mobile session code is expired or invalid")
	}
	u, err := s.users.Find(ctx, *userID)
	if err != nil {
		return nil, Tokens{}, err
	}
	return s.signInProgram(ctx, u, o)
}

// DeleteOldCodes removes codes that were used or not used in time.
func (s *Service) DeleteOldCodes(ctx context.Context) error { return store{s.db}.deleteOldCodes(ctx) }
