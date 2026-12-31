package user

import (
	"context"
	"crypto/rand"
	"math/big"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Account is what administrators see of a user.
type Account struct {
	ID              uuid.UUID
	Email           string
	FullName        *string
	Role            string
	IsActive        bool
	EmailVerified   bool
	Avatar          *string
	Timezone        *string
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
	GpsPointsCount  *int64 // nil while the user is being deleted: it would take long, and is about to be zero
	LastGpsPointAt  *time.Time
	LinkedProviders []string
	HasPassword     bool
	Deletion        *Deletion `db:"-"`
}

// Search says which accounts to list.
type Search struct {
	Text          string
	SortBy        string // see sortable
	Descending    bool
	Offset, Limit int64
}

// Accounts returns a part of the users that were found, and how many there are.
func (s *Service) Accounts(ctx context.Context, q Search) ([]Account, int64, error) {
	if _, ok := sortable[q.SortBy]; !ok {
		return nil, 0, problem.BadRequest("BAD_REQUEST", "Unknown sort field")
	}
	st := store{s.db}
	total, err := st.countAccounts(ctx, q.Text)
	if err != nil {
		return nil, 0, err
	}
	accounts, err := st.accounts(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	return accounts, total, st.addDeletions(ctx, accounts)
}

func errNoUser() error { return problem.NotFound("ADMIN_USER_NOT_FOUND", "User not found") }

func (s *Service) Account(ctx context.Context, id uuid.UUID) (*Account, error) {
	st := store{s.db}
	account, err := st.account(ctx, id)
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, errNoUser()
	}
	one := []Account{*account}
	return &one[0], st.addDeletions(ctx, one)
}

// By is the administrator who changes something.
type By struct {
	ID uuid.UUID
	IP string
}

// change runs work for a user who exists and is not being deleted, and records it.
func (s *Service) change(ctx context.Context, by By, id uuid.UUID, work func(tx pg.DB, u *User) (action string, details map[string]any, err error)) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		if err := st.lock(ctx, lastAdministrator); err != nil {
			return err
		}
		u, err := st.byID(ctx, id)
		if err != nil {
			return err
		}
		if u == nil {
			return errNoUser()
		}
		if d, err := st.deletion(ctx, id); err != nil {
			return err
		} else if d.pending() {
			return problem.Conflict("USER_DELETION_IN_PROGRESS", "The user is being deleted")
		}
		action, details, err := work(tx, u)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by.ID, Action: action, Target: "USER", TargetID: id.String(), Details: details, IP: by.IP})
	})
}

// SetActive lets a user in, or locks them out at once.
func (s *Service) SetActive(ctx context.Context, by By, id uuid.UUID, active bool) error {
	if id == by.ID && !active {
		return problem.BadRequest("ADMIN_SELF_DISABLE_FORBIDDEN", "Cannot disable your own account")
	}
	return s.change(ctx, by, id, func(tx pg.DB, _ *User) (string, map[string]any, error) {
		action := "USER_ENABLED"
		if !active {
			action = "USER_DISABLED"
			if err := (store{tx}).keepAdministrator(ctx, id); err != nil {
				return "", nil, err
			}
			if err := s.sessions.RevokeAll(ctx, tx, id, nil, "USER_DISABLED"); err != nil {
				return "", nil, err
			}
		}
		return action, map[string]any{"enabled": active}, store{tx}.setActive(ctx, id, active)
	})
}

func (s *Service) SetRole(ctx context.Context, by By, id uuid.UUID, role string) error {
	return s.change(ctx, by, id, func(tx pg.DB, u *User) (string, map[string]any, error) {
		if role != administrator {
			if err := (store{tx}).keepAdministrator(ctx, id); err != nil {
				return "", nil, err
			}
		}
		return "USER_ROLE_CHANGED", map[string]any{"oldRole": u.Role, "newRole": role}, store{tx}.setRole(ctx, id, role)
	})
}

// ResetPassword gives a user a new password, which it returns, and signs them out everywhere.
func (s *Service) ResetPassword(ctx context.Context, by By, id uuid.UUID) (string, error) {
	temporary := temporaryPassword(12)
	hash, err := password.Hash(ctx, temporary)
	if err != nil {
		return "", err
	}
	return temporary, s.change(ctx, by, id, func(tx pg.DB, _ *User) (string, map[string]any, error) {
		if err := (store{tx}).setPassword(ctx, id, hash); err != nil {
			return "", nil, err
		}
		return "USER_PASSWORD_RESET", map[string]any{}, s.sessions.RevokeAll(ctx, tx, id, nil, "PASSWORD_RESET")
	})
}

// temporaryPassword has no letters and digits that look like others.
func temporaryPassword(length int) string {
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
	text := make([]byte, length)
	for i := range text {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(letters)))) // never fails
		text[i] = letters[n.Int64()]
	}
	return string(text)
}

// Delete lets a user be deleted in the background. Asking for it again changes nothing.
func (s *Service) Delete(ctx context.Context, by By, id uuid.UUID) (*Deletion, error) {
	if id == by.ID {
		return nil, problem.BadRequest("ADMIN_SELF_DELETE_FORBIDDEN", "Cannot delete your own account")
	}
	var deletion *Deletion
	return deletion, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		u, err := store{tx}.byID(ctx, id)
		if err != nil {
			return err
		}
		if u == nil {
			return errNoUser()
		}
		var begun bool
		if deletion, begun, err = s.requestDeletion(ctx, tx, u, by.ID); err != nil || !begun {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by.ID, Action: "USER_DELETION_REQUESTED", Target: "USER", TargetID: id.String(),
			Details: map[string]any{"email": u.Email}, IP: by.IP})
	})
}

func errNoDeletion() error {
	return problem.NotFound("USER_DELETION_NOT_FOUND", "User deletion not found")
}

// Deletion returns how far the deletion of a user is. It is known after the user is gone as well.
func (s *Service) Deletion(ctx context.Context, id uuid.UUID) (*Deletion, error) {
	d, err := store{s.db}.deletion(ctx, id)
	if err == nil && d == nil {
		err = errNoDeletion()
	}
	return d, err
}

// RetryDeletion goes on with a deletion that was given up.
func (s *Service) RetryDeletion(ctx context.Context, id uuid.UUID) (*Deletion, error) {
	var d *Deletion
	return d, pg.InTx(ctx, s.db, func(tx pg.DB) (err error) {
		if d, err = (store{tx}).lockDeletion(ctx, id); err != nil {
			return err
		}
		if d == nil {
			return errNoDeletion()
		}
		if d.Status != failed {
			return problem.Conflict("USER_DELETION_NOT_RETRYABLE", "Only a failed deletion can be retried")
		}
		if d.Status = running; d.Phase == nil {
			d.Status = queued
		}
		d.Attempts = 0
		return store{tx}.saveDeletion(ctx, d, 0)
	})
}
