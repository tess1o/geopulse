package auth

import (
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/user"
)

// programResponse has the tokens of a program that signs in, and the profile of the user in fields that differ a little
// from those a browser gets.
type programResponse struct {
	ID              uuid.UUID            `json:"id"`
	Email           string               `json:"email"`
	Role            string               `json:"role"`
	DemoMode        bool                 `json:"demoMode"`
	CanViewAdmin    bool                 `json:"canViewAdmin"`
	AdminReadOnly   bool                 `json:"adminReadOnly"`
	FullName        *string              `json:"fullName"`
	Avatar          *string              `json:"avatar"`
	Timezone        string               `json:"timezone"`
	AccessToken     string               `json:"accessToken"`
	RefreshToken    string               `json:"refreshToken"`
	ExpiresIn       int                  `json:"expiresIn"`
	CreatedAt       *time.Time           `json:"createdAt"`
	HasPassword     bool                 `json:"hasPassword"`
	UIPreferences   map[string]any       `json:"uiPreferences"`
	TimelineDisplay user.DisplaySettings `json:"timelineDisplay"`
}

func newProgramResponse(p *user.Profile, t Tokens) programResponse {
	return programResponse{p.UserID, p.Email, p.Role, p.DemoMode, p.CanViewAdmin, p.AdminReadOnly, p.FullName, p.Avatar, p.Timezone,
		t.Access, t.Refresh, int(t.ExpiresIn.Seconds()), p.CreatedAt, p.HasPassword, p.UIPreferences, p.TimelineDisplay}
}

type tokenResponse struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"userId"`
	UserEmail  string     `json:"userEmail"`
	Name       string     `json:"name"`
	Preview    string     `json:"preview"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	RevokedBy  *uuid.UUID `json:"revokedBy"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	LastUsedIP *string    `json:"lastUsedIp"`
	Status     string     `json:"status"`
	Scopes     []string   `json:"scopes"`
}

func newTokenResponse(t *Token) tokenResponse {
	return tokenResponse{t.ID, t.UserID, t.UserEmail, t.Name, t.Preview, t.CreatedAt, t.ExpiresAt, t.RevokedAt, t.RevokedBy, t.LastUsedAt, t.LastUsedIP,
		t.Status, strings.Split(t.Scopes, ",")}
}

var tokenStatuses = []string{"ACTIVE", "REVOKED", "EXPIRED"}

type person struct {
	ID       uuid.UUID `json:"id"`
	Email    *string   `json:"email"`
	FullName *string   `json:"fullName"`
}

type invitationResponse struct {
	ID        uuid.UUID  `json:"id"`
	Token     string     `json:"token"`
	CreatedBy *person    `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	Status    string     `json:"status"`
	UsedAt    *time.Time `json:"usedAt"`
	UsedBy    *person    `json:"usedBy"`
	RevokedAt *time.Time `json:"revokedAt"`
}

func newInvitationResponse(i *Invitation) invitationResponse {
	who := func(id *uuid.UUID, email, name *string) *person {
		if id == nil {
			return nil
		}
		return &person{*id, email, name}
	}
	return invitationResponse{i.ID, i.Token, who(i.CreatedBy, i.CreatorEmail, i.CreatorName), i.CreatedAt, i.ExpiresAt, i.Status, i.UsedAt,
		who(i.UsedBy, i.UserEmail, i.UserName), i.RevokedAt}
}
