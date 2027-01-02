.PHONY: build whats-new openapi openapi-check test test-one test-unit test-clean check check-code check-map migrations parity-map

build: ## bin/geopulse for this machine. For another one: make build GOOS=linux GOARCH=arm64; with a version: make build VERSION=2.7.0
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(or $(VERSION),dev)" -o bin/geopulse ./cmd/geopulse

test: ## all tests; needs Docker, or GEOPULSE_TEST_POSTGRES_URL. One part: ./test.sh -run Split ./internal/favorite
	./test.sh

test-one: ## a package, or some of its tests: make test-one PKG=favorite TEST=Split
	@if [ -z "$(PKG)" ]; then echo "Usage: make test-one PKG=favorite [TEST=Split]"; exit 1; fi
	./test.sh $(if $(TEST),-run '$(TEST)') ./internal/$(PKG)

test-unit: ## without a database
	go test -short ./...

test-clean: ## removes the database server of the tests
	docker rm -f gp-go-test-postgres

check: ## what must be clean before a module is done; the parts run at the same time
	@$(MAKE) -j3 --no-print-directory check-code test check-map

check-code:
	test -z "$$(gofmt -l .)" && go vet ./...

check-map:
	python3 parity/test-map.py --check

migrations: ## copies the migrations of the Java backend
	rm -f internal/migrate/sql/*.sql && cp ../backend/src/main/resources/db/migration/*.sql internal/migrate/sql/

whats-new: ## copies the release notes of the Java backend; release.sh does it for every release
	cp ../backend/src/main/resources/whats_new.json internal/notification/ && cp ../backend/src/main/resources/whats_new.json internal/home/

parity-map: ## adds new Java tests to parity/test-map.toml and prints what is ported, also of the environment variables
	python3 parity/test-map.py
	UPDATE=1 go test -count=1 -run EnvironmentVariables -v ./internal/app | grep variables

openapi: ## writes bin/openapi/openapi.json and .yaml from the code; a version is optional: make openapi VERSION=2.7.0
	go run ./cmd/openapi $(or $(VERSION),dev) bin/openapi

openapi-check: openapi ## the schema must be the same as that of Java, which "make openapi" in the root makes
	python3 parity/openapi.py
