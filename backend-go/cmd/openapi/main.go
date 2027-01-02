// Command openapi writes the OpenAPI schema of the backend: openapi VERSION DIRECTORY. It needs the source, but no database.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tess1o/geopulse/backend-go/internal/app"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/openapi"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: openapi VERSION DIRECTORY")
		os.Exit(2)
	}
	if err := write(context.Background(), os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func write(ctx context.Context, version, directory string) error {
	cfg, err := config.Load(config.Environment([]string{"GEOPULSE_POSTGRES_URL=jdbc:postgresql://nowhere:1/none", "GEOPULSE_POSTGRES_USERNAME=none", "GEOPULSE_POSTGRES_PASSWORD=none"}))
	if err != nil {
		return err
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg.Database) // connects when it is used, which does not happen
	if err != nil {
		return err
	}
	defer db.Close()
	backend, err := app.New(ctx, cfg, db, version)
	if err != nil {
		return err
	}
	document, problems := openapi.New(backend.Endpoints, version)
	if document == nil {
		return problems
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	for name, content := range map[string]func() ([]byte, error){"openapi.json": document.JSON, "openapi.yaml": document.YAML} {
		text, err := content()
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(directory, name), text, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%d endpoints, %d not described\n", len(backend.Endpoints)-len(document.Missing), len(document.Missing))
	return problems // the files have what could be described, which helps while endpoints are being changed
}
