package auth_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const secret = "correct-horse-battery"

type fixture struct {
	*testkit.Backend
	t *testing.T
}

func start(t *testing.T, env ...testkit.Env) fixture {
	t.Parallel()
	return fixture{testkit.Start(t, env...), t}
}

func (f fixture) register(name string) {
	f.t.Helper()
	f.Anonymous().Post("/registrations", M{"email": name + "@example.com", "password": secret, "fullName": name}).Want(201)
}

func login(name, password string) M { return M{"email": name + "@example.com", "password": password} }

// browserLogin returns the session cookie.
func (f fixture) browserLogin(name string) string {
	f.t.Helper()
	return f.Anonymous().Post("/auth/sessions", login(name, secret)).Want(200).Cookie("gp_session")
}

type tokens struct {
	AccessToken, RefreshToken string
	ExpiresIn                 int
	Email                     string
}

func (f fixture) programLogin(name string) tokens {
	f.t.Helper()
	return testkit.JSON[tokens](f.Anonymous().Post("/auth/api-sessions", login(name, secret)).Want(200))
}

func (f fixture) refresh(token string) *testkit.Response {
	return f.Anonymous().Post("/auth/api-sessions/current/refresh", M{"refreshToken": token})
}

func TestLogoutEndsTheSessionAtOnce(t *testing.T) {
	f := start(t)
	f.register("anna")
	session := f.browserLogin("anna")
	if !strings.HasPrefix(session, "gp_bs_") {
		t.Errorf("got session %q", session)
	}
	anna := f.Browser(session)
	anna.Get("/users/me").Want(200)
	r := anna.Delete("/auth/sessions/current").Want(200)
	if url, ok := testkit.JSON[M](r)["idpLogoutUrl"]; !ok || url != nil {
		t.Errorf("got %s", r.Body)
	}
	if cookies := strings.Join(r.Header.Values("Set-Cookie"), "\n"); !strings.Contains(cookies, "gp_session=; Path=/; Max-Age=0") {
		t.Errorf("got cookies %s", cookies)
	}
	anna.Get("/users/me").WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestSigningInAgainReplacesTheSessionOfTheBrowser(t *testing.T) {
	f := start(t)
	f.register("anna")
	first := f.browserLogin("anna")
	second := f.Browser(first).Post("/auth/sessions", login("anna", secret)).Want(200).Cookie("gp_session")
	f.Browser(first).Get("/users/me").Want(401)
	f.Browser(second).Get("/users/me").Want(200)
}

func TestUnknownUserAndWrongPasswordAreTheSame(t *testing.T) {
	f := start(t)
	f.register("anna")
	wrong := f.Anonymous().Post("/auth/sessions", login("anna", "wrong")).WantProblem(401, "INVALID_CREDENTIALS")
	unknown := f.Anonymous().Post("/auth/sessions", login("nobody", secret)).WantProblem(401, "INVALID_CREDENTIALS")
	if wrong["detail"] != unknown["detail"] {
		t.Errorf("got %v and %v", wrong["detail"], unknown["detail"])
	}
	f.Anonymous().Post("/auth/sessions", M{"email": "x\x00@example.com", "password": "x"}).WantProblem(401, "INVALID_CREDENTIALS")
	f.Anonymous().Post("/auth/sessions", login("ANNA", secret)).Want(200)
}

func TestADisabledUserIsToldOnlyAfterTheRightPassword(t *testing.T) {
	f := start(t)
	f.register("anna")
	session, program := f.browserLogin("anna"), f.programLogin("anna")
	f.Exec(`UPDATE users SET is_active = false`)
	f.Browser(session).Get("/users/me").Want(401)
	f.Bearer(program.AccessToken).Get("/users/me").Want(401)
	f.refresh(program.RefreshToken).WantProblem(400, "INVALID_REFRESH_TOKEN")
	f.Anonymous().Post("/auth/sessions", login("anna", "wrong")).WantProblem(401, "INVALID_CREDENTIALS")
	f.Anonymous().Post("/auth/sessions", login("anna", secret)).WantProblem(403, "ACCESS_DENIED")
	f.Anonymous().Post("/auth/api-sessions", login("anna", secret)).WantProblem(403, "ACCESS_DENIED")
}

func TestPasswordLoginCanBeSwitchedOffButNotForAdministrators(t *testing.T) {
	f := start(t)
	f.register("anna")
	f.register("admin")
	f.Exec(`UPDATE users SET role = 'ADMIN' WHERE full_name = 'admin'`)
	f.Set("auth.password-login.enabled", "false")
	f.Anonymous().Post("/auth/sessions", login("anna", secret)).WantProblem(403, "PASSWORD_LOGIN_DISABLED")
	f.Anonymous().Post("/auth/sessions", login("nobody", secret)).WantProblem(403, "PASSWORD_LOGIN_DISABLED")
	f.Anonymous().Post("/auth/sessions", login("admin", secret)).Want(200)
	f.Set("auth.admin-login-bypass.enabled", "false")
	f.Anonymous().Post("/auth/sessions", login("admin", secret)).WantProblem(403, "PASSWORD_LOGIN_DISABLED")
}

func TestRefreshReplacesBothTokens(t *testing.T) {
	f := start(t)
	f.register("anna")
	first := f.programLogin("anna")
	if !strings.HasPrefix(first.AccessToken, "gp_at_") || !strings.HasPrefix(first.RefreshToken, "gp_rt_") || first.ExpiresIn != 1800 || first.Email != "anna@example.com" {
		t.Errorf("got %+v", first)
	}
	second := testkit.JSON[tokens](f.refresh(first.RefreshToken).Want(200))
	f.Bearer(first.AccessToken).Get("/users/me").Want(401)
	f.Bearer(second.AccessToken).Get("/users/me").Want(200)

	// Two requests at the same moment are no theft.
	f.refresh(first.RefreshToken).WantProblem(400, "INVALID_REFRESH_TOKEN")
	f.Bearer(second.AccessToken).Get("/users/me").Want(200)

	f.Exec(`UPDATE user_sessions SET refresh_rotated_at = now() - interval '5 minutes'`)
	f.refresh(first.RefreshToken).WantProblem(400, "INVALID_REFRESH_TOKEN")
	f.Bearer(second.AccessToken).Get("/users/me").Want(401)
	f.refresh(second.RefreshToken).WantProblem(400, "INVALID_REFRESH_TOKEN")
	if reason := testkit.Value[string](f.Backend, `SELECT revoked_reason FROM user_sessions`); reason != "REFRESH_TOKEN_REUSE" {
		t.Errorf("got reason %s", reason)
	}
	f.refresh("").WantProblem(400, "VALIDATION_FAILED")
	f.refresh("gp_rt_unknown").WantProblem(400, "INVALID_REFRESH_TOKEN")
}

func TestSessionsEnd(t *testing.T) {
	f := start(t)
	f.register("anna")
	session, program := f.browserLogin("anna"), f.programLogin("anna")
	for _, column := range []string{"idle_expires_at", "absolute_expires_at"} {
		f.Exec(`UPDATE user_sessions SET ` + column + ` = now()`)
		f.Browser(session).Get("/users/me").Want(401)
		f.Bearer(program.AccessToken).Get("/users/me").Want(401)
		f.refresh(program.RefreshToken).Want(400)
		f.Exec(`UPDATE user_sessions SET ` + column + ` = now() + interval '30 days'`)
		f.Browser(session).Get("/users/me").Want(200)
	}
	f.Exec(`UPDATE user_sessions SET access_expires_at = now()`)
	f.Bearer(program.AccessToken).Get("/users/me").Want(401)
	f.refresh(program.RefreshToken).Want(200)

	// Using a session postpones its end.
	f.Exec(`UPDATE user_sessions SET last_seen_at = now() - interval '2 minutes', idle_expires_at = now() + interval '1 minute'`)
	f.Browser(session).Get("/users/me").Want(200)
	if left := testkit.Value[float64](f.Backend, `SELECT extract(epoch FROM max(idle_expires_at) - now())::float8 FROM user_sessions`); left < 6*24*3600 {
		t.Errorf("the session ends in %v seconds", left)
	}

	f.Exec(`UPDATE user_sessions SET idle_expires_at = now() - interval '8 days' WHERE client_type = 'BROWSER'`)
	if err := f.Sessions.DeleteEnded(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM user_sessions`); n != 1 {
		t.Errorf("%d sessions are left", n)
	}
}

func TestAProgramSignsOutWithItsAccessToken(t *testing.T) {
	f := start(t)
	f.register("anna")
	program := f.Bearer(f.programLogin("anna").AccessToken)
	program.Delete("/auth/sessions/current").Want(200)
	program.Get("/users/me").Want(401)
}

func TestWhatDoesNotSignIn(t *testing.T) {
	f := start(t)
	f.register("anna")
	session := f.browserLogin("anna")
	for name, u := range map[string]*testkit.User{
		"nothing":                       f.Anonymous(),
		"a JWT of GeoPulse 1":           f.Bearer("eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.c2lnbmF0dXJl"),
		"a cookie as a bearer":          f.Bearer(session),
		"a wrong bearer with a cookie":  f.Browser(session).With("Authorization", "Bearer x"),
		"an unknown API token":          f.Anonymous().With("X-API-Key", "gp_sa_x"),
		"something else as the API key": f.Anonymous().With("X-API-Key", "x"),
		"two different API tokens":      f.Bearer("gp_sa_x").With("X-API-Key", "gp_sa_y"),
	} {
		if r := u.Get("/favorites"); r.Status != 401 || r.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: got %d", name, r.Status)
		}
	}
	// A proxy may ask for a password of its own.
	f.Browser(session).With("Authorization", "Basic eDp5").Get("/favorites").Want(200)
	f.Browser("gp_bs_old").Get("/auth/sessions/current").Want(200)
}

func TestAPITokensAreManaged(t *testing.T) {
	f := start(t)
	anna, ben := f.User("anna"), f.User("ben")
	type token struct {
		ID                    uuid.UUID
		Name, Preview, Status string
		Scopes                []string
	}
	created := testkit.JSON[struct {
		APIToken token
		Token    string
	}](anna.Post("/api-tokens", M{"name": " HA ", "scopes": []string{"gps:ingest", "read"}}).Want(201))
	if got := created.APIToken; got.Name != "HA" || !slices.Equal(got.Scopes, []string{"read", "gps:ingest"}) || got.Status != "ACTIVE" ||
		got.Preview != "gp_sa_..."+created.Token[len(created.Token)-8:] {
		t.Errorf("got %+v", got)
	}
	program := f.Bearer(created.Token)
	program.Get("/favorites").Want(200)
	f.Anonymous().With("X-API-Key", created.Token).Get("/favorites").Want(200)
	if got := testkit.JSON[token](program.Get("/api-tokens/current").Want(200)); got.ID != created.APIToken.ID {
		t.Errorf("got %+v", got)
	}
	anna.Get("/api-tokens/current").Want(404)

	path := "/api-tokens/" + created.APIToken.ID.String()
	ben.Put(path, M{"name": "Mine"}).WantProblem(400, "API_TOKEN_INVALID")
	ben.Delete(path).WantProblem(400, "API_TOKEN_INVALID")
	anna.Put(path, M{"name": "Renamed", "expiresAt": time.Now().Add(time.Hour)}).Want(200)
	anna.Put(path, M{"name": " "}).WantProblem(400, "VALIDATION_FAILED")
	anna.Put(path, M{"name": "x", "expiresAt": time.Now()}).WantProblem(400, "API_TOKEN_INVALID")

	anna.Post("/api-tokens", M{"scopes": []string{"all"}}).Want(201)
	names := func(query string) (names []string) {
		for _, t := range testkit.JSON[[]token](anna.Get("/api-tokens" + query).Want(200)) {
			names = append(names, t.Name)
		}
		return names
	}
	if got := names(""); !slices.Equal(got, []string{"API token", "Renamed"}) {
		t.Errorf("got %q", got)
	}
	if got := names("?scope=gps:ingest"); !slices.Equal(got, []string{"Renamed"}) {
		t.Errorf("got %q", got)
	}
	anna.Get("/api-tokens?scope=x").WantProblem(400, "API_TOKEN_INVALID")

	f.Exec(`UPDATE user_api_tokens SET expires_at = now() WHERE name = 'Renamed'`)
	program.Get("/favorites").Want(401)
	f.Exec(`UPDATE user_api_tokens SET expires_at = NULL`)
	program.Get("/favorites").Want(200)
	anna.Delete(path).Want(204)
	program.Get("/favorites").WantProblem(401, "AUTHENTICATION_REQUIRED")
	anna.Delete(path).WantProblem(400, "API_TOKEN_INVALID")
	anna.Put(path, M{"name": "x"}).WantProblem(400, "API_TOKEN_INVALID")

	for _, scopes := range [][]string{{}, {"all", "read"}, {"delete-everything"}} {
		if r := anna.Post("/api-tokens", M{"scopes": scopes}); r.Status != 400 {
			t.Errorf("%v: got %d", scopes, r.Status)
		}
	}
	if got := testkit.Value[string](f.Backend, `SELECT string_agg(action_type, ' ' ORDER BY id) FROM audit_log`); got != "API_TOKEN_CREATED API_TOKEN_UPDATED API_TOKEN_CREATED API_TOKEN_REVOKED" {
		t.Errorf("got audit log %s", got)
	}
}

func TestScopesLimitAPITokensOnly(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	denied := func(r *testkit.Response, scope string) {
		t.Helper()
		if p := r.WantProblem(403, "API_TOKEN_SCOPE_REQUIRED"); p["requiredScope"] != scope || r.Header.Get("X-GeoPulse-Required-Scope") != scope {
			t.Errorf("got %s, want scope %s", r.Body, scope)
		}
	}
	point := M{"name": "Home", "lat": 1, "lon": 1}
	denied(anna.WithAPIToken("read").Post("/favorites/points", point), "write")
	denied(anna.WithAPIToken("gps:ingest").Get("/favorites"), "read")
	denied(anna.WithAPIToken("export").Get("/favorites"), "read")
	denied(anna.WithAPIToken("read").Post("/timeline/corrections", M{}), "write")
	anna.WithAPIToken("read").Post("/timeline/corrections/preview", M{}).WantProblem(400, "INVALID_TIMELINE_REQUEST")
	anna.WithAPIToken("write").Post("/favorites/points", point).Want(201)

	limited := anna.WithAPIToken("read,write,gps:ingest,export,import")
	denied(limited.Get("/api-tokens"), "all")
	denied(limited.Put("/users/me/password", M{}), "all")
	denied(limited.Post("/users/me/deletion", M{}), "all")
	denied(limited.Post("/auth/mobile-codes", nil), "all")
	escalation := M{"name": "escalated", "scopes": []string{"all"}}
	denied(limited.Post("/api-tokens", escalation), "all")
	// The router must not see another path than the scopes.
	for _, path := range []string{"/api/homeassistant/%2e%2e/v1/api-tokens", "/api/v1/exports/%2e%2e/api-tokens", "/api/v1/%2e/api-tokens",
		"/api/v1/api-tokens;x=1", "/api/v1/api-tokens/;x=1", "/api//v1/api-tokens", "/api/v1/API-TOKENS"} {
		if r := limited.Post(path, escalation); r.Status < 300 {
			t.Errorf("%s: got %d", path, r.Status)
		}
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM user_api_tokens WHERE name = 'escalated'`); n != 0 {
		t.Error("a limited token has made a token without limits")
	}
	// These lead to the endpoint, and it is the scope that is missing.
	for _, path := range []string{"/api/homeassistant/%2e%2e/v1/api-tokens", "/api/v1/exports/%2e%2e/api-tokens", "/api/v1/%2e/api-tokens", "/api-tokens/"} {
		denied(limited.Post(path, escalation), "all")
		denied(limited.Get(path), "all")
		anna.WithAPIToken("all").Post(path, M{"name": "x", "scopes": []string{"read"}}).Want(201)
	}
	anna.WithAPIToken("all").Get("/api-tokens").Want(200)
}

func TestScopesOfTrackersFilesAndPrograms(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	denied := func(r *testkit.Response, scope string) {
		t.Helper()
		if p := r.WantProblem(403, "API_TOKEN_SCOPE_REQUIRED"); p["requiredScope"] != scope {
			t.Errorf("got %s, want scope %s", r.Body, scope)
		}
	}
	allowed := func(r *testkit.Response, most int) {
		t.Helper()
		if r.Status > most || r.Status == 401 || r.Status == 403 || r.Header.Get("X-GeoPulse-Required-Scope") != "" {
			t.Errorf("got %d %s", r.Status, r.Body)
		}
	}
	reads, sends, exports, imports := anna.WithAPIToken("read"), anna.WithAPIToken("gps:ingest"), anna.WithAPIToken("export"), anna.WithAPIToken("import")
	for _, path := range []string{"/api/homeassistant", "/api/v1/gps/ingest/home-assistant"} {
		sends.Post(path, M{}).WantProblem(403, "GPS_SOURCE_NOT_CONNECTED") // not because of the scope
		denied(reads.Post(path, M{}), "gps:ingest")
	}
	denied(sends.Get("/gps/sources"), "read")
	allowed(reads.Get("/gps/sources"), 200)

	allowed(exports.Post("/exports", M{"format": "geopulse", "startTime": "2026-01-01T00:00:00Z", "endTime": "2026-01-02T00:00:00Z"}), 499)
	denied(exports.Get("/friends"), "read")
	file := M{"fileName": "track.gpx", "fileSize": 1024, "importFormat": "gpx"}
	allowed(imports.Post("/import-uploads", file), 299)
	file["options"] = M{"clearDataBeforeImport": true}
	denied(imports.Post("/import-uploads", file), "write")
	allowed(reads.Post("/map-matching-jobs/searches", M{"targetIds": []int{}}), 499)

	anna.Post("/geofences/templates", M{"name": "Phone", "destination": "tgram://bot-secret/chat", "enabled": true, "sendInApp": false, "defaultForEnter": false, "defaultForLeave": false}).Want(201)
	for token, want := range map[string]any{"read": nil, "all": "tgram://bot-secret/chat"} {
		templates := testkit.JSON[[]M](anna.WithAPIToken(token).Get("/geofences/templates").Want(200))
		if i := slices.IndexFunc(templates, func(m M) bool { return m["name"] == "Phone" }); i < 0 || templates[i]["destination"] != want {
			t.Errorf("with %s: %v", token, templates)
		}
	}
	initialize := M{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": M{"protocolVersion": "2025-03-26", "capabilities": M{}, "clientInfo": M{"name": "test", "version": "1"}}}
	for scope, want := range map[string]int{"read": 200, "gps:ingest": 403} {
		anna.WithAPIToken(scope).With("Accept", "application/json, text/event-stream").Post("/mcp", initialize).Want(want)
	}
}

func TestAPITokensOfAdministrators(t *testing.T) {
	f := start(t)
	root, anna := f.Admin("root"), f.User("anna")
	anna.WithAPIToken("all").Get("/admin/users").WantProblem(403, "ACCESS_DENIED")
	if page := testkit.JSON[M](root.WithAPIToken("all").Get("/admin/users").Want(200)); len(page) == 0 {
		t.Errorf("got %v", page)
	}

	// Who is switched off is signed out.
	f.register("ben")
	session := f.browserLogin("ben")
	id := testkit.Value[string](f.Backend, `SELECT id::text FROM users WHERE email = 'ben@example.com'`)
	root.Put("/admin/users/"+id+"/status", M{"enabled": false})
	f.Browser(session).Get("/users/me").Want(401)
	if got := testkit.Value[string](f.Backend, `SELECT string_agg(DISTINCT coalesce(revoked_reason, 'none'), ', ') FROM user_sessions WHERE user_id = $1`, id); got != "USER_DISABLED" {
		t.Errorf("sessions end because of %s", got)
	}
}

func TestFormsNeedACSRFToken(t *testing.T) {
	f := start(t)
	anna, png := f.User("anna"), []byte("\x89PNG\r\n\x1a\nrest")
	upload := func(u *testkit.User) *testkit.Response {
		return u.Upload("PUT", "/users/me/avatar", "file", "image/png", png)
	}
	upload(anna).WantProblem(400, "CSRF_TOKEN_INVALID")
	upload(anna.With("Cookie", "csrf-token=a").With("X-CSRF-Token", "b")).WantProblem(400, "CSRF_TOKEN_INVALID")
	upload(anna.With("X-CSRF-Token", "a")).WantProblem(400, "CSRF_TOKEN_INVALID")
	upload(anna.With("Cookie", "csrf-token=a").With("X-CSRF-Token", "a")).Want(200)
	program := anna.WithAPIToken("write")
	upload(program).Want(200)
	upload(anna.With("X-Api-Key", "gp_sa_x")).WantProblem(400, "CSRF_TOKEN_INVALID") // the cookie counts even so
	if token := anna.Get("/users/me").Cookie("csrf-token"); token == "" {
		t.Error("no CSRF token")
	}
}

func TestTheAppSignsInWithACode(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_AUTH_MOBILE_CODE_EXPIRY_SECONDS": "60"})
	anna := f.User("anna")
	code := func() string {
		r := testkit.JSON[map[string]string](anna.Post("/auth/mobile-codes", nil).Want(200))
		if r["deeplinkUrl"] != "app://auth/code/exchange" {
			t.Errorf("got %v", r)
		}
		return r["code"]
	}
	exchange := func(code string) *testkit.Response {
		return f.Anonymous().Post("/auth/mobile-sessions", M{"sessionCode": code})
	}
	first := code()
	r := exchange(first).Want(200)
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("got %v", r.Header)
	}
	f.Bearer(testkit.JSON[tokens](r).AccessToken).Get("/users/me").Want(200)
	exchange(first).WantProblem(410, "MOBILE_SESSION_CODE_INVALID")
	exchange("unknown").WantProblem(410, "MOBILE_SESSION_CODE_INVALID")
	exchange("").WantProblem(400, "VALIDATION_FAILED")
	late := code()
	f.Exec(`UPDATE mobile_auth_codes SET expires_at = now()`)
	exchange(late).WantProblem(410, "MOBILE_SESSION_CODE_INVALID")

	valid := code()
	code()
	f.Exec(`UPDATE mobile_auth_codes SET expires_at = now() WHERE code <> $1`, valid)
	if err := f.Auth.DeleteOldCodes(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := testkit.Value[string](f.Backend, `SELECT string_agg(code, ' ') FROM mobile_auth_codes`); got != valid {
		t.Errorf("%s is left", got)
	}
	f.Anonymous().Post("/auth/mobile-codes", nil).Want(401)
}

func (f fixture) invite(token string, expires string) {
	f.t.Helper()
	f.Exec(`INSERT INTO user_invitations (token, created_by, expires_at) SELECT $1, id, now() + $2::interval FROM users LIMIT 1`, token, expires)
}

func TestInvitations(t *testing.T) {
	f := start(t)
	f.register("admin")
	f.Set("auth.registration.enabled", "false")
	person := func(name string) M {
		return M{"email": name + "@example.com", "password": secret, "language": "uk", "timezone": "Europe/Kiev"}
	}
	f.Anonymous().Post("/registrations", person("anna")).WantProblem(403, "PASSWORD_REGISTRATION_DISABLED")

	f.invite("good", "1 day")
	f.Anonymous().Post("/registration-invitations/good/registrations", person("ADMIN")).WantProblem(409, "USER_REGISTRATION_CONFLICT")
	if got := testkit.JSON[M](f.Anonymous().Get("/registration-invitations/good").Want(200)); got["valid"] != true || got["status"] != "PENDING" {
		t.Errorf("got %v", got)
	}
	created := testkit.JSON[M](f.Anonymous().Post("/registration-invitations/good/registrations", person("anna")).Want(201))
	if created["timezone"] != "Europe/Kyiv" || created["uiPreferences"].(M)["language"] != "uk" {
		t.Errorf("got %v", created)
	}
	f.browserLogin("anna")
	f.invite("late", "-1 day")
	f.invite("revoked", "1 day")
	f.Exec(`UPDATE user_invitations SET revoked = true WHERE token = 'revoked'`)
	for token, status := range map[string]string{"good": "USED", "late": "EXPIRED", "revoked": "REVOKED"} {
		p := f.Anonymous().Post("/registration-invitations/"+token+"/registrations", person("ben")).WantProblem(400, "INVALID_INVITATION")
		if p["parameters"].(M)["status"] != status {
			t.Errorf("%s: got %v", token, p)
		}
		got := testkit.JSON[M](f.Anonymous().Get("/registration-invitations/" + token).Want(200))
		if got["valid"] != false || got["message"].(M)["key"] != "invitations.status."+strings.ToLower(status) {
			t.Errorf("%s: got %v", token, got)
		}
	}
	f.Anonymous().Get("/registration-invitations/unknown").WantProblem(404, "INVITATION_NOT_FOUND")
	f.Anonymous().Post("/registration-invitations/unknown/registrations", person("ben")).WantProblem(404, "INVITATION_NOT_FOUND")
}

func TestOptions(t *testing.T) {
	f := start(t)
	options := func() M { return testkit.JSON[M](f.Anonymous().Get("/auth/sessions/current").Want(200)) }
	if got := options(); got["passwordLoginEnabled"] != true || got["oidcAutoLaunchEnabled"] != false || got["demoModeEnabled"] != false || len(got["demoPersonas"].([]any)) != 0 {
		t.Errorf("got %v", got)
	}
	f.Set("auth.oidc.auto-launch.enabled", "true")
	f.Set("auth.login.enabled", "false")
	if got := options(); got["passwordLoginEnabled"] != false || got["oidcLoginEnabled"] != false || got["oidcAutoLaunchEnabled"] != true {
		t.Errorf("got %v", got)
	}
	r := f.Anonymous().Post("/auth/demo-sessions", M{"personaId": "kyiv"})
	r.WantProblem(404, "DEMO_LOGIN_UNAVAILABLE")
	if r.Cookie("gp_session") != "" {
		t.Error("a cookie is set")
	}
}

func TestWhatIsWrongWithARegistration(t *testing.T) {
	f := start(t)
	violations := func(body M) (texts []string) {
		p := f.Anonymous().Post("/registrations", body).WantProblem(400, "VALIDATION_FAILED")
		if p["instance"] != "/registrations" {
			t.Errorf("instance %v", p["instance"])
		}
		for _, v := range p["violations"].([]any) {
			texts = append(texts, fmt.Sprint(v))
		}
		slices.Sort(texts)
		return texts
	}
	if got := violations(M{}); !slices.Equal(got, []string{
		"map[code:NOT_BLANK detail:map[fallback:Email is required key:validation.notBlank parameters:map[]] field:email in:body]",
		"map[code:NOT_BLANK detail:map[fallback:Password is required key:validation.notBlank parameters:map[]] field:password in:body]"}) {
		t.Errorf("got %q", got)
	}
	if got := violations(M{"email": "user@example.com", "password": "ab"}); !slices.Equal(got, []string{
		"map[code:SIZE detail:map[fallback:Password must be between 3 and 128 characters key:validation.size parameters:map[max:128 min:3]] field:password in:body parameters:map[max:128 min:3]]"}) {
		t.Errorf("got %q", got)
	}
}

func TestNewUsersGetTheUnitsOfTheInstallation(t *testing.T) {
	f := start(t)
	f.Set("system.user.default-distance-unit", "MILES")
	f.Set("system.user.default-temperature-unit", "FAHRENHEIT")
	f.register("admin")
	f.invite("good", "1 day")
	for path, name := range map[string]string{"/registrations": "anna", "/registration-invitations/good/registrations": "ben"} {
		created := testkit.JSON[M](f.Anonymous().Post(path, M{"email": name + "@example.com", "password": secret, "fullName": name, "timezone": "Europe/Kyiv"}).Want(201))
		if ui := created["uiPreferences"].(M); created["fullName"] != name || ui["distanceUnit"] != "MILES" || ui["temperatureUnit"] != "FAHRENHEIT" {
			t.Errorf("%s: got %v", path, created)
		}
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM users WHERE created_at BETWEEN now() - interval '1 minute' AND now() AND updated_at IS NULL`); n < 2 {
		t.Errorf("%d users are new", n)
	}
}

func TestDemoMode(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_DEMO_MODE": "true"})
	got := testkit.JSON[struct {
		DemoModeEnabled, PasswordRegistrationEnabled, OidcRegistrationEnabled bool
		DemoPersonas                                                          []M
	}](f.Anonymous().Get("/auth/sessions/current").Want(200))
	if !got.DemoModeEnabled || got.PasswordRegistrationEnabled || got.OidcRegistrationEnabled || len(got.DemoPersonas) != 3 {
		t.Fatalf("got %+v", got)
	}
	if p := got.DemoPersonas[1]; fmt.Sprint(p) != "map[detail:(Miles, 12-hour clock, US date format) id:new-york label:🗽 Login as New York]" {
		t.Errorf("got %v", p)
	}
	r := f.Anonymous().Post("/auth/demo-sessions", M{"personaId": " New-York "}).Want(200)
	user := testkit.JSON[struct{ User M }](r).User
	ui := user["uiPreferences"].(M)
	if user["email"] != "new-york@demo.geopulse.cc" || user["demoMode"] != true || user["canViewAdmin"] != true || user["adminReadOnly"] != true ||
		ui["distanceUnit"] != "MILES" || ui["temperatureUnit"] != "FAHRENHEIT" || ui["dateFormat"] != "MDY" || ui["timeFormat"] != "12h" {
		t.Errorf("got %v", user)
	}
	if r := f.Anonymous().Post("/auth/demo-sessions", M{"personaId": "unknown"}); r.Status != 404 || r.Cookie("gp_session") != "" {
		t.Errorf("got %d", r.Status)
	}
	f.Anonymous().Post("/auth/demo-sessions", M{}).WantProblem(400, "INVALID_DEMO_PERSONA")
	kyiv := testkit.JSON[struct{ User M }](f.Anonymous().Post("/auth/demo-sessions", M{"personaId": "kyiv"}).Want(200)).User["uiPreferences"].(M)
	if kyiv["distanceUnit"] != "KILOMETERS" || kyiv["temperatureUnit"] != "CELSIUS" || kyiv["dateFormat"] != "DMY" || kyiv["timeFormat"] != "24h" {
		t.Errorf("got %v", kyiv)
	}

	demo := f.Browser(r.Cookie("gp_session"))
	blocked := func(r *testkit.Response) {
		t.Helper()
		if r.WantProblem(403, "ACCESS_DENIED"); r.Header.Get("X-GeoPulse-Demo-Blocked") != "true" {
			t.Errorf("got %v", r.Header)
		}
	}
	demo.Get("/favorites").Want(200)
	demo.Get("/timeline/corrections").Want(200)
	blocked(demo.Patch("/users/me", M{"fullName": "Changed"}))
	blocked(demo.Post("/favorites/points", M{"name": "x"}))
	blocked(demo.Post("/timeline/corrections/preview", M{}))
	blocked(f.Anonymous().Post("/registrations", M{"email": "x@example.com", "password": secret}))
	blocked(f.Anonymous().Post("/api/owntracks", M{}))
	blocked(demo.Post("/timeline/corrections", M{"op": "SET_LABEL", "anchorStart": "2026-09-15T06:00:00Z", "anchorEnd": "2026-09-15T08:00:00Z", "payload": M{"visitName": "Forbidden"}}))
	blocked(demo.Get("/exports"))
	blocked(demo.Get("/api/v1/%2e/exports"))
	blocked(demo.Post("/import-uploads", M{"fileName": "demo.csv", "fileSize": 128, "importFormat": "csv", "options": "{}"}))
	demo.Put("/admin/settings/keys/auth.registration.enabled", M{"value": "false"}).Want(403)
	if d := testkit.JSON[M](demo.Get("/admin/dashboard").Want(200)); d["totalUsers"] == nil {
		t.Errorf("dashboard: %v", d)
	}
	if s := testkit.JSON[M](demo.Post("/timeline/search", M{"query": M{"version": 1}}).Want(200)); s["timezone"] != "America/New_York" || s["complete"] != true {
		t.Errorf("search: %v", s)
	}
	if c := testkit.JSON[M](demo.Get("/timeline/search/capabilities").Want(200)); c["weather"] == nil || c["photos"] != false || c["photoTextSearch"] != false {
		t.Errorf("search: %v", c)
	}
	demo.Delete("/auth/sessions/current").Want(200)

	admin := f.User("admin")
	f.Exec(`UPDATE users SET role = 'ADMIN' WHERE id = $1`, admin.ID)
	admin.Patch("/users/me", M{"fullName": "Changed"}).Want(200)
}

func TestOtherSitesNeedPermission(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_CORS_ENABLED": "true", "GEOPULSE_CORS_ORIGINS": "https://a.example, /https://.*\\.b\\.example/"})
	for origin, allowed := range map[string]bool{"https://a.example": true, "https://x.b.example": true, "https://evil.example": false, "https://a.example.evil": false} {
		question := f.Anonymous().With("Origin", origin).With("Access-Control-Request-Method", "POST").Send("OPTIONS", "/favorites", nil)
		if got := question.Header.Get("Access-Control-Allow-Origin") == origin; got != allowed || allowed && question.Status != 200 {
			t.Errorf("%s: got %d, %v", origin, question.Status, question.Header)
		}
		answer := f.Anonymous().With("Origin", origin).Get("/auth/sessions/current")
		if got := answer.Header.Get("Access-Control-Allow-Credentials") == "true"; got != allowed {
			t.Errorf("%s: got %v", origin, answer.Header)
		}
	}
}

// Two devices may send the same code at the same moment. Only one of them is signed in.
func TestACodeOfTheAppIsGoodForOneOfTwoRequestsAtOnce(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_AUTH_MOBILE_CODE_EXPIRY_SECONDS": "60"})
	code := testkit.JSON[map[string]string](f.User("anna").Post("/auth/mobile-codes", nil).Want(200))["code"]
	statuses := make(chan int, 2)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		if _, err := tx.Exec(t.Context(), `SELECT FROM mobile_auth_codes WHERE code = $1 FOR UPDATE`, code); err != nil {
			return err
		}
		for range 2 {
			go func() { statuses <- f.Anonymous().Post("/auth/mobile-sessions", M{"sessionCode": code}).Status }()
		}
		f.Eventually("both wait for the code", func() bool {
			return testkit.Value[int](f.Backend, `SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0`) == 2
		})
		return nil
	})
	if got := []int{<-statuses, <-statuses}; err != nil || min(got[0], got[1]) != 200 || max(got[0], got[1]) != 410 {
		t.Errorf("got %v, %v", got, err)
	}
}
