package auth

import (
	"github.com/tess1o/geopulse/backend-go/internal/user"
	"github.com/tess1o/geopulse/backend-go/internal/web"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema LoginRequest
type credentials struct {
	Email    string `json:"email" example:"user@example.com"`
	Password string `json:"password" example:"correct-horse-battery"`
}

//openapi:schema DemoLoginRequest
type demoRequest struct {
	PersonaID string `json:"personaId"`
}

//openapi:schema TokenRefreshRequest
type refreshRequest struct {
	RefreshToken string `json:"refreshToken" example:"eyJhbGciOiJSUzI1NiJ9.refresh-token"`
}

func (q *refreshRequest) Validate(c *problem.Check) {
	c.NotBlank("refreshToken", q.RefreshToken, "Refresh token is required")
}

//openapi:schema MobileSessionExchangeRequest
type codeRequest struct {
	SessionCode string `json:"sessionCode" example:"k3J9xQ2mP7"`
}

func (q *codeRequest) Validate(c *problem.Check) {
	c.NotBlank("sessionCode", q.SessionCode, "sessionCode is required")
}

//openapi:schema CreateApiTokenRequest
type createTokenRequest struct {
	Name      string     `json:"name" example:"Home dashboard"`
	ExpiresAt *time.Time `json:"expiresAt" example:"2026-12-31T23:59:59Z"`
	// What the token may do: `all`, or any of `read`, `write`, `gps:ingest`, `export`, `import`. `all` cannot be combined with other scopes. Scopes cannot
	// be changed later.
	Scopes []string `json:"scopes" example:"[\"read\", \"gps:ingest\"]"`
}

func (q *createTokenRequest) Validate(c *problem.Check) {
	c.MaxLength("name", q.Name, 120, "Token name cannot exceed 120 characters")
	c.NotEmpty("scopes", len(q.Scopes), "Choose at least one scope")
}

//openapi:schema UpdateApiTokenRequest
type updateTokenRequest struct {
	Name      string     `json:"name" example:"Nightly export job"`
	ExpiresAt *time.Time `json:"expiresAt" example:"2026-12-31T23:59:59Z"`
}

func (q *updateTokenRequest) Validate(c *problem.Check) {
	c.NotBlank("name", q.Name, "Token name is required")
	c.MaxLength("name", q.Name, 120, "Token name cannot exceed 120 characters")
}

//openapi:schema CreateInvitationRequest
type inviteRequest struct {
	ExpiresAt *time.Time `json:"expiresAt" example:"2025-07-01T00:00:00Z"`
}

type invitationPath struct{ Token string }

func (q *invitationPath) Read(p *web.Parameters) {
	p.Path("token", &q.Token, "Invitation token from the invitation link.")
}

//openapi:schema InvitationRegisterRequest
type invitationRegistration struct {
	user.Registration
}

func (q *invitationRegistration) Validate(c *problem.Check) { q.Registration.Validate(c) }

type invitedRegistration struct {
	invitationPath
	Body invitationRegistration
}

func (q *invitedRegistration) Read(p *web.Parameters) {
	q.invitationPath.Read(p)
	p.Body(&q.Body)
}

type scopeQuery struct{ Scope string }

func (q *scopeQuery) Read(p *web.Parameters) {
	p.Query("scope", &q.Scope, "Only active tokens with this scope.", "gps:ingest")
}

type tokenPath struct{ ID uuid.UUID }

func (q *tokenPath) Read(p *web.Parameters) { p.Path("id", &q.ID, "API token ID.") }

type editToken struct {
	tokenPath
	Body updateTokenRequest
}

func (q *editToken) Read(p *web.Parameters) {
	q.tokenPath.Read(p)
	p.Body(&q.Body)
}

type tokenPage struct {
	web.Page
	Owner  *uuid.UUID
	Status *tokenStatus
}

func (q *tokenPage) Read(p *web.Parameters) {
	q.Size = 50
	p.Query("page", &q.Number, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, from 1 to 200. Defaults to 50.")
	p.QueryWith("userId", &q.Owner, func(text string) error {
		if err := pageFilterError(&q.Page); err != nil {
			return err
		}
		id, err := uuid.Parse(text)
		if err != nil {
			return problem.NotFound("NOT_FOUND", "Invalid value for userId")
		}
		q.Owner = &id
		return nil
	}, "Only tokens owned by this user.")
	p.QueryWith("status", &q.Status, readStatus(&q.Page, &q.Status, tokenStatuses), "Only tokens with this status: `ACTIVE`, `EXPIRED`, or `REVOKED`.", "ACTIVE")
}

func (q *tokenPage) Validate(c *problem.Check) { q.Page.Check(c, 200) }

type invitationPage struct {
	web.Page
	Status *invitationStatus
}

func (q *invitationPage) Read(p *web.Parameters) {
	q.Size = 50
	p.Query("page", &q.Number, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, from 1 to 200. Defaults to 50.")
	p.QueryWith("status", &q.Status, readStatus(&q.Page, &q.Status, invitationStatuses), "Only invitations with this status: `PENDING`, `USED`, `EXPIRED`, or `REVOKED`.", "PENDING")
}

func (q *invitationPage) Validate(c *problem.Check) { q.Page.Check(c, 200) }

func readStatus[T ~string](page *web.Page, dest **T, allowed []string) func(string) error {
	return func(text string) error {
		if err := pageFilterError(page); err != nil {
			return err
		}
		if !slices.Contains(allowed, text) {
			return problem.NotFound("NOT_FOUND", "Invalid value for status")
		}
		*dest = new(T(text))
		return nil
	}
}

type invitationID struct{ ID uuid.UUID }

func (q *invitationID) Read(p *web.Parameters) { p.Path("id", &q.ID, "Invitation ID.") }

func pageFilterError(page *web.Page) error {
	c := problem.Check{Query: true}
	page.Check(&c, 200)
	return c.Err()
}
