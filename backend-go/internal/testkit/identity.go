package testkit

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json/v2"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// IdentityProvider is an OpenID Connect server for any number of providers: each has an address of its own below URL.
type IdentityProvider struct {
	URL string

	t      testing.TB
	mu     sync.Mutex
	key    jose.JSONWebKey
	tokens map[string]string // by code
	broken bool
	calls  map[string]int // by the last part of the path
}

// ClientID is how the backend is registered there.
const ClientID = "geopulse-client"

func StartIdentityProvider(t testing.TB) *IdentityProvider {
	p := newIdentityProvider(t)
	server := httptest.NewServer(p)
	t.Cleanup(server.Close)
	p.URL = server.URL
	return p
}

// StartPrivateIdentityProvider starts one with a certificate that no system trusts. It is returned as PEM, and is valid for
// 127.0.0.1 but not for localhost.
func StartPrivateIdentityProvider(t testing.TB) (p *IdentityProvider, certificate []byte) {
	p = newIdentityProvider(t)
	server := httptest.NewUnstartedServer(p)
	server.Config.ErrorLog = log.New(io.Discard, "", 0) // refused handshakes
	server.StartTLS()
	t.Cleanup(server.Close)
	p.URL = server.URL
	return p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
}

func newIdentityProvider(t testing.TB) *IdentityProvider {
	p := &IdentityProvider{t: t, tokens: map[string]string{}, calls: map[string]int{}}
	p.ChangeKey()
	return p
}

// ChangeKey lets the provider sign with a new key.
func (p *IdentityProvider) ChangeKey() {
	p.t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		p.t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.key = jose.JSONWebKey{Key: key, KeyID: rand.Text(), Algorithm: string(jose.RS256), Use: "sig"}
}

// Break lets the server refuse everything from now on.
func (p *IdentityProvider) Break() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.broken = true
}

// Calls returns how often a path was asked for, such as "jwks".
func (p *IdentityProvider) Calls(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[path]
}

// Env configures providers with these names.
func (p *IdentityProvider) Env(names ...string) Env {
	env := Env{}
	for _, name := range names {
		for option, value := range map[string]string{"ENABLED": "true", "NAME": strings.ToUpper(name), "CLIENT_ID": ClientID, "CLIENT_SECRET": "secret",
			"DISCOVERY_URL": p.Discovery(name)} {
			env["GEOPULSE_OIDC_PROVIDER_"+strings.ToUpper(name)+"_"+option] = value
		}
	}
	return env
}

func (p *IdentityProvider) issuer(name string) string { return p.URL + "/" + name }

func (p *IdentityProvider) Discovery(name string) string {
	return p.issuer(name) + "/.well-known/openid-configuration"
}

func (p *IdentityProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	issuer, path := p.issuer(parts[1]), parts[len(parts)-1]
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls[path]++
	answer := M{}
	switch {
	case p.broken:
		w.WriteHeader(http.StatusServiceUnavailable)
	case path == "openid-configuration":
		answer = M{"issuer": issuer, "authorization_endpoint": issuer + "/authorize?tenant=1", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks",
			"end_session_endpoint": issuer + "/logout"}
	case path == "jwks":
		answer = M{"keys": []any{M{"kty": "FUTURE", "kid": "x"}, p.key.Public()}}
	case path == "token" && r.PostFormValue("client_secret") == "secret" && p.tokens[r.PostFormValue("code")] != "":
		answer = M{"access_token": "access", "token_type": "Bearer", "id_token": p.tokens[r.PostFormValue("code")]}
		delete(p.tokens, r.PostFormValue("code"))
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
	json.MarshalWrite(w, answer)
}

// SignIn lets somebody sign in at the address the backend has sent them to. It returns what their browser then sends to
// the backend. The claims are those of the ID token in addition to the usual ones, or instead of them; nil removes one.
func (p *IdentityProvider) SignIn(authorizationURL string, claims M) M {
	p.t.Helper()
	target, err := url.Parse(authorizationURL)
	if err != nil {
		p.t.Fatal(err)
	}
	all := M{"nonce": target.Query().Get("nonce"), "exp": time.Now().Add(5 * time.Minute).Unix(), "sid": rand.Text()}
	for name, value := range claims {
		all[name] = value
	}
	code := rand.Text()
	token := p.Sign(strings.Split(target.Path, "/")[1], all)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tokens[code] = token
	return M{"code": code, "state": target.Query().Get("state")}
}

// Sign returns a token of a provider for the backend. Claims that are nil are left out.
func (p *IdentityProvider) Sign(name string, claims M) string {
	p.t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key}, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	all := M{"iss": p.issuer(name), "aud": ClientID, "iat": time.Now().Unix()}
	for claim, value := range claims {
		if all[claim] = value; value == nil {
			delete(all, claim)
		}
	}
	token, err := jwt.Signed(signer).Claims(all).Serialize()
	if err != nil {
		p.t.Fatal(err)
	}
	return token
}
