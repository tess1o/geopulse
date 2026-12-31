package auth

import (
	"context"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

// Invitation lets one person register, also when registration is switched off.
type Invitation struct {
	ID        uuid.UUID
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
	Status    string // see below
	UsedAt    *time.Time
	RevokedAt *time.Time

	CreatedBy    *uuid.UUID
	CreatorEmail *string
	CreatorName  *string
	UsedBy       *uuid.UUID
	UserEmail    *string
	UserName     *string
}

var invitationStatuses = []string{pending, "USED", "EXPIRED", "REVOKED"}

func (s *Service) invite(ctx context.Context, by uuid.UUID, expires *time.Time, ip string) (*Invitation, error) {
	if expires == nil {
		expires = new(time.Now().Add(7 * 24 * time.Hour))
	}
	if expires.Before(time.Now()) {
		return nil, problem.BadRequest("INVALID_INVITATION", "Expiration date must be in the future")
	}
	i := &Invitation{ID: uuid.New(), Token: newToken("", 48), ExpiresAt: expires.UTC(), CreatedBy: &by}
	return i, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).insertInvitation(ctx, i); err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by, Action: "INVITATION_CREATED", Target: "INVITATION", TargetID: i.ID.String(), IP: ip,
			Details: map[string]any{"invitationId": i.ID, "expiresAt": i.ExpiresAt}})
	})
}

func (s *Service) revokeInvitation(ctx context.Context, by, id uuid.UUID, ip string) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		revoked, err := store{tx}.revokeInvitation(ctx, id)
		if err != nil {
			return err
		}
		if !revoked {
			return problem.BadRequest("INVALID_INVITATION", "There is no such invitation, or it is used or revoked already")
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by, Action: "INVITATION_REVOKED", Target: "INVITATION", TargetID: id.String(), IP: ip,
			Details: map[string]any{"invitationId": id}})
	})
}

func (s *Service) invitationStatus(ctx context.Context, token string) (string, error) {
	status, err := store{s.db}.invitationStatus(ctx, token, false)
	if err == nil && status == "" {
		err = problem.NotFound("INVITATION_NOT_FOUND", "Invalid invitation token")
	}
	return status, err
}

// registerInvited creates the account of somebody an administrator has invited, also when registration is switched off.
func (s *Service) registerInvited(ctx context.Context, token string, n user.New) (*user.Profile, error) {
	if status, err := s.invitationStatus(ctx, token); err != nil {
		return nil, err
	} else if status != pending {
		return nil, errInvitation(status)
	}
	return s.users.CreateIn(ctx, n, func(tx pg.DB, userID uuid.UUID) error {
		// Somebody else may have used it in the meantime.
		if status, err := (store{tx}).invitationStatus(ctx, token, true); err != nil {
			return err
		} else if status != pending {
			return errInvitation(status)
		}
		return store{tx}.useInvitation(ctx, token, userID)
	})
}

const pending = "PENDING"

var invitationTexts = map[string]string{pending: "Invitation is valid and ready to use", "USED": "This invitation has already been used",
	"EXPIRED": "This invitation has expired", "REVOKED": "This invitation has been revoked"}

func errInvitation(status string) error {
	return problem.BadRequest("INVALID_INVITATION", invitationTexts[status]).With(map[string]any{"status": status})
}

func invitationMessage(status string) problem.Message {
	return problem.Message{Key: "invitations.status." + strings.ToLower(status), Parameters: map[string]any{}, Fallback: invitationTexts[status]}
}
