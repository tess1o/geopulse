package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/user"
)

func TestArgumentsOfTheRecovery(t *testing.T) {
	const email = "admin@example.com"
	for args, want := range map[string]user.Recovery{
		"--email " + email: {Email: email, Activate: true},
		"--email " + email + " --password secret123 --promote --no-activate": {Email: email, Password: "secret123", Promote: true},
	} {
		if got, err := readRecovery(strings.Fields(args)); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", args, got, err)
		}
	}
	for _, args := range []string{"", "--promote", "--email", "--email " + email + " more", "--email " + email + " --unknown"} {
		if _, err := readRecovery(strings.Fields(args)); !errors.Is(err, errUsage) || args == "--promote" && !strings.Contains(err.Error(), "--email is required") {
			t.Errorf("%q: got %v", args, err)
		}
	}
}
