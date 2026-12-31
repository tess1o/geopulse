package oidc_test

import (
	"crypto/rand"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const secret = "correct-horse-battery"

// fixture has a backend with the providers corp and other. Anna is registered with a password and linked with corp.
type fixture struct {
	*testkit.Backend
	t    *testing.T
	idp  *testkit.IdentityProvider
	anna *testkit.User
}

func start(t *testing.T, env ...testkit.Env) fixture {
	t.Parallel()
	idp := testkit.StartIdentityProvider(t)
	f := fixture{testkit.Start(t, append(env, idp.Env("corp", "other"))...), t, idp, nil}
	f.register("anna")
	f.anna = f.Browser(f.Anonymous().Post("/auth/sessions", M{"email": "anna@example.com", "password": secret}).Want(200).Cookie("gp_session"))
	f.connect("anna", "corp", "anna-corp")
	return f
}

func (f fixture) register(name string) {
	f.t.Helper()
	f.Anonymous().Post("/registrations", M{"email": name + "@example.com", "password": secret, "fullName": name}).Want(201)
}

func (f fixture) connect(name, provider, subject string) {
	f.t.Helper()
	f.Exec(`INSERT INTO user_oidc_connections (user_id, provider_name, external_user_id, last_login_at)
		SELECT id, $2, $3, now() - interval '1 day' FROM users WHERE full_name = $1`, name, provider, subject)
}

type started struct{ AuthorizationURL, State, RedirectURI string }

// who are the claims of somebody at a provider.
func who(subject, name string) M {
	return M{"sub": subject, "email": name + "@example.com", "name": strings.ToUpper(name)}
}

// back lets somebody sign in at the provider and come back.
func (f fixture) back(begun *testkit.Response, claims M) *testkit.Response {
	f.t.Helper()
	at := testkit.JSON[started](begun.Want(200)).AuthorizationURL
	return f.Anonymous().Post("/auth/oidc/callbacks", f.idp.SignIn(at, claims))
}

func (f fixture) signIn(provider string, claims M) *testkit.Response {
	f.t.Helper()
	return f.back(f.Anonymous().Post("/auth/oidc/login-authorizations/"+provider, nil), claims)
}

// linkingToken lets somebody with Anna's address sign in with an identity that is not linked.
func (f fixture) linkingToken(provider, subject string) string {
	f.t.Helper()
	type linking struct {
		Parameters struct {
			Linking struct {
				Email, NewProvider, LinkingToken string
				VerificationMethods              struct {
					Password      bool
					OidcProviders []string
				}
			}
		}
	}
	r := f.signIn(provider, who(subject, "anna"))
	r.WantProblem(409, "OIDC_ACCOUNT_LINKING_REQUIRED")
	l := testkit.JSON[linking](r).Parameters.Linking
	if l.Email != "anna@example.com" || l.NewProvider != provider || !l.VerificationMethods.Password || !slices.Contains(l.VerificationMethods.OidcProviders, "corp") {
		f.t.Fatalf("got %s", r.Body)
	}
	return l.LinkingToken
}

func (f fixture) verifyWith(provider, linkingToken string) *testkit.Response {
	f.t.Helper()
	return f.Anonymous().Post("/auth/oidc/account-links/oidc", M{"verificationProvider": provider, "newProvider": "other", "linkingToken": linkingToken})
}

func (f fixture) wantSignedIn(r *testkit.Response, name string) *testkit.User {
	f.t.Helper()
	u := f.Browser(r.Want(200).Cookie("gp_session"))
	if got := testkit.JSON[struct{ Email string }](u.Get("/users/me").Want(200)).Email; got != name+"@example.com" {
		f.t.Fatalf("signed in as %s", got)
	}
	return u
}

func (f fixture) wantConnections(name, want string) {
	f.t.Helper()
	got := testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(provider_name || ':' || external_user_id, ' ' ORDER BY provider_name), '')
		FROM user_oidc_connections c JOIN users u ON u.id = c.user_id WHERE u.email = $1`, name+"@example.com")
	if got != want {
		f.t.Errorf("%s is linked with %q, want %q", name, got, want)
	}
}

func TestProvidersFromTheEnvironmentAndTheDatabase(t *testing.T) {
	f := start(t)
	insert := `INSERT INTO oidc_providers (name, display_name, enabled, client_id, client_secret_encrypted, client_secret_key_id, discovery_url, icon)
		VALUES ($1, $2, $3, 'x', 'x', 'v1', 'http://localhost:1/x', 'pi pi-google')`
	f.Exec(insert, "google", "Google", true)
	f.Exec(insert, "other", "Off", false)
	// The list does not need the providers to answer, so the sign-in page works without them.
	f.idp.Break()
	got := string(f.Anonymous().Get("/auth/oidc/providers").Want(200).Body)
	if want := `[{"name":"corp","displayName":"CORP","icon":null},{"name":"google","displayName":"Google","icon":"pi pi-google"}]`; got != want {
		t.Errorf("got %s", got)
	}
	f.Anonymous().Post("/auth/oidc/login-authorizations/other", nil).WantProblem(400, "OIDC_PROVIDER_INVALID")
	f.Anonymous().Post("/auth/oidc/login-authorizations/unknown", nil).WantProblem(400, "OIDC_PROVIDER_INVALID")
	f.Anonymous().Post("/auth/oidc/login-authorizations/corp", nil).WantProblem(502, "OIDC_PROVIDER_CONNECTION_FAILED")
}

func TestTheBrowserIsSentToTheProvider(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_PUBLIC_BASE_URL": "", "GEOPULSE_UI_URL": " https://geo.example , https://other.example"})
	begun := testkit.JSON[started](f.Anonymous().Post("/auth/oidc/login-authorizations/corp?redirectUri=/app/trips", nil).Want(200))
	at, err := url.Parse(begun.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	q := at.Query()
	if at.Path != "/corp/authorize" || q.Get("tenant") != "1" || q.Get("response_type") != "code" || q.Get("client_id") != testkit.ClientID ||
		q.Get("redirect_uri") != "https://geo.example/oidc/callback" || q.Get("scope") != "openid profile email" || q.Get("state") != begun.State ||
		len(q.Get("nonce")) < 20 || begun.RedirectURI != "/app/trips" {
		t.Errorf("got %+v", begun)
	}
	f.Set("auth.oidc.callback-base-url", "https://set.example")
	begun = testkit.JSON[started](f.Anonymous().Post("/auth/oidc/login-authorizations/corp", nil).Want(200))
	if !strings.Contains(begun.AuthorizationURL, "redirect_uri=https%3A%2F%2Fset.example%2Foidc%2Fcallback") || begun.RedirectURI != "/app/timeline" {
		t.Errorf("got %+v", begun)
	}
}

func TestALinkedUserSignsIn(t *testing.T) {
	f := start(t)
	r := f.signIn("corp", who("anna-corp", "new-address"))
	f.wantSignedIn(r, "anna")
	if got := testkit.JSON[M](r)["redirectUri"]; got != "/app/timeline" {
		t.Errorf("got redirect %v", got)
	}
	if !testkit.Value[bool](f.Backend, `SELECT last_login_at > now() - interval '1 minute' FROM user_oidc_connections`) {
		t.Error("the time of the last login is old")
	}
	if got := testkit.Value[string](f.Backend, `SELECT auth_method || ' ' || oidc_provider || ' ' || idp_subject FROM user_sessions WHERE oidc_provider IS NOT NULL`); got != "OIDC corp anna-corp" {
		t.Errorf("got session %s", got)
	}
}

func TestSomebodyNewGetsAnAccount(t *testing.T) {
	f := start(t)
	f.Set("system.user.default-distance-unit", "MILES")
	f.Set("system.user.default-temperature-unit", "FAHRENHEIT")
	ben := f.wantSignedIn(f.signIn("other", M{"sub": "ben-1", "email": "ben@example.com", "name": "Ben", "picture": "https://x/" + strings.Repeat("x", 600)}), "ben")
	profile := testkit.JSON[struct {
		FullName      string
		HasPassword   bool
		UIPreferences struct{ DistanceUnit, TemperatureUnit string }
	}](ben.Get("/users/me").Want(200))
	if profile.FullName != "Ben" || profile.HasPassword || profile.UIPreferences.DistanceUnit != "MILES" || profile.UIPreferences.TemperatureUnit != "FAHRENHEIT" {
		t.Errorf("got %+v", profile)
	}
	f.wantConnections("ben", "other:ben-1")

	for _, setting := range []string{"auth.oidc.registration.enabled", "auth.registration.enabled"} {
		f.Set(setting, "false")
		f.signIn("other", who("cleo-1", "cleo")).WantProblem(403, "OIDC_REGISTRATION_DISABLED")
		f.wantSignedIn(f.signIn("other", who("ben-1", "ben")), "ben")
		f.Set(setting, "true")
	}
}

func TestTheFirstUserWithAProviderIsAdministrator(t *testing.T) {
	t.Parallel()
	idp := testkit.StartIdentityProvider(t)
	f := fixture{testkit.Start(t, idp.Env("corp"), testkit.Env{"GEOPULSE_FIRST_USER_ADMIN": "true"}), t, idp, nil}
	for _, c := range [][2]string{{"anna", "ADMIN"}, {"ben", "USER"}} {
		u := f.wantSignedIn(f.signIn("corp", who(c[0], c[0])), c[0])
		if got := testkit.JSON[M](u.Get("/users/me").Want(200))["role"]; got != c[1] {
			t.Errorf("%s is %v", c[0], got)
		}
	}
}

func TestLoginWithProvidersCanBeSwitchedOffButNotForAdministrators(t *testing.T) {
	f := start(t)
	begin := func() *testkit.Response {
		return f.Anonymous().Post("/auth/oidc/login-authorizations/corp", nil).Want(200)
	}
	first, second, third := begin(), begin(), begin()
	f.Set("auth.oidc.login.enabled", "false")
	f.Anonymous().Post("/auth/oidc/login-authorizations/corp", nil).WantProblem(403, "OIDC_LOGIN_DISABLED")
	f.back(first, who("anna-corp", "anna")).WantProblem(403, "OIDC_LOGIN_DISABLED")
	f.back(second, who("new", "new")).WantProblem(403, "OIDC_LOGIN_DISABLED")
	f.Exec(`UPDATE users SET role = 'ADMIN'`)
	f.wantSignedIn(f.back(third, who("anna-corp", "anna")), "anna")
}

func TestATokenThatIsNotForThisSignInIsRefused(t *testing.T) {
	f := start(t)
	for name, claims := range map[string]M{
		"another nonce":    {"nonce": "x"},
		"no nonce":         {"nonce": nil},
		"expired":          {"exp": time.Now().Add(-time.Second).Unix()},
		"no expiry":        {"exp": nil},
		"another client":   {"aud": "x"},
		"another issuer":   {"iss": "https://evil.example"},
		"no email address": {"email": nil},
		"no subject":       {"sub": nil},
	} {
		all := who("anna-corp", "anna")
		maps.Copy(all, claims)
		if r := f.signIn("corp", all); r.Status != 400 || r.Cookie("gp_session") != "" || !strings.Contains(string(r.Body), "OIDC_AUTHENTICATION_FAILED") {
			t.Errorf("%s: got %d %s", name, r.Status, r.Body)
		}
	}
	f.Anonymous().Post("/auth/oidc/callbacks", M{"code": "x", "state": "unknown"}).WantProblem(400, "OIDC_AUTHENTICATION_FAILED")
	f.Anonymous().Post("/auth/oidc/callbacks", M{}).WantProblem(400, "VALIDATION_FAILED")

	// A state works once, and not for long.
	begin := func() string {
		return testkit.JSON[started](f.Anonymous().Post("/auth/oidc/login-authorizations/corp", nil).Want(200)).AuthorizationURL
	}
	at := begin()
	f.Anonymous().Post("/auth/oidc/callbacks", f.idp.SignIn(at, who("anna-corp", "anna"))).Want(200)
	f.Anonymous().Post("/auth/oidc/callbacks", f.idp.SignIn(at, who("anna-corp", "anna"))).WantProblem(400, "OIDC_AUTHENTICATION_FAILED")
	at = begin()
	f.Exec(`UPDATE oidc_session_states SET expires_at = now()`)
	f.Anonymous().Post("/auth/oidc/callbacks", f.idp.SignIn(at, who("anna-corp", "anna"))).WantProblem(400, "OIDC_AUTHENTICATION_FAILED")
}

func TestNewKeysOfTheProvider(t *testing.T) {
	f := start(t)
	f.signIn("corp", who("anna-corp", "anna")).Want(200)
	f.signIn("corp", who("anna-corp", "anna")).Want(200)
	if n := f.idp.Calls("jwks"); n != 1 {
		t.Errorf("the keys were loaded %d times", n)
	}
	// Right after loading them, an unknown key is not looked for: anyone can send one.
	f.idp.ChangeKey()
	f.signIn("corp", who("anna-corp", "anna")).Want(400)
	if n := f.idp.Calls("jwks"); n != 1 {
		t.Errorf("the keys were loaded %d times", n)
	}
	f.signIn("other", who("x", "somebody")).Want(200)
}

func TestLinkingWithThePassword(t *testing.T) {
	f := start(t)
	body := M{"email": "anna@example.com", "password": secret, "provider": "other", "linkingToken": f.linkingToken("other", "anna-other")}
	r := f.Anonymous().Post("/auth/oidc/account-links/password", body)
	f.wantSignedIn(r, "anna")
	f.wantConnections("anna", "corp:anna-corp other:anna-other")
	f.Anonymous().Post("/auth/oidc/account-links/password", body).WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED")
	f.wantSignedIn(f.signIn("other", who("anna-other", "anna")), "anna")

	// A wrong password uses up the token.
	f.Exec(`DELETE FROM user_oidc_connections WHERE provider_name = 'other'`)
	body["linkingToken"], body["password"] = f.linkingToken("other", "anna-other"), "wrong"
	f.Anonymous().Post("/auth/oidc/account-links/password", body).WantProblem(400, "INVALID_PASSWORD")
	body["password"] = secret
	f.Anonymous().Post("/auth/oidc/account-links/password", body).WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED")
	for field, value := range map[string]string{"email": "ben@example.com", "provider": "corp"} {
		wrong := maps.Clone(body)
		wrong["linkingToken"], wrong[field] = f.linkingToken("other", "anna-other"), value
		f.Anonymous().Post("/auth/oidc/account-links/password", wrong).WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED")
	}
	f.wantConnections("anna", "corp:anna-corp")
}

func TestLinkingWithALinkedProvider(t *testing.T) {
	f := start(t)
	r := f.back(f.verifyWith("corp", f.linkingToken("other", "anna-other")), who("anna-corp", "anna"))
	f.wantSignedIn(r, "anna")
	if got := testkit.JSON[M](r)["redirectUri"]; got != nil {
		t.Errorf("got redirect %v", got)
	}
	f.wantConnections("anna", "corp:anna-corp other:anna-other")

	// The owner can also move to another identity at the same provider.
	f.wantSignedIn(f.back(f.verifyWith("corp", f.linkingToken("corp", "anna-new")), who("anna-corp", "anna")), "anna")
	f.wantConnections("anna", "corp:anna-new other:anna-other")
}

func TestSomebodyElseCannotLinkTheirIdentity(t *testing.T) {
	f := start(t)
	f.register("eve")
	f.connect("eve", "corp", "eve-corp")
	noSubject := who("", "anna")
	noSubject["sub"] = nil
	for name, claims := range map[string]M{"a stranger": who("stranger", "stranger"), "another user": who("eve-corp", "eve"), "nobody": noSubject} {
		for _, provider := range []string{"other", "corp"} {
			r := f.back(f.verifyWith("corp", f.linkingToken(provider, "eve-as-anna")), claims)
			if r.WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED"); r.Cookie("gp_session") != "" {
				t.Errorf("%s is signed in", name)
			}
		}
	}
	f.wantConnections("anna", "corp:anna-corp")
	f.wantConnections("eve", "corp:eve-corp")

	// The owner can still do it afterwards.
	f.wantSignedIn(f.back(f.verifyWith("corp", f.linkingToken("other", "anna-other")), who("anna-corp", "anna")), "anna")
	f.wantConnections("anna", "corp:anna-corp other:anna-other")
}

func TestALinkingTokenStartsOneVerification(t *testing.T) {
	f := start(t)
	token := f.linkingToken("other", "anna-other")
	f.verifyWith("corp", token).Want(200)
	f.verifyWith("corp", token).WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED")
	f.verifyWith("other", f.linkingToken("other", "anna-other")).WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED")
}

func TestAccountsAreLinkedByAddressWhenTheAdministratorTrustsTheProviders(t *testing.T) {
	f := start(t)
	// Whether the provider has checked the address makes no difference.
	for _, verified := range []any{true, false, nil} {
		claims := who("anna-other", "anna")
		claims["email_verified"] = verified
		f.signIn("other", claims).WantProblem(409, "OIDC_ACCOUNT_LINKING_REQUIRED")
		f.Set("auth.oidc.auto-link-accounts", "true")
		f.wantSignedIn(f.signIn("other", claims), "anna")
		f.wantConnections("anna", "corp:anna-corp other:anna-other")
		f.Set("auth.oidc.auto-link-accounts", "false")
		f.Exec(`DELETE FROM user_oidc_connections WHERE provider_name = 'other'`)
	}
	// A new identity at a linked provider replaces the old one.
	f.Set("auth.oidc.auto-link-accounts", "true")
	f.wantSignedIn(f.signIn("corp", who("anna-new", "ANNA")), "anna")
	f.wantConnections("anna", "corp:anna-new")
	if got := testkit.Value[string](f.Backend, `SELECT display_name FROM user_oidc_connections`); got != "ANNA" {
		t.Errorf("got name %s", got)
	}
}

func TestConnectionsInTheProfile(t *testing.T) {
	f := start(t)
	connect := func(subject string) *testkit.Response {
		return f.back(f.anna.Post("/auth/oidc/connections/other/authorizations", nil), who(subject, "somebody"))
	}
	r := connect("anna-other")
	f.wantSignedIn(r, "anna")
	if got := testkit.JSON[M](r)["redirectUri"]; got != "/app/profile" {
		t.Errorf("got redirect %v", got)
	}
	f.wantConnections("anna", "corp:anna-corp other:anna-other")
	type connection struct{ ProviderName, ProviderDisplayName, DisplayName, Email string }
	got := testkit.JSON[[]connection](f.anna.Get("/auth/oidc/connections").Want(200))
	if len(got) != 2 || got[1] != (connection{"other", "OTHER", "SOMEBODY", "anna@example.com"}) {
		t.Errorf("got %+v", got)
	}

	f.register("eve")
	f.connect("eve", "other", "eve-other")
	connect("eve-other").WantProblem(400, "OIDC_ACCOUNT_LINKING_FAILED")
	f.wantConnections("anna", "corp:anna-corp other:anna-other")

	f.anna.Delete("/auth/oidc/connections/unknown").WantProblem(400, "OIDC_PROVIDER_INVALID")
	f.anna.Delete("/auth/oidc/connections/corp").Want(204)
	f.anna.Delete("/auth/oidc/connections/corp").WantProblem(400, "OIDC_PROVIDER_INVALID")
	f.Exec(`UPDATE users SET password_hash = NULL`)
	f.anna.Delete("/auth/oidc/connections/other").WantProblem(400, "OIDC_PROVIDER_INVALID")
	f.wantConnections("anna", "other:anna-other")

	f.Anonymous().Get("/auth/oidc/connections").Want(401)
	f.User("ben").WithAPIToken("read,write").Get("/auth/oidc/connections").WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
}

// logout is a logout token of corp.
func (f fixture) logout(claims M) *testkit.Response {
	f.t.Helper()
	all := M{"jti": rand.Text(), "events": M{"http://schemas.openid.net/event/backchannel-logout": M{}}}
	maps.Copy(all, claims)
	return f.sendLogout(f.idp.Sign("corp", all))
}

func (f fixture) sendLogout(token string) *testkit.Response {
	return f.Anonymous().PostForm("/auth/oidc/backchannel-logouts/corp", url.Values{"logout_token": {token}})
}

func TestTheProviderSignsPeopleOut(t *testing.T) {
	f := start(t)
	signIn := func(sid string) *testkit.User {
		claims := who("anna-corp", "anna")
		claims["sid"] = sid
		return f.wantSignedIn(f.signIn("corp", claims), "anna")
	}
	first, second, third := signIn("1"), signIn("2"), signIn("3")
	f.logout(M{"sid": "1"}).Want(200)
	first.Get("/users/me").Want(401)
	second.Get("/users/me").Want(200)
	f.logout(M{"sid": "unknown"}).Want(200)

	// Sessions that began after the token are not meant.
	f.logout(M{"sub": "anna-corp", "iat": time.Now().Add(-200 * time.Second).Unix()}).Want(200)
	second.Get("/users/me").Want(200)
	f.logout(M{"sub": "anna-corp"}).Want(200)
	second.Get("/users/me").Want(401)
	third.Get("/users/me").Want(401)
	f.anna.Get("/users/me").Want(200) // has signed in with a password
}

func TestInvalidLogoutTokensSignNobodyOut(t *testing.T) {
	f := start(t)
	claims := who("anna-corp", "anna")
	claims["sid"] = "1"
	session := f.wantSignedIn(f.signIn("corp", claims), "anna")
	for name, wrong := range map[string]M{
		"another client": {"aud": "x"},
		"another issuer": {"iss": "https://evil.example"},
		"a nonce":        {"nonce": "x"},
		"another event":  {"events": M{}},
		"no events":      {"events": nil},
		"old":            {"iat": time.Now().Add(-time.Hour).Unix()},
		"from tomorrow":  {"iat": time.Now().Add(24 * time.Hour).Unix()},
		"no time":        {"iat": nil},
		"expired":        {"exp": time.Now().Add(-time.Hour).Unix()},
		"no ID":          {"jti": nil},
		"for nobody":     {"sid": nil},
	} {
		all := M{"sid": "1"}
		maps.Copy(all, wrong)
		if r := f.logout(all); r.Status != 400 || !strings.Contains(string(r.Body), "OIDC_LOGOUT_TOKEN_INVALID") {
			t.Errorf("%s: got %d %s", name, r.Status, r.Body)
		}
	}
	f.sendLogout("not-a-jwt").WantProblem(400, "OIDC_LOGOUT_TOKEN_INVALID")
	f.sendLogout("").WantProblem(400, "OIDC_LOGOUT_TOKEN_INVALID")
	f.sendLogout("eyJhbGciOiJub25lIn0.eyJzaWQiOiIxIn0.").WantProblem(400, "OIDC_LOGOUT_TOKEN_INVALID")
	f.idp.ChangeKey()
	f.logout(M{"sid": "1"}).WantProblem(400, "OIDC_LOGOUT_TOKEN_INVALID")
	session.Get("/users/me").Want(200)
}

func TestSigningOutAtTheProviderToo(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_OIDC_CALLBACK_BASE_URL": "https://geo.example"})
	logoutURL := func() any {
		session := f.wantSignedIn(f.signIn("corp", who("anna-corp", "anna")), "anna")
		answer := testkit.JSON[M](session.Delete("/auth/sessions/current").Want(200))
		session.Get("/users/me").Want(401)
		return answer["idpLogoutUrl"]
	}
	text, _ := logoutURL().(string)
	at, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	q := at.Query()
	if at.Path != "/corp/logout" || q.Get("client_id") != testkit.ClientID || q.Get("post_logout_redirect_uri") != "https://geo.example/login" ||
		strings.Count(q.Get("id_token_hint"), ".") != 2 {
		t.Errorf("got %s", text)
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM user_sessions WHERE idp_id_token IS NOT NULL`); n != 0 {
		t.Error("the ID token is kept")
	}
	f.Set("auth.oidc.rp-logout.enabled", "false")
	if got := logoutURL(); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestUnfinishedSignInsAreRemoved(t *testing.T) {
	f := start(t)
	insert := `INSERT INTO oidc_session_states (id, state_token, provider_name, created_at, expires_at) VALUES (gen_random_uuid(), $1, 'corp', now() - $2::interval, now() + $3::interval)`
	f.Exec(insert, "expired", "1 hour", "-1 hour")
	f.Exec(insert, "old", "25 hours", "1 hour")
	f.Exec(insert, "valid", "1 minute", "1 hour")
	left := func() string {
		if err := f.OIDC.DeleteOldAttempts(t.Context()); err != nil {
			t.Fatal(err)
		}
		return testkit.Value[string](f.Backend, `SELECT string_agg(state_token, ' ' ORDER BY state_token) FROM oidc_session_states`)
	}
	f.Set("auth.oidc.cleanup.session-states.enabled", "false")
	if got := left(); got != "expired old valid" {
		t.Errorf("got %s", got)
	}
	f.Set("auth.oidc.cleanup.session-states.enabled", "true")
	if got := left(); got != "valid" {
		t.Errorf("got %s", got)
	}
}

func TestAProviderWithAPrivateCertificate(t *testing.T) {
	t.Parallel()
	idp, certificate := testkit.StartPrivateIdentityProvider(t)
	wrongHost := testkit.Env{"GEOPULSE_OIDC_PROVIDER_HOST_DISCOVERY_URL": strings.Replace(idp.Discovery("host"), "127.0.0.1", "localhost", 1)}
	b := testkit.Start(t, idp.Env("a", "b", "c", "d", "host"), wrongHost)
	login := func(provider string) *testkit.Response {
		return b.Anonymous().Post("/auth/oidc/login-authorizations/"+provider, nil)
	}
	const setting = "auth.oidc.tls.ca-cert-path"
	file := t.TempDir() + "/ca.pem"
	write := func(text []byte, changed time.Time) {
		if err := os.WriteFile(file, text, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, changed, changed); err != nil {
			t.Fatal(err)
		}
	}
	login("a").WantProblem(502, "OIDC_PROVIDER_CONNECTION_FAILED")
	write(certificate, time.Now())
	b.Set(setting, file)
	login("a").Want(200)
	login("host").WantProblem(502, "OIDC_PROVIDER_CONNECTION_FAILED") // the certificate is not for this name

	// Changes of the setting and of the file count at once.
	b.Set(setting, "")
	login("b").WantProblem(502, "OIDC_PROVIDER_CONNECTION_FAILED")
	_, other := testkit.StartPrivateIdentityProvider(t)
	b.Set(setting, file)
	login("b").Want(200)
	write([]byte("rotated, but broken"), time.Now().Add(5*time.Second))
	login("c").WantProblem(502, "OIDC_PROVIDER_CONNECTION_FAILED")
	write(append(other, certificate...), time.Now().Add(10*time.Second))
	login("c").Want(200)

	r := b.Anonymous().Post("/auth/oidc/callbacks", idp.SignIn(testkit.JSON[started](login("d").Want(200)).AuthorizationURL, who("ben-1", "ben")))
	if r.Want(200).Cookie("gp_session") == "" {
		t.Error("not signed in")
	}
}
