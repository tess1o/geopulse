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
	r.Public("GET /auth/oidc/providers", h.list)
	r.Public("POST /auth/oidc/login-authorizations/{provider}", h.startLogin)
	r.Public("POST /auth/oidc/callbacks", h.finish)
	r.Public("POST /auth/oidc/account-links/password", h.linkWithPassword)
	r.Public("POST /auth/oidc/account-links/oidc", h.linkWithProvider)
	r.Public("POST /auth/oidc/backchannel-logouts/{provider}", h.providerLogout)

	r.User("GET /auth/oidc/connections", h.connections, web.ScopeAll)
	r.User("POST /auth/oidc/connections/{provider}/authorizations", h.startConnection, web.ScopeAll)
	r.User("DELETE /auth/oidc/connections/{provider}", h.disconnect, web.ScopeAll)

	r.AdminView("GET /admin/oidc-providers", h.listAll)
	r.AdminView("GET /admin/oidc-providers/{name}", h.show)
	r.Admin("POST /admin/oidc-providers", h.create)
	r.Admin("PUT /admin/oidc-providers/{name}", h.update)
	r.Admin("DELETE /admin/oidc-providers/{name}", h.delete)
	r.Admin("POST /admin/oidc-providers/{name}/reset", h.reset)
	r.Admin("POST /admin/oidc-providers/{name}/connection-tests", h.test)
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func (h handler) list(w http.ResponseWriter, r *http.Request) error {
	type response struct {
		Name        string  `json:"name"`
		DisplayName string  `json:"displayName"`
		Icon        *string `json:"icon"`
	}
	providers, err := h.enabled(r.Context())
	if err != nil {
		return err
	}
	list := []response{}
	for _, p := range providers {
		list = append(list, response{p.Name, p.DisplayName, optional(p.Icon)})
	}
	return web.WriteJSON(w, list)
}

// redirectURI is where to go in the web application afterwards.
func redirectURI(r *http.Request, fallback string) (string, error) {
	if !r.URL.Query().Has("redirectUri") {
		return fallback, nil
	}
	uri := r.URL.Query().Get("redirectUri")
	if len(uri) > 500 {
		return "", problem.BadRequest("BAD_REQUEST", "redirectUri cannot exceed 500 characters")
	}
	return uri, nil
}

func (h handler) startLogin(w http.ResponseWriter, r *http.Request) error {
	target, err := redirectURI(r, "/app/timeline")
	if err != nil {
		return err
	}
	start, err := h.StartLogin(r.Context(), r.PathValue("provider"), target)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, start)
}

func (h handler) startConnection(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	target, err := redirectURI(r, "/app/profile")
	if err != nil {
		return err
	}
	start, err := h.StartConnection(r.Context(), userID, r.PathValue("provider"), target)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, start)
}

func (h handler) finish(w http.ResponseWriter, r *http.Request) error {
	var body callbackRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	in, err := h.Finish(r.Context(), body.State, body.Code)
	if err != nil {
		return err
	}
	return h.respond(w, r, in)
}

func (h handler) respond(w http.ResponseWriter, r *http.Request, in *SignIn) error {
	in.Origin.UserAgent, in.Origin.IP = r.UserAgent(), web.ClientIP(r)
	return h.signIn.Respond(w, r, in.User, in.Origin, in.RedirectURI)
}

func (h handler) linkWithPassword(w http.ResponseWriter, r *http.Request) error {
	var body passwordRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	in, err := h.LinkWithPassword(r.Context(), body.LinkingToken, body.Provider, body.Email, body.Password)
	if err != nil {
		return err
	}
	return h.respond(w, r, in)
}

func (h handler) linkWithProvider(w http.ResponseWriter, r *http.Request) error {
	var body providerRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	start, err := h.StartLinkWithProvider(r.Context(), body.LinkingToken, body.VerificationProvider)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, start)
}

func (h handler) providerLogout(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := h.ProviderLogout(r.Context(), r.PathValue("provider"), r.PostFormValue("logout_token")); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	return nil
}

func (h handler) connections(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	type response struct {
		ProviderName        string     `json:"providerName"`
		ProviderDisplayName *string    `json:"providerDisplayName"` // nil when the provider does not exist any more
		ProviderIcon        *string    `json:"providerIcon"`
		DisplayName         *string    `json:"displayName"`
		Email               string     `json:"email"`
		AvatarURL           *string    `json:"avatarUrl"`
		LinkedAt            *time.Time `json:"linkedAt"`
	}
	connections, err := store{h.db}.connections(r.Context(), userID)
	if err != nil {
		return err
	}
	providers, err := h.providers(r.Context())
	if err != nil {
		return err
	}
	list := []response{}
	for _, c := range connections {
		one := response{ProviderName: c.Provider, DisplayName: c.DisplayName, Email: c.Email, AvatarURL: c.AvatarURL, LinkedAt: c.LinkedAt}
		if i := slices.IndexFunc(providers, func(p *provider) bool { return p.Name == c.Provider }); i >= 0 {
			one.ProviderDisplayName, one.ProviderIcon = &providers[i].DisplayName, optional(providers[i].Icon)
		}
		list = append(list, one)
	}
	return web.WriteJSON(w, list)
}

func (h handler) disconnect(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	if err := h.Disconnect(r.Context(), userID, r.PathValue("provider")); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) listAll(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	all, err := h.providers(r.Context())
	if err != nil {
		return err
	}
	list := make([]providerResponse, len(all))
	for i, p := range all {
		list[i] = h.response(p)
	}
	return web.WriteJSON(w, list)
}

func (h handler) show(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	p, err := h.find(r.Context(), r.PathValue("name"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, h.response(p))
}

func (h handler) create(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body newProvider
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	p, err := h.add(r.Context(), by{userID, web.ClientIP(r)}, body.provider())
	if err != nil {
		return err
	}
	return web.WriteCreated(w, h.response(p))
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var body changedProvider
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	p := body.provider()
	p.Name = r.PathValue("name")
	p, err := h.change(r.Context(), by{userID, web.ClientIP(r)}, p)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, h.response(p))
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	if err := h.remove(r.Context(), by{userID, web.ClientIP(r)}, r.PathValue("name")); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) reset(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	p, err := h.Service.reset(r.Context(), by{userID, web.ClientIP(r)}, r.PathValue("name"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, h.response(p))
}

func (h handler) test(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	e, err := h.Service.test(r.Context(), r.PathValue("name"))
	if err != nil {
		return web.WriteJSON(w, testResponse{Code: new("OIDC_PROVIDER_CONNECTION_FAILED"), Detail: new("Failed to connect to OIDC provider"),
			ErrorType: new("ConnectionError"), ErrorDetails: new(err.Error())})
	}
	return web.WriteJSON(w, testResponse{Success: true, Authorization: optional(e.Authorization), Token: optional(e.Token), Userinfo: optional(e.Userinfo),
		Keys: optional(e.Keys), Issuer: optional(e.Issuer)})
}
