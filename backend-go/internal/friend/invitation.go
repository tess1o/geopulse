package friend

import (
	"context"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Invitation is a question to become friends.
type Invitation struct {
	SenderID         uuid.UUID `json:"senderId"`
	SenderName       string    `json:"senderName"`
	ReceiverID       uuid.UUID `json:"receiverId"`
	ReceiverName     string    `json:"receiverName"`
	ID               int64     `json:"id"`
	InvitationStatus string    `json:"invitationStatus"`
}

const (
	pending   = "PENDING"
	accepted  = "ACCEPTED"
	rejected  = "REJECTED"
	cancelled = "CANCELLED"
)

func errInvitation(detail string) error {
	return problem.BadRequest("INVALID_FRIEND_INVITATION", detail)
}

func (s *Service) Invite(ctx context.Context, userID uuid.UUID, email string) (invitation *Invitation, err error) {
	receiver, err := s.users.IDOf(ctx, email)
	switch {
	case err != nil:
		return nil, err
	case receiver == nil:
		return nil, problem.NotFound("FRIEND_INVITATION_RECIPIENT_NOT_FOUND", "Invitation recipient not found")
	case *receiver == userID:
		return nil, errInvitation("You cannot invite yourself")
	}
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		// Two people who invite each other at the same moment must not end up with two invitations.
		if err := st.lockPair(ctx, userID, *receiver); err != nil {
			return err
		}
		if connected, err := st.permissions(ctx, userID, *receiver); err != nil {
			return err
		} else if connected != nil {
			return errInvitation("You are friends already")
		}
		if waiting, err := st.hasPending(ctx, userID, *receiver); err != nil {
			return err
		} else if waiting {
			return errInvitation("There is already an invitation that waits for an answer")
		}
		id, err := st.insertInvitation(ctx, userID, *receiver)
		if err != nil {
			return err
		}
		invitation, err = st.invitation(ctx, id)
		return err
	})
	return invitation, err
}

// Answer accepts or rejects an invitation somebody has received, or cancels one they have sent.
func (s *Service) Answer(ctx context.Context, userID uuid.UUID, id int64, status string) (invitation *Invitation, err error) {
	with := map[string]any{"invitationId": id}
	err = pg.InTx(ctx, s.db, func(tx pg.DB) (err error) {
		st := store{tx}
		if err := st.lockInvitation(ctx, id); err != nil {
			return err
		}
		if invitation, err = st.invitation(ctx, id); err != nil {
			return err
		}
		if invitation == nil {
			return problem.NotFound("FRIEND_INVITATION_NOT_FOUND", "Invitation not found").With(with)
		}
		mayAnswer := invitation.ReceiverID
		if status == cancelled {
			mayAnswer = invitation.SenderID
		}
		switch {
		case mayAnswer != userID:
			return problem.Forbidden("FRIEND_INVITATION_ACCESS_DENIED", "This invitation is not yours").With(with)
		case invitation.InvitationStatus != pending:
			return problem.Conflict("FRIEND_INVITATION_WRONG_STATUS", "This invitation is not waiting for an answer any more").With(with)
		}
		invitation.InvitationStatus = status
		if err := st.setStatus(ctx, id, status); err != nil || status != accepted {
			return err
		}
		return st.connect(ctx, invitation.SenderID, invitation.ReceiverID)
	})
	if err != nil {
		return nil, err
	}
	return invitation, nil
}
