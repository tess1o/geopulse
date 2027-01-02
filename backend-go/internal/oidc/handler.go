package oidc

import (
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/auth"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct {
	*Service
	signIn *auth.Service
}

func Routes(r *web.Router, service *Service, signIn *auth.Service) {
	h := handler{service, signIn}
	api := r.API("OIDC Sign-in")
	admin := r.API("Admin: OIDC Providers")
	api.Public("GET /auth/oidc/providers", "OidcAuthenticationResource_getEnabledProviders", h.list)
	api.Public("POST /auth/oidc/login-authorizations/{provider}", "OidcAuthenticationResource_initiateLogin", h.startLogin, web.Internal)
	api.Public("POST /auth/oidc/callbacks", "OidcAuthenticationResource_handleCallback", h.finish, web.Internal)
	api.Public("POST /auth/oidc/account-links/password", "OidcAuthenticationResource_linkAccountWithPassword", h.linkWithPassword, web.Internal)
	api.Public("POST /auth/oidc/account-links/oidc", "OidcAuthenticationResource_linkAccountWithOidc", h.linkWithProvider, web.Internal)
	api.Public("POST /auth/oidc/backchannel-logouts/{provider}", "OidcAuthenticationResource_backchannelLogout", h.providerLogout, web.Status(200))
	api.User("GET /auth/oidc/connections", "OidcAuthenticationResource_getUserConnections", h.connections, web.Internal, web.Scopes(web.ScopeAll))
	api.User("POST /auth/oidc/connections/{provider}/authorizations", "OidcAuthenticationResource_initiateLinking", h.startConnection, web.Internal, web.Scopes(web.ScopeAll))
	api.User("DELETE /auth/oidc/connections/{provider}", "OidcAuthenticationResource_unlinkProvider", h.disconnect, web.Internal, web.Scopes(web.ScopeAll))
	admin.AdminView("GET /admin/oidc-providers", "AdminOidcProviderResource_getAllProviders", h.listAll)
	admin.AdminView("GET /admin/oidc-providers/{name}", "AdminOidcProviderResource_getProvider", h.show)
	admin.Admin("POST /admin/oidc-providers", "AdminOidcProviderResource_createProvider", h.create, web.Created)
	admin.Admin("PUT /admin/oidc-providers/{name}", "AdminOidcProviderResource_updateProvider", h.update)
	admin.Admin("DELETE /admin/oidc-providers/{name}", "AdminOidcProviderResource_deleteProvider", h.delete)
	admin.Admin("POST /admin/oidc-providers/{name}/reset", "AdminOidcProviderResource_resetProvider", h.reset)
	admin.Admin("POST /admin/oidc-providers/{name}/connection-tests", "AdminOidcProviderResource_testProvider", h.test, web.Internal)
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

//openapi:schema OidcProviderResponse1
type publicProvider struct {
	Name        string  `json:"name"`
	DisplayName string  `json:"displayName"`
	Icon        *string `json:"icon"`
}

// List OIDC providers
//
// Returns the OpenID Connect providers users can sign in with, including their display names and icons.
func (h handler) list(r *http.Request, _ web.None) (out []publicProvider, err error) {
	providers, err := h.enabled(r.Context())
	if err != nil {
		return out, err
	}
	list := []publicProvider{}
	for _, p := range providers {
		list = append(list, publicProvider{p.Name, p.DisplayName, optional(p.Icon)})
	}
	return list, nil
}

// redirectURI is where to go in the web application afterwards.
func (q redirectQuery) target(r *http.Request) (string, error) {
	uri := q.Redirect
	if r.URL.Query().Has("redirectUri") && r.URL.Query().Get("redirectUri") == "" {
		uri = ""
	}
	if len(uri) > 500 {
		return "", problem.BadRequest("BAD_REQUEST", "redirectUri cannot exceed 500 characters")
	}
	return uri, nil
}

// Start OIDC sign-in
//
// Starts signing in with an OIDC provider. Returns the provider authorization URL to redirect the browser to. After the user signs in at the provider,
// the provider redirects back to the GeoPulse web app, which completes the flow with `POST /api/v1/auth/oidc/callbacks`.
func (h handler) startLogin(r *http.Request, q loginQuery) (out *Start, err error) {
	target, err := q.target(r)
	if err != nil {
		return out, err
	}
	start, err := h.StartLogin(r.Context(), q.Provider, target)
	if err != nil {
		return out, err
	}
	return start, nil
}

// Start linking an OIDC provider
//
// Starts linking an OIDC provider to the signed-in account. Returns the provider authorization URL; the flow completes through `POST
// /api/v1/auth/oidc/callbacks`.
func (h handler) startConnection(r *http.Request, userID uuid.UUID, q connectionQuery) (out *Start, err error) {
	target, err := q.target(r)
	if err != nil {
		return out, err
	}
	start, err := h.StartConnection(r.Context(), userID, q.Provider, target)
	if err != nil {
		return out, err
	}
	return start, nil
}

// Complete OIDC sign-in
//
// Completes an OIDC sign-in or account-linking flow with the authorization code and state the provider returned. On success, sets the session cookie
// like password sign-in. A new account is created on first sign-in when OIDC registration is enabled. If an account with the same email already exists,
// the request fails with `OIDC_ACCOUNT_LINKING_REQUIRED` and the error contains a linking token for `POST /api/v1/auth/oidc/account-links/password` or
// `POST /api/v1/auth/oidc/account-links/oidc`.
//
//openapi:answer Authenticated browser session
func (h handler) finish(r *http.Request, body callbackRequest) (out web.With[auth.BrowserResponse], err error) {
	in, err := h.Finish(r.Context(), body.State, body.Code)
	if err != nil {
		return out, err
	}
	return h.respond(r, in)
}

func (h handler) respond(r *http.Request, in *SignIn) (web.With[auth.BrowserResponse], error) {
	in.Origin.UserAgent, in.Origin.IP = r.UserAgent(), web.ClientIP(r)
	return h.signIn.BrowserSession(r, in.User, in.Origin, in.RedirectURI)
}

// Link OIDC identity by password
//
// Confirms an account-linking request by verifying the existing account password. Use the linking token from the `OIDC_ACCOUNT_LINKING_REQUIRED` error.
// On success, the OIDC identity is linked and the user is signed in.
//
//openapi:answer Linked and authenticated browser session
func (h handler) linkWithPassword(r *http.Request, body passwordRequest) (out web.With[auth.BrowserResponse], err error) {
	in, err := h.LinkWithPassword(r.Context(), body.LinkingToken, body.Provider, body.Email, body.Password)
	if err != nil {
		return out, err
	}
	return h.respond(r, in)
}

// Link OIDC identity by another provider
//
// Confirms an account-linking request by signing in with a provider that is already linked to the existing account. Returns the authorization URL of
// that provider; the flow completes through `POST /api/v1/auth/oidc/callbacks`.
func (h handler) linkWithProvider(r *http.Request, body providerRequest) (out *Start, err error) {
	start, err := h.StartLinkWithProvider(r.Context(), body.LinkingToken, body.VerificationProvider)
	if err != nil {
		return out, err
	}
	return start, nil
}

// Receive an OIDC back-channel logout
//
// Called by the OIDC provider, not by users: configure this URL as the provider's back-channel logout URI. The provider posts a signed `logout_token`
// (OpenID Connect Back-Channel Logout 1.0); GeoPulse verifies it and signs out the sessions started from that provider session (`sid`), or all of that
// user's sessions from the provider (`sub`). Returns 200 even when no session matched, and 400 when the token is invalid.
//
//openapi:answer Logout token accepted; matching sessions are signed out
func (h handler) providerLogout(r *http.Request, q backchannelInput) (web.None, error) {
	if err := h.ProviderLogout(r.Context(), q.Provider, q.Form.Token); err != nil {
		return web.None{}, err
	}
	q.writer.Header().Set("Cache-Control", "no-store")
	return web.None{}, nil
}

//openapi:schema UserOidcConnectionResponse
type userConnection struct {
	ProviderName        string     `json:"providerName"`
	ProviderDisplayName *string    `json:"providerDisplayName"` // nil when the provider does not exist any more
	ProviderIcon        *string    `json:"providerIcon"`
	DisplayName         *string    `json:"displayName"`
	Email               string     `json:"email"`
	AvatarURL           *string    `json:"avatarUrl"`
	LinkedAt            *time.Time `json:"linkedAt"`
}

// List linked OIDC providers
//
// Returns the OIDC providers linked to the signed-in account.
func (h handler) connections(r *http.Request, userID uuid.UUID, _ web.None) (out []userConnection, err error) {
	connections, err := store{h.db}.connections(r.Context(), userID)
	if err != nil {
		return out, err
	}
	providers, err := h.providers(r.Context())
	if err != nil {
		return out, err
	}
	list := []userConnection{}
	for _, c := range connections {
		one := userConnection{ProviderName: c.Provider, DisplayName: c.DisplayName, Email: c.Email, AvatarURL: c.AvatarURL, LinkedAt: c.LinkedAt}
		if i := slices.IndexFunc(providers, func(p *provider) bool { return p.Name == c.Provider }); i >= 0 {
			one.ProviderDisplayName, one.ProviderIcon = &providers[i].DisplayName, optional(providers[i].Icon)
		}
		list = append(list, one)
	}
	return list, nil
}

// Unlink an OIDC provider
//
// Removes the link between the signed-in account and an OIDC provider.
func (h handler) disconnect(r *http.Request, userID uuid.UUID, q providerPath) (out web.None, err error) {
	if err := h.Disconnect(r.Context(), userID, q.Provider); err != nil {
		return out, err
	}
	return out, nil
}

// List OIDC providers
//
// Returns all OpenID Connect providers, whether they are defined by environment variables or in the database, with their source. Client secrets are not
// returned.
func (h handler) listAll(r *http.Request, _ uuid.UUID, _ web.None) (out []providerResponse, err error) {
	all, err := h.providers(r.Context())
	if err != nil {
		return out, err
	}
	list := make([]providerResponse, len(all))
	for i, p := range all {
		list[i] = h.response(p)
	}
	return list, nil
}

// Get an OIDC provider
//
// Returns one OpenID Connect provider and where its configuration comes from.
func (h handler) show(r *http.Request, _ uuid.UUID, q providerName) (out providerResponse, err error) {
	p, err := h.find(r.Context(), q.Name)
	if err != nil {
		return out, err
	}
	return h.response(p), nil
}

// Create an OIDC provider
//
// Adds an OpenID Connect provider with its discovery URL, client ID, client secret, scopes, and display name.
//
//openapi:answer OIDC provider created
func (h handler) create(r *http.Request, userID uuid.UUID, body newProvider) (out providerResponse, err error) {
	p, err := h.add(r.Context(), by{userID, web.ClientIP(r)}, body.provider())
	if err != nil {
		return out, err
	}
	return h.response(p), nil
}

// Update an OIDC provider
//
// Updates an OpenID Connect provider. Leave the client secret empty to keep the current one. Updating a provider that comes from environment variables
// saves a database copy that takes precedence.
func (h handler) update(r *http.Request, userID uuid.UUID, body providerUpdate) (out providerResponse, err error) {
	p := body.Body.provider()
	p.Name = body.Name
	p, err = h.change(r.Context(), by{userID, web.ClientIP(r)}, p)
	if err != nil {
		return out, err
	}
	return h.response(p), nil
}

// Delete an OIDC provider
//
// Deletes a provider stored in the database. Providers defined only by environment variables cannot be deleted here; when a provider exists in both, it
// reverts to the environment configuration.
func (h handler) delete(r *http.Request, userID uuid.UUID, q providerName) (out web.None, err error) {
	if err := h.remove(r.Context(), by{userID, web.ClientIP(r)}, q.Name); err != nil {
		return out, err
	}
	return out, nil
}

// Reset an OIDC provider
//
// Removes the database override of a provider so its environment-variable configuration applies again.
func (h handler) reset(r *http.Request, userID uuid.UUID, q providerName) (out providerResponse, err error) {
	p, err := h.Service.reset(r.Context(), by{userID, web.ClientIP(r)}, q.Name)
	if err != nil {
		return out, err
	}
	return h.response(p), nil
}

// Test an OIDC provider
//
// Fetches the provider's discovery document and returns its endpoints and issuer, to confirm the discovery URL works.
func (h handler) test(r *http.Request, _ uuid.UUID, q providerName) (out testResponse, err error) {
	e, err := h.Service.test(r.Context(), q.Name)
	if err != nil {
		return testResponse{Code: new("OIDC_PROVIDER_CONNECTION_FAILED"), Detail: new("Failed to connect to OIDC provider"),
			ErrorType: new("ConnectionError"), ErrorDetails: new(err.Error())}, nil
	}
	return testResponse{Success: true, Authorization: optional(e.Authorization), Token: optional(e.Token), Userinfo: optional(e.Userinfo),
		Keys: optional(e.Keys), Issuer: optional(e.Issuer)}, nil
}
