// Command geopulse is the GeoPulse backend.
//
//	geopulse                              runs the server
//	geopulse migrate                      only updates the database schema
//	geopulse admin reset-password ...     lets an administrator in again, see admin.go
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tess1o/geopulse/backend-go/internal/app"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/logging"
	"github.com/tess1o/geopulse/backend-go/internal/memory"
	"github.com/tess1o/geopulse/backend-go/internal/migrate"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/user"
)

// version is set by the build.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	err := command(ctx, os.Args[1:])
	switch {
	case errors.Is(err, errUsage):
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	case err != nil:
		slog.Error("backend stopped", "error", err)
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string) error {
	switch {
	case len(args) == 0:
		return run(ctx, false, nil)
	case len(args) == 1 && args[0] == "migrate":
		return run(ctx, true, nil)
	case len(args) >= 2 && args[0] == "admin" && args[1] == "reset-password":
		r, err := readRecovery(args[2:])
		if err != nil {
			return err
		}
		return run(ctx, false, &r)
	}
	return errUsage
}

// run serves until it is stopped, or only does one thing.
func run(ctx context.Context, onlyMigrate bool, recovery *user.Recovery) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cfg, err := config.Load(config.Environment(os.Environ()))
	if err != nil {
		return err
	}
	logging.Setup(os.Stdout, cfg.LogJSON)
	memory.RespectContainer()
	if err := pg.Wait(ctx, cfg.Database.ConnConfig, time.Minute); err != nil {
		return err
	}
	if (cfg.Migrate || onlyMigrate) && recovery == nil {
		if err := migrate.Run(ctx, cfg.Database.ConnConfig); err != nil || onlyMigrate {
			return err
		}
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()

	backend, err := app.New(ctx, cfg, db, version)
	if err != nil {
		return err
	}
	backend.Endpoints = nil
	if recovery != nil {
		return resetPassword(ctx, backend, *recovery, os.Stdout)
	}
	if err := backend.Prepare(ctx); err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           backend.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       75 * time.Second,
	}
	backend.Start()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", srv.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	case <-backend.Backups.Stopped:
		slog.Info("the backend ends, because its database was replaced")
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	backend.Background.Wait() // the same signal has stopped it
	backend.Backups.Close()
	return err
}
