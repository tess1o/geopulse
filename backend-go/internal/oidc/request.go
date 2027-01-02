package oidc

import (
	"cmp"
	"net/http"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema OidcCallbackRequest
type callbackRequest struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

func (q *callbackRequest) Validate(c *problem.Check) {
	c.NotBlank("code", q.Code, "Authorization code is required")
	c.NotBlank("state", q.State, "State token is required")
}

//openapi:schema LinkAccountWithPasswordRequest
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

//openapi:schema InitiateOidcLinkingRequest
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

//openapi:schema UpdateOidcProviderRequest
type changedProvider struct {
	DisplayName  *string `json:"displayName" example:"Google"`
	Enabled      bool    `json:"enabled" example:"true"`
	ClientID     string  `json:"clientId" example:"geopulse-client-id"`
	ClientSecret string  `json:"clientSecret" example:"geopulse-client-secret"`
	DiscoveryURL string  `json:"discoveryUrl" example:"https://accounts.google.com/.well-known/openid-configuration"`
	Icon         *string `json:"icon" example:"pi pi-google"`
	Scopes       *string `json:"scopes" example:"openid profile email"`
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

//openapi:schema CreateOidcProviderRequest
type newProvider struct {
	Name         *string            `json:"name" example:"google"`
	DisplayName  *string            `json:"displayName" example:"Google"`
	Enabled      web.Optional[bool] `json:"enabled" example:"true"`
	ClientID     string             `json:"clientId" example:"geopulse-client-id"`
	ClientSecret string             `json:"clientSecret" example:"geopulse-client-secret"`
	DiscoveryURL string             `json:"discoveryUrl" example:"https://accounts.google.com/.well-known/openid-configuration"`
	Icon         *string            `json:"icon" example:"pi pi-google"`
	Scopes       *string            `json:"scopes" example:"openid profile email"`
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

type providerPath struct{ Provider string }

func (q *providerPath) Read(p *web.Parameters) {
	p.Path("provider", &q.Provider, "Provider name to unlink.", "google")
}

type providerName struct{ Name string }

func (q *providerName) Read(p *web.Parameters) {
	p.Path("name", &q.Name, "Provider name (identifier).", "google")
}

type redirectQuery struct {
	providerPath
	Redirect string
}

type loginQuery struct{ redirectQuery }

func (q *loginQuery) Read(p *web.Parameters) {
	q.Redirect = "/app/timeline"
	p.Path("provider", &q.Provider, "Provider name, as returned by `GET /api/v1/auth/oidc/providers`.", "google")
	p.Query("redirectUri", &q.Redirect, "Web app path to open after sign-in completes. Defaults to `/app/timeline`.", "/app/timeline")
}

type connectionQuery struct{ redirectQuery }

func (q *connectionQuery) Read(p *web.Parameters) {
	q.Redirect = "/app/profile"
	p.Path("provider", &q.Provider, "Provider name to link.", "google")
	p.Query("redirectUri", &q.Redirect, "Web app path to open after linking completes. Defaults to `/app/profile`.", "/app/profile")
}

type providerUpdate struct {
	providerName
	Body changedProvider
}

func (q *providerUpdate) Read(p *web.Parameters) {
	q.providerName.Read(p)
	p.Body(&q.Body)
}

//openapi:schema -
type logoutForm struct {
	Token string `json:"logout_token"`
}

type backchannelInput struct {
	providerPath
	Form   logoutForm
	writer http.ResponseWriter
}

func (q *backchannelInput) Read(p *web.Parameters) {
	p.Path("provider", &q.Provider, "Name of the OIDC provider as configured in GeoPulse.")
	p.Form("application/x-www-form-urlencoded", &q.Form, func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		q.Form.Token = r.PostFormValue("logout_token")
		q.writer = w
		return nil
	})
}
