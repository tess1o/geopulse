package user_test

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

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

func person(name string) M {
	return M{"email": name + "@example.com", "password": secret, "fullName": name}
}

func (f fixture) register(name string) M {
	f.t.Helper()
	return testkit.JSON[M](f.Anonymous().Post("/registrations", person(name)).Want(201))
}

func (f fixture) login(name, password string) *testkit.Response {
	return f.Anonymous().Post("/auth/sessions", M{"email": name + "@example.com", "password": password})
}

func (f fixture) signedIn(name string) *testkit.User {
	f.t.Helper()
	return f.Browser(f.login(name, secret).Want(200).Cookie("gp_session"))
}

func get(u *testkit.User, path string) M { return testkit.JSON[M](u.Get(path).Want(200)) }

func TestRegistration(t *testing.T) {
	f := start(t)
	f.Set("system.user.default-distance-unit", "MILES")
	created := f.register("anna")
	ui := created["uiPreferences"].(M)
	if created["role"] != "USER" || created["timezone"] != "UTC" || created["hasPassword"] != true || ui["distanceUnit"] != "MILES" || ui["language"] != "en" {
		t.Errorf("got %v", created)
	}
	for _, email := range []string{"anna@example.com", "ANNA@example.com"} {
		body := person("anna")
		body["email"] = email
		if p := f.Anonymous().Post("/registrations", body).WantProblem(409, "USER_REGISTRATION_CONFLICT"); strings.Contains(p["detail"].(string), "anna") {
			t.Errorf("got %v", p)
		}
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM notification_templates`); n != 2 {
		t.Errorf("%d notification templates", n)
	}
	for problem, change := range map[string]M{
		"email": {"email": "nobody"}, "password": {"password": "ab"}, "fullName": {"fullName": ""}, "language": {"language": "xx"},
		"timezone": {"timezone": strings.Repeat("x", 256)},
	} {
		body := person("ben")
		for name, value := range change {
			body[name] = value
		}
		p := f.Anonymous().Post("/registrations", body).WantProblem(400, "VALIDATION_FAILED")
		if v := p["violations"].([]any); len(v) != 1 || v[0].(M)["field"] != problem {
			t.Errorf("%s: got %v", problem, v)
		}
	}
	f.Set("auth.password-registration.enabled", "false")
	f.Anonymous().Post("/registrations", person("ben")).WantProblem(403, "PASSWORD_REGISTRATION_DISABLED")
}

func TestWhatJavaAcceptsAndRefusesToo(t *testing.T) {
	f := start(t)
	for language, status := range map[string]int{"": 400, "UK": 400, "uk": 201} {
		body := person("anna" + language)
		body["language"] = language
		if r := f.Anonymous().Post("/registrations", body); r.Status != status {
			t.Errorf("language %q: got %d %s", language, r.Status, r.Body)
		}
	}
	f.Anonymous().Post("/registrations", person(strings.Repeat("x", 64))).Want(201)
	f.Anonymous().Post("/registrations", person(strings.Repeat("x", 65))).WantProblem(400, "VALIDATION_FAILED")
	if v := f.Anonymous().Post("/registrations", M{}).WantProblem(400, "VALIDATION_FAILED")["violations"].([]any); len(v) != 2 {
		t.Errorf("got %v", v) // a missing password is not also too short
	}
	body := person("ben")
	body["timezone"] = "+02:00"
	if got := testkit.JSON[M](f.Anonymous().Post("/registrations", body).Want(201))["timezone"]; got != "+02:00" {
		t.Errorf("got time zone %v", got)
	}
	display := testkit.JSON[M](f.User("cleo").Put("/preferences/timeline-display", M{"pathWidth": 5.9, "pathMaxPoints": 200.0}).Want(200))["preferences"].(M)
	if display["pathWidth"] != 5.0 || display["pathMaxPoints"] != 200.0 {
		t.Errorf("got %v", display)
	}
}

func TestLongPasswordsWorkAsInJava(t *testing.T) {
	f := start(t)
	long := strings.Repeat("x", 100)
	body := person("anna")
	body["password"] = long
	f.Anonymous().Post("/registrations", body).Want(201)
	f.login("anna", long).Want(200)
}

func TestExactEmailWinsWhereOldAccountsDifferOnlyInCase(t *testing.T) {
	f := start(t)
	f.register("anna")
	f.Exec(`DO $$ DECLARE i text; BEGIN FOR i IN SELECT indexname FROM pg_indexes WHERE tablename = 'users' AND indexdef ILIKE '%lower%email%'
		LOOP EXECUTE 'DROP INDEX ' || i; END LOOP; END $$`)
	f.Exec(`INSERT INTO users (id, email, emailverified, password_hash, role, is_active, created_at) SELECT gen_random_uuid(), 'Anna@example.com', true,
		password_hash, 'USER', true, now() FROM users`)
	for _, name := range []string{"anna", "Anna"} {
		if got := get(f.Browser(f.login(name, secret).Want(200).Cookie("gp_session")), "/users/me"); got["email"] != name+"@example.com" {
			t.Errorf("%s: got %v", name, got["email"])
		}
	}
}

func TestFirstUserIsAdministrator(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_FIRST_USER_ADMIN": "true"})
	if first, second := f.register("anna"), f.register("ben"); first["role"] != "ADMIN" || first["canViewAdmin"] != true || second["role"] != "USER" {
		t.Errorf("got %v and %v", first["role"], second["role"])
	}
}

func TestNobodyIsAdministratorWhenThatIsSwitchedOff(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_FIRST_USER_ADMIN": "false"})
	if got := f.register("anna"); got["role"] != "USER" {
		t.Errorf("got %v", got["role"])
	}
	if err := f.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := get(f.signedIn("anna"), "/users/me"); got["role"] != "USER" {
		t.Errorf("got %v", got["role"])
	}
}

func TestConfiguredAdministrator(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_FIRST_USER_ADMIN": "true", "GEOPULSE_ADMIN_EMAIL": " BOSS@example.com "})
	if got := f.register("anna"); got["role"] != "USER" {
		t.Errorf("the first user is %v", got["role"])
	}
	if got := f.register("boss"); got["role"] != "ADMIN" {
		t.Errorf("the configured user is %v", got["role"])
	}
	role := func() string {
		return testkit.Value[string](f.Backend, `SELECT role FROM users WHERE full_name = 'boss'`)
	}
	for name, act := range map[string]func(){
		"the next sign-in": func() { f.login("boss", secret).Want(200) },
		"the next start": func() {
			if err := f.Prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
		},
	} {
		f.Exec(`UPDATE users SET role = 'USER'`)
		if act(); role() != "ADMIN" {
			t.Errorf("%s does not make them administrator", name)
		}
	}
}

func TestAtTheStartOnlyASingleUserIsPromoted(t *testing.T) {
	for _, c := range []struct {
		names  []string
		admins int
	}{{nil, 0}, {[]string{"anna"}, 1}, {[]string{"anna", "ben"}, 0}} {
		t.Run(strings.Join(c.names, " and "), func(t *testing.T) {
			f := start(t, testkit.Env{"GEOPULSE_FIRST_USER_ADMIN": "true"})
			for _, name := range c.names {
				f.User(name)
			}
			if err := f.Prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM users WHERE role = 'ADMIN'`); n != c.admins {
				t.Errorf("%d administrators", n)
			}
		})
	}
}

func TestProfileIsChangedInParts(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	change := func(body M) M { return testkit.JSON[M](anna.Patch("/users/me", body).Want(200)) }
	got := change(M{"fullName": "Anna B", "timezone": "Europe/Kiev", "avatar": "/avatars/avatar3.png",
		"uiPreferences": M{"timeFormat": "12h", "dateFormat": "DMY_DOT", "defaultRedirectUrl": " /app/timeline "}})
	ui := M{"distanceUnit": "KILOMETERS", "temperatureUnit": "CELSIUS", "timeFormat": "12h", "language": "en", "dateFormat": "DMY_DOT", "defaultRedirectUrl": "/app/timeline"}
	if got["fullName"] != "Anna B" || got["timezone"] != "Europe/Kyiv" || got["avatar"] != "/avatars/avatar3.png" || !reflect.DeepEqual(got["uiPreferences"], ui) {
		t.Errorf("got %v", got)
	}
	// What is left out stays, and an empty text brings back the default. The name is always replaced.
	got = change(M{"uiPreferences": M{"dateFormat": nil, "defaultRedirectUrl": "", "language": "uk"}, "timezone": "Nowhere/City"})
	delete(ui, "defaultRedirectUrl")
	ui["language"] = "uk"
	if got["fullName"] != nil || got["timezone"] != "UTC" || got["avatar"] != "/avatars/avatar3.png" || !reflect.DeepEqual(got["uiPreferences"], ui) {
		t.Errorf("got %v", got)
	}
	if stored := testkit.Value[string](f.Backend, `SELECT ui_preferences::text FROM users`); strings.Contains(stored, "KILOMETERS") {
		t.Errorf("a default is stored: %s", stored)
	}
	for name, body := range map[string]M{
		"avatar elsewhere":     {"avatar": "https://x/avatar3.png"},
		"avatar path":          {"avatar": "/avatars/../avatar3.png"},
		"time format":          {"uiPreferences": M{"timeFormat": "AMPM"}},
		"redirect elsewhere":   {"uiPreferences": M{"defaultRedirectUrl": "//evil.example"}},
		"redirect with scheme": {"uiPreferences": M{"defaultRedirectUrl": "/javascript:alert(1)"}},
		"redirect upwards":     {"uiPreferences": M{"defaultRedirectUrl": "/app/../x"}},
		"date format":          {"uiPreferences": M{"dateFormat": "dd.mm"}},
		"language":             {"uiPreferences": M{"language": "UK"}},
		"unit":                 {"uiPreferences": M{"distanceUnit": "FEET"}},
	} {
		if r := anna.Patch("/users/me", body); r.Status != 400 {
			t.Errorf("%s: got %d", name, r.Status)
		}
	}
}

func TestPathsOfAvatars(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	change := func(path string) int { return anna.Patch("/users/me", M{"fullName": "Anna", "avatar": path}).Status }
	for _, path := range []string{"/avatars/avatar1.png", "/avatars/avatar5.png", "/avatars/avatar10.png", "/avatars/avatar20.png", "/api/v1/users/" + anna.ID.String() + "/avatar"} {
		if status := change(path); status != 200 {
			t.Errorf("%s: got %d", path, status)
		}
		if got := testkit.JSON[M](anna.Get("/users/me").Want(200))["avatar"]; got != path {
			t.Errorf("%s: got %v", path, got)
		}
	}
	for _, path := range []string{"/avatars/avatar0.png", "/avatars/avatar21.png", "/avatars/avatar1.jpg", "/avatars/avatar-1.png", "/images/avatar1.png", "../avatars/avatar1.png", "/avatars//avatar1.png",
		"/avatars/avatar1.png.exe", "/api/v1/users/not-a-uuid/avatar", "/api/v1/users//avatar", "javascript:alert(1)", "/avatars/script.js", "avatar1.png"} {
		if status := change(path); status != 400 {
			t.Errorf("%s: got %d", path, status)
		}
	}
	if status := change(""); status != 200 {
		t.Errorf("no avatar: got %d", status)
	}
	anna.Patch("/users/me", M{"fullName": "Anna", "avatar": nil}).Want(200)
}

func TestAvatars(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_AVATAR_MAX_SIZE_BYTES": "1000"})
	anna, ben := f.User("anna").WithAPIToken("write,read"), f.User("ben")
	upload := func(contentType string, content []byte) *testkit.Response {
		return anna.Upload("PUT", "/users/me/avatar", "file", contentType, content)
	}
	path := "/users/" + anna.ID.String() + "/avatar"
	ben.Get(path).WantProblem(404, "NOT_FOUND")
	image := []byte("RIFF\x00\x00\x00\x00WEBPrest")
	if got := testkit.JSON[M](upload("image/webp; x=y", image).Want(200)); got["avatar"] != "/api/v1"+path {
		t.Errorf("got %v", got)
	}
	r := ben.Get(path).Want(200)
	if !bytes.Equal(r.Body, image) || r.Header.Get("Content-Type") != "image/webp" {
		t.Errorf("got %q, %v", r.Body, r.Header)
	}
	ben.With("If-None-Match", r.Header.Get("ETag")).Get(path).Want(304)
	for name, r := range map[string]*testkit.Response{
		"too large":        upload("image/webp", append(image, make([]byte, 1000)...)),
		"far too large":    upload("image/webp", append(image, make([]byte, 200_000)...)),
		"not what it says": upload("image/png", image),
		"other type":       upload("image/gif", []byte("GIF89a")),
		"empty":            upload("image/png", nil),
		"other field":      anna.Upload("PUT", "/users/me/avatar", "x", "image/webp", image),
	} {
		if r.Status != 400 {
			t.Errorf("%s: got %d", name, r.Status)
		}
	}
	// Choosing one of the pictures of the application removes the own one.
	anna.Patch("/users/me", M{"avatar": "/avatars/avatar1.png"}).Want(200)
	ben.Get(path).Want(404)
}

func TestChangingThePasswordSignsOutElsewhere(t *testing.T) {
	f := start(t)
	f.register("anna")
	here, elsewhere := f.signedIn("anna"), f.signedIn("anna")
	here.Put("/users/me/password", M{"oldPassword": "wrong", "newPassword": "new"}).WantProblem(400, "INVALID_PASSWORD")
	here.Put("/users/me/password", M{"newPassword": "new"}).WantProblem(400, "INVALID_PASSWORD")
	here.Put("/users/me/password", M{"oldPassword": secret}).WantProblem(400, "VALIDATION_FAILED")
	if got := testkit.JSON[M](here.Put("/users/me/password", M{"oldPassword": secret, "newPassword": "new"}).Want(200)); got["hasPassword"] != true {
		t.Errorf("got %v", got)
	}
	here.Get("/users/me").Want(200)
	elsewhere.Get("/users/me").Want(401)
	f.login("anna", secret).Want(401)
	f.login("anna", "new").Want(200)
	// Somebody who has come with a provider has no old password.
	f.Exec(`UPDATE users SET password_hash = NULL`)
	here.Put("/users/me/password", M{"newPassword": "first"}).Want(200)
	f.login("anna", "first").Want(200)
}

func TestDeletingAnAccountLocksItAtOnce(t *testing.T) {
	f := start(t)
	f.register("anna")
	anna := f.signedIn("anna")
	for _, body := range []M{{}, {"password": "wrong"}, {"email": "anna@example.com"}} {
		anna.Post("/users/me/deletion", body).WantProblem(400, "INVALID_PASSWORD")
	}
	got := testkit.JSON[M](anna.Post("/users/me/deletion", M{"password": secret}).Want(202))
	if got["status"] != "QUEUED" || got["phase"] != "WAITING" || got["userEmail"] != "anna@example.com" {
		t.Errorf("got %v", got)
	}
	anna.Get("/users/me").Want(401)
	f.login("anna", secret).WantProblem(403, "ACCESS_DENIED")
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM audit_log WHERE action_type = 'USER_DELETION_REQUESTED' AND admin_user_id IS NULL`); n != 1 {
		t.Errorf("%d entries in the audit log", n)
	}
}

func TestAnAccountWithoutPasswordIsDeletedWithItsEmail(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	anna.Post("/users/me/deletion", M{"email": "someone@example.com"}).WantProblem(400, "BAD_REQUEST")
	anna.Post("/users/me/deletion", M{"email": " ANNA@example.com "}).Want(202)
}

func TestTheLastAdministratorStays(t *testing.T) {
	f := start(t)
	anna, ben := f.User("anna"), f.User("ben")
	f.Exec(`UPDATE users SET role = 'ADMIN'`)
	anna.Post("/users/me/deletion", M{"email": anna.Email}).Want(202)
	ben.Post("/users/me/deletion", M{"email": ben.Email}).WantProblem(400, "ADMIN_USER_UPDATE_INVALID")
}

const display = "/preferences/timeline-display"

func TestDisplayPreferences(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	preferences := func(r *testkit.Response) M { return testkit.JSON[M](r.Want(200))["preferences"].(M) }
	if got := preferences(anna.Get(display)); got["mapRenderMode"] != "VECTOR" || got["pathWidth"] != 4.0 || got["defaultPathColor"] != nil {
		t.Errorf("got %v", got)
	}
	got := preferences(anna.Put(display, M{"pathWidth": 6, "enable3dBuildingsByDefault": true, "showMapScale": false, "defaultPathColor": "#007bff",
		"customMapTileUrl": " https://tiles.example/{z}/{x}/{y}.png "}))
	if got["pathWidth"] != 6.0 || got["enable3dBuildingsByDefault"] != true || got["showMapScale"] != false || got["customMapTileUrl"] != "https://tiles.example/{z}/{x}/{y}.png" {
		t.Errorf("got %v", got)
	}
	if got = preferences(anna.Put(display, M{"defaultPathColor": "", "pathWidth": nil})); got["pathWidth"] != 6.0 || got["defaultPathColor"] != nil {
		t.Errorf("got %v", got)
	}
	for name, body := range map[string]M{
		"color": {"activePathColor": "red"}, "width": {"pathWidth": 11}, "tolerance": {"pathSimplificationTolerance": 0.5}, "points": {"pathMaxPoints": 1001},
		"preset": {"defaultDateRangePreset": "tomorrow"}, "mode": {"mapRenderMode": "GLOBE"}, "palette": {"dayPalette": "x"},
		"tiles without places": {"customMapTileUrl": "https://tiles.example/"}, "tiles with a script": {"customMapTileUrl": "javascript:{x}{y}{z}"},
		"style with places": {"customMapStyleUrl": "https://x/style.json?{z}"}, "no style": {"customMapStyleUrl": "https://x/page"},
	} {
		if r := anna.Put(display, body); r.Status != 400 {
			t.Errorf("%s: got %d", name, r.Status)
		}
	}
	anna.Put(display, M{"customMapStyleUrl": "https://x/styles/dark"}).Want(200)
}

func TestChoicesOfPreferences(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	choices := func(name string, send func(value string) *testkit.Response, values ...string) {
		t.Helper()
		for _, value := range values {
			if r := send(value); r.Status != 200 {
				t.Errorf("%s %q: got %d", name, value, r.Status)
			}
		}
		if r := send("RAINBOW"); r.Status != 400 {
			t.Errorf("%s: an unknown value gets %d", name, r.Status)
		}
	}
	for name, values := range map[string][]string{
		"speedBandPalette": {"DEFAULT", "RED_GREEN_SAFE", "BLUE_YELLOW_SAFE", "HIGH_CONTRAST", "OFF", ""},
		"heatmapGradient":  {"CLASSIC", "VIRIDIS", "CIVIDIS", ""},
		"dayPalette":       {"CLASSIC", "OKABE_ITO", "TOL_MUTED", "CONTRAST", ""},
		"colorScheme":      {"RED_GREEN_SAFE", "BLUE_YELLOW_SAFE", "HIGH_CONTRAST", "DEFAULT"},
		"pathColorMode":    {"DAY", "SINGLE"},
	} {
		choices(name, func(value string) *testkit.Response { return anna.Put(display, M{name: value}) }, values...)
	}
	for name, values := range map[string][]string{
		"dateFormat": {"MDY", "DMY", "DMY_DOT", "YMD"}, "timeFormat": {"12h", "24h"}, "language": {"en", "uk", "de", "nl", "zh"}, "timeDisplayMode": {"profile", "location"},
	} {
		choices(name, func(value string) *testkit.Response {
			return anna.Patch("/users/me", M{"uiPreferences": M{name: value}})
		}, values...)
	}
	// Those that follow the color scheme have no default of their own.
	got := get(anna, display)["preferences"].(M)
	for _, name := range []string{"dayPalette", "speedBandPalette", "heatmapGradient", "defaultPathColor", "activePathColor"} {
		if got[name] != nil {
			t.Errorf("%s is %v", name, got[name])
		}
	}
}

func TestMapMatchingNeedsAnAdministrator(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	anna.Put(display, M{"mapMatchingEnabled": true}).WantProblem(400, "INVALID_TIMELINE_PREFERENCES")
	anna.Put(display, M{"mapMatchingEnabled": false}).Want(200)
	f.Set("map-matching.valhalla.base-url", "http://valhalla:8002")
	f.Set("map-matching.enabled", "true")
	read := func(r *testkit.Response) (preferences, capabilities M) {
		t.Helper()
		all := testkit.JSON[M](r.Want(200))
		return all["preferences"].(M), all["capabilities"].(M)
	}
	p, c := read(anna.Put(display, M{"mapMatchingEnabled": true, "mapMatchingExcludedMovementTypes": []string{"CAR", "WALK", "CAR"}}))
	if p["mapMatchingEnabled"] != true || c["mapMatchingAvailable"] != true || !reflect.DeepEqual(p["mapMatchingExcludedMovementTypes"], []any{"WALK", "CAR"}) {
		t.Errorf("got %v, %v", p, c)
	}
	anna.Put(display, M{"mapMatchingExcludedMovementTypes": []string{"FLIGHT"}}).WantProblem(400, "INVALID_TIMELINE_PREFERENCES")
	if p, _ = read(anna.Put(display, M{"mapMatchingExcludedMovementTypes": []string{}})); len(p["mapMatchingExcludedMovementTypes"].([]any)) != 0 {
		t.Errorf("got %v", p)
	}
	// Who had it on can still change the rest, and has it on again later.
	f.Set("map-matching.enabled", "false")
	if p, c = read(anna.Put(display, M{"pathWidth": 5})); p["mapMatchingEnabled"] != false || c["mapMatchingAvailable"] != false {
		t.Errorf("got %v, %v", p, c)
	}
	f.Set("map-matching.enabled", "true")
	if p, _ = read(anna.Get(display)); p["mapMatchingEnabled"] != true {
		t.Errorf("got %v", p)
	}
}

func TestPanoramaxIsOfferedWhenItIsConfigured(t *testing.T) {
	f := start(t)
	anna := f.User("anna")
	if c := get(anna, display)["capabilities"].(M); c["panoramaxAvailable"] != true || c["panoramaxEndpoint"] != "https://api.panoramax.xyz/api" {
		t.Errorf("got %v", c)
	}
	f.Set("panoramax.endpoint", "")
	if c := get(anna, display)["capabilities"].(M); c["panoramaxAvailable"] != false || c["panoramaxEndpoint"] != nil {
		t.Errorf("got %v", c)
	}
}

// The documentation promises that the old name still works. Java reads it, but nothing uses it there.
func TestTheOldNameOfTheSwitchForRegistrations(t *testing.T) {
	t.Parallel()
	const old, current = "GEOPULSE_AUTH_SIGN_UP_ENABLED", "GEOPULSE_AUTH_PASSWORD_REGISTRATION_ENABLED"
	for _, c := range []struct {
		env  testkit.Env
		open bool
	}{{testkit.Env{}, true}, {testkit.Env{old: "false"}, false}, {testkit.Env{old: "false", current: "true"}, true}, {testkit.Env{old: "true", current: "false"}, false}} {
		var status struct{ PasswordRegistrationEnabled bool }
		status = testkit.JSON[struct{ PasswordRegistrationEnabled bool }](testkit.Start(t, c.env).Anonymous().Get("/auth/sessions/current").Want(200))
		if status.PasswordRegistrationEnabled != c.open {
			t.Errorf("%v: got %v", c.env, status)
		}
	}
}

// Old databases may have accounts that differ only in the case of their addresses. Then the index that forbids it is not made, and each account is found by its exact address.
func TestTheMigrationToUniqueAddresses(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	migration, err := os.ReadFile("../migrate/sql/V36.101.0__Unique_user_email_ignoring_case.sql")
	if err != nil {
		t.Fatal(err)
	}
	indexes := func() int {
		return testkit.Value[int](b, `SELECT count(*) FROM pg_indexes WHERE tablename = 'users' AND indexname = 'uq_users_email_lower'`)
	}
	anna := b.User("anna")
	if indexes() != 1 {
		t.Error("the index is missing")
	}
	b.Exec(`DROP INDEX uq_users_email_lower`)
	b.Exec(string(migration))
	if indexes() != 1 {
		t.Error("the index was not made for accounts that are all different")
	}
	insert := `INSERT INTO users (id, email, emailverified, full_name, role, is_active, created_at, updated_at) SELECT gen_random_uuid(), upper(email), true, 'variant', 'USER', true, now(), now() FROM users WHERE id = $1`
	if _, err := b.DB.Exec(t.Context(), insert, anna.ID); err == nil || !strings.Contains(err.Error(), "uq_users_email_lower") {
		t.Errorf("the database accepts another case: %v", err)
	}

	b.Exec(`DROP INDEX uq_users_email_lower`)
	b.Exec(insert, anna.ID)
	b.Exec(string(migration))
	if indexes() != 0 {
		t.Error("the index was made although two accounts have the same address")
	}
	b.Exec(`UPDATE users SET password_hash = (SELECT password_hash FROM users WHERE id = $1) WHERE full_name = 'variant'`, anna.ID)
	b.Anonymous().Post("/registrations", M{"email": "A" + anna.Email[1:], "password": "password-1234", "fullName": "x"}).WantProblem(409, "USER_REGISTRATION_CONFLICT")
}

// Both write what they have read before. Whoever comes second must read what the first one has saved.
func TestChangesOfTheProfileAndTheDisplayKeepEachOther(t *testing.T) {
	f := start(t)
	for name, c := range map[string]struct {
		sql  string
		send func(u *testkit.User) *testkit.Response
		kept string
	}{
		"profile": {`UPDATE users SET timeline_display_preferences = '{"pathMaxPoints": 77}' WHERE id = $1`,
			func(u *testkit.User) *testkit.Response { return u.Patch("/users/me", M{"fullName": "New"}) },
			`SELECT full_name = 'New' AND coalesce(timeline_display_preferences->>'pathMaxPoints', '') = '77' FROM users WHERE id = $1`},
		"display": {`UPDATE users SET full_name = 'New' WHERE id = $1`,
			func(u *testkit.User) *testkit.Response {
				return u.Put("/preferences/timeline-display", M{"pathMaxPoints": 77})
			},
			`SELECT full_name = 'New' AND coalesce(timeline_display_preferences->>'pathMaxPoints', '') = '77' FROM users WHERE id = $1`},
	} {
		u, done := f.User(name), make(chan *testkit.Response, 1)
		err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
			if _, err := tx.Exec(t.Context(), c.sql, u.ID); err != nil {
				return err
			}
			go func() { done <- c.send(u) }()
			f.WaitUntilBlocked(tx)
			return nil
		})
		if r := <-done; err != nil || r.Status >= 300 {
			t.Fatalf("%s: %v, %d %s", name, err, r.Status, r.Body)
		}
		if !testkit.Value[bool](f.Backend, c.kept, u.ID) {
			t.Errorf("%s: the other change is lost", name)
		}
	}
}
