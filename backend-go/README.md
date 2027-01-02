# GeoPulse Go backend

A replacement for the Java backend, being ported module by module: same API, JSON, cookies, database and environment variables.

- [ARCHITECTURE.md](ARCHITECTURE.md): how the code is organised. Read it first; `internal/favorite` is the example.
- [PORTING.md](PORTING.md): the plan and when a module is done.
- [NEXT.md](NEXT.md): what is unfinished and comes next.
- [HANDOFF.md](HANDOFF.md): what works, how it was verified, measurements, findings.

## Run

```bash
docker build -t geopulse-backend-go backend-go
docker run -p 8080:8080 -e GEOPULSE_POSTGRES_URL=jdbc:postgresql://host:5432/geopulse \
  -e GEOPULSE_POSTGRES_USERNAME=... -e GEOPULSE_POSTGRES_PASSWORD=... geopulse-backend-go
```

At the start it brings the database schema up to date, like Flyway in the Java backend, and either backend can start on a database the other one has
used. `geopulse migrate` does only that. An older Java release refuses a database with newer migrations; set
`QUARKUS_FLYWAY_MIGRATE_AT_START=false` to leave the schema alone.

Scheduled jobs run as in Java. Only when Java works on the same database at the same time, set `GEOPULSE_SCHEDULER_ENABLED=false`, or both do the work.
Connection pool: `GEOPULSE_DB_POOL_MIN_SIZE` (default 1) and `GEOPULSE_DB_POOL_MAX_SIZE` (default 5, never less than two for each rebuild that can run
at once, plus one).

## Build

`make build` writes `bin/geopulse`, and `make build GOOS=linux GOARCH=arm64` builds it for another machine. In the root of the repository the same is `make backend-go-build`;
`backend-go-test`, `backend-go-test-unit`, `backend-go-test-one PKG=favorite TEST=Split` and `backend-go-check` are there too.

Old CPUs need no build of their own, as they do with the native image of Java: Go builds for every 64-bit x86 CPU and for ARMv8.0 (Raspberry Pi 3 and 4), and looks for faster
instructions when it runs. So do not set `GOAMD64` or `GOARM64`. Checked on 2026-12-31 with QEMU as a Core 2 and a Cortex-A53: the server starts, and the unit tests and those of
`auth`, `user`, `oidc` and `backup` pass.

## Image

`.github/workflows/backend-go-image.yml` builds one image for amd64 and arm64 and pushes it; `dev-build.yml` calls it for `tess1o/geopulse-backend:dev-go` (checkbox "Backend: Go"). It has the name of the
Java image, so an installation changes only the end of the tag (`-native` to `-go`). `parity/dropin.sh IMAGE` does that with the `docker-compose.yml` of the repository.

The version is a build argument, so no file has to change for a release. `release.sh` copies the release notes (`make whats-new`).

## Test

`.github/workflows/backend-go-ci.yml` builds and runs everything; PR CI calls it for each pull request, and runs the smoke tests in the browser with both backends.

The OpenAPI schema is made from the code and must be the same as that of Java, which is the one that is published. `make openapi` here writes `bin/openapi`, and `make openapi-check` compares it with what `make openapi` in the
root has made before. PR CI and `release.sh` do the same.

Browser tests with Go alone, in the root of the repository (once before: `cd tests && npm ci && npx playwright install chromium`):

```bash
make e2e-start E2E_BACKEND=go                # builds the image from the current code and starts everything
make test-e2e                                # the tests ask the backend which one it is
make e2e-rebuild-backend E2E_BACKEND=go      # after a change
make e2e-stop
make backend-go-image                        # only the image, geopulse-backend-go:latest
```

Without `E2E_BACKEND=go` the same targets use the Java backend. `parity/e2e.sh` stays for runs that publish no ports, and for those with both backends.

```bash
make test                                    # everything; starts a PostgreSQL container that stays for the next time
./test.sh -run Split ./internal/favorite     # a part
make test-unit                               # without a database
make check                                   # what must be clean before a module is done
make parity-map                              # which Java tests are ported

parity/stack.sh favorites.py 1 250           # the same requests to the Java and the Go backend: seed, random steps
parity/flyway.sh                             # our migrations against the real Flyway
parity/e2e.sh --project=chromium --no-deps favorites-management  # browser tests; what is not in parity/e2e/routes.conf is answered by Java
```
