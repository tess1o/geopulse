package user_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func (f fixture) count(sql string, args ...any) int {
	f.t.Helper()
	return testkit.Value[int](f.Backend, "SELECT count(*)::int FROM "+sql, args...)
}

func (f fixture) points(u *testkit.User, n int) {
	f.t.Helper()
	f.Exec(`INSERT INTO gps_points (user_id, timestamp, coordinates, device_id, source_type, created_at)
		SELECT $1, now() - make_interval(mins => n), ST_SetSRID(ST_MakePoint(24, 49), 4326), 'phone', 'OWNTRACKS', now() FROM generate_series(1, $2::int) n`, u.ID, n)
}

func TestAdministratorsListAccounts(t *testing.T) {
	f := start(t)
	admin, anna := f.Admin("root"), f.User("anna")
	f.User("ben_50%") // small letters: whether capitals come first depends on the collation of the database
	f.points(anna, 3)
	f.Exec(`INSERT INTO user_oidc_connections (user_id, provider_name, external_user_id, linked_at) VALUES ($1, 'google', 'x', now())`, anna.ID)
	emails := func(query string) (all []string) {
		page := get(admin, "/admin/users?"+query)
		for _, item := range page["items"].([]any) {
			name, _, _ := strings.Cut(item.(M)["email"].(string), "@")
			all = append(all, name)
		}
		return append(all, fmt.Sprint(page["totalElements"], page["totalPages"]))
	}
	for query, want := range map[string][]string{
		"sortBy=email&sortDirection=asc":                {"anna", "ben_50%", "root", "3 1"},
		"sortBy=active&size=2&page=1":                   {"", "3 2"},
		"search=ANN":                                    {"anna", "1 1"},
		"search=nobody":                                 {"0 0"},
		"sortBy=email&sortDirection=desc&size=1&page=9": {"3 3"},
	} {
		got := emails(query)
		if want[0] == "" {
			want[0] = got[0] // all are active
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", query, got, want)
		}
	}
	admin.Get("/admin/users?sortBy=passwordHash").WantProblem(400, "BAD_REQUEST")
	admin.Get("/admin/users?size=201").WantProblem(400, "VALIDATION_FAILED")
	anna.Get("/admin/users").WantProblem(403, "ACCESS_DENIED")

	got := get(admin, "/admin/users/"+anna.ID.String())
	if got["gpsPointsCount"] != 3.0 || got["lastGpsPointAt"] == nil || got["hasPassword"] != false || got["active"] != true ||
		fmt.Sprint(got["linkedOidcProviders"]) != "[google]" || got["deletion"] != nil {
		t.Errorf("got %v", got)
	}
	admin.Get("/admin/users/"+uuid.New().String()).WantProblem(404, "ADMIN_USER_NOT_FOUND")
}

func TestAdministratorsLockUsersOut(t *testing.T) {
	f := start(t)
	admin, anna := f.Admin("root"), f.User("anna")
	status := func(u *testkit.User, active bool) *testkit.Response {
		return admin.Put("/admin/users/"+u.ID.String()+"/status", M{"active": active})
	}
	status(anna, false).Want(204)
	anna.Get("/users/me").Want(401)
	status(anna, true).Want(204)
	anna.Get("/users/me").Want(401) // the session has ended
	status(admin, false).WantProblem(400, "ADMIN_SELF_DISABLE_FORBIDDEN")
	actions := testkit.Value[string](f.Backend, `SELECT string_agg(action_type || ' ' || details::text, ', ' ORDER BY id) FROM audit_log WHERE admin_email = 'root@example.com'`)
	if actions != `USER_DISABLED {"enabled": false}, USER_ENABLED {"enabled": true}` {
		t.Errorf("got %s", actions)
	}
}

func TestRolesAndTheLastAdministrator(t *testing.T) {
	f := start(t)
	admin, anna := f.Admin("root"), f.User("anna")
	role := func(u *testkit.User, name any) *testkit.Response {
		return admin.Put("/admin/users/"+u.ID.String()+"/role", M{"role": name})
	}
	role(admin, "USER").WantProblem(400, "ADMIN_USER_UPDATE_INVALID")
	role(anna, "KING").Want(400)
	role(anna, nil).Want(400)
	role(anna, "ADMIN").Want(204)
	f.Exec(`UPDATE users SET is_active = false WHERE id = $1`, anna.ID)
	role(admin, "USER").WantProblem(400, "ADMIN_USER_UPDATE_INVALID") // anna could not do anything
	f.Exec(`UPDATE users SET is_active = true WHERE id = $1`, anna.ID)
	role(admin, "USER").Want(204)
	admin.Get("/admin/users").WantProblem(403, "ACCESS_DENIED")
}

// Two administrators who remove each other at the same moment must not leave an installation without one.
func TestAdministratorsWhoRemoveEachOther(t *testing.T) {
	f := start(t)
	anna, ben := f.Admin("anna"), f.Admin("ben")
	tx, err := f.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(5138679074417897075)`); err != nil {
		t.Fatal(err)
	}
	results := make(chan int, 2)
	go func() { results <- anna.Put("/admin/users/"+ben.ID.String()+"/role", M{"role": "USER"}).Status }()
	go func() { results <- ben.Delete("/admin/users/" + anna.ID.String()).Status }()
	f.WaitUntilBlocked(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-results
	<-results
	if n := f.count(`users u WHERE role = 'ADMIN' AND is_active AND NOT EXISTS (SELECT 1 FROM user_deletions d WHERE d.user_id = u.id)`); n != 1 {
		t.Errorf("%d administrators are left", n)
	}
}

func TestResettingAPassword(t *testing.T) {
	f := start(t)
	admin := f.Admin("root")
	f.register("anna")
	anna := f.signedIn("anna")
	id := get(anna, "/users/me")["userId"].(string)
	temporary := testkit.JSON[M](admin.Post("/admin/users/"+id+"/password-resets", nil).Want(200))["temporaryPassword"].(string)
	anna.Get("/users/me").Want(401)
	f.login("anna", secret).Want(401)
	f.login("anna", temporary).Want(200)
	if len(temporary) != 12 {
		t.Errorf("got %q", temporary)
	}
}

func TestDeletingAUser(t *testing.T) {
	f := start(t)
	f.Deletions.Batch, f.Deletions.Busy = 2, 0 // the new favorite may still be at work on the timeline
	admin, anna, ben := f.Admin("root"), f.Admin("anna"), f.User("ben")
	f.points(anna, 5)
	f.points(ben, 1)
	anna.Post("/favorites/points", M{"name": "Home", "lat": 49.8, "lon": 24.0}).Want(201)
	anna.Put("/admin/users/"+ben.ID.String()+"/status", M{"active": true}).Want(204)
	f.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, anna.ID, ben.ID)
	f.Exec(`INSERT INTO user_invitations (token, created_by, expires_at) VALUES ('a', $1, now())`, anna.ID)
	f.Exec(`INSERT INTO user_invitations (token, created_by, expires_at, used, used_by) VALUES ('b', $1, now(), true, $2)`, admin.ID, anna.ID)
	path := "/admin/users/" + anna.ID.String()

	admin.Get(path+"/deletion").WantProblem(404, "USER_DELETION_NOT_FOUND")
	admin.Delete("/admin/users/"+admin.ID.String()).WantProblem(400, "ADMIN_SELF_DELETE_FORBIDDEN")
	for range 2 { // asking again changes nothing
		if got := testkit.JSON[M](admin.Delete(path).Want(202)); got["status"] != "QUEUED" || got["phase"] != "WAITING" {
			t.Fatalf("got %v", got)
		}
	}
	if n := f.count(`audit_log WHERE action_type = 'USER_DELETION_REQUESTED'`); n != 1 {
		t.Errorf("%d requests in the audit log", n)
	}
	if n := f.count(`user_friends`); n != 0 {
		t.Errorf("%d friendships are left", n)
	}
	anna.Get("/users/me").Want(401)
	admin.Put(path+"/role", M{"role": "USER"}).WantProblem(409, "USER_DELETION_IN_PROGRESS")
	admin.Post(path+"/password-resets", nil).WantProblem(409, "USER_DELETION_IN_PROGRESS")
	admin.Post(path+"/deletion/retries", nil).WantProblem(409, "USER_DELETION_NOT_RETRYABLE")
	if got := get(admin, path); got["gpsPointsCount"] != nil || got["deletion"].(M)["status"] != "QUEUED" {
		t.Errorf("got %v", got)
	}

	if err := f.Deletions.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := get(admin, path+"/deletion")
	if got["status"] != "COMPLETED" || got["phase"] != "FINALIZING" || got["deletedGpsPoints"] != 5.0 || got["completedAt"] == nil {
		t.Errorf("got %v", got)
	}
	admin.Get(path).WantProblem(404, "ADMIN_USER_NOT_FOUND")
	for table, want := range map[string]int{"users": 2, "gps_points": 1, "favorite_locations": 0, "user_invitations": 1, "audit_log WHERE action_type = 'USER_DELETED'": 1,
		"audit_log WHERE action_type = 'USER_ENABLED' AND admin_user_id IS NULL AND admin_email = 'anna@example.com'": 1} {
		if n := f.count(table); n != want {
			t.Errorf("%s: got %d rows, want %d", table, n, want)
		}
	}
}

func (f fixture) step(want bool) {
	f.t.Helper()
	if worked, err := f.Deletions.Step(f.t.Context()); err != nil || worked != want {
		f.t.Fatalf("worked: %v, error: %v", worked, err)
	}
}

func TestADeletionWaitsForTheTimelineOfTheUser(t *testing.T) {
	f := start(t)
	f.Deletions.Busy = 0
	admin, anna := f.Admin("root"), f.User("anna")
	path := "/admin/users/" + anna.ID.String()
	admin.Delete(path).Want(202)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error { // as a job does
		_, err := tx.Exec(t.Context(), `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, anna.ID)
		f.step(true)
		if got := get(admin, path+"/deletion"); got["phase"] != "WAITING" || got["status"] != "QUEUED" || got["attempts"] != 0.0 {
			t.Errorf("got %v", got)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.step(true)
	if got := get(admin, path+"/deletion"); got["phase"] != "TIMELINE" || got["status"] != "RUNNING" {
		t.Errorf("got %v", got)
	}
	err = pg.InTx(t.Context(), f.DB, func(tx pg.DB) error { // as the other backend does
		_, err := tx.Exec(t.Context(), `SELECT 1 FROM user_deletions FOR UPDATE`)
		f.step(false)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAFailedDeletionIsTriedAgain(t *testing.T) {
	f := start(t)
	f.Deletions.Retry, f.Deletions.MostAttempts = 0, 2
	admin, anna := f.Admin("root"), f.User("anna")
	path := "/admin/users/" + anna.ID.String()
	f.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'disk full'; END $$`)
	f.Exec(`CREATE TRIGGER refuse BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION refuse()`)
	admin.Delete(path).Want(202)
	if err := f.Deletions.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := get(admin, path+"/deletion")
	if got["status"] != "FAILED" || got["attempts"] != 2.0 || !strings.Contains(got["lastError"].(string), "disk full") {
		t.Errorf("got %v", got)
	}
	f.Exec(`DROP TRIGGER refuse ON users`)
	f.step(false) // given up
	if got := testkit.JSON[M](admin.Post(path+"/deletion/retries", nil).Want(200)); got["status"] != "RUNNING" || got["attempts"] != 0.0 {
		t.Errorf("got %v", got)
	}
	if err := f.Deletions.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := get(admin, path+"/deletion"); got["status"] != "COMPLETED" || got["lastError"] != nil {
		t.Errorf("got %v", got)
	}
}
