# Makefile for GeoPulse Docker image building and publishing

# Variables
VERSION := $(shell grep -m1 "<version>" pom.xml | sed -E 's/.*<version>(.*)<\/version>.*/\1/')
VERSION_NATIVE := $(VERSION)-native
VERSION_JVM := $(VERSION)-jvm
BACKEND_IMAGE := tess1o/geopulse-backend
FRONTEND_IMAGE := tess1o/geopulse-ui
GHCR_NAMESPACE := ghcr.io/tess1o
GHCR_BACKEND_IMAGE := $(GHCR_NAMESPACE)/geopulse-backend
GHCR_FRONTEND_IMAGE := $(GHCR_NAMESPACE)/geopulse-ui
GHCR_NAMESPACE := ghcr.io/tess1o
GHCR_BACKEND_IMAGE := $(GHCR_NAMESPACE)/geopulse-backend
PLATFORMS := linux/amd64,linux/arm64/v8

define create_annotated_manifest
	@tmpdir=$$(mktemp -d); \
	docker buildx imagetools inspect "$(2)" --raw | jq '.manifests[] | select(.platform.os == "linux" and .platform.architecture == "amd64")' > "$$tmpdir/amd64.json"; \
	docker buildx imagetools inspect "$(3)" --raw | jq '.manifests[] | select(.platform.os == "linux" and .platform.architecture == "arm64") | .platform.variant = "v8"' > "$$tmpdir/arm64.json"; \
	docker buildx imagetools create -t "$(1)" -f "$$tmpdir/amd64.json" -f "$$tmpdir/arm64.json"; \
	rm -rf "$$tmpdir"
endef

# Build both backend and frontend images for multiple architectures
.PHONY: all
all: build-backend-jvm build-backend-native build-frontend openapi
.PHONY: build-all
build-all: build-backend-jvm build-backend-native build-frontend

# ==========================
# Create or reuse builder
# ==========================
.PHONY: ensure-builder
ensure-builder:
	@docker buildx inspect geopulse-builder >/dev/null 2>&1 || \
	(docker buildx create --name geopulse-builder --use --bootstrap && echo "✅ Buildx builder created")
	@docker buildx use geopulse-builder

.PHONY: build-backend-native-arm64
build-backend-native-arm64: ensure-builder
	@echo "🏗️  Building native backend Docker image for ARM64..."
	docker buildx build --platform linux/arm64/v8 \
		-t $(BACKEND_IMAGE):$(VERSION_NATIVE)-arm64 \
		-t $(BACKEND_IMAGE):native-latest-arm64 \
		-t $(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-arm64 \
		-t $(GHCR_BACKEND_IMAGE):native-latest-arm64 \
		--build-arg VERSION=$(VERSION_NATIVE) \
		--build-arg QUARKUS_NATIVE_BUILD_ARGS="" \
		-f backend/Dockerfile.native \
		--push \
		.
	@echo "✅ ARM64 native backend image pushed successfully."

.PHONY: build-backend-native-amd64
build-backend-native-amd64: ensure-builder
	@echo "🏗️  Building native backend Docker image for AMD64..."
	docker buildx build --platform linux/amd64 \
		-t $(BACKEND_IMAGE):$(VERSION_NATIVE)-amd64 \
		-t $(BACKEND_IMAGE):native-latest-amd64 \
		-t $(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-amd64 \
		-t $(GHCR_BACKEND_IMAGE):native-latest-amd64 \
		--build-arg VERSION=$(VERSION_NATIVE) \
		--build-arg QUARKUS_NATIVE_BUILD_ARGS="" \
		-f backend/Dockerfile.native \
		--push \
		.
	@echo "✅ AMD64 native backend image pushed successfully."

.PHONY: build-backend-native
build-backend-native: build-backend-native-arm64 build-backend-native-amd64
	@echo "🧩 Creating multi-arch manifest for Docker Hub..."
	$(call create_annotated_manifest,$(BACKEND_IMAGE):$(VERSION_NATIVE),$(BACKEND_IMAGE):$(VERSION_NATIVE)-amd64,$(BACKEND_IMAGE):$(VERSION_NATIVE)-arm64)
	$(call create_annotated_manifest,$(BACKEND_IMAGE):native-latest,$(BACKEND_IMAGE):native-latest-amd64,$(BACKEND_IMAGE):native-latest-arm64)
	$(call create_annotated_manifest,$(BACKEND_IMAGE):latest-native,$(BACKEND_IMAGE):native-latest-amd64,$(BACKEND_IMAGE):native-latest-arm64)
	$(call create_annotated_manifest,$(BACKEND_IMAGE):latest,$(BACKEND_IMAGE):native-latest-amd64,$(BACKEND_IMAGE):native-latest-arm64)

	@echo "🧩 Creating multi-arch manifest for GHCR..."
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE),$(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-amd64,$(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-arm64)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):native-latest,$(GHCR_BACKEND_IMAGE):native-latest-amd64,$(GHCR_BACKEND_IMAGE):native-latest-arm64)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):latest-native,$(GHCR_BACKEND_IMAGE):native-latest-amd64,$(GHCR_BACKEND_IMAGE):native-latest-arm64)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):latest,$(GHCR_BACKEND_IMAGE):native-latest-amd64,$(GHCR_BACKEND_IMAGE):native-latest-arm64)
	@echo "✅ Multi-arch native images built and pushed successfully (Docker Hub + GHCR)."

# Build Compatible Native Images (x86-64-v2 for old CPUs, armv8-a+nolse for Raspberry Pi)
.PHONY: build-backend-native-amd64-compat
build-backend-native-amd64-compat: ensure-builder
	@echo "🏗️  Building compatible native backend Docker image for AMD64 (x86-64-v2)..."
	docker buildx build --platform linux/amd64 \
		-t $(BACKEND_IMAGE):$(VERSION_NATIVE)-amd64-compat \
		-t $(BACKEND_IMAGE):native-compat-amd64 \
		-t $(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-amd64-compat \
		-t $(GHCR_BACKEND_IMAGE):native-compat-amd64 \
		--build-arg VERSION=$(VERSION_NATIVE) \
		--build-arg QUARKUS_NATIVE_BUILD_ARGS=",-march=x86-64-v2" \
		-f backend/Dockerfile.native \
		--push \
		.
	@echo "✅ AMD64 compatible native backend image pushed successfully."

.PHONY: build-backend-native-arm64-compat
build-backend-native-arm64-compat: ensure-builder
	@echo "🏗️  Building compatible native backend Docker image for ARM64 (Raspberry Pi)..."
	docker buildx build --platform linux/arm64/v8 \
		-t $(BACKEND_IMAGE):$(VERSION_NATIVE)-arm64-compat \
		-t $(BACKEND_IMAGE):native-compat-arm64 \
		-t $(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-arm64-compat \
		-t $(GHCR_BACKEND_IMAGE):native-compat-arm64 \
		--build-arg VERSION=$(VERSION_NATIVE) \
		--build-arg QUARKUS_NATIVE_BUILD_ARGS=",-march=armv8-a+nolse" \
		-f backend/Dockerfile.native \
		--push \
		.
	@echo "✅ ARM64 compatible native backend image pushed successfully."

.PHONY: build-backend-native-compat
build-backend-native-compat: build-backend-native-amd64-compat build-backend-native-arm64-compat
	@echo "🧩 Creating multi-arch compatible manifest for Docker Hub..."
	$(call create_annotated_manifest,$(BACKEND_IMAGE):$(VERSION_NATIVE)-compat,$(BACKEND_IMAGE):$(VERSION_NATIVE)-amd64-compat,$(BACKEND_IMAGE):$(VERSION_NATIVE)-arm64-compat)
	$(call create_annotated_manifest,$(BACKEND_IMAGE):native-compat-latest,$(BACKEND_IMAGE):native-compat-amd64,$(BACKEND_IMAGE):native-compat-arm64)
	$(call create_annotated_manifest,$(BACKEND_IMAGE):latest-native-compat,$(BACKEND_IMAGE):native-compat-amd64,$(BACKEND_IMAGE):native-compat-arm64)
	$(call create_annotated_manifest,$(BACKEND_IMAGE):compat-latest,$(BACKEND_IMAGE):native-compat-amd64,$(BACKEND_IMAGE):native-compat-arm64)

	@echo "🧩 Creating multi-arch compatible manifest for GHCR..."
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-compat,$(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-amd64-compat,$(GHCR_BACKEND_IMAGE):$(VERSION_NATIVE)-arm64-compat)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):native-compat-latest,$(GHCR_BACKEND_IMAGE):native-compat-amd64,$(GHCR_BACKEND_IMAGE):native-compat-arm64)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):latest-native-compat,$(GHCR_BACKEND_IMAGE):native-compat-amd64,$(GHCR_BACKEND_IMAGE):native-compat-arm64)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):compat-latest,$(GHCR_BACKEND_IMAGE):native-compat-amd64,$(GHCR_BACKEND_IMAGE):native-compat-arm64)
	@echo "✅ Multi-arch compatible native images built and pushed successfully (Docker Hub + GHCR)."

# Build multi-architecture backend image
.PHONY: build-backend-jvm
build-backend-jvm: ensure-builder
	@echo "Building backend JVM Docker image for multiple architectures..."
	docker buildx build --platform $(PLATFORMS) \
		-t $(BACKEND_IMAGE):$(VERSION_JVM) \
		-t $(BACKEND_IMAGE):jvm-latest \
		-t $(GHCR_BACKEND_IMAGE):$(VERSION_JVM) \
		-t $(GHCR_BACKEND_IMAGE):jvm-latest \
		--build-arg VERSION=$(VERSION_JVM) \
		-f backend/Dockerfile \
		--push \
		.
	$(call create_annotated_manifest,$(BACKEND_IMAGE):$(VERSION_JVM),$(BACKEND_IMAGE):$(VERSION_JVM),$(BACKEND_IMAGE):$(VERSION_JVM))
	$(call create_annotated_manifest,$(BACKEND_IMAGE):jvm-latest,$(BACKEND_IMAGE):jvm-latest,$(BACKEND_IMAGE):jvm-latest)
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):$(VERSION_JVM),$(GHCR_BACKEND_IMAGE):$(VERSION_JVM),$(GHCR_BACKEND_IMAGE):$(VERSION_JVM))
	$(call create_annotated_manifest,$(GHCR_BACKEND_IMAGE):jvm-latest,$(GHCR_BACKEND_IMAGE):jvm-latest,$(GHCR_BACKEND_IMAGE):jvm-latest)
	@echo "✅ Backend JVM image built and pushed to Docker Hub and GHCR successfully."

# Build multi-architecture frontend image
.PHONY: build-frontend
build-frontend: ensure-builder
	@echo "Building frontend Docker image for multiple architectures..."
	docker buildx build --platform $(PLATFORMS) \
		-t $(FRONTEND_IMAGE):$(VERSION) \
		-t $(FRONTEND_IMAGE):latest \
		-t $(GHCR_FRONTEND_IMAGE):$(VERSION) \
		-t $(GHCR_FRONTEND_IMAGE):latest \
		--build-arg VERSION=$(VERSION) \
		-f frontend/Dockerfile \
		--push \
		.
	$(call create_annotated_manifest,$(FRONTEND_IMAGE):$(VERSION),$(FRONTEND_IMAGE):$(VERSION),$(FRONTEND_IMAGE):$(VERSION))
	$(call create_annotated_manifest,$(FRONTEND_IMAGE):latest,$(FRONTEND_IMAGE):latest,$(FRONTEND_IMAGE):latest)
	$(call create_annotated_manifest,$(GHCR_FRONTEND_IMAGE):$(VERSION),$(GHCR_FRONTEND_IMAGE):$(VERSION),$(GHCR_FRONTEND_IMAGE):$(VERSION))
	$(call create_annotated_manifest,$(GHCR_FRONTEND_IMAGE):latest,$(GHCR_FRONTEND_IMAGE):latest,$(GHCR_FRONTEND_IMAGE):latest)
	@echo "Frontend image built successfully"

.PHONY: openapi
openapi:
	@echo "Removing old OpenAPI specification"
	rm -rf backend/target/openapi docs/openapi
	@echo "📘 Generating OpenAPI specification..."
	./mvnw -pl backend -am package -DskipTests=true -Dmaven.test.skip=true
	@echo "📦 Copying OpenAPI files to docs/openapi..."
	mkdir -p docs/openapi
	cp -v backend/target/openapi/* docs/openapi/
	@grep -q '"x-tagGroups"' docs/openapi/openapi.json || \
		(echo "❌ OpenAPI filter did not run: x-tagGroups is missing. Check the GeoPulseOpenApiFilter build logs." && exit 1)
	@echo "✅ OpenAPI spec copied to docs/openapi/"

# Backend unit tests
.PHONY: backend-test-unit
backend-test-unit:
	@echo "Running backend unit tests"
	./mvnw -pl backend clean test

# Keep these selectors shared by local runs and CI; each shard keeps one Quarkus JVM.
BACKEND_IT_SHARDS := replay timeline other
BACKEND_IT_TARGETS := $(addprefix backend-test-integration-shard-,$(BACKEND_IT_SHARDS))
BACKEND_IT_TESTS_replay := SyntheticDaysReplayIntegrationTest,TimelineEditLifecycleIntegrationTest,TimelineEditMatchingIntegrationTest,RealDayReplayIntegrationTest
BACKEND_IT_TESTS_timeline := **/streaming/**/*Test.java,!**/SyntheticDaysReplayIntegrationTest.java,!**/TimelineEditLifecycleIntegrationTest.java,!**/TimelineEditMatchingIntegrationTest.java,!**/RealDayReplayIntegrationTest.java
BACKEND_IT_TESTS_other := **/*Test.java,!**/streaming/**/*Test.java

# Called after compilation, so concurrent shards only read the compiled classes.
.PHONY: $(BACKEND_IT_TARGETS)
$(BACKEND_IT_TARGETS): backend-test-integration-shard-%:
	./mvnw -pl backend -DskipITs=false "-Dit.test=$(BACKEND_IT_TESTS_$*)" \
		"-Dintegration-test-reports-directory=$(CURDIR)/backend/target/failsafe-reports/$*" \
		-DtempDir=surefire-$* failsafe:integration-test failsafe:verify

# Backend integration tests
.PHONY: backend-test-integration
backend-test-integration:
	@echo "Running backend integration tests"
	./mvnw -pl backend test-compile
	$(MAKE) --no-print-directory -k -j3 $(BACKEND_IT_TARGETS)

.PHONY: backend-test-integration-one
backend-test-integration-one:
	@if [ -z "$(TEST)" ]; then echo "Usage: make backend-test-integration-one TEST=ApiTokenAuthenticationTest"; exit 1; fi
	@echo "Running integration test: $(TEST)"
	./mvnw -pl backend -DskipITs=false -Dit.test=$(TEST) test-compile failsafe:integration-test failsafe:verify

# Full backend test suite (unit + integration) plus the PMD gate
.PHONY: backend-test-all
backend-test-all:
	@echo "Running full backend test suite"
	./mvnw -pl backend clean verify pmd:check -DskipITs=true
	$(MAKE) --no-print-directory -k -j3 $(BACKEND_IT_TARGETS)

# PMD gate (backend/pmd-ruleset.xml). Compiles first: without target/classes PMD cannot type our own classes
# and reports false positives (e.g. a project exception passed to log.warn counted as a format argument).
.PHONY: backend-pmd
backend-pmd:
	@echo "Running PMD checks"
	./mvnw -pl backend compile pmd:check

# Go backend (backend-go/Makefile has more)
# Binary in backend-go/bin/geopulse. Other platform: make backend-go-build GOOS=linux GOARCH=arm64
.PHONY: backend-go-build
backend-go-build:
	@echo "Building the Go backend"
	$(MAKE) --no-print-directory -C backend-go build VERSION=$(VERSION)-go

# Docker image of the Go backend for this machine; it is not pushed. Another platform:
# make backend-go-image GO_PLATFORM=linux/amd64 GO_IMAGE=geopulse-backend-go:amd64
GO_IMAGE ?= geopulse-backend-go:latest
GO_PLATFORM ?=
.PHONY: backend-go-image
backend-go-image:
	@echo "Building the image of the Go backend: $(GO_IMAGE)"
	docker buildx build --load $(if $(GO_PLATFORM),--platform $(GO_PLATFORM)) --build-arg VERSION=$(VERSION)-go -t $(GO_IMAGE) backend-go

# All tests of the Go backend; needs Docker
.PHONY: backend-go-test
backend-go-test:
	@echo "Running all tests of the Go backend"
	$(MAKE) --no-print-directory -C backend-go test

# Go tests that need neither Docker nor a database
.PHONY: backend-go-test-unit
backend-go-test-unit:
	@echo "Running Go backend unit tests"
	$(MAKE) --no-print-directory -C backend-go test-unit

# One package, or some of its tests: make backend-go-test-one PKG=favorite TEST=Split
.PHONY: backend-go-test-one
backend-go-test-one:
	$(MAKE) --no-print-directory -C backend-go test-one PKG="$(PKG)" TEST="$(TEST)"

# Formatting, go vet, all tests and the map of ported Java tests
.PHONY: backend-go-check
backend-go-check:
	$(MAKE) --no-print-directory -C backend-go check

# Frontend unit tests (vitest, single run)
# Filter by file name: make frontend-test TEST=timelineStore
.PHONY: frontend-test
frontend-test:
	@echo "Running frontend tests"
	cd frontend && npm run test:run -- $(TEST)

#==============================================================================
# TRANSLATION TARGETS (see frontend/src/locales/README.md)
#==============================================================================
# LOCALE, not LANG: make imports the environment, and LANG is the shell's own locale (en_US.UTF-8).

# Scaffold a new UI language as a draft (hidden in production until marked ready)
.PHONY: i18n-add
i18n-add:
	@if [ -z "$(LOCALE)" ] || [ -z "$(NAME)" ] || [ -z "$(INTL)" ]; then echo "Usage: make i18n-add LOCALE=de NAME=Deutsch INTL=de-DE"; exit 1; fi
	cd frontend && npm run --silent i18n:add -- "$(LOCALE)" --name "$(NAME)" --intl "$(INTL)"

# Translation coverage per language (optional LOCALE=<code> for one language)
.PHONY: i18n-status
i18n-status:
	cd frontend && npm run --silent i18n:status -- $(LOCALE)

# Every string still to translate for one language, with its English text
.PHONY: i18n-missing
i18n-missing:
	@if [ -z "$(LOCALE)" ]; then echo "Usage: make i18n-missing LOCALE=de"; exit 1; fi
	cd frontend && npm run --silent i18n:status -- "$(LOCALE)" --list

# Timezone matrix settings for local verification
# Override like:
#   make backend-test-unit-tz-matrix TZ_MATRIX="UTC Europe/Kyiv America/New_York"
#   make backend-test-integration-tz-matrix IT_TEST=FriendshipRepositoryIntegrationTest
TZ_MATRIX ?= UTC Europe/Kyiv
UNIT_TEST ?=
IT_TEST ?=

# Backend unit tests in timezone matrix
.PHONY: backend-test-unit-tz-matrix
backend-test-unit-tz-matrix:
	@set -e; \
	for tz in $(TZ_MATRIX); do \
		echo "Running backend unit tests with timezone $$tz"; \
		if [ -n "$(UNIT_TEST)" ]; then \
			TZ=$$tz ./mvnw -pl backend -Duser.timezone=$$tz -Dtest="$(UNIT_TEST)" test; \
		else \
			TZ=$$tz ./mvnw -pl backend -Duser.timezone=$$tz clean test; \
		fi; \
	done

# Backend integration tests in timezone matrix
.PHONY: backend-test-integration-tz-matrix
backend-test-integration-tz-matrix:
	@set -e; \
	for tz in $(TZ_MATRIX); do \
		echo "Running backend integration tests with timezone $$tz"; \
		if [ -n "$(IT_TEST)" ]; then \
			TZ=$$tz ./mvnw -pl backend -DskipITs=false -Duser.timezone=$$tz -Dit.test="$(IT_TEST)" test-compile failsafe:integration-test failsafe:verify; \
		else \
			TZ=$$tz ./mvnw -pl backend -DskipITs=false -Duser.timezone=$$tz test-compile failsafe:integration-test failsafe:verify; \
		fi; \
	done

#==============================================================================
# E2E TESTING TARGETS
#==============================================================================

# Variables for E2E testing
E2E_COMPOSE_FILE := tests/docker-compose.e2e.yml
# Which backend the environment runs: java (default) or go. Needed for the targets that start or build something, not for
# the tests, which ask the backend: make e2e-start E2E_BACKEND=go && make test-e2e
E2E_BACKEND ?= java
$(if $(filter java go,$(E2E_BACKEND)),,$(error E2E_BACKEND must be java or go, not "$(E2E_BACKEND)"))
E2E_COMPOSE := docker-compose -f $(E2E_COMPOSE_FILE) $(if $(filter go,$(E2E_BACKEND)),-f tests/docker-compose.e2e.go.yml)
# The Go image takes seconds to build, so starting always uses the current code. The Java image is only built when it is
# missing, or with e2e-rebuild-backend.
E2E_BUILD := $(if $(filter go,$(E2E_BACKEND)),$(E2E_COMPOSE) build geopulse-backend-e2e,@true)
# chromium-oidc runs after the other two (it switches global auth settings); see tests/playwright.config.js
E2E_PLAYWRIGHT_PROJECTS ?= --project=chromium --project=chromium-vector --project=chromium-oidc
# test-e2e runs the OIDC project as a second step, so it still runs when an earlier spec fails (as a Playwright
# dependency it would be skipped). These are the projects chromium-oidc depends on.
E2E_MAIN_PROJECTS ?= --project=chromium --project=chromium-vector --project=chromium-timeline-vector \
	--project=chromium-timeline-mobile $(if $(DEMO_BASE_URL),--project=chromium-timeline-demo)
E2E_SERVICES := geopulse-postgres-e2e geopulse-backend-e2e geopulse-ui-e2e geopulse-demo-integrations-e2e

# Start E2E test environment (UI + Backend + DB + fake Immich/Memos/OIDC)
.PHONY: e2e-start
e2e-start:
	@echo "🚀 Starting E2E test environment..."
	@echo "  Backend ($(E2E_BACKEND)): http://localhost:8081"
	@echo "  Frontend: http://localhost:5556"
	@echo "  Database: localhost:5433"
	@echo "  Fake Immich/Memos: geopulse-demo-integrations-e2e:2283/5230 (Docker network only)"
	@echo "  Fake OIDC provider: http://localhost:9400 (geopulse-demo-integrations-e2e:9400)"
	$(E2E_BUILD)
	$(E2E_COMPOSE) up -d $(E2E_SERVICES)
	@echo "✅ E2E environment started"

# Stop E2E test environment (down removes every service in the compose file, demo-integrations included)
.PHONY: e2e-stop
e2e-stop:
	@echo "🛑 Stopping E2E test environment..."
	$(E2E_COMPOSE) down
	@echo "✅ E2E environment stopped"

# Restart E2E test environment
.PHONY: e2e-restart
e2e-restart:
	@echo "🔄 Restarting E2E test environment..."
	$(E2E_BUILD)
	$(E2E_COMPOSE) down
	$(E2E_COMPOSE) up -d $(E2E_SERVICES)
	@echo "✅ E2E environment restarted"

# Show E2E environment status
.PHONY: e2e-status
e2e-status:
	@echo "📊 E2E Environment Status:"
	@$(E2E_COMPOSE) ps

# Show E2E environment logs
.PHONY: e2e-logs
e2e-logs:
	@echo "📋 E2E Environment Logs:"
	$(E2E_COMPOSE) logs -f

# Run E2E tests (requires environment to be running)
.PHONY: test-e2e
test-e2e:
	@echo "🧪 Running E2E tests (RASTER + VECTOR, then OIDC)..."
	@status=0; cd tests && \
	PLAYWRIGHT_HTML_OPEN=never npx playwright test $(E2E_MAIN_PROJECTS) || status=$$?; \
	echo "🔐 Running OIDC E2E tests (report: tests/playwright-report/oidc)..."; \
	PLAYWRIGHT_HTML_OPEN=never PLAYWRIGHT_HTML_OUTPUT_DIR=playwright-report/oidc \
	PLAYWRIGHT_JUNIT_OUTPUT_FILE=test-results/oidc/results.xml \
	npx playwright test --project=chromium-oidc --no-deps --output=test-results/oidc --reporter=list,html,junit || status=$$?; \
	node scripts/validate-backend-logs.js || status=$$?; exit $$status

# Run E2E tests with UI (interactive)
.PHONY: test-e2e-ui
test-e2e-ui:
	@echo "🧪 Running E2E tests in UI mode (RASTER + VECTOR + OIDC)..."
	cd tests && npx playwright test --ui $(E2E_PLAYWRIGHT_PROJECTS)

# Run E2E tests in headed mode (visible browser)
.PHONY: test-e2e-headed
test-e2e-headed:
	@echo "🧪 Running E2E tests in headed mode (RASTER + VECTOR + OIDC)..."
	cd tests && npx playwright test --headed $(E2E_PLAYWRIGHT_PROJECTS)

# Debug E2E tests
.PHONY: test-e2e-debug
test-e2e-debug:
	@echo "🐛 Running E2E tests in debug mode (RASTER + VECTOR + OIDC)..."
	cd tests && npx playwright test --debug $(E2E_PLAYWRIGHT_PROJECTS)

# Show E2E test report
.PHONY: test-e2e-report
test-e2e-report:
	@echo "📊 Opening E2E test report..."
	cd tests && npm run test:e2e:report

# Full E2E workflow: start environment → run tests → show report
.PHONY: test-e2e-full
test-e2e-full:
	@echo "🚀 Running full E2E test workflow..."
	$(MAKE) e2e-start
	@echo "⏳ Waiting for services to be ready..."
	sleep 10
	$(MAKE) test-e2e
	$(MAKE) test-e2e-report
	@echo "✅ Full E2E test workflow completed"

# Rebuild E2E backend and restart
.PHONY: e2e-rebuild-backend
e2e-rebuild-backend:
	@echo "🔧 Rebuilding E2E backend..."
	$(E2E_COMPOSE) build geopulse-backend-e2e
	$(E2E_COMPOSE) stop geopulse-backend-e2e
	$(E2E_COMPOSE) rm -f geopulse-backend-e2e
	$(E2E_COMPOSE) up -d geopulse-backend-e2e
	@echo "✅ E2E backend rebuilt and restarted"

# Rebuild E2E frontend and restart
.PHONY: e2e-rebuild-frontend
e2e-rebuild-frontend:
	@echo "🔧 Rebuilding E2E frontend..."
	$(E2E_COMPOSE) build geopulse-ui-e2e
	$(E2E_COMPOSE) stop geopulse-ui-e2e
	$(E2E_COMPOSE) rm -f geopulse-ui-e2e
	$(E2E_COMPOSE) up -d geopulse-ui-e2e
	@echo "✅ E2E frontend rebuilt and restarted"

# Rebuild E2E demo integrations (fake Immich/Memos/OIDC) and restart
.PHONY: e2e-rebuild-integrations
e2e-rebuild-integrations:
	@echo "🔧 Rebuilding E2E demo integrations..."
	$(E2E_COMPOSE) build geopulse-demo-integrations-e2e
	$(E2E_COMPOSE) stop geopulse-demo-integrations-e2e
	$(E2E_COMPOSE) rm -f geopulse-demo-integrations-e2e
	$(E2E_COMPOSE) up -d geopulse-demo-integrations-e2e
	@echo "✅ E2E demo integrations rebuilt and restarted"

# Rebuild all E2E images and start the whole E2E environment
.PHONY: e2e-rebuild-all
e2e-rebuild-all:
	@echo "🔧 Rebuilding all E2E containers..."
	$(MAKE) e2e-rebuild-backend
	$(MAKE) e2e-rebuild-frontend
	$(MAKE) e2e-rebuild-integrations
	$(E2E_COMPOSE) up -d $(E2E_SERVICES)
	@echo "✅ All E2E containers rebuilt"

# Clean E2E environment (remove containers and volumes)
.PHONY: e2e-clean
e2e-clean:
	@echo "🧹 Cleaning E2E environment..."
	$(E2E_COMPOSE) down -v
	$(E2E_COMPOSE) rm -f
	@echo "✅ E2E environment cleaned"

# E2E health check
.PHONY: e2e-health
e2e-health:
	@echo "🏥 Checking E2E environment health..."
	@echo "Backend health:"
	@curl -fs http://localhost:8081/api/v1/system/health >/dev/null && echo "✅ Backend OK" || echo "❌ Backend DOWN"
	@echo "Frontend health:"
	@curl -f http://localhost:5556 2>/dev/null >/dev/null && echo "✅ Frontend OK" || echo "❌ Frontend DOWN"
	@echo "Database health:"
	@docker exec geopulse-postgres-e2e pg_isready -U geopulse_test -d geopulse_test 2>/dev/null && echo "✅ Database OK" || echo "❌ Database DOWN"
	@echo "Demo integrations (fake Immich/Memos) health:"
	@[ "$$(docker inspect -f '{{.State.Health.Status}}' geopulse-demo-integrations-e2e 2>/dev/null)" = "healthy" ] && echo "✅ Demo integrations OK" || echo "❌ Demo integrations DOWN"
	@echo "Fake OIDC provider health:"
	@curl -fs http://localhost:9400/healthz >/dev/null && echo "✅ Fake OIDC OK" || echo "❌ Fake OIDC DOWN"

#==============================================================================
# DEVELOPMENT ENVIRONMENT TARGETS
#==============================================================================

# Start development environment
.PHONY: dev-start
dev-start:
	@echo "🚀 Starting development environment..."
	@echo "  Backend: http://localhost:8080"
	@echo "  Frontend: http://localhost:5555"
	docker-compose up -d
	@echo "✅ Development environment started"

# Stop development environment
.PHONY: dev-stop
dev-stop:
	@echo "🛑 Stopping development environment..."
	docker-compose down
	@echo "✅ Development environment stopped"

# Show development environment status
.PHONY: dev-status
dev-status:
	@echo "📊 Development Environment Status:"
	@docker-compose ps

# Rebuild development containers using dev-rebuild.sh script
.PHONY: dev-rebuild-backend
dev-rebuild-backend:
	@echo "🔧 Rebuilding development backend..."
	./dev-rebuild.sh backend

.PHONY: dev-rebuild-frontend
dev-rebuild-frontend:
	@echo "🔧 Rebuilding development frontend..."
	./dev-rebuild.sh frontend

.PHONY: dev-rebuild-all
dev-rebuild-all:
	@echo "🔧 Rebuilding all development containers..."
	./dev-rebuild.sh both

# Run frontend in local dev mode
.PHONY: dev-frontend
dev-frontend:
	@echo "Starting frontend dev server..."
	cd frontend && npm run dev

# Run backend in local dev mode
.PHONY: dev-backend
dev-backend:
	@echo "Starting backend in Quarkus dev mode..."
	./mvnw -pl backend clean quarkus:dev

# Help
.PHONY: help
help:
	@echo "GeoPulse Development & Testing System"
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "📦 BUILD & PUBLISH TARGETS:"
	@echo "  all                     Build and push all images (default)"
	@echo "  build-all              Build both backend and frontend images for multiple architectures"
	@echo "  build-all-local        Build both backend and frontend images for local architecture only"
	@echo "  push-all               Push both backend and frontend images"
	@echo "  build-backend          Build backend image for multiple architectures"
	@echo "  build-backend-local    Build backend image for local architecture only"  
	@echo "  build-frontend         Build frontend image for multiple architectures"
	@echo "  build-frontend-local   Build frontend image for local architecture only"
	@echo "  push-backend           Push backend image"
	@echo "  push-frontend          Push frontend image"
	@echo ""
	@echo "🧪 TESTING TARGETS:"
	@echo "  backend-test-unit      Run backend unit tests"
	@echo "  backend-test-integration Run backend integration tests in three parallel shards"
	@echo "  backend-test-all       Run unit tests, PMD, and all integration tests in three parallel shards"
	@echo "  backend-pmd            Run the backend PMD checks"
	@echo "  frontend-test          Run frontend vitest tests (optional TEST=<file filter>)"
	@echo "  test-e2e               Run E2E tests (RASTER + VECTOR + OIDC, requires E2E environment)"
	@echo "  test-e2e-ui            Run E2E tests in UI mode (RASTER + VECTOR + OIDC)"
	@echo "  test-e2e-headed        Run E2E tests in headed mode (RASTER + VECTOR + OIDC)"
	@echo "  test-e2e-debug         Debug E2E tests (RASTER + VECTOR + OIDC)"
	@echo "  test-e2e-report        Show E2E test report"
	@echo "  test-e2e-full          Complete E2E workflow: start → test → report"
	@echo ""
	@echo "🌐 TRANSLATIONS:"
	@echo "  i18n-add               Scaffold a draft language (LOCALE=de NAME=Deutsch INTL=de-DE)"
	@echo "  i18n-status            Show translation coverage (optional LOCALE=<code>)"
	@echo "  i18n-missing           List strings still to translate (LOCALE=<code>)"
	@echo ""
	@echo "🧪 E2E ENVIRONMENT MANAGEMENT:"
	@echo "  e2e-start              Start E2E test environment (UI + Backend + DB + fake Immich/Memos/OIDC)"
	@echo "  e2e-stop               Stop E2E test environment"
	@echo "  e2e-restart            Restart E2E test environment"
	@echo "  e2e-status             Show E2E environment status"
	@echo "  e2e-logs               Show E2E environment logs (follow mode)"
	@echo "  e2e-health             Check E2E environment health"
	@echo "  e2e-clean              Clean E2E environment (remove containers & volumes)"
	@echo ""
	@echo "🔧 E2E REBUILD TARGETS:"
	@echo "  e2e-rebuild-backend    Rebuild E2E backend container"
	@echo "  e2e-rebuild-frontend   Rebuild E2E frontend container"
	@echo "  e2e-rebuild-integrations Rebuild E2E demo integrations (fake Immich/Memos/OIDC)"
	@echo "  e2e-rebuild-all        Rebuild all E2E containers"
	@echo ""
	@echo "🚀 DEVELOPMENT ENVIRONMENT:"
	@echo "  dev-start              Start development environment"
	@echo "  dev-stop               Stop development environment"
	@echo "  dev-status             Show development environment status"
	@echo "  dev-rebuild-backend    Rebuild development backend container"
	@echo "  dev-rebuild-frontend   Rebuild development frontend container"
	@echo "  dev-rebuild-all        Rebuild all development containers"
	@echo "  dev-frontend           Run frontend locally (cd frontend && npm run dev)"
	@echo "  dev-backend            Run backend locally (./mvnw -pl backend clean quarkus:dev)"
	@echo "  dev-run-suite          Run frontend + backend together in local dev mode"
	@echo ""
	@echo "ℹ️  UTILITY TARGETS:"
	@echo "  version                Show current version"
	@echo "  help                   Show this help message"
	@echo ""
	@echo "🔗 QUICK WORKFLOWS:"
	@echo "  Development: make dev-start → code changes → make dev-rebuild-backend"
	@echo "  E2E Testing: make test-e2e-full (complete workflow)"
	@echo "  Bug Fixing:  make e2e-start → fix code → make e2e-rebuild-* → make test-e2e"
