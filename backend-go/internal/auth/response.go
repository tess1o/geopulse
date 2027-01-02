package auth

import (
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

//openapi:schema AuthResponse
type programResponse struct {
	ID              uuid.UUID            `json:"id" openapi:"as=string"`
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
	ExpiresIn       int64                `json:"expiresIn"`
	CreatedAt       *time.Time           `json:"createdAt"`
	HasPassword     bool                 `json:"hasPassword"`
	UIPreferences   user.UIPreferences   `json:"uiPreferences"`
	TimelineDisplay user.DisplaySettings `json:"timelineDisplay"`
}

func newProgramResponse(p *user.Profile, t Tokens) programResponse {
	return programResponse{p.UserID, p.Email, p.Role, p.DemoMode, p.CanViewAdmin, p.AdminReadOnly, p.FullName, p.Avatar, p.Timezone,
		t.Access, t.Refresh, int64(t.ExpiresIn.Seconds()), p.CreatedAt, p.HasPassword, p.UIPreferences, p.TimelineDisplay}
}

//openapi:schema ApiTokenResponse
type tokenResponse struct {
	ID         uuid.UUID   `json:"id"`
	UserID     uuid.UUID   `json:"userId"`
	UserEmail  string      `json:"userEmail"`
	Name       string      `json:"name"`
	Preview    string      `json:"preview"`
	CreatedAt  time.Time   `json:"createdAt"`
	ExpiresAt  *time.Time  `json:"expiresAt"`
	RevokedAt  *time.Time  `json:"revokedAt"`
	RevokedBy  *uuid.UUID  `json:"revokedBy"`
	LastUsedAt *time.Time  `json:"lastUsedAt"`
	LastUsedIP *string     `json:"lastUsedIp"`
	Status     tokenStatus `json:"status"`
	// What the token may do, e.g. `all` or `read`, `gps:ingest`.
	Scopes []string `json:"scopes"`
}

func newTokenResponse(t *Token) tokenResponse {
	return tokenResponse{t.ID, t.UserID, t.UserEmail, t.Name, t.Preview, t.CreatedAt, t.ExpiresAt, t.RevokedAt, t.RevokedBy, t.LastUsedAt, t.LastUsedIP,
		tokenStatus(t.Status), strings.Split(t.Scopes, ",")}
}

var tokenStatuses = []string{"ACTIVE", "REVOKED", "EXPIRED"}

//openapi:schema AdminUserInfo
type person struct {
	ID       uuid.UUID `json:"id"`
	Email    *string   `json:"email"`
	FullName *string   `json:"fullName"`
}

//openapi:schema InvitationResponse
type invitationResponse struct {
	ID        uuid.UUID        `json:"id"`
	Token     string           `json:"token"`
	CreatedBy *person          `json:"createdBy"`
	CreatedAt time.Time        `json:"createdAt"`
	ExpiresAt time.Time        `json:"expiresAt"`
	Status    invitationStatus `json:"status"`
	UsedAt    *time.Time       `json:"usedAt"`
	UsedBy    *person          `json:"usedBy"`
	RevokedAt *time.Time       `json:"revokedAt"`
}

func newInvitationResponse(i *Invitation) invitationResponse {
	who := func(id *uuid.UUID, email, name *string) *person {
		if id == nil {
			return nil
		}
		return &person{*id, email, name}
	}
	return invitationResponse{i.ID, i.Token, who(i.CreatedBy, i.CreatorEmail, i.CreatorName), i.CreatedAt, i.ExpiresAt, invitationStatus(i.Status), i.UsedAt,
		who(i.UsedBy, i.UserEmail, i.UserName), i.RevokedAt}
}

//openapi:schema BrowserAuthResponse
type BrowserResponse struct {
	User     *user.Profile `json:"user"`
	Redirect *string       `json:"redirectUri"`
}

//openapi:schema RefreshTokenResponse
type refreshResponse struct {
	Access    string  `json:"accessToken"`
	Refresh   string  `json:"refreshToken"`
	CSRF      *string `json:"csrfToken"`
	ExpiresIn int64   `json:"expiresIn"`
}

//openapi:schema LogoutResponse
type logoutResponse struct {
	// URL that also signs the user out of the OIDC provider, or null when there is nothing to do at the provider (password session, provider without an
	// end-session endpoint, or the feature is disabled).
	URL *string `json:"idpLogoutUrl" openapi:"nullable"`
}

//openapi:schema DemoPersonaResponse
type demoPersona struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

//openapi:schema AuthStatusResponse
type authStatus struct {
	PasswordRegistrationEnabled     bool          `json:"passwordRegistrationEnabled"`
	OidcRegistrationEnabled         bool          `json:"oidcRegistrationEnabled"`
	PasswordLoginEnabled            bool          `json:"passwordLoginEnabled"`
	OidcLoginEnabled                bool          `json:"oidcLoginEnabled"`
	AdminLoginBypassEnabled         bool          `json:"adminLoginBypassEnabled"`
	OidcAutoLaunchEnabled           bool          `json:"oidcAutoLaunchEnabled"`
	GuestRootRedirectToLoginEnabled bool          `json:"guestRootRedirectToLoginEnabled"`
	DemoModeEnabled                 bool          `json:"demoModeEnabled"`
	DemoAdminReadOnlyEnabled        bool          `json:"demoAdminReadOnlyEnabled"`
	DemoPersonas                    []demoPersona `json:"demoPersonas"`
}

//openapi:schema MobileAuthInitResponse
type mobileCodeResponse struct {
	Code     *string `json:"code"`
	Deeplink *string `json:"deeplinkUrl"`
}

//openapi:schema ValidateInvitationResponse
type inviteStatusResponse struct {
	Valid   bool             `json:"valid"`
	Status  invitationStatus `json:"status"`
	Message problem.Message  `json:"message"`
}

//openapi:schema CreateApiTokenResponse
type createdToken struct {
	API   tokenResponse `json:"apiToken"`
	Token string        `json:"token"`
}

//openapi:schema InvitationBaseUrlResponse
type baseURLResponse struct {
	URL string `json:"baseUrl"`
}

//openapi:schema CreateInvitationResponse
type createdInvitation struct {
	ID        uuid.UUID `json:"id"`
	Token     string    `json:"token"`
	URL       string    `json:"baseUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
}

//openapi:schema InvitationStatus
type invitationStatus string

const (
	invitationStatusPending invitationStatus = "PENDING"
	invitationStatusUsed    invitationStatus = "USED"
	invitationStatusExpired invitationStatus = "EXPIRED"
	invitationStatusRevoked invitationStatus = "REVOKED"
)

//openapi:schema ApiTokenStatus
type tokenStatus string

const (
	tokenStatusActive  tokenStatus = "ACTIVE"
	tokenStatusExpired tokenStatus = "EXPIRED"
	tokenStatusRevoked tokenStatus = "REVOKED"
)
