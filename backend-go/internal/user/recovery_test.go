package user_test

import (
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

func TestAnAdministratorWhoCannotSignIn(t *testing.T) {
	f := start(t)
	f.register("anna")
	anna := f.signedIn("anna")
	recover := func(r user.Recovery) *user.Recovered {
		t.Helper()
		done, err := f.Users.Recover(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	for _, wrong := range []user.Recovery{{Email: "nobody@example.com"}, {Email: "anna@example.com"}, {Email: "anna@example.com", Promote: true, Password: "short"}, {Email: "anna@example.com", Promote: true, Password: "       "}} {
		if _, err := f.Users.Recover(t.Context(), wrong); err == nil {
			t.Errorf("%+v is accepted", wrong)
		}
	}
	f.Exec(`UPDATE users SET is_active = false`)
	if done := recover(user.Recovery{Email: " ANNA@example.com ", Promote: true}); !done.Promoted || done.Activated || len(done.Temporary) != 16 {
		t.Errorf("got %+v", done)
	}
	f.login("anna", secret).Want(401)
	if done := recover(user.Recovery{Email: "anna@example.com", Password: "another-one", Activate: true}); done.Promoted || !done.Activated || done.Temporary != "" {
		t.Errorf("got %+v", done)
	}
	anna.Get("/users/me").Want(401)
	admin := f.Browser(f.login("anna", "another-one").Want(200).Cookie("gp_session"))
	if role := testkit.JSON[M](admin.Get("/users/me").Want(200))["role"]; role != "ADMIN" {
		t.Errorf("got %v", role)
	}
}
