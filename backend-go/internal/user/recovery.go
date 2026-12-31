package user

import (
	"context"
	"errors"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Recovery is what somebody with access to the server wants to do for an administrator who cannot sign in.
type Recovery struct {
	Email    string
	Password string // or "" to make one
	Promote  bool   // also when the user is no administrator
	Activate bool   // when the account is disabled
}

type Recovered struct {
	UserID              uuid.UUID
	Email, Temporary    string // the password that was made, or ""
	Promoted, Activated bool
}

// Recover sets a new password and signs the user out everywhere.
func (s *Service) Recover(ctx context.Context, r Recovery) (*Recovered, error) {
	u, err := s.FindByEmail(ctx, strings.TrimSpace(r.Email))
	switch {
	case err != nil:
		return nil, err
	case u == nil:
		return nil, errors.New("User not found: " + strings.TrimSpace(r.Email))
	case u.Role != administrator && !r.Promote:
		return nil, errors.New("Target user is not an admin. Pass --promote to promote and reset this account.")
	}
	done := &Recovered{UserID: u.ID, Email: u.Email}
	text := r.Password
	switch {
	case text == "":
		text = temporaryPassword(16)
		done.Temporary = text
	case strings.TrimSpace(text) == "":
		return nil, errors.New("Password must not be blank")
	case len([]rune(text)) < 6:
		return nil, errors.New("Password must be at least 6 characters")
	}
	hash, err := password.Hash(ctx, text)
	if err != nil {
		return nil, err
	}
	return done, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		if u.Role != administrator {
			done.Promoted = true
			if err := st.setRole(ctx, u.ID, administrator); err != nil {
				return err
			}
		}
		if r.Activate {
			if done.Activated, err = st.activate(ctx, u.ID); err != nil {
				return err
			}
		}
		if err := st.setPassword(ctx, u.ID, hash); err != nil {
			return err
		}
		return s.sessions.RevokeAll(ctx, tx, u.ID, nil, "PASSWORD_RESET")
	})
}
