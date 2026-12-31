package auth

import (
	"context"
	"net/http"
	"strings"
	"time"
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
	r.Public("GET /auth/sessions/current", h.options)
	r.Public("POST /auth/sessions", h.login)
	r.Public("POST /auth/demo-sessions", h.demoLogin)
	r.Public("DELETE /auth/sessions/current", h.logout)
	r.Public("POST /auth/api-sessions", h.programLogin)
	r.Public("POST /auth/api-sessions/current/refresh", h.refresh)

	r.User("POST /auth/mobile-codes", h.mobileCode, web.ScopeAll)
	r.Public("POST /auth/mobile-sessions", h.mobileLogin)

	r.Public("GET /registration-invitations/{token}", h.invitation)
	r.Public("POST /registration-invitations/{token}/registrations", h.registerInvited)

	r.User("GET /api-tokens", h.listTokens, web.ScopeAll)
	r.User("GET /api-tokens/current", h.currentToken, web.AnyScope...)
	r.User("POST /api-tokens", h.createToken, web.ScopeAll)
	r.User("PUT /api-tokens/{id}", h.updateToken, web.ScopeAll)
	r.User("DELETE /api-tokens/{id}", h.revokeToken, web.ScopeAll)

	r.Admin("GET /admin/api-tokens", h.listAllTokens)
	r.Admin("DELETE /admin/api-tokens/{id}", h.revokeAnyToken)
	r.AdminView("GET /admin/invitations", h.listInvitations)
	r.AdminView("GET /admin/invitations/base-url", h.invitationBaseURL)
	r.Admin("POST /admin/invitations", h.invite)
	r.Admin("DELETE /admin/invitations/{id}", h.revokeInvitation)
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

// Respond signs a user in and sets the cookie. Every way to sign in with a browser ends here.
func (s *Service) Respond(w http.ResponseWriter, r *http.Request, u *user.User, o Origin, redirectURI *string) error {
	profile, token, err := s.SignIn(r.Context(), u, o, sessionCookie(r))
	if err != nil {
		return err
	}
	profile.CreatedAt = nil // the Java backend does not send it here
	http.SetCookie(w, web.NewCookie(s.cfg, web.SessionCookie, token, s.cfg.Sessions.Absolute))
	return web.WriteJSON(w, map[string]any{"user": profile, "redirectUri": redirectURI})
}

func (h handler) login(w http.ResponseWriter, r *http.Request) error {
	var body credentials
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	u, err := h.verify(r.Context(), body.Email, body.Password)
	if err != nil {
		return err
	}
	return h.Respond(w, r, u, OriginOf(r, "PASSWORD"), nil)
}

func (h handler) demoLogin(w http.ResponseWriter, r *http.Request) error {
	var body demoRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	u, err := h.findPersona(r.Context(), body.PersonaID)
	if err != nil {
		return err
	}
	return h.Respond(w, r, u, OriginOf(r, "DEMO"), nil)
}

func (h handler) programLogin(w http.ResponseWriter, r *http.Request) error {
	var body credentials
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	u, err := h.verify(r.Context(), body.Email, body.Password)
	if err != nil {
		return err
	}
	profile, tokens, err := h.signInProgram(r.Context(), u, OriginOf(r, "PASSWORD"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, newProgramResponse(profile, tokens))
}

func (h handler) refresh(w http.ResponseWriter, r *http.Request) error {
	var body refreshRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	tokens, err := h.sessions.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]any{"accessToken": tokens.Access, "refreshToken": tokens.Refresh, "csrfToken": nil,
		"expiresIn": int(tokens.ExpiresIn.Seconds())})
}

func (h handler) logout(w http.ResponseWriter, r *http.Request) error {
	token, _ := bearerToken(r)
	if !strings.HasPrefix(token, accessPrefix) {
		token = sessionCookie(r)
	}
	ended, err := h.sessions.Revoke(r.Context(), token, "LOGOUT")
	if err != nil {
		return err
	}
	var elsewhere *string
	if ended != nil && ended.Provider != "" {
		elsewhere = h.logoutURL(r.Context(), ended)
	}
	// The last three are from before GeoPulse 2.0.
	for _, name := range []string{web.SessionCookie, web.CSRFCookie, "access_token", "refresh_token", "token_expires_at"} {
		http.SetCookie(w, web.NewCookie(h.cfg, name, "", 0))
	}
	w.Header().Set("Cache-Control", "no-store")
	return web.WriteJSON(w, map[string]any{"idpLogoutUrl": elsewhere})
}

// options tells the sign-in page what is possible, not who is signed in.
func (h handler) options(w http.ResponseWriter, r *http.Request) error {
	v, err := h.settings.Get(r.Context())
	if err != nil {
		return err
	}
	type demoPersona struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Detail string `json:"detail"`
	}
	offered := []demoPersona{}
	for _, p := range h.demo {
		offered = append(offered, demoPersona{p.ID, p.Label, p.Detail})
	}
	demo := h.cfg.Demo.Enabled
	login, registration := v.Bool("auth.login.enabled"), v.Bool("auth.registration.enabled") && !demo
	return web.WriteJSON(w, map[string]any{
		"passwordRegistrationEnabled":     registration && v.Bool("auth.password-registration.enabled"),
		"oidcRegistrationEnabled":         registration && v.Bool("auth.oidc.registration.enabled"),
		"passwordLoginEnabled":            login && v.Bool("auth.password-login.enabled"),
		"oidcLoginEnabled":                login && v.Bool("auth.oidc.login.enabled"),
		"adminLoginBypassEnabled":         v.Bool("auth.admin-login-bypass.enabled"),
		"oidcAutoLaunchEnabled":           !demo && v.Bool("auth.oidc.auto-launch.enabled"),
		"guestRootRedirectToLoginEnabled": v.Bool("auth.guest-root-redirect-to-login.enabled"),
		"demoModeEnabled":                 demo,
		"demoAdminReadOnlyEnabled":        h.cfg.Demo.AdminReadOnly,
		"demoPersonas":                    offered,
	})
}

func (h handler) mobileCode(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	code, err := h.newCode(r.Context(), userID)
	if err != nil {
		return err
	}
	if code == "" {
		return web.WriteJSON(w, map[string]any{"code": nil, "deeplinkUrl": nil})
	}
	return web.WriteJSON(w, map[string]string{"code": code, "deeplinkUrl": h.cfg.Mobile.DeepLink})
}

func (h handler) mobileLogin(w http.ResponseWriter, r *http.Request) error {
	var body codeRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	profile, tokens, err := h.exchangeCode(r.Context(), body.SessionCode, OriginOf(r, "MOBILE_CODE"))
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	return web.WriteJSON(w, newProgramResponse(profile, tokens))
}

func (h handler) invitation(w http.ResponseWriter, r *http.Request) error {
	status, err := h.invitationStatus(r.Context(), r.PathValue("token"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]any{"valid": status == pending, "status": status, "message": invitationMessage(status)})
}

func (h handler) registerInvited(w http.ResponseWriter, r *http.Request) error {
	var body user.Registration
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	profile, err := h.Service.registerInvited(r.Context(), r.PathValue("token"), body.New())
	if err != nil {
		return err
	}
	return web.WriteCreated(w, profile)
}

func (h handler) listTokens(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	tokens, err := h.tokens(r.Context(), userID, r.URL.Query().Get("scope"))
	if err != nil {
		return err
	}
	list := []tokenResponse{}
	for i := range tokens {
		list = append(list, newTokenResponse(&tokens[i]))
	}
	return web.WriteJSON(w, list)
}

func (h handler) currentToken(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id := web.WhoIs(r).Token
	if id == nil {
		return problem.NotFound("NOT_FOUND", "This request is not authenticated with an API token")
	}
	t, err := h.token(r.Context(), userID, *id)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, newTokenResponse(t))
}

func (h handler) createToken(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body createTokenRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	var t *Token
	var secret string
	err := pg.InTx(r.Context(), h.db, func(tx pg.DB) (err error) {
		t, secret, err = createToken(r.Context(), tx, userID, body.Name, body.ExpiresAt, body.Scopes, web.ClientIP(r))
		return err
	})
	if err != nil {
		return err
	}
	return web.WriteCreated(w, map[string]any{"apiToken": newTokenResponse(t), "token": secret})
}

func (h handler) updateToken(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var body updateTokenRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	var t *Token
	err = pg.InTx(r.Context(), h.db, func(tx pg.DB) (err error) {
		t, err = updateToken(r.Context(), tx, userID, id, body.Name, body.ExpiresAt, web.ClientIP(r))
		return err
	})
	if err != nil {
		return err
	}
	return web.WriteJSON(w, newTokenResponse(t))
}

func (h handler) revokeToken(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	err = pg.InTx(r.Context(), h.db, func(tx pg.DB) error { return revokeToken(r.Context(), tx, userID, id, web.ClientIP(r)) })
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) listAllTokens(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	page, err := web.ReadPage(r, 50, 200)
	if err != nil {
		return err
	}
	owner, err := web.UUID(r, "userId")
	if err != nil {
		return err
	}
	status, err := web.Choice(r, "status", tokenStatuses)
	if err != nil {
		return err
	}
	tokens, total, err := store{h.db}.allTokens(r.Context(), owner, status, int64(page.Size), page.Offset())
	if err != nil {
		return err
	}
	list := []tokenResponse{}
	for i := range tokens {
		list = append(list, newTokenResponse(&tokens[i]))
	}
	return web.WritePage(w, page, list, total)
}

func (h handler) revokeAnyToken(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	if err := pg.InTx(r.Context(), h.db, func(tx pg.DB) error { return revokeAnyToken(r.Context(), tx, userID, id, web.ClientIP(r)) }); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) listInvitations(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	page, err := web.ReadPage(r, 50, 200)
	if err != nil {
		return err
	}
	status, err := web.Choice(r, "status", invitationStatuses)
	if err != nil {
		return err
	}
	invitations, total, err := store{h.db}.invitations(r.Context(), status, int64(page.Size), page.Offset())
	if err != nil {
		return err
	}
	list := []invitationResponse{}
	for i := range invitations {
		list = append(list, newInvitationResponse(&invitations[i]))
	}
	return web.WritePage(w, page, list, total)
}

func (h handler) invitationBaseURL(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error {
	return web.WriteJSON(w, map[string]string{"baseUrl": h.cfg.InvitationURL})
}

func (h handler) invite(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body struct {
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	i, err := h.Service.invite(r.Context(), userID, body.ExpiresAt, web.ClientIP(r))
	if err != nil {
		return err
	}
	return web.WriteCreated(w, map[string]any{"id": i.ID, "token": i.Token, "baseUrl": h.cfg.InvitationURL, "expiresAt": i.ExpiresAt})
}

func (h handler) revokeInvitation(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Service.revokeInvitation(r.Context(), userID, id, web.ClientIP(r)); err != nil {
		return err
	}
	return web.NoContent(w)
}
