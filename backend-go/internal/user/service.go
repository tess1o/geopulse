// Package user manages accounts: registration, the profile, preferences, passwords and avatars.
package user

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// Sessions signs people out.
type Sessions interface {
	// RevokeAll ends all sessions of a user but one, or all when keep is nil.
	RevokeAll(ctx context.Context, tx pg.DB, userID uuid.UUID, keep *uuid.UUID, reason string) error
}

type Service struct {
	db       *pg.Pool
	cfg      *config.Config
	settings *settings.Store
	sessions Sessions
	// welcome adds what a new user begins with, in the transaction that creates the user.
	welcome func(ctx context.Context, tx pg.DB, userID uuid.UUID) error
}

func NewService(db *pg.Pool, cfg *config.Config, settings *settings.Store, sessions Sessions,
	welcome func(context.Context, pg.DB, uuid.UUID) error) *Service {
	return &Service{db, cfg, settings, sessions, welcome}
}

// Find returns nil when there is no such user.
func (s *Service) Find(ctx context.Context, id uuid.UUID) (*User, error) {
	return store{s.db}.byID(ctx, id)
}

// FindByEmail returns nil when there is no such user.
func (s *Service) FindByEmail(ctx context.Context, email string) (*User, error) {
	if strings.TrimSpace(email) == "" || strings.ContainsRune(email, 0) { // PostgreSQL text cannot hold it
		return nil, nil
	}
	return store{s.db}.byEmail(ctx, email)
}

// IDOf returns nil when nobody has this address.
func (s *Service) IDOf(ctx context.Context, email string) (*uuid.UUID, error) {
	u, err := s.FindByEmail(ctx, email)
	if err != nil || u == nil {
		return nil, err
	}
	return &u.ID, nil
}

// New is an account to be created.
type New struct {
	Email         string
	EmailVerified bool
	Password      string // or "" when the user signs in with a provider
	FullName      *string
	Avatar        *string
	Timezone      string
	Language      string
}

func (s *Service) Register(ctx context.Context, n New) (*Profile, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if !v.Bool("auth.registration.enabled") || !v.Bool("auth.password-registration.enabled") {
		return nil, problem.Forbidden("PASSWORD_REGISTRATION_DISABLED", "Password registration is disabled")
	}
	return s.CreateIn(ctx, n, func(pg.DB, uuid.UUID) error { return nil })
}

// CreateIn creates an account in one transaction with other work, for example using up an invitation. It does not ask
// whether registration is allowed.
func (s *Service) CreateIn(ctx context.Context, n New, work func(tx pg.DB, userID uuid.UUID) error) (*Profile, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	u := &User{ID: uuid.New(), Email: n.Email, EmailVerified: n.EmailVerified, FullName: n.FullName, Avatar: n.Avatar, Timezone: timezone(n.Timezone),
		UI: map[string]any{"distanceUnit": v.String("system.user.default-distance-unit"),
			"temperatureUnit": v.String("system.user.default-temperature-unit"), "language": language(n.Language)}}
	if n.Password != "" { // before the transaction, because it takes a while
		if u.PasswordHash, err = password.Hash(ctx, n.Password); err != nil {
			return nil, err
		}
	}
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		// Two people who register at the same moment must not both be the first, or have the same address.
		if err := st.lock(ctx, firstAdministrator); err != nil {
			return err
		}
		if taken, err := st.byEmail(ctx, n.Email); err != nil {
			return err
		} else if taken != nil {
			return problem.Conflict("USER_REGISTRATION_CONFLICT", "An account with this email already exists")
		}
		if u.Role, err = s.firstRole(ctx, st, n.Email); err != nil {
			return err
		}
		if err := st.insert(ctx, u, s.cfg.CoverageByDefault); err != nil {
			return err
		}
		if err := s.welcome(ctx, tx, u.ID); err != nil {
			return err
		}
		return work(tx, u.ID)
	})
	if err != nil {
		return nil, err
	}
	return s.Profile(ctx, u.ID)
}

// Ensure makes sure that an account exists and has these values, without administrator rights. It is for demo users.
func (s *Service) Ensure(ctx context.Context, n New, ui map[string]any) error {
	u, err := s.FindByEmail(ctx, n.Email)
	if err != nil {
		return err
	}
	if u == nil {
		if _, err := s.CreateIn(ctx, n, func(pg.DB, uuid.UUID) error { return nil }); err != nil {
			return err
		}
		if u, err = s.FindByEmail(ctx, n.Email); err != nil {
			return err
		}
	}
	hash, err := password.Hash(ctx, n.Password)
	if err != nil {
		return err
	}
	u.FullName, u.Timezone, u.UI = n.FullName, timezone(n.Timezone), patch(u.UI, ui)
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).update(ctx, u); err != nil {
			return err
		}
		if err := (store{tx}).setPassword(ctx, u.ID, hash); err != nil {
			return err
		}
		return store{tx}.enableAsUser(ctx, u.ID)
	})
}

// firstRole decides whether a new user is an administrator.
func (s *Service) firstRole(ctx context.Context, st store, email string) (string, error) {
	if admin := s.cfg.Admin.Email; admin != "" {
		if strings.EqualFold(admin, email) {
			return administrator, nil
		}
		return plain, nil
	}
	if s.cfg.Demo.Enabled || !s.cfg.Admin.FirstUser {
		return plain, nil
	}
	users, _, err := st.counts(ctx)
	if err != nil || users > 0 {
		return plain, err
	}
	return administrator, nil
}

const (
	plain         = "USER"
	administrator = "ADMIN"
)

// Bootstrap makes sure at the start that there is an administrator, if it is clear who that is.
func (s *Service) Bootstrap(ctx context.Context) error {
	email := s.cfg.Admin.Email
	if email == "" && (s.cfg.Demo.Enabled || !s.cfg.Admin.FirstUser) {
		return nil
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		if err := st.lock(ctx, firstAdministrator); err != nil {
			return err
		}
		if email != "" {
			u, err := st.byEmail(ctx, email)
			if err != nil || u == nil || u.Role == administrator {
				return err
			}
			return st.promote(ctx, u.ID)
		}
		users, admins, err := st.counts(ctx)
		if err != nil || users == 0 || admins > 0 {
			return err
		}
		if users > 1 {
			slog.Warn("there is no administrator, and it is not clear who should be one; set GEOPULSE_ADMIN_EMAIL and restart", "users", users)
			return nil
		}
		id, err := st.onlyUser(ctx)
		if err != nil {
			return err
		}
		return st.promote(ctx, id)
	})
}

// PromoteConfigured makes the user with the configured address an administrator when they sign in.
func (s *Service) PromoteConfigured(ctx context.Context, u *User) error {
	if s.cfg.Admin.Email == "" || u.Role == administrator || !strings.EqualFold(s.cfg.Admin.Email, u.Email) {
		return nil
	}
	u.Role = administrator
	return store{s.db}.promote(ctx, u.ID)
}

var errWrongPassword = func() error { return problem.BadRequest("INVALID_PASSWORD", "Invalid password") }

// ChangePassword signs out all other sessions. Users who have signed in only with a provider so far have no old password.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, session *uuid.UUID, old, new string) error {
	u, err := s.Find(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash != "" {
		if ok, err := password.Matches(ctx, old, u.PasswordHash); err != nil {
			return err
		} else if !ok {
			return errWrongPassword()
		}
	}
	hash, err := password.Hash(ctx, new)
	if err != nil {
		return err
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).setPassword(ctx, userID, hash); err != nil {
			return err
		}
		return s.sessions.RevokeAll(ctx, tx, userID, session, "PASSWORD_CHANGED")
	})
}

// DeleteAccount lets users delete themselves. They confirm it with their password, or without one with their address.
func (s *Service) DeleteAccount(ctx context.Context, userID uuid.UUID, text, email, ip string) (*Deletion, error) {
	u, err := s.Find(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.PasswordHash != "" {
		if ok, err := password.Matches(ctx, text, u.PasswordHash); err != nil {
			return nil, err
		} else if !ok {
			return nil, errWrongPassword()
		}
	} else if !strings.EqualFold(strings.TrimSpace(email), u.Email) {
		return nil, problem.BadRequest("BAD_REQUEST", "The email address is not the one of this account")
	}
	var deletion *Deletion
	err = pg.InTx(ctx, s.db, func(tx pg.DB) (err error) {
		if deletion, _, err = s.requestDeletion(ctx, tx, u, userID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Action: "USER_DELETION_REQUESTED", Target: "USER", TargetID: userID.String(),
			Details: map[string]any{"email": u.Email, "requestedByUser": true}, IP: ip})
	})
	return deletion, err
}

// requestDeletion returns the deletion, and whether it is new.
func (s *Service) requestDeletion(ctx context.Context, tx pg.DB, u *User, by uuid.UUID) (d *Deletion, begun bool, err error) {
	st := store{tx}
	if err := st.lock(ctx, lastAdministrator); err != nil {
		return nil, false, err
	}
	if d, err = st.deletion(ctx, u.ID); err != nil || d.pending() {
		return d, false, err
	}
	if err := st.keepAdministrator(ctx, u.ID); err != nil {
		return nil, false, err
	}
	if err := st.queueDeletion(ctx, u.ID, u.Email, by); err != nil {
		return nil, false, err
	}
	if err := s.sessions.RevokeAll(ctx, tx, u.ID, nil, "USER_DELETED"); err != nil {
		return nil, false, err
	}
	d, err = st.deletion(ctx, u.ID)
	return d, true, err
}

// timezone returns UTC for a zone that is missing or unknown. Browsers still send the old name of Kyiv.
func timezone(name string) string {
	name = strings.TrimSpace(name)
	if name == "Europe/Kiev" {
		return "Europe/Kyiv"
	}
	if _, err := zone.Load(name); err != nil {
		return "UTC"
	}
	return name
}

// Zone is the time zone in which a user lives, or UTC when nobody knows it.
func (s *Service) Zone(ctx context.Context, userID uuid.UUID) (*time.Location, error) {
	name, err := (store{s.db}).timezone(ctx, userID)
	return zone.OrUTC(name), err
}
