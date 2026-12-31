package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/app"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

const usage = "geopulse admin reset-password --email <email> [--password <password>] [--promote] [--no-activate]"

var errUsage = errors.New("usage: " + usage)

// readRecovery reads the arguments after "admin reset-password".
func readRecovery(args []string) (r user.Recovery, err error) {
	f := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&r.Email, "email", "", "")
	f.StringVar(&r.Password, "password", "", "")
	f.BoolVar(&r.Promote, "promote", false, "")
	keep := f.Bool("no-activate", false, "")
	if err := f.Parse(args); err != nil {
		return r, errors.Join(err, errUsage)
	}
	if strings.TrimSpace(r.Email) == "" || f.NArg() > 0 {
		return r, errors.Join(errors.New("--email is required, and nothing else than these options"), errUsage)
	}
	r.Activate = !*keep
	return r, nil
}

func resetPassword(ctx context.Context, backend *app.App, r user.Recovery, out io.Writer) error {
	done, err := backend.Users.Recover(ctx, r)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Password reset completed for %s (%s).\n", done.Email, done.UserID)
	if done.Promoted {
		fmt.Fprintln(out, "User was promoted to ADMIN.")
	}
	if done.Activated {
		fmt.Fprintln(out, "User account was activated.")
	}
	if done.Temporary != "" {
		fmt.Fprintf(out, "Temporary password: %s\nChange this password after logging in.\n", done.Temporary)
	}
	return nil
}
