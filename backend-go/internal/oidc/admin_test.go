package oidc_test

import (
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestAdministratorsManageProviders(t *testing.T) {
	f := start(t)
	admin := f.Admin("root")
	const path = "/admin/oidc-providers"
	provider := func(changes M) M {
		m := M{"name": "mine", "displayName": "Mine", "clientId": testkit.ClientID, "clientSecret": "secret", "discoveryUrl": f.idp.URL + "/mine/.well-known/openid-configuration"}
		for k, v := range changes {
			m[k] = v
		}
		return m
	}
	f.anna.Get(path).WantProblem(403, "ACCESS_DENIED")
	if list := testkit.JSON[[]M](admin.Get(path).Want(200)); len(list) != 2 || list[0]["source"] != "ENVIRONMENT" || list[0]["hasEnvironmentConfig"] != true || list[0]["hasClientSecret"] != true {
		t.Errorf("got %v", list)
	}
	got := testkit.JSON[M](admin.Post(path, provider(nil)).Want(201))
	if got["enabled"] != true || got["scopes"] != "openid profile email" || got["source"] != "DATABASE" || got["hasEnvironmentConfig"] != false || got["clientSecret"] != nil {
		t.Errorf("got %v", got)
	}
	admin.Post(path, provider(nil)).WantProblem(409, "OIDC_PROVIDER_CONFLICT")
	admin.Post(path, provider(M{"name": "corp"})).WantProblem(409, "OIDC_PROVIDER_CONFLICT")
	admin.Post(path, provider(M{"name": "No Good"})).WantProblem(400, "VALIDATION_FAILED")
	admin.Post(path, provider(M{"name": "other2", "clientSecret": ""})).WantProblem(400, "VALIDATION_FAILED")
	f.connect("anna", "mine", "anna-mine")
	f.signIn("mine", who("anna-mine", "anna")).Want(200)

	// Without a new secret the old one stays, so people can still sign in.
	admin.Put(path+"/mine", provider(M{"displayName": "Better", "enabled": true, "clientSecret": ""})).Want(200)
	f.signIn("mine", who("anna-mine", "anna")).Want(200)
	admin.Put(path+"/nobody", provider(nil)).WantProblem(404, "OIDC_PROVIDER_NOT_FOUND")
	admin.Get(path+"/nobody").WantProblem(404, "OIDC_PROVIDER_NOT_FOUND")

	if got := testkit.JSON[M](admin.Post(path+"/mine/connection-tests", nil).Want(200)); got["success"] != true || got["issuer"] == nil {
		t.Errorf("got %v", got)
	}
	admin.Put(path+"/mine", provider(M{"discoveryUrl": "http://127.0.0.1:1/x"})).Want(200)
	if got := testkit.JSON[M](admin.Post(path+"/mine/connection-tests", nil).Want(200)); got["success"] != false || got["code"] != "OIDC_PROVIDER_CONNECTION_FAILED" || got["errorDetails"] == nil {
		t.Errorf("got %v", got)
	}
	admin.Delete(path + "/mine").Want(204)
	admin.Delete(path+"/mine").WantProblem(404, "OIDC_PROVIDER_NOT_FOUND")

	// A provider of the environment can be overridden, and brought back.
	admin.Delete(path+"/corp").WantProblem(400, "OIDC_PROVIDER_ENVIRONMENT_ONLY")
	if got := testkit.JSON[M](admin.Put(path+"/corp", provider(M{"displayName": "Ours", "enabled": false})).Want(200)); got["source"] != "DATABASE" || got["hasEnvironmentConfig"] != true {
		t.Errorf("got %v", got)
	}
	f.Anonymous().Post("/auth/oidc/login-authorizations/corp", nil).WantProblem(400, "OIDC_PROVIDER_INVALID")
	if got := testkit.JSON[M](admin.Post(path+"/corp/reset", nil).Want(200)); got["source"] != "ENVIRONMENT" || got["enabled"] != true {
		t.Errorf("got %v", got)
	}
	admin.Post(path+"/mine/reset", nil).WantProblem(400, "OIDC_PROVIDER_ENVIRONMENT_MISSING")
	actions := testkit.Value[string](f.Backend, `SELECT string_agg(action_type, ' ' ORDER BY id) FROM audit_log WHERE target_type = 'OIDC_PROVIDER'`)
	const c, u, d, r = "OIDC_PROVIDER_CREATED", "OIDC_PROVIDER_UPDATED", "OIDC_PROVIDER_DELETED", "OIDC_PROVIDER_RESET"
	if want := c + " " + u + " " + u + " " + d + " " + u + " " + r; actions != want {
		t.Errorf("got %s, want %s", actions, want)
	}
}
