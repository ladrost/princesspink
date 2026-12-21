# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Multi-Module Go Microservices Makefile
# Aligned with docs/Concept.md, standalone multi-module libs/*, services/* & tools/* layout
# (with optional local gitignored go.work), independent per-module versioning,
# and the strict Linux-binaries-only policy for Dev, Test, and Prod (ADR-0023).

SHELL        := /usr/bin/env bash
.SHELLFLAGS  := -euo pipefail -c
.DEFAULT_GOAL := help

# ------------------------------------------------------------------------------
# Tooling & Configuration
# ------------------------------------------------------------------------------
GO                ?= go
GOFMT             ?= gofmt
GOIMPORTS         ?= goimports
GOIMPORTS_LOCAL   ?= github.com/ladrost/princesspink
GOLANGCI_LINT     ?= golangci-lint
GOSEC             ?= gosec
GOSEC_FLAGS       ?=
QODANA            ?= qodana
QODANA_FLAGS      ?=
QODANA_TOKEN_FILE ?= .local/secrets/qodana-token
GOVULNCHECK       ?= govulncheck
BUF               ?= buf
DOCKER            ?= docker
TRIVY             ?= trivy

# Pinned developer tool versions for reproducible local and CI runs (installed via 'make tools' / 'make tools-qodana').
# Update these versions during scheduled Go/toolchain upgrades.
GOIMPORTS_VERSION     ?= v0.54.0
GOLANGCI_LINT_VERSION ?= v2.15.0
GOSEC_VERSION         ?= v2.30.0
GOVULNCHECK_VERSION   ?= v1.11.0
BUF_VERSION           ?= v1.75.0
QODANA_VERSION        ?= v2026.3.4

# Append Go's tool install directory (GOBIN or GOPATH/bin) and ~/.local/bin as
# PATH fallbacks so binaries installed via 'make tools', 'make tools-qodana', or
# JetBrains' Qodana installer are found in non-login shells, CI, and AI-agent sessions.
GO_BIN_DIR := $(shell $(GO) env GOBIN 2>/dev/null)
ifeq ($(strip $(GO_BIN_DIR)),)
GO_PATH_DIR := $(shell $(GO) env GOPATH 2>/dev/null)
ifneq ($(strip $(GO_PATH_DIR)),)
GO_BIN_DIR := $(GO_PATH_DIR)/bin
endif
endif
QODANA_INSTALL_DIR ?= $(if $(strip $(GO_BIN_DIR)),$(GO_BIN_DIR),$(if $(strip $(HOME)),$(HOME)/.local/bin,))
ifneq ($(strip $(GO_BIN_DIR)),)
export PATH := $(PATH):$(GO_BIN_DIR)
endif
ifneq ($(strip $(HOME)),)
export PATH := $(PATH):$(HOME)/.local/bin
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
TOOLS_MODULES   := $(sort $(patsubst %/go.mod,%,$(shell find tools -mindepth 2 -maxdepth 2 -name go.mod 2>/dev/null)))
ALL_MODULES     := $(strip $(LIBS_MODULES) $(SERVICE_MODULES) $(TOOLS_MODULES))
SERVICES        := $(patsubst services/%,%,$(SERVICE_MODULES))

# Reference SQLite dataset generation & verification settings (ADR-0020, ADR-0021, ADR-0024).
REFDATA_DIR              ?= data/refdata
REFDATA_SIGNING_KEY_FILE ?= .local/secrets/refdata-signing-key
REFDATA_SIGNING_KEY_ID   ?= princesspink-refdata-mldsa65-2026-v1
REFDATA_BUILT_AT         ?=

# Optional single-module or single-service scope:
#   - MODULE=<path>   (e.g. `make check MODULE=libs/uuid`, `MODULE=services/user-admin`, or `MODULE=tools/refdata`)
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
ifeq ($(filter libs/% services/% tools/%,$(MODULE_PATH)),)
$(error Invalid MODULE='$(MODULE)': expected a module path under libs/, services/, or tools/ (e.g. MODULE=libs/uuid, MODULE=services/user-admin, or MODULE=tools/refdata))
endif
ifneq ($(or $(filter-out 1,$(words $(MODULE_PATH))),$(findstring ..,$(MODULE_PATH)),$(findstring //,$(MODULE_PATH)),$(findstring /./,$(MODULE_PATH)),$(filter %/.,$(MODULE_PATH))),)
$(error Invalid MODULE='$(MODULE)': expected a clean module path under libs/, services/, or tools/ (e.g. MODULE=libs/uuid, MODULE=services/user-admin, or MODULE=tools/refdata))
endif
ifneq ($(filter services/%,$(MODULE_PATH)),)
ifneq ($(findstring /,$(patsubst services/%,%,$(MODULE_PATH))),)
$(error Invalid MODULE='$(MODULE)': service modules live directly under services/<name> (e.g. MODULE=services/user-admin))
endif
endif
ifneq ($(filter tools/%,$(MODULE_PATH)),)
ifneq ($(findstring /,$(patsubst tools/%,%,$(MODULE_PATH))),)
$(error Invalid MODULE='$(MODULE)': tool modules live directly under tools/<name> (e.g. MODULE=tools/refdata))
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
FMT_DIRS        := libs services tools
TARGET_SERVICES := $(SERVICES)
endif

# ------------------------------------------------------------------------------
# Help
# ------------------------------------------------------------------------------
##@ General

.PHONY: help
help: ## Display this help message
	@awk 'BEGIN {FS = ":.*##[[:space:]]*"; printf "\nPrincessPink Makefile (Linux binaries only — GOOS=linux; see ADR-0023)\n\nUsage:\n  make \033[36m<target>\033[0m [MODULE=<libs/name|services/name|tools/name> | SERVICE=<service-name>]\n"} \
		{ sub(/\r$$/, "") } \
		/^[a-zA-Z0-9_-]+:.*##/ { printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2 } \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)
	@printf "\nExamples:\n"
	@printf "  make check                                # Run full Linux CI quality gate across workspace\n"
	@printf "  make check MODULE=libs/uuid               # Run quality gate for a single shared library\n"
	@printf "  make goimports                            # Organize imports & format non-generated Go files\n"
	@printf "  make gosec MODULE=libs/config             # Run gosec Go security static analysis on one module\n"
	@printf "  make test-race SERVICE=user-admin         # Run Linux race-enabled tests for one microservice\n"
	@printf "  make doc MODULE=libs/config               # Render Go docs & examples for a single module\n"
	@printf "  make qodana MODULE=libs/uuid              # Run JetBrains Qodana Go static analysis on one module\n"
	@printf "  make tools-qodana                         # Install pinned Linux Qodana CLI (SHA-256 verified)\n"
	@printf "  make build SERVICE=sim-gamete-surface     # Build a single static Linux microservice binary\n"
	@printf "  make dev-up && make setup-local           # Start local PG 19+/NATS & run idempotent Phase 1 setup\n"
	@printf "  make setup-verify                         # Run non-destructive Phase 1 Stage 8 verification\n"
	@printf "  make refdata-verify                       # Verify ML-DSA-65 + SHA-384 signed SQLite reference datasets\n"
	@printf "  make proto-lint                           # Lint Protobuf contracts under libs/proto/\n"
	@printf "  make proto-gen-check                      # Verify committed Go stubs under libs/proto/gen/go/\n"
	@printf "  make docker-build SERVICE=sim-dna         # Build versioned Linux container image\n"
	@printf "  make versions                             # List all libs/*, services/* & tools/* modules and semantic versions\n"
	@printf "  make release-plan                         # Inspect dependency DAG, tag status & outdated libs/* pins\n"
	@printf "  make release-prep MODE=lib-bump LIB=libs/crypto DRY_RUN=1 # Preview mass release prep for a lib update\n"
	@printf "  make release-prep MODE=go-upgrade TARGET_GO=1.28.0 DRY_RUN=1 # Preview mass Go toolchain upgrade prep\n"
	@printf "  make release-verify                       # Verify VERSION, README.md, CHANGELOG.md & Dockerfile consistency\n"
	@printf "  make tag MODULE=libs/uuid                 # Create Go submodule tag (libs/<name>/v<VERSION>)\n"
	@printf "  make tag MODULE=tools/refdata             # Create tool Go submodule tag (tools/<name>/v<VERSION>)\n"
	@printf "  make tag SERVICE=user-admin               # Create service release tag (<service>/v<VERSION>)\n"
	@printf "  make tag-missing [SCOPE=services]         # Batch-create missing annotated tags for prepared VERSION bumps\n"
	@printf "  make tag-push [SERVICE=user-admin]        # Push release tag(s) 1-by-1 to avoid GitHub's 3-tag push limit\n\n"

# ------------------------------------------------------------------------------
# Go Workspace & Dependencies
# ------------------------------------------------------------------------------
##@ Workspace & Dependencies

.PHONY: work-use
work-use: ## Initialize or update optional local gitignored go.work with all libs/, services/, and tools/ modules
	@if [ -z "$(ALL_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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
		echo "No Go modules found under libs/, services/, or tools/."; \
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
		echo "No Go modules found under libs/, services/, or tools/."; \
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
		echo "No Go modules found under libs/, services/, or tools/."; \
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

RACE_PARALLEL ?= $(shell nproc 2>/dev/null || echo 4)
SERVICE_COVER_MIN ?= 70.0
SERVICE_COVER_MAX ?= 90.0

.PHONY: test-race
test-race: require-linux-host ## Run Linux tests with race detector (-race -count=1; or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [test-race] $$mod"; \
		(cd "$$mod" && CGO_ENABLED=1 $(GO) test -race -count=1 -p=$(RACE_PARALLEL) ./...); \
	done

.PHONY: test-cover
test-cover: require-linux-host ## Run Linux tests with coverage profiles, HTML reports in .coverage/, & 70–90% services/* gate
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	mkdir -p "$(COVERAGE_DIR)"; \
	cov_dir="$$(cd "$(COVERAGE_DIR)" && pwd)"; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		name="$$(echo "$$mod" | tr '/' '_')"; \
		profile="$$cov_dir/$$name.coverprofile"; \
		html="$$cov_dir/$$name.html"; \
		echo "==> [test-cover] $$mod"; \
		( \
			cd "$$mod" && \
			CGO_ENABLED=1 $(GO) test -race -count=1 -p=$(RACE_PARALLEL) -covermode=atomic -coverprofile="$$profile" ./... && \
			total_line="$$($(GO) tool cover -func="$$profile" | tail -n 1)" && \
			echo "$$total_line" && \
			$(GO) tool cover -html="$$profile" -o "$$html" && \
			case "$$mod" in \
				services/*) \
					pct="$$(echo "$$total_line" | awk '{ gsub(/%/, "", $$NF); print $$NF }')" && \
					awk -v mod="$$mod" -v pct="$$pct" -v min="$(SERVICE_COVER_MIN)" -v max="$(SERVICE_COVER_MAX)" 'BEGIN { \
						if (pct + 0 < min + 0 || pct + 0 > max + 0) { \
							printf "Error: service %s statement coverage %.1f%% is outside required [%.1f%%, %.1f%%] range.\n", mod, pct, min, max > "/dev/stderr"; \
							exit 1; \
						} \
					}' ;; \
			esac \
		) || exit 1; \
	done

.PHONY: test-sim
test-sim: require-linux-host ## Run Linux deterministic fixed-seed simulation cohort tests (-tags=simulation)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [test-integration] $$mod"; \
		(cd "$$mod" && CGO_ENABLED=1 $(GO) test -race -count=1 -p=$(RACE_PARALLEL) -tags=integration ./...); \
	done

.PHONY: bench
bench: require-linux-host ## Run Linux Go benchmarks across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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

.PHONY: goimports
goimports: ## Organize imports & format non-generated Go files with goimports -w (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	command -v $(GOIMPORTS) >/dev/null 2>&1 || { echo "Error: $(GOIMPORTS) is not installed (run 'make tools')." >&2; exit 1; }; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		files="$$(find "$$mod" -path '$(PROTO_GEN_DIR)' -prune -o -name '*.go' -print 2>/dev/null || true)"; \
		if [ -z "$$files" ]; then \
			continue; \
		fi; \
		rel_files="$$(printf '%s\n' "$$files" | sed "s|^$$mod/||")"; \
		echo "==> [goimports] $$mod"; \
		(cd "$$mod" && printf '%s\n' "$$rel_files" | tr '\n' '\0' | xargs -0 $(GOIMPORTS) -local "$(GOIMPORTS_LOCAL)" -w) || exit 1; \
	done

.PHONY: goimports-check
goimports-check: ## Verify non-generated Go imports & formatting with goimports (CI check; or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	command -v $(GOIMPORTS) >/dev/null 2>&1 || { echo "Error: $(GOIMPORTS) is not installed (run 'make tools')." >&2; exit 1; }; \
	failed=0; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		files="$$(find "$$mod" -path '$(PROTO_GEN_DIR)' -prune -o -name '*.go' -print 2>/dev/null || true)"; \
		if [ -z "$$files" ]; then \
			continue; \
		fi; \
		rel_files="$$(printf '%s\n' "$$files" | sed "s|^$$mod/||")"; \
		echo "==> [goimports-check] $$mod"; \
		unformatted="$$(cd "$$mod" && printf '%s\n' "$$rel_files" | tr '\n' '\0' | xargs -0 $(GOIMPORTS) -local "$(GOIMPORTS_LOCAL)" -l)"; \
		if [ -n "$$unformatted" ]; then \
			echo "The following files in $$mod have unformatted or ungrouped imports (run 'make goimports'):" >&2; \
			printf '%s\n' "$$unformatted" | sed "s|^|  $$mod/|" >&2; \
			failed=1; \
		fi; \
	done; \
	exit "$$failed"

.PHONY: vet
vet: ## Run 'go vet' across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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
		echo "No Go modules found under libs/, services/, or tools/."; \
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

.PHONY: gosec
gosec: ## Run gosec Go security static analysis across all modules (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	command -v $(GOSEC) >/dev/null 2>&1 || { echo "Error: $(GOSEC) is not installed (run 'make tools')." >&2; exit 1; }; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		echo "==> [gosec] $$mod"; \
		(cd "$$mod" && $(GOSEC) -exclude-generated -nosec-require-rules -nosec-require-justification -quiet $(GOSEC_FLAGS) ./...); \
	done

.PHONY: doc
doc: ## Render Go package documentation & examples via 'go doc' (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	if [ -n "$(SCOPE_MODULE)" ] && [ ! -f "$(SCOPE_MODULE)/go.mod" ]; then \
		echo "Error: Go module not found at $(SCOPE_MODULE)/go.mod" >&2; \
		exit 1; \
	fi; \
	if [ "$${GOWORK:-}" = "off" ] && [ -f go.work ]; then \
		echo "Error: cannot run 'make qodana' with GOWORK=off while a local 'go.work' file exists." >&2; \
		echo "GoLand/Qodana detects 'go.work' and runs 'go list' from the repo root, which fails under GOWORK=off and silently skips dependency & license audit." >&2; \
		echo "Run 'make qodana' without GOWORK=off, or remove gitignored 'go.work' / 'go.work.sum' first for a standalone CI-parity scan." >&2; \
		exit 1; \
	fi; \
	if ! command -v "$(QODANA)" >/dev/null 2>&1; then \
		if [ "$(QODANA)" = "qodana" ] && command -v qodana-cli >/dev/null 2>&1; then \
			echo "Error: '$(QODANA)' was not found on PATH, though legacy 'qodana-cli' was detected." >&2; \
			echo "Note: 'go install github.com/JetBrains/qodana-cli@latest' installs outdated v1.1.1 (May 2022) without native mode or --only-directory." >&2; \
			echo "Run 'make tools-qodana' to install pinned Linux Qodana CLI $(QODANA_VERSION) into '$(QODANA_INSTALL_DIR)'." >&2; \
		else \
			echo "Error: $(QODANA) CLI is not installed (run 'make tools-qodana' or see https://www.jetbrains.com/help/qodana/quick-start.html#quickstart-prerequisites-qodana-cli)." >&2; \
		fi; \
		exit 1; \
	fi; \
	scan_help="$$("$(QODANA)" scan --help 2>&1 || true)"; \
	if ! printf '%s\n' "$$scan_help" | grep -q -- '--within-docker' || ! printf '%s\n' "$$scan_help" | grep -q -- '--only-directory'; then \
		echo "Error: '$(QODANA)' does not support native mode (--within-docker) or --only-directory required by qodana.yaml and Makefile." >&2; \
		echo "If you installed via 'go install github.com/JetBrains/qodana-cli@latest' (v1.1.1), run 'make tools-qodana' to install pinned Linux Qodana CLI $(QODANA_VERSION)." >&2; \
		exit 1; \
	fi; \
	qodana_token="$${QODANA_TOKEN:-}"; \
	qodana_license_token="$${QODANA_LICENSE_ONLY_TOKEN:-}"; \
	if [ -z "$$qodana_token" ] && [ -z "$$qodana_license_token" ] && [ -n "$(QODANA_TOKEN_FILE)" ] && [ -f "$(QODANA_TOKEN_FILE)" ]; then \
		token_mode="$$(stat -c '%a' "$(QODANA_TOKEN_FILE)" 2>/dev/null || true)"; \
		if [ -n "$$token_mode" ] && [ "$$token_mode" != "600" ] && [ "$$token_mode" != "400" ]; then \
			echo "Warning: '$(QODANA_TOKEN_FILE)' has mode $$token_mode; restrict it with 'chmod 600 $(QODANA_TOKEN_FILE)'." >&2; \
		fi; \
		qodana_token="$$(tr -d '\r\n' < "$(QODANA_TOKEN_FILE)" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$$//')"; \
	fi; \
	if [ -z "$$qodana_token" ] && [ -z "$$qodana_license_token" ]; then \
		echo "Error: QODANA_TOKEN is required to run Qodana for Go (qodana-go)." >&2; \
		echo "Save your Qodana Cloud project token to '$(QODANA_TOKEN_FILE)' (chmod 600; gitignored under .local/) or export QODANA_TOKEN in your shell." >&2; \
		exit 1; \
	fi; \
	if [ -n "$$qodana_token" ]; then \
		export QODANA_TOKEN="$$qodana_token"; \
	fi; \
	goroot="$$($(GO) env GOROOT)"; \
	if [ -n "$(SCOPE_MODULE)" ]; then \
		echo "==> [qodana] $(SCOPE_MODULE)"; \
		GOROOT="$$goroot" "$(QODANA)" scan --only-directory "$(SCOPE_MODULE)" --fail-threshold 0 --print-problems $(QODANA_FLAGS); \
	else \
		echo "==> [qodana] workspace"; \
		GOROOT="$$goroot" "$(QODANA)" scan --fail-threshold 0 --print-problems $(QODANA_FLAGS); \
	fi

.PHONY: vuln
vuln: ## Run govulncheck vulnerability scan across all modules (or MODULE= / SERVICE=)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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

.PHONY: test-gate
test-gate: require-linux-host ## Run test-cover (70–90% gate + -race) on services/* and test-race on libs/* & tools/*
	@for mod in $(TARGET_MODULES); do \
		case "$$mod" in \
			services/*) $(MAKE) --no-print-directory SERVICE= MODULE="$$mod" test-cover || exit 1 ;; \
			*)          $(MAKE) --no-print-directory SERVICE= MODULE="$$mod" test-race || exit 1 ;; \
		esac; \
	done

.PHONY: check
check: fmt-check goimports-check vet lint gosec test-gate vuln ## Run full Linux CI quality gate (fmt-check, goimports-check, vet, lint, gosec, test-race + 70–90% service coverage, vuln; or MODULE= / SERVICE=)

# ------------------------------------------------------------------------------
# Code Generation & API Contracts (gRPC / Protobuf)
# ------------------------------------------------------------------------------
##@ Code Generation & Contracts

.PHONY: generate
generate: ## Run 'go generate ./...' across all modules (or MODULE=<path> / SERVICE=<name>)
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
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
# Independent Module & Microservice Versioning
# ------------------------------------------------------------------------------
##@ Versioning

.PHONY: versions
versions: ## List all discovered libs/*, services/*, and tools/* modules with their independent semantic versions and tags
	@if [ -z "$(TARGET_MODULES)" ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	printf "%-30s %-14s %s\n" "MODULE" "VERSION" "TAG"; \
	printf "%-30s %-14s %s\n" "------" "-------" "---"; \
	semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$$'; \
	invalid=0; \
	for mod in $(TARGET_MODULES); do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod" >&2; \
			exit 1; \
		fi; \
		ver_file="$$mod/VERSION"; \
		if [ ! -f "$$ver_file" ]; then \
			printf "%-30s %-14s %s\n" "$$mod" "MISSING" "INVALID (missing VERSION file)"; \
			invalid=1; \
			continue; \
		fi; \
		line_count="$$(awk 'END { print NR }' "$$ver_file")"; \
		ver="$$(tr -d '\r\n' < "$$ver_file")"; \
		if [ "$$line_count" -ne 1 ] || [[ ! "$$ver" =~ $$semver_re ]]; then \
			display_ver="$$(tr '\r\n' ' ' < "$$ver_file" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$$//')"; \
			if [ -z "$$display_ver" ]; then display_ver="EMPTY"; fi; \
			printf "%-30s %-14s %s\n" "$$mod" "$$display_ver" "INVALID (expected single-line SemVer X.Y.Z)"; \
			invalid=1; \
			continue; \
		fi; \
		if [[ "$$mod" == libs/* || "$$mod" == tools/* ]]; then \
			tag="$$mod/v$$ver"; \
		else \
			svc="$${mod#services/}"; \
			tag="$$svc/v$$ver"; \
		fi; \
		printf "%-30s %-14s %s\n" "$$mod" "$$ver" "$$tag"; \
	done; \
	if [ "$$invalid" -ne 0 ]; then \
		echo "Error: one or more modules have a missing or malformed SemVer VERSION file (expected single-line MAJOR.MINOR.PATCH)." >&2; \
		exit 1; \
	fi

REMOTE      ?= origin
DRY_RUN     ?= 0
ALLOW_DIRTY ?= 0
MODE        ?=
LIB         ?=
BUMP        ?=
SCOPE       ?=
NOTE        ?=
ISSUE       ?=
ARGS        ?=
ifeq ($(origin GO_VERSION),command line)
TARGET_GO   ?= $(GO_VERSION)
else
TARGET_GO   ?=
endif

.PHONY: release-plan
release-plan: ## Inspect workspace dependency DAG, tag status & outdated libs/* pins (supports ARGS=)
	@(cd tools/releaseprep && GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/releaseprep plan --root "$(CURDIR)" $(ARGS))

.PHONY: release-prep
release-prep: ## Prepare VERSION/README.md/CHANGELOG.md/go.mod/Dockerfile updates (MODE=lib-bump|go-upgrade|sync-changed|bump|tag-plan or ARGS=)
	@mode="$(strip $(MODE))"; \
	extra_args="$(strip $(ARGS))"; \
	if [ -z "$$mode" ] && [ -z "$$extra_args" ]; then \
		echo "Error: specify MODE=<lib-bump|go-upgrade|sync-changed|bump|tag-plan> or ARGS=\"<subcommand> ...\"." >&2; \
		echo "Examples:" >&2; \
		echo "  make release-prep MODE=lib-bump LIB=libs/crypto [DRY_RUN=1]" >&2; \
		echo "  make release-prep MODE=go-upgrade TARGET_GO=1.28.0 [DRY_RUN=1]" >&2; \
		echo "  make release-prep MODE=sync-changed [SCOPE=services]" >&2; \
		echo "  make release-prep MODE=bump SERVICE=user-admin [DRY_RUN=1]" >&2; \
		echo "  make release-prep ARGS=\"lib-bump --all-libs --scope services,tools --dry-run\"" >&2; \
		exit 1; \
	fi; \
	if [ -n "$$mode" ]; then \
		flags=(--root "$(CURDIR)"); \
		case "$$mode" in \
			lib-bump) \
				lib_val="$(strip $(LIB))"; \
				if [ "$$lib_val" = "all" ]; then \
					flags+=(--all-libs); \
				elif [ -n "$$lib_val" ]; then \
					flags+=(--lib "$$lib_val"); \
				fi; \
				if [ -n "$(strip $(SCOPE))" ]; then flags+=(--scope "$(strip $(SCOPE))"); fi; \
				if [ -n "$(strip $(BUMP))" ]; then flags+=(--bump "$(strip $(BUMP))"); fi; \
				if [ -n "$(strip $(ISSUE))" ]; then flags+=(--issue "$(strip $(ISSUE))"); fi; \
				if [ -n "$(NOTE)" ]; then flags+=(--note "$(NOTE)"); fi; \
				if [ "$(DRY_RUN)" = "1" ]; then flags+=(--dry-run); fi; \
				;; \
			go-upgrade) \
				if [ -n "$(strip $(TARGET_GO))" ]; then flags+=(--go-version "$(strip $(TARGET_GO))"); fi; \
				if [ -n "$(strip $(SCOPE))" ]; then flags+=(--scope "$(strip $(SCOPE))"); fi; \
				if [ -n "$(strip $(BUMP))" ]; then flags+=(--bump "$(strip $(BUMP))"); fi; \
				if [ -n "$(strip $(ISSUE))" ]; then flags+=(--issue "$(strip $(ISSUE))"); fi; \
				if [ -n "$(NOTE)" ]; then flags+=(--note "$(NOTE)"); fi; \
				if [ "$(DRY_RUN)" = "1" ]; then flags+=(--dry-run); fi; \
				;; \
			sync-changed) \
				if [ -n "$(strip $(SCOPE))" ]; then flags+=(--scope "$(strip $(SCOPE))"); fi; \
				if [ -n "$(strip $(BUMP))" ]; then flags+=(--bump "$(strip $(BUMP))"); fi; \
				if [ -n "$(strip $(ISSUE))" ]; then flags+=(--issue "$(strip $(ISSUE))"); fi; \
				if [ -n "$(NOTE)" ]; then flags+=(--note "$(NOTE)"); fi; \
				if [ "$(DRY_RUN)" = "1" ]; then flags+=(--dry-run); fi; \
				;; \
			bump) \
				if [ -n "$(SCOPE_MODULE)" ]; then flags+=(--module "$(SCOPE_MODULE)"); fi; \
				if [ -n "$(strip $(BUMP))" ]; then flags+=(--bump "$(strip $(BUMP))"); fi; \
				if [ -n "$(strip $(ISSUE))" ]; then flags+=(--issue "$(strip $(ISSUE))"); fi; \
				if [ -n "$(NOTE)" ]; then flags+=(--note "$(NOTE)"); fi; \
				if [ "$(DRY_RUN)" = "1" ]; then flags+=(--dry-run); fi; \
				;; \
			tag-plan) \
				if [ -n "$(strip $(SCOPE))" ]; then flags+=(--scope "$(strip $(SCOPE))"); fi; \
				;; \
			*) \
				echo "Error: unknown MODE='$$mode' (expected lib-bump, go-upgrade, sync-changed, bump, or tag-plan)." >&2; \
				exit 1; \
				;; \
		esac; \
		(cd tools/releaseprep && GOWORK=off CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/releaseprep "$$mode" "$${flags[@]}" $(ARGS)); \
	else \
		set -- $(ARGS); \
		subcmd="$$1"; \
		shift; \
		if [ "$$subcmd" = "version" ] || [ "$$subcmd" = "help" ] || [ "$$subcmd" = "-h" ] || [ "$$subcmd" = "--help" ]; then \
			(cd tools/releaseprep && GOWORK=off CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/releaseprep "$$subcmd" "$$@"); \
		else \
			(cd tools/releaseprep && GOWORK=off CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/releaseprep "$$subcmd" --root "$(CURDIR)" "$$@"); \
		fi; \
	fi

.PHONY: release-verify
release-verify: ## Verify VERSION, go.mod, README.md, CHANGELOG.md & Dockerfile consistency (supports ARGS=)
	@(cd tools/releaseprep && GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/releaseprep verify --root "$(CURDIR)" $(ARGS))

.PHONY: tag-missing
tag-missing: ## Batch-create missing annotated tags for prepared VERSION bumps (supports SCOPE=all|libs|tools|services, MODULE=, SERVICE=, DRY_RUN=1)
	@if [ "$(DRY_RUN)" != "1" ] && [ "$(ALLOW_DIRTY)" != "1" ]; then \
		dirty="$$(git status --porcelain --untracked-files=no)"; \
		if [ -n "$$dirty" ]; then \
			echo "Error: working tree has uncommitted changes. Commit and push to $(REMOTE) before tagging (or pass ALLOW_DIRTY=1 / DRY_RUN=1)." >&2; \
			exit 1; \
		fi; \
	fi; \
	scope_filter="$(strip $(SCOPE))"; \
	if [ -z "$$scope_filter" ]; then scope_filter="all"; fi; \
	ordered_mods=(); \
	if [ -n "$(SCOPE_MODULE)" ]; then \
		ordered_mods=("$(SCOPE_MODULE)"); \
	else \
		case "$$scope_filter" in \
			all) ordered_mods=($(LIBS_MODULES) $(TOOLS_MODULES) $(SERVICE_MODULES)) ;; \
			libs) ordered_mods=($(LIBS_MODULES)) ;; \
			tools) ordered_mods=($(TOOLS_MODULES)) ;; \
			services) ordered_mods=($(SERVICE_MODULES)) ;; \
			*) echo "Error: invalid SCOPE='$$scope_filter' (expected all, libs, tools, or services)." >&2; exit 1 ;; \
		esac; \
	fi; \
	if [ "$${#ordered_mods[@]}" -eq 0 ]; then \
		echo "No matching Go modules found."; \
		exit 0; \
	fi; \
	semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$$'; \
	created=0; \
	skipped=0; \
	for mod in "$${ordered_mods[@]}"; do \
		ver_file="$$mod/VERSION"; \
		cl_file="$$mod/CHANGELOG.md"; \
		if [ ! -f "$$mod/go.mod" ] || [ ! -f "$$ver_file" ]; then \
			echo "Error: missing go.mod or VERSION in $$mod." >&2; \
			exit 1; \
		fi; \
		line_count="$$(awk 'END { print NR }' "$$ver_file")"; \
		ver="$$(tr -d '\r\n' < "$$ver_file")"; \
		if [ "$$line_count" -ne 1 ] || [[ ! "$$ver" =~ $$semver_re ]]; then \
			echo "Error: invalid semantic version in $$ver_file." >&2; \
			exit 1; \
		fi; \
		if [[ "$$mod" == libs/* || "$$mod" == tools/* ]]; then \
			tag="$$mod/v$$ver"; \
			label="$$mod"; \
		else \
			svc="$${mod#services/}"; \
			tag="$$svc/v$$ver"; \
			label="$$svc"; \
		fi; \
		if git rev-parse --verify --quiet "refs/tags/$$tag" >/dev/null; then \
			skipped=$$((skipped + 1)); \
			continue; \
		fi; \
		if [ ! -f "$$cl_file" ] || ! grep -Eq "^## \[($$ver)\] - [0-9]{4}-[0-9]{2}-[0-9]{2}$$" "$$cl_file"; then \
			echo "Error: $$cl_file is missing dated release heading '## [$$ver] - YYYY-MM-DD' (run 'make release-prep' first)." >&2; \
			exit 1; \
		fi; \
		if [ "$(DRY_RUN)" = "1" ]; then \
			echo "==> [tag-missing] [dry-run] git tag -a $$tag -m \"Release $$label v$$ver\""; \
		else \
			echo "==> [tag-missing] creating $$tag"; \
			git tag -a "$$tag" -m "Release $$label v$$ver"; \
		fi; \
		created=$$((created + 1)); \
	done; \
	echo "==> [tag-missing] summary: created=$$created, already_tagged=$$skipped"; \
	if [ "$$created" -gt 0 ] && [ "$(DRY_RUN)" != "1" ]; then \
		echo "Next step: ensure commits are pushed ('git push $(REMOTE) main'), then push tags 1-by-1 via 'make tag-push'."; \
	fi

.PHONY: tag
tag: ## Create annotated tag ('libs/<name>/v<VERSION>', 'tools/<name>/v<VERSION>', or '<service>/v<VERSION>')
	@if [ -z "$(SCOPE_MODULE)" ]; then \
		echo "Error: MODULE=libs/<name>, MODULE=tools/<name>, or SERVICE=<name> (or MODULE=services/<name>) is required (e.g. make tag MODULE=libs/uuid, make tag MODULE=tools/refdata, or make tag SERVICE=user-admin)." >&2; \
		exit 1; \
	fi; \
	mod="$(SCOPE_MODULE)"; \
	if [ ! -f "$$mod/go.mod" ]; then \
		echo "Error: Go module not found at $$mod/go.mod." >&2; \
		exit 1; \
	fi; \
	ver_file="$$mod/VERSION"; \
	if [ ! -f "$$ver_file" ]; then \
		echo "Error: $$ver_file not found." >&2; \
		exit 1; \
	fi; \
	semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$$'; \
	line_count="$$(awk 'END { print NR }' "$$ver_file")"; \
	ver="$$(tr -d '\r\n' < "$$ver_file")"; \
	if [ "$$line_count" -ne 1 ] || [[ ! "$$ver" =~ $$semver_re ]]; then \
		echo "Error: invalid semantic version in $$ver_file (expected single-line MAJOR.MINOR.PATCH, e.g. 0.1.0)." >&2; \
		exit 1; \
	fi; \
	if [[ "$$mod" == libs/* || "$$mod" == tools/* ]]; then \
		tag="$$mod/v$$ver"; \
		label="$$mod"; \
		is_lib=1; \
	else \
		svc="$${mod#services/}"; \
		tag="$$svc/v$$ver"; \
		label="$$svc"; \
		is_lib=0; \
	fi; \
	if git rev-parse --verify --quiet "refs/tags/$$tag" >/dev/null; then \
		echo "Error: Git tag '$$tag' already exists. Never delete or force-move published tags; bump $$ver_file to a new semantic version instead." >&2; \
		exit 1; \
	fi; \
	echo "==> Creating Git tag $$tag"; \
	git tag -a "$$tag" -m "Release $$label v$$ver"; \
	echo "Next step: push individually once verified on $(REMOTE)/main via 'make tag-push $(if $(SERVICE_NAME),SERVICE=$(SERVICE_NAME),MODULE=$(SCOPE_MODULE))' (or 'git push $(REMOTE) $$tag')."; \
	echo "WARNING: Never push more than 3 tags in a single 'git push' (for example 'git push --tags'); GitHub silently skips tag workflow triggers when >3 tags are pushed at once."; \
	if [ "$$is_lib" -eq 1 ]; then \
		echo "WARNING: Published Go module tags recorded in sum.golang.org are permanently immutable — never delete or force-move '$$tag' after pushing; bump $$ver_file for any follow-up change."; \
	else \
		echo "WARNING: Published release tags are immutable — never delete or force-move '$$tag' after pushing; bump $$ver_file for any follow-up release."; \
	fi

.PHONY: tag-push
tag-push: ## Push local SemVer tag(s) one-by-one to REMOTE (prevents GitHub's >3-tag event drop; supports MODULE=, SERVICE=, DRY_RUN=1)
	@remote="$(strip $(REMOTE))"; \
	if [ -z "$$remote" ] || [ "$$(printf '%s\n' "$$remote" | wc -w)" -ne 1 ]; then \
		echo "Error: invalid REMOTE='$(REMOTE)'." >&2; \
		exit 1; \
	fi; \
	if ! git remote get-url "$$remote" >/dev/null 2>&1; then \
		echo "Error: Git remote '$$remote' is not configured." >&2; \
		exit 1; \
	fi; \
	semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$$'; \
	candidate_tags=(); \
	untagged_count=0; \
	if [ -n "$(SCOPE_MODULE)" ]; then \
		ordered_mods=("$(SCOPE_MODULE)"); \
	else \
		ordered_mods=($(LIBS_MODULES) $(TOOLS_MODULES) $(SERVICE_MODULES)); \
	fi; \
	if [ "$${#ordered_mods[@]}" -eq 0 ]; then \
		echo "No Go modules found under libs/, services/, or tools/."; \
		exit 0; \
	fi; \
	for mod in "$${ordered_mods[@]}"; do \
		if [ ! -f "$$mod/go.mod" ]; then \
			echo "Error: Go module not found at $$mod/go.mod." >&2; \
			exit 1; \
		fi; \
		ver_file="$$mod/VERSION"; \
		if [ ! -f "$$ver_file" ]; then \
			echo "Error: $$ver_file not found." >&2; \
			exit 1; \
		fi; \
		line_count="$$(awk 'END { print NR }' "$$ver_file")"; \
		ver="$$(tr -d '\r\n' < "$$ver_file")"; \
		if [ "$$line_count" -ne 1 ] || [[ ! "$$ver" =~ $$semver_re ]]; then \
			echo "Error: invalid semantic version in $$ver_file (expected single-line MAJOR.MINOR.PATCH)." >&2; \
			exit 1; \
		fi; \
		if [[ "$$mod" == libs/* || "$$mod" == tools/* ]]; then \
			tag="$$mod/v$$ver"; \
		else \
			tag="$${mod#services/}/v$$ver"; \
		fi; \
		if git rev-parse --verify --quiet "refs/tags/$$tag" >/dev/null; then \
			candidate_tags+=("$$tag"); \
		elif [ -n "$(SCOPE_MODULE)" ]; then \
			echo "Error: local tag '$$tag' does not exist (run 'make tag $(if $(SERVICE_NAME),SERVICE=$(SERVICE_NAME),MODULE=$(SCOPE_MODULE))' first)." >&2; \
			exit 1; \
		else \
			untagged_count=$$((untagged_count + 1)); \
			echo "==> [tag-push] skipping $$tag (not tagged locally yet)"; \
		fi; \
	done; \
	if [ "$${#candidate_tags[@]}" -eq 0 ]; then \
		echo "No local release tags found to push."; \
		exit 0; \
	fi; \
	remote_refs="$$(git ls-remote --tags "$$remote")"; \
	pushed_count=0; \
	already_count=0; \
	for tag in "$${candidate_tags[@]}"; do \
		local_oid="$$(git rev-parse "refs/tags/$$tag^{}")"; \
		remote_oid="$$(printf '%s\n' "$$remote_refs" | awk -v t="$$tag" ' \
			$$2 == ("refs/tags/" t "^{}") { peeled = $$1 } \
			$$2 == ("refs/tags/" t) { direct = $$1 } \
			END { print (peeled != "" ? peeled : direct) }')"; \
		if [ -n "$$remote_oid" ]; then \
			if [ "$$remote_oid" != "$$local_oid" ]; then \
				echo "Error: remote tag '$$tag' on $$remote points to $$remote_oid while local tag points to $$local_oid. Never delete or force-move published tags!" >&2; \
				exit 1; \
			fi; \
			already_count=$$((already_count + 1)); \
			echo "==> [tag-push] already on $$remote: $$tag"; \
			continue; \
		fi; \
		if [ "$(DRY_RUN)" = "1" ]; then \
			echo "==> [tag-push] [dry-run] git push $$remote refs/tags/$$tag"; \
		else \
			echo "==> [tag-push] pushing $$tag to $$remote (1 tag per push)"; \
			git push "$$remote" "refs/tags/$$tag"; \
		fi; \
		pushed_count=$$((pushed_count + 1)); \
	done; \
	echo "==> [tag-push] summary: pushed=$$pushed_count, already_on_remote=$$already_count, untagged_locally=$$untagged_count"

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
	crlf_scripts="$$(LC_ALL=C find deploy/local -type f -name '*.sh' -exec grep -l -F $$'\r' {} + 2>/dev/null || true)"; \
	if [ -n "$$crlf_scripts" ]; then \
		echo "Error: CRLF line endings detected in local Linux shell script(s):" >&2; \
		printf '%s\n' "$$crlf_scripts" | sed 's/^/  /' >&2; \
		echo "Normalize them to LF (for example: sed -i 's/\\r\$$//' deploy/local/*.sh deploy/local/*/*.sh) and ensure Git enforces .gitattributes (eol=lf)." >&2; \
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

.PHONY: setup-local
setup-local: require-linux-host ## Initialize .local/secrets (0600), migrate PG 19+, seal bootstrap & start user-admin (idempotent)
	@crlf_scripts="$$(LC_ALL=C find deploy/local -type f -name '*.sh' -exec grep -l -F $$'\r' {} + 2>/dev/null || true)"; \
	if [ -n "$$crlf_scripts" ]; then \
		echo "Error: CRLF line endings detected in local Linux shell script(s): $$crlf_scripts" >&2; \
		exit 1; \
	fi; \
	DOCKER="$(DOCKER)" REGISTRY="$(REGISTRY)" ./deploy/local/setup-local.sh

.PHONY: setup-verify
setup-verify: require-linux-host ## Verify PG 19+, 23 tables/triggers/REVOKE, sealed system_state, probes, gRPC & gdpr-sweep --dry-run
	@DOCKER="$(DOCKER)" REGISTRY="$(REGISTRY)" ./deploy/local/setup-verify.sh

.PHONY: setup-reset-local
setup-reset-local: require-linux-host ## Wipe local Compose volumes & generated .local/secrets (strictly ENVIRONMENT=local only)
	@if [ "$${ENVIRONMENT:-local}" != "local" ]; then \
		echo "Error: make setup-reset-local is strictly restricted to ENVIRONMENT=local (got ENVIRONMENT='$${ENVIRONMENT}')." >&2; \
		exit 1; \
	fi; \
	DOCKER="$(DOCKER)" ./deploy/local/setup-reset-local.sh

.PHONY: refdata-build
refdata-build: require-linux-host ## Build and ML-DSA-65 sign Phase 2 read-only SQLite reference datasets (CGO_ENABLED=0)
	@./deploy/local/init-secrets.sh; \
	key_path="$(REFDATA_SIGNING_KEY_FILE)"; \
	if [[ "$$key_path" != /* ]]; then key_path="$(CURDIR)/$$key_path"; fi; \
	out_dir="$(REFDATA_DIR)"; \
	if [[ "$$out_dir" != /* ]]; then out_dir="$(CURDIR)/$$out_dir"; fi; \
	(cd tools/refdata && CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/refdata build --out-dir "$$out_dir" --signing-key-file "$$key_path" --signing-key-id "$(REFDATA_SIGNING_KEY_ID)" --built-at "$(REFDATA_BUILT_AT)")

.PHONY: refdata-verify
refdata-verify: require-linux-host ## Verify ML-DSA-65 + SHA-384 signed SQLite datasets (?mode=ro&immutable=1, CGO_ENABLED=0) & tamper fail-fast
	@ref_dir="$(REFDATA_DIR)"; \
	if [[ "$$ref_dir" != /* ]]; then ref_dir="$(CURDIR)/$$ref_dir"; fi; \
	(cd tools/refdata && CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) run ./cmd/refdata verify --dir "$$ref_dir" --tamper-self-test)

# ------------------------------------------------------------------------------
# Developer Tooling & Cleanup
# ------------------------------------------------------------------------------
##@ Tooling & Cleanup

.PHONY: tools
tools: require-linux-host ## Install pinned Go developer tools (goimports, golangci-lint, gosec, govulncheck, buf)
	$(GO) install golang.org/x/tools/cmd/goimports@$(GOIMPORTS_VERSION)
	$(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	$(GO) install github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION)
	$(GO) install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)

.PHONY: tools-qodana
tools-qodana: require-linux-host ## Install pinned Linux Qodana CLI (SHA-256 verified) into QODANA_INSTALL_DIR
	@if [ -z "$(QODANA_INSTALL_DIR)" ]; then \
		echo "Error: could not determine QODANA_INSTALL_DIR (set QODANA_INSTALL_DIR=<dir> explicitly)." >&2; \
		exit 1; \
	fi; \
	command -v curl >/dev/null 2>&1 || { echo "Error: curl is required to install Qodana CLI." >&2; exit 1; }; \
	command -v tar >/dev/null 2>&1 || { echo "Error: tar is required to install Qodana CLI." >&2; exit 1; }; \
	command -v sha256sum >/dev/null 2>&1 || { echo "Error: sha256sum is required to verify Qodana CLI." >&2; exit 1; }; \
	arch="$$(uname -m)"; \
	case "$$arch" in \
		x86_64|amd64) asset="qodana_linux_x86_64.tar.gz" ;; \
		aarch64|arm64) asset="qodana_linux_arm64.tar.gz" ;; \
		*) echo "Error: unsupported Linux architecture '$$arch' for Qodana CLI (supported: x86_64, aarch64/arm64; see ADR-0023)." >&2; exit 1 ;; \
	esac; \
	base_url="https://github.com/JetBrains/qodana-cli/releases/download/$(QODANA_VERSION)"; \
	tmp_dir="$$(mktemp -d)"; \
	trap 'rm -rf -- "$$tmp_dir"' EXIT; \
	echo "==> [tools-qodana] downloading $$asset ($(QODANA_VERSION))"; \
	curl -fsSL "$$base_url/checksums.txt" -o "$$tmp_dir/checksums.txt"; \
	curl -fsSL "$$base_url/$$asset" -o "$$tmp_dir/$$asset"; \
	expected_line="$$(awk -v f="$$asset" '$$2 == f { print; found = 1; exit } END { exit(found ? 0 : 1) }' "$$tmp_dir/checksums.txt")" || { \
		echo "Error: checksum entry for '$$asset' not found in checksums.txt." >&2; \
		exit 1; \
	}; \
	printf '%s\n' "$$expected_line" > "$$tmp_dir/expected.sha256"; \
	(cd "$$tmp_dir" && sha256sum -c expected.sha256); \
	tar -xzf "$$tmp_dir/$$asset" -C "$$tmp_dir" qodana; \
	mkdir -p "$(QODANA_INSTALL_DIR)"; \
	install -m 0755 "$$tmp_dir/qodana" "$(QODANA_INSTALL_DIR)/qodana"; \
	echo "==> [tools-qodana] installed $$("$(QODANA_INSTALL_DIR)/qodana" --version) -> $(QODANA_INSTALL_DIR)/qodana"; \
	if [ -x "$(QODANA_INSTALL_DIR)/qodana-cli" ]; then \
		echo "Note: legacy '$(QODANA_INSTALL_DIR)/qodana-cli' (from 'go install') is unused by 'make qodana' and can be removed with: rm -f '$(QODANA_INSTALL_DIR)/qodana-cli'"; \
	fi

.PHONY: clean
clean: ## Remove build binaries and test coverage artifacts
	rm -rf "$(BIN_DIR)" "$(COVERAGE_DIR)"
	find . -maxdepth 3 \( -name 'coverage.out' -o -name 'coverage.html' -o -name '*.coverprofile' \) -delete
