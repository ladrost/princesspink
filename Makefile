# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-Module Go Microservices Makefile
# Aligned with docs/Concept.md, standalone multi-module libs/* & services/* layout
# (with optional local gitignored go.work), independent per-service versioning,
# and the strict Linux-binaries-only policy for Dev, Test, and Prod (ADR-0023).

SHELL        := /usr/bin/env bash
.SHELLFLAGS  := -euo pipefail -c
.DEFAULT_GOAL := help

# ------------------------------------------------------------------------------
# Tooling & Configuration
# ------------------------------------------------------------------------------
GO            ?= go
GOFMT         ?= gofmt
GOLANGCI_LINT ?= golangci-lint
QODANA        ?= qodana
QODANA_FLAGS  ?=
GOVULNCHECK   ?= govulncheck
BUF           ?= buf
DOCKER        ?= docker
TRIVY         ?= trivy

# Pinned Go developer tool versions for reproducible local and CI runs (installed via 'make tools').
# Update these versions during scheduled Go/toolchain upgrades.
GOLANGCI_LINT_VERSION ?= v2.15.0
GOVULNCHECK_VERSION   ?= v1.10.0
BUF_VERSION           ?= v1.75.0

# Append Go's tool install directory (GOBIN or GOPATH/bin) as a PATH fallback so
# binaries installed via 'make tools' are found in non-login shells and CI steps.
GO_BIN_DIR := $(shell $(GO) env GOBIN 2>/dev/null)
ifeq ($(strip $(GO_BIN_DIR)),)
GO_PATH_DIR := $(shell $(GO) env GOPATH 2>/dev/null)
ifneq ($(strip $(GO_PATH_DIR)),)
GO_BIN_DIR := $(GO_PATH_DIR)/bin
endif
endif
ifneq ($(strip $(GO_BIN_DIR)),)
export PATH := $(PATH):$(GO_BIN_DIR)
endif

BIN_DIR       ?= bin
COVERAGE_DIR  ?= .coverage

# Protobuf / Buf configuration (libs/proto/ is the authoritative Phase 1+ root; ADR-0005)
hash                   := \#
PROTO_DIR              ?= libs/proto
PROTO_DIR_CLEAN        := $(patsubst ./%,%,$(patsubst %/,%,$(strip $(PROTO_DIR))))
PROTO_GEN_DIR          ?= $(PROTO_DIR_CLEAN)/gen/go
PROTO_BREAKING_BRANCH  ?= main
PROTO_BREAKING_AGAINST ?= .git$(hash)branch=$(PROTO_BREAKING_BRANCH),subdir=$(PROTO_DIR_CLEAN)

# Build settings — Linux binaries only across Dev, Test, and Prod (ADR-0023).
# Windows and macOS binaries are neither built, tested, published, nor used.
# Override GOARCH on CLI if needed, e.g. make build GOARCH=arm64
CGO_ENABLED   ?= 0
ifeq ($(origin GOOS),environment)
ifneq ($(GOOS),linux)
$(error Unsupported GOOS='$(GOOS)': PrincessPink builds and uses Linux binaries only (GOOS=linux) in Dev, Test, and Prod; Windows and macOS binaries are not supported (see docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
endif
endif
GOOS          := linux
export GOOS
GOARCH        ?= $(shell $(GO) env GOARCH 2>/dev/null || echo amd64)
VERSION_LIBS   ?= main

ifneq ($(GOOS),linux)
$(error Unsupported GOOS='$(GOOS)': PrincessPink builds and uses Linux binaries only (GOOS=linux) in Dev, Test, and Prod; Windows and macOS binaries are not supported (see docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
endif

# Container / Azure Container Registry (ACR) settings (Linux multi-arch only; ADR-0023)
REGISTRY       ?= princesspink.azurecr.io
PLATFORMS      ?= linux/amd64,linux/arm64
comma          := ,
PLATFORMS_LIST := $(strip $(subst $(comma), ,$(PLATFORMS)))
ifeq ($(PLATFORMS_LIST),)
$(error Unsupported PLATFORMS='$(PLATFORMS)': PrincessPink publishes Linux container images only (e.g. linux/amd64,linux/arm64); empty PLATFORMS is not supported (see docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
endif
ifneq ($(or $(filter-out linux/%,$(PLATFORMS_LIST)),$(filter linux/,$(PLATFORMS_LIST))),)
$(error Unsupported PLATFORMS='$(PLATFORMS)': PrincessPink publishes Linux container images only (e.g. linux/amd64,linux/arm64); Windows and macOS platforms are not supported (see docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
endif

# Git & Build Metadata
GIT_COMMIT    := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE    := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

# ------------------------------------------------------------------------------
# Workspace & Service Discovery
# ------------------------------------------------------------------------------
LIBS_MODULES    := $(sort $(patsubst %/go.mod,%,$(shell find libs -name go.mod 2>/dev/null)))
SERVICE_MODULES := $(sort $(patsubst %/go.mod,%,$(shell find services -mindepth 2 -maxdepth 2 -name go.mod 2>/dev/null)))
ALL_MODULES     := $(strip $(LIBS_MODULES) $(SERVICE_MODULES))
SERVICES        := $(patsubst services/%,%,$(SERVICE_MODULES))

# Optional single-module or single-service scope:
#   - MODULE=<path>   (e.g. `make check MODULE=libs/uuid` or `make check MODULE=services/user-admin`)
#   - SERVICE=<name>  (shorthand for `services/<name>`, e.g. `make test-race SERVICE=user-admin`)
SERVICE_NAME := $(patsubst %/,%,$(strip $(SERVICE)))
MODULE_PATH  := $(patsubst ./%,%,$(patsubst %/,%,$(strip $(MODULE))))

ifneq ($(and $(MODULE_PATH),$(SERVICE_NAME)),)
$(error Conflicting scope: specify either MODULE=<path> or SERVICE=<name>, not both (got MODULE='$(MODULE)', SERVICE='$(SERVICE)'))
endif

ifneq ($(SERVICE_NAME),)
ifneq ($(or $(filter-out 1,$(words $(SERVICE_NAME))),$(findstring /,$(SERVICE_NAME)),$(findstring ..,$(SERVICE_NAME)),$(filter .,$(SERVICE_NAME))),)
$(error Invalid SERVICE='$(SERVICE)': expected a single service name under services/ (e.g. SERVICE=user-admin), or use MODULE=services/<name>)
endif
endif

ifneq ($(MODULE_PATH),)
ifeq ($(filter libs/% services/%,$(MODULE_PATH)),)
$(error Invalid MODULE='$(MODULE)': expected a module path under libs/ or services/ (e.g. MODULE=libs/uuid or MODULE=services/user-admin))
endif
ifneq ($(or $(filter-out 1,$(words $(MODULE_PATH))),$(findstring ..,$(MODULE_PATH)),$(findstring //,$(MODULE_PATH)),$(findstring /./,$(MODULE_PATH)),$(filter %/.,$(MODULE_PATH))),)
$(error Invalid MODULE='$(MODULE)': expected a clean module path under libs/ or services/ (e.g. MODULE=libs/uuid or MODULE=services/user-admin))
endif
ifneq ($(filter services/%,$(MODULE_PATH)),)
ifneq ($(findstring /,$(patsubst services/%,%,$(MODULE_PATH))),)
$(error Invalid MODULE='$(MODULE)': service modules live directly under services/<name> (e.g. MODULE=services/user-admin))
endif
endif
endif

ifneq ($(MODULE_PATH),)
SCOPE_MODULE    := $(MODULE_PATH)
TARGET_MODULES  := $(MODULE_PATH)
FMT_DIRS        := $(MODULE_PATH)
ifneq ($(filter services/%,$(MODULE_PATH)),)
TARGET_SERVICES := $(patsubst services/%,%,$(MODULE_PATH))
else
TARGET_SERVICES :=
endif
else ifneq ($(SERVICE_NAME),)
SCOPE_MODULE    := services/$(SERVICE_NAME)
TARGET_MODULES  := services/$(SERVICE_NAME)
FMT_DIRS        := services/$(SERVICE_NAME)
TARGET_SERVICES := $(SERVICE_NAME)
else
SCOPE_MODULE    :=
TARGET_MODULES  := $(ALL_MODULES)
FMT_DIRS        := libs services
TARGET_SERVICES := $(SERVICES)
endif

# ------------------------------------------------------------------------------
# Help
# ------------------------------------------------------------------------------
##@ General

.PHONY: help
help: ## Display this help message
	@awk 'BEGIN {FS = ":.*##[[:space:]]*"; printf "\nPrincessPink Makefile (Linux binaries only — GOOS=linux; see ADR-0023)\n\nUsage:\n  make \033[36m<target>\033[0m [MODULE=<libs/name|services/name> | SERVICE=<service-name>]\n"} \
		{ sub(/\r$$/, "") } \
		/^[a-zA-Z0-9_-]+:.*##/ { printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2 } \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)
	@printf "\nExamples:\n"
	@printf "  make check                                # Run full Linux CI quality gate across workspace\n"
	@printf "  make check MODULE=libs/uuid               # Run quality gate for a single shared library\n"
	@printf "  make test-race SERVICE=user-admin         # Run Linux race-enabled tests for one microservice\n"
	@printf "  make doc MODULE=libs/config               # Render Go docs & examples for a single module\n"
	@printf "  make build SERVICE=sim-gamete-surface     # Build a single static Linux microservice binary\n"
	@printf "  make proto-lint                           # Lint Protobuf contracts under libs/proto/\n"
	@printf "  make proto-gen-check                      # Verify committed Go stubs under libs/proto/gen/go/\n"
	@printf "  make docker-build SERVICE=sim-dna         # Build versioned Linux container image\n"
	@printf "  make tag SERVICE=attr-eye-color           # Create scoped git tag (<service>/v<VERSION>)\n\n"

# ------------------------------------------------------------------------------
# Go Workspace & Dependencies
# ------------------------------------------------------------------------------
##@ Workspace & Dependencies

.PHONY: work-use
work-use: ## Initialize or update optional local gitignored go.work with all libs/ and services/ modules
	@if [ -z "$(ALL_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	if [ ! -f go.work ]; then \
		$(GO) work init $(ALL_MODULES); \
	else \
		$(GO) work use $(ALL_MODULES); \
	fi

.PHONY: work-sync
work-sync: ## Synchronize optional local gitignored go.work build list
	@if [ ! -f go.work ]; then \
		echo "No local go.work found (go.work is gitignored for local development; run 'make work-use' to create one)."; \
		exit 0; \
	fi; \
	$(GO) work sync

.PHONY: deps
deps: ## Download and verify Go module dependencies (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [deps] $$mod"; \
		(cd "$$mod" && $(GO) mod download && $(GO) mod verify); \
	done

.PHONY: tidy
tidy: ## Run 'go mod tidy' across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [tidy] $$mod"; \
		(cd "$$mod" && $(GO) mod tidy); \
	done

# ------------------------------------------------------------------------------
# Build
# ------------------------------------------------------------------------------
##@ Build

.PHONY: build
build: ## Build all microservices (or SERVICE=<name> / MODULE=services/<name>) as static Linux binaries
	@if [ -z "$(TARGET_SERVICES)" ]; then \
		if [ -n "$(SCOPE_MODULE)" ]; then \
			echo "Error: MODULE='$(SCOPE_MODULE)' is not a microservice under services/ (use SERVICE=<name> or MODULE=services/<name>)." >&2; \
			exit 1; \
		fi; \
		echo "No microservice modules found under services/."; \
		exit 0; \
	fi; \
	mkdir -p "$(BIN_DIR)"; \
	for svc in $(TARGET_SERVICES); do \
		dir="services/$$svc"; \
		if [ ! -f "$$dir/go.mod" ]; then \
			echo "Error: service '$$svc' not found at $$dir/go.mod" >&2; \
			exit 1; \
		fi; \
		if [ -f "$$dir/VERSION" ]; then \
			ver="$$(tr -d '[:space:]' < "$$dir/VERSION")"; \
		else \
			ver="0.0.0-dev"; \
		fi; \
		if [ -d "$$dir/cmd/$$svc" ]; then \
			entry="./cmd/$$svc"; \
		elif [ -d "$$dir/cmd/server" ]; then \
			entry="./cmd/server"; \
		else \
			entry="."; \
		fi; \
		ldflags="-s -w -X '$(VERSION_LIBS).Version=$$ver' -X '$(VERSION_LIBS).Commit=$(GIT_COMMIT)' -X '$(VERSION_LIBS).BuildDate=$(BUILD_DATE)'"; \
		echo "==> [build] $$svc (v$$ver, $(GOOS)/$(GOARCH), entry=$$entry)"; \
		(cd "$$dir" && CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) build -trimpath -ldflags "$$ldflags" -o "$(CURDIR)/$(BIN_DIR)/$$svc" "$$entry"); \
	done

.PHONY: build-linux
build-linux: ## Build static Linux amd64 binaries into bin/ (alias for 'make build GOARCH=amd64')
	@$(MAKE) --no-print-directory build GOOS=linux GOARCH=amd64 CGO_ENABLED=0

# ------------------------------------------------------------------------------
# Testing (Linux binaries only — ADR-0023)
# ------------------------------------------------------------------------------
##@ Testing

.PHONY: require-linux-host
require-linux-host:
	@host_os="$$(uname -s)"; \
	if [ "$$host_os" != "Linux" ]; then \
		echo "Error: PrincessPink tests, benchmarks, and tool installs execute Linux binaries only (detected host OS: $$host_os). Run inside native Linux, a Linux container/Dev Container, a Linux VM, or Windows WSL2 (see ADR-0023)." >&2; \
		exit 1; \
	fi

.PHONY: test
test: require-linux-host ## Run Linux unit tests across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [test] $$mod"; \
		(cd "$$mod" && $(GO) test ./...); \
	done

.PHONY: test-race
test-race: require-linux-host ## Run Linux tests with race detector (-race -count=1; or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [test-race] $$mod"; \
		(cd "$$mod" && CGO_ENABLED=1 $(GO) test -race -count=1 ./...); \
	done

.PHONY: test-cover
test-cover: require-linux-host ## Run Linux tests with coverage profiles & HTML reports in .coverage/ (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	mkdir -p "$(COVERAGE_DIR)"; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		name="$$(echo "$$mod" | tr '/' '_')"; \
		profile="$(CURDIR)/$(COVERAGE_DIR)/$$name.coverprofile"; \
		html="$(CURDIR)/$(COVERAGE_DIR)/$$name.html"; \
		echo "==> [test-cover] $$mod"; \
		(cd "$$mod" && CGO_ENABLED=1 $(GO) test -race -covermode=atomic -coverprofile="$$profile" ./...); \
		$(GO) tool cover -func="$$profile" | tail -n 1; \
		$(GO) tool cover -html="$$profile" -o "$$html"; \
	done

.PHONY: test-sim
test-sim: require-linux-host ## Run Linux deterministic fixed-seed simulation cohort tests (-tags=simulation)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [test-sim] $$mod"; \
		(cd "$$mod" && CGO_ENABLED=1 $(GO) test -race -count=1 -tags=simulation ./...); \
	done

.PHONY: test-integration
test-integration: require-linux-host ## Run Linux containerized integration tests (-tags=integration)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [test-integration] $$mod"; \
		(cd "$$mod" && CGO_ENABLED=1 $(GO) test -race -count=1 -tags=integration ./...); \
	done

.PHONY: bench
bench: require-linux-host ## Run Linux Go benchmarks across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [bench] $$mod"; \
		(cd "$$mod" && $(GO) test -run='^$$' -bench=. -benchmem ./...); \
	done

# ------------------------------------------------------------------------------
# Code Quality & Security
# ------------------------------------------------------------------------------
##@ Code Quality & Security

.PHONY: fmt
fmt: ## Format non-generated Go files with gofmt -s -w (or MODULE=<path> / SERVICE=<name>)
	@if [ -n "$(SCOPE_MODULE)" ] && [ ! -f "$(SCOPE_MODULE)/go.mod" ]; then \
		echo "Error: Go module not found at $(SCOPE_MODULE)/go.mod" >&2; \
		exit 1; \
	fi; \
	files="$$(find $(FMT_DIRS) -path '$(PROTO_GEN_DIR)' -prune -o -name '*.go' -print 2>/dev/null || true)"; \
	if [ -z "$$files" ]; then \
		echo "No Go source files found under $(FMT_DIRS)."; \
		exit 0; \
	fi; \
	printf '%s\n' "$$files" | xargs $(GOFMT) -s -w

.PHONY: fmt-check
fmt-check: ## Verify non-generated Go files are formatted (CI check; or MODULE= / SERVICE=)
	@if [ -n "$(SCOPE_MODULE)" ] && [ ! -f "$(SCOPE_MODULE)/go.mod" ]; then \
		echo "Error: Go module not found at $(SCOPE_MODULE)/go.mod" >&2; \
		exit 1; \
	fi; \
	files="$$(find $(FMT_DIRS) -path '$(PROTO_GEN_DIR)' -prune -o -name '*.go' -print 2>/dev/null || true)"; \
	if [ -z "$$files" ]; then \
		echo "No Go source files found under $(FMT_DIRS)."; \
		exit 0; \
	fi; \
	unformatted="$$(printf '%s\n' "$$files" | xargs $(GOFMT) -s -l)"; \
	if [ -n "$$unformatted" ]; then \
		echo "The following files are not properly formatted (run 'make fmt'):" >&2; \
		echo "$$unformatted" >&2; \
		exit 1; \
	fi

.PHONY: vet
vet: ## Run 'go vet' across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [vet] $$mod"; \
		(cd "$$mod" && $(GO) vet ./...); \
	done

.PHONY: lint
lint: ## Run golangci-lint v2 with root .golangci.yml (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	command -v $(GOLANGCI_LINT) >/dev/null 2>&1 || { echo "Error: $(GOLANGCI_LINT) is not installed (run 'make tools')." >&2; exit 1; }; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [lint] $$mod"; \
		(cd "$$mod" && $(GOLANGCI_LINT) run --config "$(CURDIR)/.golangci.yml" ./...); \
	done

.PHONY: doc
doc: ## Render Go package documentation & examples via 'go doc' (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [doc] $$mod"; \
		(cd "$$mod" && pkgs="$$($(GO) list ./...)" && for pkg in $$pkgs; do $(GO) doc -all -ex "$$pkg"; done); \
	done

.PHONY: qodana
qodana: require-linux-host ## Run JetBrains Qodana Go static analysis using qodana.yaml (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	if [ -n "$(SCOPE_MODULE)" ] && [ ! -f "$(SCOPE_MODULE)/go.mod" ]; then \
		echo "Error: Go module not found at $(SCOPE_MODULE)/go.mod" >&2; \
		exit 1; \
	fi; \
	command -v $(QODANA) >/dev/null 2>&1 || { echo "Error: $(QODANA) CLI is not installed (see https://www.jetbrains.com/help/qodana/qodana-cli.html)." >&2; exit 1; }; \
	goroot="$$($(GO) env GOROOT)"; \
	if [ -n "$(SCOPE_MODULE)" ]; then \
		echo "==> [qodana] $(SCOPE_MODULE)"; \
		GOROOT="$$goroot" $(QODANA) scan --only-directory "$(SCOPE_MODULE)" --fail-threshold 0 --print-problems $(QODANA_FLAGS); \
	else \
		echo "==> [qodana] workspace"; \
		GOROOT="$$goroot" $(QODANA) scan --fail-threshold 0 --print-problems $(QODANA_FLAGS); \
	fi

.PHONY: vuln
vuln: ## Run govulncheck vulnerability scan across all modules (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	command -v $(GOVULNCHECK) >/dev/null 2>&1 || { echo "Error: $(GOVULNCHECK) is not installed (run 'make tools')." >&2; exit 1; }; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [vuln] $$mod"; \
		(cd "$$mod" && $(GOVULNCHECK) ./...); \
	done

.PHONY: check
check: fmt-check vet lint test-race vuln ## Run full Linux CI quality gate (fmt-check, vet, lint, test-race, vuln; or MODULE= / SERVICE=)

# ------------------------------------------------------------------------------
# Code Generation & API Contracts (gRPC / Protobuf)
# ------------------------------------------------------------------------------
##@ Code Generation & Contracts

.PHONY: generate
generate: ## Run 'go generate ./...' across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/ or services/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [generate] $$mod"; \
		(cd "$$mod" && $(GO) generate ./...); \
	done

.PHONY: proto-lint
proto-lint: ## Lint Protobuf API contracts in libs/proto/ using buf
	@if [ ! -f "$(PROTO_DIR_CLEAN)/buf.yaml" ]; then \
		echo "No Buf configuration found at $(PROTO_DIR_CLEAN)/buf.yaml (skipping proto-lint)."; \
		exit 0; \
	fi; \
	command -v $(BUF) >/dev/null 2>&1 || { echo "Error: $(BUF) is not installed (run 'make tools')." >&2; exit 1; }; \
	echo "==> [proto-lint] $(PROTO_DIR_CLEAN)"; \
	$(BUF) lint "$(PROTO_DIR_CLEAN)"

.PHONY: proto-breaking
proto-breaking: ## Check Protobuf contracts in libs/proto/ for breaking changes against main
	@if [ ! -f "$(PROTO_DIR_CLEAN)/buf.yaml" ]; then \
		echo "No Buf configuration found at $(PROTO_DIR_CLEAN)/buf.yaml (skipping proto-breaking)."; \
		exit 0; \
	fi; \
	command -v $(BUF) >/dev/null 2>&1 || { echo "Error: $(BUF) is not installed (run 'make tools')." >&2; exit 1; }; \
	if [ "$(PROTO_BREAKING_AGAINST)" = ".git#branch=$(PROTO_BREAKING_BRANCH),subdir=$(PROTO_DIR_CLEAN)" ] && \
		git rev-parse --verify --quiet "refs/heads/$(PROTO_BREAKING_BRANCH)" >/dev/null && \
		! git cat-file -e "refs/heads/$(PROTO_BREAKING_BRANCH):$(PROTO_DIR_CLEAN)/buf.yaml" 2>/dev/null; then \
		echo "No baseline found at $(PROTO_BREAKING_BRANCH):$(PROTO_DIR_CLEAN)/buf.yaml yet (skipping proto-breaking until promoted to $(PROTO_BREAKING_BRANCH))."; \
		exit 0; \
	fi; \
	echo "==> [proto-breaking] $(PROTO_DIR_CLEAN) against $(PROTO_BREAKING_AGAINST)"; \
	$(BUF) breaking "$(PROTO_DIR_CLEAN)" --against '$(PROTO_BREAKING_AGAINST)'

.PHONY: proto-gen
proto-gen: ## Generate Go gRPC/Protobuf code in libs/proto/ using buf
	@if [ ! -f "$(PROTO_DIR_CLEAN)/buf.yaml" ]; then \
		echo "No Buf configuration found at $(PROTO_DIR_CLEAN)/buf.yaml (skipping proto-gen)."; \
		exit 0; \
	fi; \
	if [ ! -f "$(PROTO_DIR_CLEAN)/buf.gen.yaml" ]; then \
		echo "Error: $(PROTO_DIR_CLEAN)/buf.gen.yaml not found." >&2; \
		exit 1; \
	fi; \
	command -v $(BUF) >/dev/null 2>&1 || { echo "Error: $(BUF) is not installed (run 'make tools')." >&2; exit 1; }; \
	echo "==> [proto-gen] $(PROTO_DIR_CLEAN)"; \
	(cd "$(PROTO_DIR_CLEAN)" && $(BUF) generate)

.PHONY: proto-gen-check
proto-gen-check: ## Regenerate Protobuf stubs and verify zero uncommitted diffs under libs/proto/gen/go/
	@if [ ! -f "$(PROTO_DIR_CLEAN)/buf.yaml" ]; then \
		echo "No Buf configuration found at $(PROTO_DIR_CLEAN)/buf.yaml (skipping proto-gen-check)."; \
		exit 0; \
	fi; \
	$(MAKE) --no-print-directory proto-gen; \
	echo "==> [proto-gen-check] $(PROTO_GEN_DIR)"; \
	status="$$(git status --porcelain --untracked-files=all -- "$(PROTO_GEN_DIR)")"; \
	if [ -n "$$status" ]; then \
		echo "Error: uncommitted Protobuf generated code detected under $(PROTO_GEN_DIR):" >&2; \
		echo "$$status" >&2; \
		git diff HEAD -- "$(PROTO_GEN_DIR)" >&2 2>/dev/null || git diff -- "$(PROTO_GEN_DIR)" >&2; \
		echo "Run 'make proto-gen' and commit the updated files under $(PROTO_GEN_DIR)." >&2; \
		exit 1; \
	fi

# ------------------------------------------------------------------------------
# Independent Microservice Versioning
# ------------------------------------------------------------------------------
##@ Versioning

.PHONY: versions
versions: ## List all discovered microservices and their independent semantic versions
	@if [ -z "$(SERVICES)" ]; then \
		echo "No microservices found under services/."; \
		exit 0; \
	fi; \
	printf "%-30s %s\n" "SERVICE" "VERSION"; \
	printf "%-30s %s\n" "-------" "-------"; \
	for svc in $(SERVICES); do \
		if [ -f "services/$$svc/VERSION" ]; then \
			ver="$$(tr -d '[:space:]' < "services/$$svc/VERSION")"; \
		else \
			ver="0.0.0-dev (missing VERSION file)"; \
		fi; \
		printf "%-30s %s\n" "$$svc" "$$ver"; \
	done

.PHONY: tag
tag: ## Create an annotated scoped Git tag '<SERVICE>/v<VERSION>' (requires SERVICE=<name>)
	@if [ -z "$(SCOPE_MODULE)" ] || [ -z "$(TARGET_SERVICES)" ]; then \
		echo "Error: SERVICE is required (e.g. make tag SERVICE=sim-gamete-surface or MODULE=services/sim-gamete-surface)" >&2; \
		exit 1; \
	fi; \
	svc="$(TARGET_SERVICES)"; \
	ver_file="services/$$svc/VERSION"; \
	if [ ! -f "$$ver_file" ]; then \
		echo "Error: $$ver_file not found." >&2; \
		exit 1; \
	fi; \
	ver="$$(tr -d '[:space:]' < "$$ver_file")"; \
	tag="$$svc/v$$ver"; \
	echo "==> Creating Git tag $$tag"; \
	git tag -a "$$tag" -m "Release $$svc v$$ver"

# ------------------------------------------------------------------------------
# Containers (ACR / AKS) & Local Development
# ------------------------------------------------------------------------------
##@ Containers & Local Development

.PHONY: docker-build
docker-build: ## Build Linux container image(s) tagged with each service's own version (or SERVICE=<name>)
	@if [ -z "$(TARGET_SERVICES)" ]; then \
		if [ -n "$(SCOPE_MODULE)" ]; then \
			echo "Error: MODULE='$(SCOPE_MODULE)' is not a microservice under services/ (use SERVICE=<name> or MODULE=services/<name>)." >&2; \
			exit 1; \
		fi; \
		echo "No microservices found under services/."; \
		exit 0; \
	fi; \
	for svc in $(TARGET_SERVICES); do \
		dir="services/$$svc"; \
		if [ ! -f "$$dir/Dockerfile" ]; then \
			echo "==> [docker-build] skipping $$svc (no $$dir/Dockerfile)"; \
			continue; \
		fi; \
		if [ -f "$$dir/VERSION" ]; then \
			ver="$$(tr -d '[:space:]' < "$$dir/VERSION")"; \
		else \
			ver="0.0.0-dev"; \
		fi; \
		image="$(REGISTRY)/$$svc"; \
		echo "==> [docker-build] $$image:$$ver"; \
		$(DOCKER) build \
			--file "$$dir/Dockerfile" \
			--build-arg SERVICE_NAME="$$svc" \
			--build-arg SERVICE_VERSION="$$ver" \
			--build-arg GIT_COMMIT="$(GIT_COMMIT)" \
			--build-arg BUILD_DATE="$(BUILD_DATE)" \
			--tag "$$image:$$ver" \
			--tag "$$image:latest" \
			.; \
	done

.PHONY: docker-buildx
docker-buildx: ## Build & push multi-arch Linux container image(s) (linux/amd64,linux/arm64) to ACR
	@if [ -z "$(TARGET_SERVICES)" ]; then \
		if [ -n "$(SCOPE_MODULE)" ]; then \
			echo "Error: MODULE='$(SCOPE_MODULE)' is not a microservice under services/ (use SERVICE=<name> or MODULE=services/<name>)." >&2; \
			exit 1; \
		fi; \
		echo "No microservices found under services/."; \
		exit 0; \
	fi; \
	for svc in $(TARGET_SERVICES); do \
		dir="services/$$svc"; \
		if [ ! -f "$$dir/Dockerfile" ]; then \
			echo "==> [docker-buildx] skipping $$svc (no $$dir/Dockerfile)"; \
			continue; \
		fi; \
		if [ -f "$$dir/VERSION" ]; then \
			ver="$$(tr -d '[:space:]' < "$$dir/VERSION")"; \
		else \
			ver="0.0.0-dev"; \
		fi; \
		image="$(REGISTRY)/$$svc"; \
		echo "==> [docker-buildx] $$image:$$ver ($(PLATFORMS))"; \
		$(DOCKER) buildx build \
			--platform "$(PLATFORMS)" \
			--file "$$dir/Dockerfile" \
			--build-arg SERVICE_NAME="$$svc" \
			--build-arg SERVICE_VERSION="$$ver" \
			--build-arg GIT_COMMIT="$(GIT_COMMIT)" \
			--build-arg BUILD_DATE="$(BUILD_DATE)" \
			--tag "$$image:$$ver" \
			--push \
			.; \
	done

.PHONY: docker-push
docker-push: ## Push versioned container image(s) to registry (ACR)
	@if [ -z "$(TARGET_SERVICES)" ]; then \
		if [ -n "$(SCOPE_MODULE)" ]; then \
			echo "Error: MODULE='$(SCOPE_MODULE)' is not a microservice under services/ (use SERVICE=<name> or MODULE=services/<name>)." >&2; \
			exit 1; \
		fi; \
		echo "No microservices found under services/."; \
		exit 0; \
	fi; \
	for svc in $(TARGET_SERVICES); do \
		dir="services/$$svc"; \
		if [ ! -f "$$dir/Dockerfile" ]; then \
			continue; \
		fi; \
		if [ -f "$$dir/VERSION" ]; then \
			ver="$$(tr -d '[:space:]' < "$$dir/VERSION")"; \
		else \
			ver="0.0.0-dev"; \
		fi; \
		image="$(REGISTRY)/$$svc"; \
		echo "==> [docker-push] $$image:$$ver"; \
		$(DOCKER) push "$$image:$$ver"; \
	done

.PHONY: docker-scan
docker-scan: ## Scan built service container image(s) for vulnerabilities using Trivy
	@if [ -z "$(TARGET_SERVICES)" ]; then \
		if [ -n "$(SCOPE_MODULE)" ]; then \
			echo "Error: MODULE='$(SCOPE_MODULE)' is not a microservice under services/ (use SERVICE=<name> or MODULE=services/<name>)." >&2; \
			exit 1; \
		fi; \
		echo "No microservices found under services/."; \
		exit 0; \
	fi; \
	command -v $(TRIVY) >/dev/null 2>&1 || { echo "Error: $(TRIVY) is not installed." >&2; exit 1; }; \
	for svc in $(TARGET_SERVICES); do \
		dir="services/$$svc"; \
		if [ ! -f "$$dir/Dockerfile" ]; then \
			continue; \
		fi; \
		if [ -f "$$dir/VERSION" ]; then \
			ver="$$(tr -d '[:space:]' < "$$dir/VERSION")"; \
		else \
			ver="0.0.0-dev"; \
		fi; \
		echo "==> [docker-scan] $(REGISTRY)/$$svc:$$ver"; \
		$(TRIVY) image --exit-code 1 --severity HIGH,CRITICAL "$(REGISTRY)/$$svc:$$ver"; \
	done

.PHONY: dev-up
dev-up: require-linux-host ## Start local Linux development stack (PG 19+, encrypted NATS JetStream) via Docker Compose
	@if [ ! -f "compose.yaml" ]; then \
		echo "No compose.yaml found."; \
		exit 1; \
	fi; \
	./deploy/local/init-secrets.sh; \
	$(DOCKER) compose up -d; \
	DOCKER="$(DOCKER)" ./deploy/local/wait-healthy.sh

.PHONY: dev-down
dev-down: require-linux-host ## Stop local Linux development stack via Docker Compose (preserving volumes)
	@if [ -f "compose.yaml" ] || [ -f "docker-compose.yml" ]; then \
		$(DOCKER) compose --profile "*" down; \
	else \
		echo "No compose.yaml or docker-compose.yml found yet."; \
		exit 1; \
	fi

# ------------------------------------------------------------------------------
# Developer Tooling & Cleanup
# ------------------------------------------------------------------------------
##@ Tooling & Cleanup

.PHONY: tools
tools: require-linux-host ## Install pinned Go developer tools (golangci-lint, govulncheck, buf)
	$(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	$(GO) install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)

.PHONY: clean
clean: ## Remove build binaries and test coverage artifacts
	rm -rf "$(BIN_DIR)" "$(COVERAGE_DIR)"
	find . -maxdepth 3 \( -name 'coverage.out' -o -name 'coverage.html' -o -name '*.coverprofile' \) -delete
