package web

import (
	"net/http"
	"slices"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Identity is who sends a request.
type Identity struct {
	UserID  uuid.UUID
	Role    string
	Session *uuid.UUID // that the request belongs to, or nil for an API token
	Token   *uuid.UUID // the API token that was sent, or nil
	Scopes  []string   // what the API token may do
}

const RoleAdmin = "ADMIN"

// What an API token can be limited to. ScopeAll is without limits.
const (
	ScopeAll    = "all"
	ScopeRead   = "read"
	ScopeWrite  = "write"
	ScopeIngest = "gps:ingest"
	ScopeExport = "export"
	ScopeImport = "import"
)

// AnyScope is for endpoints that every valid API token may use.
var AnyScope = []string{ScopeRead, ScopeWrite, ScopeIngest, ScopeExport, ScopeImport}

// Allows tells whether the request may do what one of the scopes stands for. A session may do everything its user may.
func (i Identity) Allows(scopes ...string) bool {
	return i.Token == nil || slices.Contains(i.Scopes, ScopeAll) ||
		slices.ContainsFunc(scopes, func(s string) bool { return slices.Contains(i.Scopes, s) })
}

// Require fails when an API token may not do what one of the scopes stands for.
func (i Identity) Require(w http.ResponseWriter, scopes ...string) error {
	if i.Allows(scopes...) {
		return nil
	}
	w.Header().Set("X-GeoPulse-Required-Scope", scopes[0])
	return problem.Forbidden("API_TOKEN_SCOPE_REQUIRED", "This API token does not have the '"+scopes[0]+"' scope.").
		With(map[string]any{"requiredScope": scopes[0]})
}

type identityKey struct{}

// WhoIs returns who sends the request, for the few endpoints that need more than the ID of the user.
func WhoIs(r *http.Request) Identity {
	who, _ := r.Context().Value(identityKey{}).(Identity)
	return who
}

// ClientIP returns the peer address or the address reported by a trusted proxy.
func ClientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientIPKey{}).(string); ok {
		return ip
	}
	if ip := peerAddress(r); ip.IsValid() {
		return ip.String()
	}
	return ""
}
