package auth

import (
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type demoRequest struct {
	PersonaID string `json:"personaId"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

func (q *refreshRequest) Validate(c *problem.Check) {
	c.NotBlank("refreshToken", q.RefreshToken, "Refresh token is required")
}

type codeRequest struct {
	SessionCode string `json:"sessionCode"`
}

func (q *codeRequest) Validate(c *problem.Check) {
	c.NotBlank("sessionCode", q.SessionCode, "sessionCode is required")
}

type createTokenRequest struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Scopes    []string   `json:"scopes"`
}

func (q *createTokenRequest) Validate(c *problem.Check) {
	c.MaxLength("name", q.Name, 120, "Token name cannot exceed 120 characters")
	c.NotEmpty("scopes", len(q.Scopes), "Choose at least one scope")
}

type updateTokenRequest struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

func (q *updateTokenRequest) Validate(c *problem.Check) {
	c.NotBlank("name", q.Name, "Token name is required")
	c.MaxLength("name", q.Name, 120, "Token name cannot exceed 120 characters")
}
