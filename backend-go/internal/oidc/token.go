package oidc

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// claims are what a provider says in a token about somebody who signs in or out.
type claims struct {
	jwt.Claims
	Nonce   *string        `json:"nonce"`
	Email   string         `json:"email"`
	Name    string         `json:"name"`
	Picture string         `json:"picture"`
	Session string         `json:"sid"` // at the provider
	Events  map[string]any `json:"events"`
}

// algorithms are the signatures that are accepted. All need a public key; the others would let anyone sign.
var algorithms = []jose.SignatureAlgorithm{jose.RS256, jose.RS384, jose.RS512, jose.PS256, jose.PS384, jose.PS512, jose.ES256, jose.ES384, jose.ES512}

// verify checks that a token was signed by the provider for us. Whether it is still valid is up to the caller.
func (k *keys) verify(ctx context.Context, token string, p *provider) (*claims, error) {
	parsed, err := jwt.ParseSigned(token, algorithms)
	if err != nil {
		return nil, err
	}
	key, err := k.find(ctx, p.Keys, parsed.Headers[0].KeyID)
	if err != nil {
		return nil, err
	}
	var c claims
	if err := parsed.Claims(key, &c); err != nil {
		return nil, err
	}
	if c.Issuer != p.Issuer {
		return nil, fmt.Errorf("the issuer is %q instead of %q", c.Issuer, p.Issuer)
	}
	if !c.Audience.Contains(p.ClientID) {
		return nil, fmt.Errorf("the token is for %q instead of %q", c.Audience, p.ClientID)
	}
	return &c, nil
}

// keys remembers the public keys of providers.
type keys struct {
	client   *client
	settings *settings.Store

	mu    sync.Mutex
	byURL map[string]keySet
}

type keySet struct {
	keys []jose.JSONWebKey
	at   time.Time
}

// A provider may have new keys at any time. But tokens with invented key IDs, which anyone can send, must not make us ask
// it again and again.
const askAgainAfter = time.Minute

func (k *keys) find(ctx context.Context, url, id string) (*jose.JSONWebKey, error) {
	v, err := k.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	known, found := k.byURL[url]
	k.mu.Unlock()
	age := time.Since(known.at)
	key := known.key(id)
	if !found || age > max(1, time.Duration(v.Int("auth.oidc.jwks-cache.ttl-hours")))*time.Hour || key == nil && age > askAgainAfter {
		fresh, err := k.load(ctx, url)
		switch {
		case err == nil:
			key = fresh.key(id)
		case !found:
			return nil, err
		default:
			slog.Warn("keys of the OIDC provider cannot be loaded, using the old ones", "url", url, "error", err)
		}
	}
	if key == nil {
		return nil, fmt.Errorf("the provider has no key %q", id)
	}
	return key, nil
}

func (k *keys) load(ctx context.Context, url string) (keySet, error) {
	var answer struct {
		Keys []jsontext.Value `json:"keys"`
	}
	if err := k.client.get(ctx, url, &answer); err != nil {
		return keySet{}, err
	}
	set := keySet{at: time.Now()}
	for _, text := range answer.Keys {
		var key jose.JSONWebKey
		if err := json.Unmarshal(text, &key); err == nil { // a provider may also have keys of kinds we do not need
			set.keys = append(set.keys, key)
		}
	}
	if len(set.keys) == 0 {
		return keySet{}, errors.New("the provider has no keys that can be used")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.byURL[url] = set
	return set, nil
}

// key returns nil when there is no such key. A token does not need to name the key if there is only one.
func (s keySet) key(id string) *jose.JSONWebKey {
	if id == "" && len(s.keys) == 1 {
		return &s.keys[0]
	}
	if i := slices.IndexFunc(s.keys, func(key jose.JSONWebKey) bool { return id != "" && key.KeyID == id }); i >= 0 {
		return &s.keys[i]
	}
	return nil
}
