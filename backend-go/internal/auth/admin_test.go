package auth_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// column returns one field of all items of a page, and after them how many there are.
func column(u *testkit.User, path, field string) (values []string) {
	page := testkit.JSON[M](u.Get(path).Want(200))
	for _, item := range page["items"].([]any) {
		values = append(values, fmt.Sprint(item.(M)[field]))
	}
	return append(values, fmt.Sprint(page["totalElements"]))
}

func (f fixture) list(u *testkit.User, path, field string, want ...string) {
	f.t.Helper()
	if got := column(u, path, field); !slices.Equal(got, want) {
		f.t.Errorf("%s: got %q, want %q", path, got, want)
	}
}

func TestAdministratorsInvite(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_INVITATION_BASE_URL": "https://geo.example.com", "GEOPULSE_AUTH_REGISTRATION_ENABLED": "false"})
	admin := f.Admin("root")
	invite := func(body any) M { return testkit.JSON[M](admin.Post("/admin/invitations", body).Want(201)) }
	first := invite(M{})
	expires, err := time.Parse(time.RFC3339, first["expiresAt"].(string))
	if days := time.Until(expires).Hours() / 24; err != nil || days < 6.9 || days > 7 || first["baseUrl"] != "https://geo.example.com" || len(first["token"].(string)) != 64 {
		t.Errorf("got %v", first)
	}
	second := invite(M{"expiresAt": time.Now().Add(time.Hour)})
	admin.Post("/admin/invitations", M{"expiresAt": time.Now().Add(-time.Hour)}).WantProblem(400, "INVALID_INVITATION")
	f.Anonymous().Post("/registration-invitations/"+first["token"].(string)+"/registrations", M{"email": "anna@example.com", "password": secret, "fullName": "Anna"}).Want(201)

	const path = "/admin/invitations"
	f.list(admin, path, "status", "PENDING", "USED", "2")
	f.list(admin, path+"?status=USED", "id", first["id"].(string), "1")
	f.list(admin, path+"?size=1&page=1", "id", first["id"].(string), "2")
	used := testkit.JSON[M](admin.Get(path + "?status=USED").Want(200))["items"].([]any)[0].(M)
	if used["usedBy"].(M)["email"] != "anna@example.com" || used["createdBy"].(M)["email"] != "root@example.com" || used["usedAt"] == nil {
		t.Errorf("got %v", used)
	}
	admin.Delete(path + "/" + second["id"].(string)).Want(204)
	for _, id := range []any{first["id"], second["id"], uuid.New()} { // used, revoked, unknown
		admin.Delete(fmt.Sprint(path, "/", id)).WantProblem(400, "INVALID_INVITATION")
	}
	f.list(admin, path+"?status=REVOKED", "id", second["id"].(string), "1")
	f.list(admin, path+"?status=PENDING", "id", "0")
	admin.Get(path + "?status=LOST").Want(404)
	f.list(admin, "/admin/audit-logs?targetType=INVITATION", "actionType", "INVITATION_REVOKED", "INVITATION_CREATED", "INVITATION_CREATED", "3")
	if got := testkit.JSON[M](admin.Get(path + "/base-url").Want(200)); got["baseUrl"] != "https://geo.example.com" {
		t.Errorf("got %v", got)
	}
}

func TestAdministratorsRevokeTokens(t *testing.T) {
	f := start(t)
	admin, anna, ben := f.Admin("root"), f.User("anna"), f.User("ben")
	create := func(u *testkit.User, name string) string {
		return testkit.JSON[M](u.Post("/api-tokens", M{"name": name, "scopes": []string{"read"}}).Want(201))["apiToken"].(M)["id"].(string)
	}
	phone := create(anna, "phone")
	create(ben, "watch")
	old := create(anna, "old")
	f.Exec(`UPDATE user_api_tokens SET expires_at = now() WHERE id = $1::uuid`, old)

	const path = "/admin/api-tokens"
	anna.Get(path).WantProblem(403, "ACCESS_DENIED")
	f.list(admin, path, "name", "old", "watch", "phone", "3")
	f.list(admin, path+"?status=ACTIVE&userId="+anna.ID.String(), "name", "phone", "1")
	f.list(admin, path+"?status=EXPIRED", "userEmail", "anna@example.com", "1")
	admin.Delete(path + "/" + phone).Want(204)
	admin.Delete(path+"/"+phone).WantProblem(400, "API_TOKEN_INVALID")
	admin.Delete(path+"/"+uuid.New().String()).WantProblem(400, "API_TOKEN_INVALID")
	f.list(admin, path+"?status=REVOKED", "revokedBy", admin.ID.String(), "1")
	f.list(admin, "/admin/audit-logs?actionType=API_TOKEN_ADMIN_REVOKED", "targetId", phone, "1")
}

func TestAuditLogs(t *testing.T) {
	f := start(t)
	admin, anna := f.Admin("root"), f.User("anna")
	for i := range 3 {
		f.Exec(`INSERT INTO audit_log (timestamp, admin_user_id, admin_email, action_type, target_type, target_id, details)
			VALUES (to_timestamp($1::int), $2, 'before@example.com', 'SETTING_CHANGED', 'SETTING', $1::int::text, '{"a": 1}')`, 1000*(i+1), admin.ID)
	}
	f.Exec(`INSERT INTO audit_log (timestamp, admin_email, action_type, target_type) VALUES (to_timestamp(500), 'gone@example.com', 'USER_DELETED', 'USER'), (to_timestamp(400), NULL, 'USER_DELETED', 'USER')`)
	const path = "/admin/audit-logs"
	f.list(admin, path, "adminEmail", "root@example.com", "root@example.com", "root@example.com", "gone@example.com", "Unknown", "5")
	f.list(admin, path+"?from=2000000&to=3000000", "targetId", "3000", "2000", "2")
	f.list(admin, path+"?adminUserId="+admin.ID.String()+"&size=1&page=2", "targetId", "1000", "3")
	f.list(admin, path+"?actionType=USER_DELETED&targetType=USER", "details", "<nil>", "<nil>", "2")
	admin.Get(path+"?actionType=DANCED").WantProblem(400, "BAD_REQUEST")
	admin.Get(path+"?targetType=MOON").WantProblem(400, "BAD_REQUEST")
	admin.Get(path + "?from=yesterday").Want(404)
	anna.Get(path).WantProblem(403, "ACCESS_DENIED")
	anna.WithAPIToken("all").Get(path).WantProblem(403, "ACCESS_DENIED")
	admin.WithAPIToken("read").Get(path).WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
}
