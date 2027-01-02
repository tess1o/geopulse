package auth

import (
	"cmp"
	"context"
	"net/http"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/user"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct {
	*Service
	// logoutURL returns where to sign out at the provider, or nil.
	logoutURL func(context.Context, *Ended) *string
}

func Routes(r *web.Router, service *Service, logoutURL func(context.Context, *Ended) *string) {
	h := handler{service, logoutURL}
	sessions := r.API("Sessions")
	sessions.Public("GET /auth/sessions/current", "AuthenticationResource_getAuthStatus", h.options)
	sessions.Public("POST /auth/sessions", "AuthenticationResource_loginUser", h.login)
	sessions.Public("POST /auth/demo-sessions", "AuthenticationResource_demoLogin", h.demoLogin, web.Internal)
	sessions.Public("DELETE /auth/sessions/current", "AuthenticationResource_logout", h.logout)
	sessions.Public("POST /auth/api-sessions", "AuthenticationResource_apiLogin", h.programLogin)
	sessions.Public("POST /auth/api-sessions/current/refresh", "AuthenticationResource_refreshToken", h.refresh)
	mobile := r.API("Mobile Sign-in")
	mobile.User("POST /auth/mobile-codes", "MobileAuthenticationResource_generateCode", h.mobileCode, web.Scopes(web.ScopeAll))
	mobile.Public("POST /auth/mobile-sessions", "MobileSessionExchangeResource_exchangeSessionCode", h.mobileLogin)
	registration := r.API("Registration")
	registration.Public("GET /registration-invitations/{token}", "InvitationAuthResource_validateToken", h.invitation)
	registration.Public("POST /registration-invitations/{token}/registrations", "InvitationAuthResource_registerViaInvitation", h.registerInvited, web.Created)
	tokens := r.API("API Tokens")
	tokens.User("GET /api-tokens", "ApiTokenResource_listTokens", h.listTokens, web.Scopes(web.ScopeAll))
	tokens.User("GET /api-tokens/current", "ApiTokenResource_currentToken", h.currentToken, web.Scopes(web.AnyScope...))
	tokens.User("POST /api-tokens", "ApiTokenResource_createToken", h.createToken, web.Scopes(web.ScopeAll), web.Created)
	tokens.User("PUT /api-tokens/{id}", "ApiTokenResource_updateToken", h.updateToken, web.Scopes(web.ScopeAll))
	tokens.User("DELETE /api-tokens/{id}", "ApiTokenResource_revokeToken", h.revokeToken, web.Scopes(web.ScopeAll))
	adminTokens := r.API("Admin: API Tokens")
	adminTokens.Admin("GET /admin/api-tokens", "AdminApiTokenResource_listTokens", h.listAllTokens)
	adminTokens.Admin("DELETE /admin/api-tokens/{id}", "AdminApiTokenResource_revokeToken", h.revokeAnyToken)
	adminInvitations := r.API("Admin: Invitations")
	adminInvitations.AdminView("GET /admin/invitations", "AdminInvitationResource_getInvitations", h.listInvitations)
	adminInvitations.AdminView("GET /admin/invitations/base-url", "AdminInvitationResource_getBaseUrl", h.invitationBaseURL, web.Internal)
	adminInvitations.Admin("POST /admin/invitations", "AdminInvitationResource_createInvitation", h.invite, web.Created)
	adminInvitations.Admin("DELETE /admin/invitations/{id}", "AdminInvitationResource_revokeInvitation", h.revokeInvitation)
}

// Authenticate finds out who sends a request: by an API token, an access token, or the session of a browser.
func (s *Service) Authenticate(r *http.Request) (web.Identity, error) {
	bearer, isBearer := bearerToken(r)
	key := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if isAPI := strings.HasPrefix(bearer, apiPrefix); key != "" || isAPI {
		if key != "" && isAPI && key != bearer {
			return web.Identity{}, unauthenticated("Conflicting service account credentials")
		}
		if key == "" {
			key = bearer
		}
		used, err := store{s.db}.useToken(r.Context(), hash(key), web.ClientIP(r))
		if err != nil {
			return web.Identity{}, err
		}
		if used == nil {
			return web.Identity{}, unauthenticated("Invalid service account token")
		}
		return web.Identity{UserID: used.UserID, Role: used.Role, Token: &used.ID, Scopes: strings.Split(used.Scopes, ",")}, nil
	}
	token := sessionCookie(r)
	if isBearer { // it wins over the cookie; other kinds of tokens belong elsewhere
		if token = bearer; !strings.HasPrefix(token, accessPrefix) {
			return web.Identity{}, unauthenticated("Session is invalid or has expired")
		}
	}
	if token == "" {
		return web.Identity{}, unauthenticated("Authentication is required")
	}
	found, err := s.sessions.find(r.Context(), token)
	if err != nil {
		return web.Identity{}, err
	}
	if found == nil {
		return web.Identity{}, unauthenticated("Session is invalid or has expired")
	}
	return web.Identity{UserID: found.UserID, Role: found.Role, Session: &found.ID}, nil
}

func unauthenticated(detail string) error {
	return problem.Unauthorized("AUTHENTICATION_REQUIRED", detail)
}

func bearerToken(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", false
	}
	return strings.TrimSpace(token), true
}

func sessionCookie(r *http.Request) string {
	cookie, err := r.Cookie(web.SessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// OriginOf describes a sign-in with a request.
func OriginOf(r *http.Request, method string) Origin {
	return Origin{Method: method, UserAgent: r.UserAgent(), IP: web.ClientIP(r)}
}

// BrowserSession signs a user in and prepares the browser response.
func (s *Service) BrowserSession(r *http.Request, u *user.User, o Origin, redirectURI *string) (out web.With[BrowserResponse], err error) {
	profile, token, err := s.SignIn(r.Context(), u, o, sessionCookie(r))
	if err != nil {
		return out, err
	}
	profile.CreatedAt = nil // the Java backend does not send it here
	out.Body = BrowserResponse{profile, redirectURI}
	out.Before = func(w http.ResponseWriter) {
		http.SetCookie(w, web.NewCookie(s.cfg, web.SessionCookie, token, s.cfg.Sessions.Absolute))
	}
	return out, nil
}

// Sign in with email and password
//
// Signs in a browser user. On success the session is stored in a secure HTTP-only session cookie and the response describes the signed-in user. Fails
// when password login is disabled for this user. API clients that cannot use cookies should call `POST /api/v1/auth/api-sessions` or, better, use an API
// token.
//
//openapi:answer Authenticated browser session
func (h handler) login(r *http.Request, body credentials) (out web.With[BrowserResponse], err error) {
	u, err := h.verify(r.Context(), body.Email, body.Password)
	if err != nil {
		return out, err
	}
	return h.BrowserSession(r, u, OriginOf(r, "PASSWORD"), nil)
}

// Sign in as a demo persona
//
// Signs in as one of the demo accounts listed by `GET /api/v1/auth/sessions/current`. Only available when the server runs in demo mode.
//
//openapi:answer Authenticated demo browser session
func (h handler) demoLogin(r *http.Request, body demoRequest) (out web.With[BrowserResponse], err error) {
	u, err := h.findPersona(r.Context(), body.PersonaID)
	if err != nil {
		return out, err
	}
	return h.BrowserSession(r, u, OriginOf(r, "DEMO"), nil)
}

// Sign in and get tokens
//
// Signs in with email and password and returns the access token and refresh token in the response body instead of cookies. Send the access token as
// `Authorization: Bearer <token>` and renew it with `POST /api/v1/auth/api-sessions/current/refresh` before it expires. For scripts and integrations, a
// long-lived API token is usually simpler.
func (h handler) programLogin(r *http.Request, body credentials) (out programResponse, err error) {
	u, err := h.verify(r.Context(), body.Email, body.Password)
	if err != nil {
		return out, err
	}
	profile, tokens, err := h.signInProgram(r.Context(), u, OriginOf(r, "PASSWORD"))
	if err != nil {
		return out, err
	}
	return newProgramResponse(profile, tokens), nil
}

// Refresh tokens
//
// Exchanges a refresh token obtained from `POST /api/v1/auth/api-sessions` (or the mobile sign-in) for a new access token and refresh token. Each
// refresh token works once: the previous one stops working, and presenting an already used refresh token again signs the session out.
func (h handler) refresh(r *http.Request, body refreshRequest) (out refreshResponse, err error) {
	tokens, err := h.sessions.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		return out, err
	}
	return refreshResponse{tokens.Access, tokens.Refresh, nil, int64(tokens.ExpiresIn.Seconds())}, nil
}

// Sign out
//
// Ends the current session: the browser session cookie, or the API session whose access token is sent as `Authorization: Bearer`. The session stops
// working immediately and the session cookies are cleared. When the session was started with an OIDC provider that supports RP-initiated logout,
// `idpLogoutUrl` is the provider URL that ends the provider session too; otherwise it is null.
//
//openapi:answer Session ended and cookies cleared
func (h handler) logout(r *http.Request, _ web.None) (out web.With[logoutResponse], err error) {
	token, _ := bearerToken(r)
	if !strings.HasPrefix(token, accessPrefix) {
		token = sessionCookie(r)
	}
	ended, err := h.sessions.Revoke(r.Context(), token, "LOGOUT")
	if err != nil {
		return out, err
	}
	var elsewhere *string
	if ended != nil && ended.Provider != "" {
		elsewhere = h.logoutURL(r.Context(), ended)
	}
	out.Body = logoutResponse{elsewhere}
	out.Before = func(w http.ResponseWriter) {
		// The last three cookies are from before GeoPulse 2.0.
		for _, name := range []string{web.SessionCookie, web.CSRFCookie, "access_token", "refresh_token", "token_expires_at"} {
			http.SetCookie(w, web.NewCookie(h.cfg, name, "", 0))
		}
		w.Header().Set("Cache-Control", "no-store")
	}
	return out, nil
}

// Get sign-in options
//
// Returns which sign-in and registration methods are enabled on this server (password, OIDC), whether demo mode is on, and the available demo personas.
// It does not say who is signed in; use `GET /api/v1/users/me` for that.
func (h handler) options(r *http.Request, _ web.None) (out authStatus, err error) {
	v, err := h.settings.Get(r.Context())
	if err != nil {
		return out, err
	}
	offered := []demoPersona{}
	for _, p := range h.demo {
		offered = append(offered, demoPersona{p.ID, p.Label, p.Detail})
	}
	demo := h.cfg.Demo.Enabled
	login, registration := v.Bool("auth.login.enabled"), v.Bool("auth.registration.enabled") && !demo
	return authStatus{
		PasswordRegistrationEnabled:     registration && v.Bool("auth.password-registration.enabled"),
		OidcRegistrationEnabled:         registration && v.Bool("auth.oidc.registration.enabled"),
		PasswordLoginEnabled:            login && v.Bool("auth.password-login.enabled"),
		OidcLoginEnabled:                login && v.Bool("auth.oidc.login.enabled"),
		AdminLoginBypassEnabled:         v.Bool("auth.admin-login-bypass.enabled"),
		OidcAutoLaunchEnabled:           !demo && v.Bool("auth.oidc.auto-launch.enabled"),
		GuestRootRedirectToLoginEnabled: v.Bool("auth.guest-root-redirect-to-login.enabled"),
		DemoModeEnabled:                 demo,
		DemoAdminReadOnlyEnabled:        h.cfg.Demo.AdminReadOnly,
		DemoPersonas:                    offered,
	}, nil
}

// Create a mobile sign-in code
//
// Creates a short-lived, one-time code and a deep link that signs the GeoPulse mobile app in as the current user. Open the deep link on the phone, or
// pass the code to `POST /api/v1/auth/mobile-sessions`.
func (h handler) mobileCode(r *http.Request, userID uuid.UUID, _ web.None) (out mobileCodeResponse, err error) {
	code, err := h.newCode(r.Context(), userID)
	if err != nil {
		return out, err
	}
	if code == "" {
		return out, nil
	}
	return mobileCodeResponse{&code, &h.cfg.Mobile.DeepLink}, nil
}

// Exchange a mobile sign-in code
//
// Exchanges a code created with `POST /api/v1/auth/mobile-codes` for an API session: an access token and a refresh token, renewed with `POST
// /api/v1/auth/api-sessions/current/refresh`. Each code works once and expires after a short time.
//
//openapi:answer Authenticated mobile session
func (h handler) mobileLogin(r *http.Request, body codeRequest) (out web.With[programResponse], err error) {
	profile, tokens, err := h.exchangeCode(r.Context(), body.SessionCode, OriginOf(r, "MOBILE_CODE"))
	if err != nil {
		return out, err
	}
	return web.With[programResponse]{
		Body: newProgramResponse(profile, tokens),
		Before: func(w http.ResponseWriter) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Pragma", "no-cache")
		},
	}, nil
}

// Check an invitation
//
// Returns whether an invitation link can still be used, and its status (pending, used, expired, or revoked).
func (h handler) invitation(r *http.Request, q invitationPath) (out inviteStatusResponse, err error) {
	status, err := h.invitationStatus(r.Context(), q.Token)
	if err != nil {
		return out, err
	}
	return inviteStatusResponse{status == pending, invitationStatus(status), invitationMessage(status)}, nil
}

// Register with an invitation
//
// Creates an account using an invitation link. Works even when open registration is disabled. The invitation is marked as used. The new user signs in
// afterwards.
//
//openapi:answer Account created
func (h handler) registerInvited(r *http.Request, body invitedRegistration) (out *user.Profile, err error) {
	profile, err := h.Service.registerInvited(r.Context(), body.Token, body.Body.New())
	if err != nil {
		return out, err
	}
	return profile, nil
}

// List API tokens
//
// Returns the API tokens of the signed-in user with name, short preview, status, expiration, scopes, and last-use metadata. Token secrets are never
// returned. With `scope`, returns only active tokens created with that scope (for example `gps:ingest` to pick a token for sending locations).
func (h handler) listTokens(r *http.Request, userID uuid.UUID, q scopeQuery) (out []tokenResponse, err error) {
	tokens, err := h.tokens(r.Context(), userID, q.Scope)
	if err != nil {
		return out, err
	}
	list := []tokenResponse{}
	for i := range tokens {
		list = append(list, newTokenResponse(&tokens[i]))
	}
	return list, nil
}

// Get the calling API token
//
// Returns the API token used to authenticate this request, including its scopes, so a client can check what it is allowed to do. Works with a token of
// any scope. Returns 404 when the request is not authenticated with an API token.
func (h handler) currentToken(r *http.Request, userID uuid.UUID, _ web.None) (out tokenResponse, err error) {
	id := web.WhoIs(r).Token
	if id == nil {
		return out, problem.NotFound("NOT_FOUND", "This request is not authenticated with an API token")
	}
	t, err := h.token(r.Context(), userID, *id)
	if err != nil {
		return out, err
	}
	return newTokenResponse(t), nil
}

// Create an API token
//
// Creates an API token that acts as the signed-in user, limited to the requested scopes (`all` for full access). Scopes cannot be changed later. The
// response contains the full token secret; it is shown only once and cannot be retrieved later. Optionally set an expiration time.
//
//openapi:answer API token created
func (h handler) createToken(r *http.Request, userID uuid.UUID, body createTokenRequest) (out createdToken, err error) {
	var t *Token
	var secret string
	err = pg.InTx(r.Context(), h.db, func(tx pg.DB) (err error) {
		t, secret, err = createToken(r.Context(), tx, userID, body.Name, body.ExpiresAt, body.Scopes, web.ClientIP(r))
		return err
	})
	if err != nil {
		return out, err
	}
	return createdToken{newTokenResponse(t), secret}, nil
}

// Rename an API token
//
// Changes the name or expiration time of an API token owned by the signed-in user.
func (h handler) updateToken(r *http.Request, userID uuid.UUID, body editToken) (out tokenResponse, err error) {
	var t *Token
	err = pg.InTx(r.Context(), h.db, func(tx pg.DB) (err error) {
		t, err = updateToken(r.Context(), tx, userID, body.ID, body.Body.Name, body.Body.ExpiresAt, web.ClientIP(r))
		return err
	})
	if err != nil {
		return out, err
	}
	return newTokenResponse(t), nil
}

// Revoke an API token
//
// Revokes an API token owned by the signed-in user. Requests using the token are rejected from then on.
func (h handler) revokeToken(r *http.Request, userID uuid.UUID, q tokenPath) (out web.None, err error) {
	err = pg.InTx(r.Context(), h.db, func(tx pg.DB) error { return revokeToken(r.Context(), tx, userID, q.ID, web.ClientIP(r)) })
	if err != nil {
		return out, err
	}
	return out, nil
}

// List all API tokens
//
// Returns API tokens of all users one page at a time, with owner, status, expiration, and last use. Token secrets are never returned.
func (h handler) listAllTokens(r *http.Request, _ uuid.UUID, q tokenPage) (out web.PageOf[tokenResponse], err error) {
	tokens, total, err := store{h.db}.allTokens(r.Context(), q.Owner, string(*cmp.Or(q.Status, new(tokenStatus))), int64(q.Size), q.Offset())
	if err != nil {
		return out, err
	}
	list := []tokenResponse{}
	for i := range tokens {
		list = append(list, newTokenResponse(&tokens[i]))
	}
	return q.Page.Of(list, total), nil
}

// Revoke a user's API token
//
// Revokes any user's API token, for example after a leak. The revocation is recorded in the audit log.
func (h handler) revokeAnyToken(r *http.Request, userID uuid.UUID, q tokenPath) (out web.None, err error) {
	if err := pg.InTx(r.Context(), h.db, func(tx pg.DB) error { return revokeAnyToken(r.Context(), tx, userID, q.ID, web.ClientIP(r)) }); err != nil {
		return out, err
	}
	return out, nil
}

// List invitations
//
// Returns registration invitations one page at a time, optionally filtered by status.
func (h handler) listInvitations(r *http.Request, _ uuid.UUID, q invitationPage) (out web.PageOf[invitationResponse], err error) {
	invitations, total, err := store{h.db}.invitations(r.Context(), string(*cmp.Or(q.Status, new(invitationStatus))), int64(q.Size), q.Offset())
	if err != nil {
		return out, err
	}
	list := []invitationResponse{}
	for i := range invitations {
		list = append(list, newInvitationResponse(&invitations[i]))
	}
	return q.Page.Of(list, total), nil
}

// Get the invitation base URL
//
// Returns the base URL configured for invitation links (`GEOPULSE_INVITATION_BASE_URL`), or an empty string when links should use the address the
// administrator is browsing from.
func (h handler) invitationBaseURL(_ *http.Request, _ uuid.UUID, _ web.None) (out baseURLResponse, err error) {
	return baseURLResponse{h.cfg.InvitationURL}, nil
}

// Create an invitation
//
// Creates a single-use registration invitation, optionally with an expiration time. The response contains the invitation token; the link is `<base
// URL>/register/invite/<token>`. Invitations work even when open registration is disabled.
//
//openapi:answer Invitation created
func (h handler) invite(r *http.Request, userID uuid.UUID, body inviteRequest) (out createdInvitation, err error) {
	i, err := h.Service.invite(r.Context(), userID, body.ExpiresAt, web.ClientIP(r))
	if err != nil {
		return out, err
	}
	return createdInvitation{i.ID, i.Token, h.cfg.InvitationURL, i.ExpiresAt}, nil
}

// Revoke an invitation
//
// Revokes an unused invitation so its link stops working.
func (h handler) revokeInvitation(r *http.Request, userID uuid.UUID, q invitationID) (out web.None, err error) {
	if err := h.Service.revokeInvitation(r.Context(), userID, q.ID, web.ClientIP(r)); err != nil {
		return out, err
	}
	return out, nil
}
