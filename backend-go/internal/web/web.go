// Package web holds what every endpoint shares: routing, error responses, security headers and CSRF protection.
package web

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

const (
	apiRoot        = "/api/v1"
	requestTimeout = 60 * time.Second

	SessionCookie = "gp_session"
	CSRFCookie    = "csrf-token"
)

// Handler is an endpoint. A *problem.Error it returns is sent to the client; any other error is logged and sent as a 500.
type Handler func(w http.ResponseWriter, r *http.Request) error

// UserHandler is an endpoint for signed-in users.
type UserHandler func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error

// Authenticator finds out who sends a request, or returns a *problem.Error.
type Authenticator func(r *http.Request) (Identity, error)

type Router struct {
	mux          *http.ServeMux
	cfg          *config.Config
	authenticate Authenticator

	metrics   *metrics.Registry
	blocked   func() bool // see BlockWhen
	unblocked []string

	endpoints []Endpoint // see TakeEndpoints
}

// Measure counts requests and how long they take.
func (router *Router) Measure(m *metrics.Registry) { router.metrics = m }

// quiet are requests that come all the time, and those with a secret in the address. They are not in the log.
var quiet = regexp.MustCompile(`^/api/(v1/(system/(health|metrics)|registration-invitations/|public/share-links/)|health$|prometheus/metrics$)`)

// answered notices what is sent to the client.
type answered struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (a *answered) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
	a.ResponseWriter.WriteHeader(status)
}

func (a *answered) Write(p []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
	}
	n, err := a.ResponseWriter.Write(p)
	a.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController find the connection.
func (a *answered) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (router *Router) finished(a *answered, r *http.Request, begun time.Time, requestID string) {
	if isInside(r.Context()) {
		return // it is part of another request
	}
	status := cmp.Or(a.status, http.StatusOK)
	_, route, _ := strings.Cut(r.Pattern, " ")
	if route == "" {
		route = "NOT_FOUND" // not the address: there would be as many series as somebody can think of
	}
	router.metrics.Since("http_server_requests_seconds", begun, "method", r.Method, "outcome", outcomes[min(max(status/100, 1), 5)-1], "status", strconv.Itoa(status), "uri", route)
	if router.cfg.AccessLog && !quiet.MatchString(r.URL.Path) {
		slog.Info("request", "method", r.Method, "path", r.URL.Path, "status", status, "bytes", a.bytes, "ms", time.Since(begun).Milliseconds(), "requestId", requestID)
	}
}

var outcomes = []string{"INFORMATIONAL", "SUCCESS", "REDIRECTION", "CLIENT_ERROR", "SERVER_ERROR"}

// BlockWhen refuses all requests while blocked returns true, except for these routes.
func (router *Router) BlockWhen(blocked func() bool, except ...string) {
	router.blocked, router.unblocked = blocked, except
}

func (router *Router) checkBlocked(w http.ResponseWriter, r *http.Request) error {
	if router.blocked == nil || !router.blocked() {
		return nil
	}
	method, path, _ := strings.Cut(r.Pattern, " ")
	if slices.Contains(router.unblocked, method+" "+strings.TrimPrefix(path, apiRoot)) {
		return nil
	}
	w.Header().Set("X-GeoPulse-Restore-Blocked", "true")
	w.Header().Set("Cache-Control", "no-store")
	return &problem.Error{Status: http.StatusServiceUnavailable, Code: "RESTORE_IN_PROGRESS",
		Detail: "GeoPulse is unavailable while full restore activation requires administrator attention."}
}

func NewRouter(cfg *config.Config, authenticate Authenticator) *Router {
	r := &Router{mux: http.NewServeMux(), cfg: cfg, authenticate: authenticate}
	r.mux.Handle("/", r.wrap(func(w http.ResponseWriter, req *http.Request) error {
		if allowed := r.methods(req); len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			return &problem.Error{Status: http.StatusMethodNotAllowed, Code: "METHOD_NOT_ALLOWED", Detail: "This address does not support " + req.Method}
		}
		slog.Warn("endpoint is not implemented", "method", req.Method, "path", req.URL.Path)
		return problem.NotFound("NOT_FOUND", "Resource not found")
	}))
	return r
}

// methods returns what an address supports, or nothing when it does not exist.
func (router *Router) methods(r *http.Request) (allowed []string) {
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		other := r.Clone(r.Context())
		other.Method = method
		if _, pattern := router.mux.Handler(other); pattern != "/" {
			allowed = append(allowed, method)
		}
	}
	return allowed
}

// ServeHTTP resolves dot segments, also encoded ones, and leaves out a slash at the end, as the Java backend does. The mux
// alone would answer with a redirect. Query parameters without a value count as left out, as in Java.
func (router *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	clean, query := path.Clean("/"+r.URL.Path), withoutEmpty(r.URL.RawQuery)
	if clean != r.URL.Path || query != r.URL.RawQuery {
		r = r.Clone(r.Context())
		r.URL.RawQuery = query
		if clean != r.URL.Path {
			r.URL.Path, r.URL.RawPath = clean, ""
		}
	}
	router.mux.ServeHTTP(w, forwardAddress(r, router.cfg.Proxy))
}

func withoutEmpty(query string) string {
	if query == "" {
		return ""
	}
	parameters := slices.DeleteFunc(strings.Split(query, "&"), func(p string) bool {
		_, value, _ := strings.Cut(p, "=")
		return value == ""
	})
	return strings.Join(parameters, "&")
}

// User registers an endpoint for signed-in users, for example "GET /timeline". An API token needs one of the given scopes.
// Without any that is read for GET, and write for everything else.
func (router *Router) User(route string, h UserHandler, scopes ...string) {
	if len(scopes) == 0 {
		scopes = []string{ScopeWrite}
		if strings.HasPrefix(route, "GET ") {
			scopes = []string{ScopeRead}
		}
	}
	router.restricted(route, h, func(Identity) bool { return true }, scopes...)
}

// Admin registers an endpoint for administrators. An API token of one needs access to everything.
func (router *Router) Admin(route string, h UserHandler) {
	router.restricted(route, h, func(who Identity) bool { return who.Role == RoleAdmin }, ScopeAll)
}

// AdminView is like Admin for an endpoint without secrets, which the users of a demo may see as well.
func (router *Router) AdminView(route string, h UserHandler) {
	router.restricted(route, h, func(who Identity) bool {
		return who.Role == RoleAdmin || router.cfg.Demo.Enabled && router.cfg.Demo.AdminReadOnly
	}, ScopeAll)
}

// UserAt is like User for a full path outside of /api/v1.
func (router *Router) UserAt(route string, h UserHandler, scopes ...string) {
	router.register(route, router.onlyFor(route, h, func(Identity) bool { return true }, scopes...))
}

func (router *Router) restricted(route string, h UserHandler, allowed func(Identity) bool, scopes ...string) {
	router.handle(route, router.onlyFor(route, h, allowed, scopes...))
}

func (router *Router) onlyFor(route string, h UserHandler, allowed func(Identity) bool, scopes ...string) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		who, err := router.whoAsks(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			return err
		}
		if !allowed(who) {
			return problem.Forbidden("ACCESS_DENIED", "")
		}
		if router.cfg.Demo.Enabled && blockedForDemoUsers(route) && who.Role != RoleAdmin {
			return errDemo(w)
		}
		if err := who.Require(scopes...); err != nil {
			return err
		}
		return h(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, who)), who.UserID)
	}
}

// Public registers an endpoint anyone can call.
func (router *Router) Public(route string, h Handler) {
	if router.cfg.Demo.Enabled && blockedInDemo(route) {
		h = func(w http.ResponseWriter, _ *http.Request) error { return errDemo(w) }
	}
	router.handle(route, h)
}

func (router *Router) handle(route string, h Handler) {
	router.register(fullRoute(route), h)
}

func fullRoute(route string) string {
	method, path, _ := strings.Cut(route, " ")
	return method + " " + apiRoot + path
}

// Alias registers another full path of a public endpoint, which monitoring of older installations asks for.
func (router *Router) Alias(route string, h Handler) { router.register(route, h) }

// Legacy registers an endpoint at a full path from before /api/v1, which trackers in the field still use.
func (router *Router) Legacy(route string, h Handler) {
	if router.cfg.Demo.Enabled {
		h = func(w http.ResponseWriter, _ *http.Request) error { return errDemo(w) }
	}
	router.register(route, h)
}

func (router *Router) register(route string, h Handler) {
	router.mux.Handle(route, router.wrap(h))
	if last := len(router.endpoints) - 1; last < 0 || cmp.Or(router.endpoints[last].Pattern, router.endpoints[last].Route) != route { // it was not registered with API, so nothing is known about it
		router.endpoints = append(router.endpoints, Endpoint{Route: route})
	}
}

func (router *Router) wrap(h Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), longKey{}, r.Context()), requestTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		requestID := uuid.New().String()
		a := &answered{ResponseWriter: w}
		w = a
		defer router.finished(a, r, time.Now(), requestID)
		router.setHeaders(w.Header(), requestID)

		if router.preflight(w, r) {
			return
		}
		err := router.checkBlocked(w, r)
		if err == nil {
			err = router.checkCSRF(w, r)
		}
		if err == nil {
			err = call(h, w, r)
		}
		if err == nil || errors.Is(ctx.Err(), context.Canceled) { // canceled: the client is gone
			return
		}
		p, ok := errors.AsType[*problem.Error](err)
		if !ok || p.Status >= 500 && p.Code != "RESTORE_IN_PROGRESS" {
			slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "requestId", requestID, "error", err)
		}
		if !ok {
			p = &problem.Error{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Detail: "An unexpected error occurred"}
		}
		writeProblem(w, r, p, requestID)
	})
}

type longKey struct{}

// WithoutTimeout is for files, which may take as long as the connection of the client needs. It ends when the client is gone.
func WithoutTimeout(r *http.Request) context.Context {
	return r.Context().Value(longKey{}).(context.Context)
}

// WithoutDeadlines lets a request take longer than the server allows usually, for large files and slow connections.
func WithoutDeadlines(w http.ResponseWriter) {
	c := http.NewResponseController(w)
	if err := errors.Join(c.SetReadDeadline(time.Time{}), c.SetWriteDeadline(time.Time{})); err != nil {
		slog.Warn("a request may be cut off", "error", err)
	}
}

// call turns a panic into an error, so that the client gets an answer. ErrAbortHandler is not a fault, see writeJSON.
func call(h Handler, w http.ResponseWriter, r *http.Request) (err error) {
	defer func() {
		if fault := recover(); fault == http.ErrAbortHandler {
			panic(fault)
		} else if fault != nil {
			err = fmt.Errorf("panic: %v\n%s", fault, debug.Stack())
		}
	}()
	return h(w, r)
}

// WriteJSON sends v with status 200.
func WriteJSON(w http.ResponseWriter, v any) error {
	writeJSON(w, http.StatusOK, "application/json;charset=UTF-8", v)
	return nil
}

// WriteCreated sends v with status 201.
func WriteCreated(w http.ResponseWriter, v any) error {
	writeJSON(w, http.StatusCreated, "application/json;charset=UTF-8", v)
	return nil
}

// WriteAccepted sends v with status 202: the work goes on in the background.
func WriteAccepted(w http.ResponseWriter, v any) error {
	writeJSON(w, http.StatusAccepted, "application/json;charset=UTF-8", v)
	return nil
}

// writeJSON encodes straight to the client, so a large response is never held in memory as a whole.
func writeJSON(w http.ResponseWriter, status int, contentType string, v any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, v); err != nil {
		// Usually the client is gone. Closing the connection keeps a cut-off response from passing for a complete one.
		slog.Warn("response not sent completely", "error", err)
		panic(http.ErrAbortHandler)
	}
}

// WriteFile sends a file while it is written. An error after the beginning can only end the connection.
func WriteFile(w http.ResponseWriter, name, contentType string, write func(io.Writer) error) error {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	WithoutDeadlines(w)
	out := &started{Writer: w}
	err := write(out)
	if err != nil && out.wrote {
		slog.Warn("file not sent completely", "name", name, "error", err)
		panic(http.ErrAbortHandler)
	}
	if err != nil {
		w.Header().Del("Content-Disposition")
	}
	return err
}

// started notices when the first bytes were sent.
type started struct {
	io.Writer
	wrote bool
}

func (s *started) Write(data []byte) (int, error) {
	s.wrote = true
	return s.Writer.Write(data)
}

// Problem is the answer to a request that failed.
//
//openapi:schema ApiProblemResponse
//openapi:about RFC 9457 problem details with stable GeoPulse extensions
type Problem struct {
	Type     string `json:"type" openapi:"format=uri"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitzero"`
	Instance string `json:"instance" openapi:"format=uri"`
	// Stable machine-readable error code
	Code string `json:"code" example:"EXPORT_NOT_FOUND" openapi:"required,as=ApiErrorCode"`
	// Unique identifier for this error
	ErrorID string `json:"errorId" openapi:"required"`
	// Request correlation identifier
	RequestID string `json:"requestId" openapi:"required"`
	// Field of the request body that could not be read, when applicable
	Field string `json:"field,omitzero"`
	// Scope the API token lacks, when applicable
	RequiredScope string `json:"requiredScope,omitzero"` // where Home Assistant looks for it
	// Error-code specific parameters, used to format the detail
	Parameters map[string]any `json:"parameters,omitempty"`
	// Validation failures, when applicable
	Violations []problem.Violation `json:"violations,omitempty"`
}

func writeProblem(w http.ResponseWriter, r *http.Request, e *problem.Error, requestID string) {
	errorID := uuid.New().String()
	w.Header().Set("X-Error-Id", errorID)
	scope, _ := e.Parameters["requiredScope"].(string)
	if scope != "" {
		w.Header().Set("X-GeoPulse-Required-Scope", scope)
	}
	writeJSON(w, e.Status, "application/problem+json", Problem{Type: "urn:geopulse:error:" + e.Code, Title: http.StatusText(e.Status), Status: e.Status, Detail: e.Detail,
		Instance: strings.TrimPrefix(r.URL.EscapedPath(), apiRoot), Code: e.Code, ErrorID: errorID, RequestID: requestID, Field: e.Field, Parameters: e.Parameters,
		RequiredScope: scope, Violations: e.Violations})
}

const (
	cspStrict = "default-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data: https:; " +
		"connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	cspDevelopment = "default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval' https://cdnjs.cloudflare.com https://unpkg.com; " +
		"style-src 'self' 'unsafe-inline' https://cdnjs.cloudflare.com https://unpkg.com; font-src 'self' https://cdnjs.cloudflare.com; " +
		"img-src 'self' data: https: blob:; connect-src 'self' https:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
)

func (router *Router) setHeaders(h http.Header, requestID string) {
	h.Set("X-Request-Id", requestID)
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Xss-Protection", "1; mode=block")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(self), payment=()")
	if router.cfg.Cookies.Secure {
		h.Set("Content-Security-Policy", cspStrict)
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	} else {
		h.Set("Content-Security-Policy", cspDevelopment)
	}
}

// checkCSRF is the double-submit-cookie check the frontend works with. The header is optional except for forms, as in the
// Java backend: forms are all that other sites can send without the browser asking first.
func (router *Router) checkCSRF(w http.ResponseWriter, r *http.Request) error {
	cookie, err := r.Cookie(CSRFCookie)
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if err != nil {
			http.SetCookie(w, NewCookie(router.cfg, CSRFCookie, rand.Text(), 2*time.Hour))
		}
		return nil
	}
	header := r.Header.Get("X-CSRF-Token")
	if _, noSession := r.Cookie(SessionCookie); noSession != nil {
		return nil
	}
	if header == "" {
		if isForm(r) {
			return problem.BadRequest("CSRF_TOKEN_INVALID", "CSRF token is required")
		}
		return nil
	}
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) != 1 {
		return problem.BadRequest("CSRF_TOKEN_INVALID", "CSRF token is invalid")
	}
	return nil
}

func isForm(r *http.Request) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mediaType == "multipart/form-data" || mediaType == "application/x-www-form-urlencoded"
}

// NewCookie builds a cookie with the settings all cookies share. Without a lifetime it deletes the cookie. Only the
// CSRF cookie is readable by scripts, because the frontend repeats it in a header.
func NewCookie(cfg *config.Config, name, value string, lifetime time.Duration) *http.Cookie {
	maxAge := int(lifetime.Seconds())
	if maxAge == 0 {
		maxAge = -1
	}
	return &http.Cookie{
		Name: name, Value: value, MaxAge: maxAge, Path: "/", Domain: cfg.Cookies.Domain,
		HttpOnly: name != CSRFCookie, Secure: cfg.Cookies.Secure, SameSite: http.SameSiteLaxMode,
	}
}
