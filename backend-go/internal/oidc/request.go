package oidc

import (
	"cmp"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type callbackRequest struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

func (q *callbackRequest) Validate(c *problem.Check) {
	c.NotBlank("code", q.Code, "Authorization code is required")
	c.NotBlank("state", q.State, "State token is required")
}

type passwordRequest struct {
	Email        string `json:"email"`
	Password     string `json:"password"`
	Provider     string `json:"provider"`
	LinkingToken string `json:"linkingToken"`
}

func (q *passwordRequest) Validate(c *problem.Check) {
	c.NotBlank("email", q.Email, "Email is required")
	c.Email("email", q.Email, "Invalid email format")
	c.NotBlank("password", q.Password, "Password is required")
	c.NotBlank("provider", q.Provider, "Provider name is required")
	c.NotBlank("linkingToken", q.LinkingToken, "Linking token is required")
}

type providerRequest struct {
	VerificationProvider string `json:"verificationProvider"`
	NewProvider          string `json:"newProvider"`
	LinkingToken         string `json:"linkingToken"`
}

func (q *providerRequest) Validate(c *problem.Check) {
	c.NotBlank("verificationProvider", q.VerificationProvider, "Verification provider is required")
	c.NotBlank("newProvider", q.NewProvider, "New provider is required")
	c.NotBlank("linkingToken", q.LinkingToken, "Linking token is required")
}

// changedProvider changes a provider. Without a secret the old one stays.
type changedProvider struct {
	DisplayName  *string `json:"displayName"`
	Enabled      bool    `json:"enabled"`
	ClientID     string  `json:"clientId"`
	ClientSecret string  `json:"clientSecret"`
	DiscoveryURL string  `json:"discoveryUrl"`
	Icon         *string `json:"icon"`
	Scopes       *string `json:"scopes"`
}

func (q *changedProvider) Validate(c *problem.Check) {
	c.NotBlank("displayName", text(q.DisplayName), "Display name is required")
	c.Length("displayName", q.DisplayName, 2, 100, "Display name must be between 2 and 100 characters")
	c.NotBlank("clientId", q.ClientID, "Client ID is required")
	c.MaxLength("clientId", q.ClientID, 255, "Client ID must not exceed 255 characters")
	c.NotBlank("discoveryUrl", q.DiscoveryURL, "Discovery URL is required")
	c.MaxLength("discoveryUrl", q.DiscoveryURL, 500, "Discovery URL must not exceed 500 characters")
	c.MaxLength("icon", text(q.Icon), 100, "Icon must not exceed 100 characters")
	c.MaxLength("scopes", text(q.Scopes), 255, "Scopes must not exceed 255 characters")
}

func (q *changedProvider) provider() *provider {
	return &provider{DisplayName: text(q.DisplayName), Enabled: q.Enabled, ClientID: q.ClientID, Secret: q.ClientSecret, DiscoveryURL: q.DiscoveryURL, Icon: text(q.Icon),
		Scopes: cmp.Or(text(q.Scopes), usualScopes)}
}

// newProvider adds a provider, which is on unless the request says something else.
type newProvider struct {
	Name         *string            `json:"name"`
	DisplayName  *string            `json:"displayName"`
	Enabled      web.Optional[bool] `json:"enabled"`
	ClientID     string             `json:"clientId"`
	ClientSecret string             `json:"clientSecret"`
	DiscoveryURL string             `json:"discoveryUrl"`
	Icon         *string            `json:"icon"`
	Scopes       *string            `json:"scopes"`
}

func (q *newProvider) common() *changedProvider {
	enabled := !q.Enabled.Given
	if q.Enabled.Value != nil {
		enabled = *q.Enabled.Value
	}
	return &changedProvider{q.DisplayName, enabled, q.ClientID, q.ClientSecret, q.DiscoveryURL, q.Icon, q.Scopes}
}

func (q *newProvider) Validate(c *problem.Check) {
	c.NotBlank("name", text(q.Name), "Provider name is required")
	c.Pattern("name", q.Name, allowedName, "Provider name must be lowercase alphanumeric with hyphens")
	c.Length("name", q.Name, 2, 50, "Provider name must be between 2 and 50 characters")
	q.common().Validate(c)
	c.NotBlank("clientSecret", q.ClientSecret, "Client secret is required")
}

func (q *newProvider) provider() *provider {
	p := q.common().provider()
	p.Name = text(q.Name)
	return p
}
