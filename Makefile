# Resolve repository root (Makefile can live anywhere)
REPO_ROOT := $(shell git rev-parse --show-toplevel 2>/dev/null || pwd)

MK_COMMON_REPO        ?= leinardi/make-common
MK_COMMON_VERSION     ?= v1

MK_COMMON_DIR         := $(REPO_ROOT)/.mk

# Shared snippets coming from make-common
MK_COMMON_FILES       := docker.mk help.mk go.mk password.mk pre-commit.mk

# Repo-local snippets that are NOT in make-common
MK_LOCAL_FILES        := docker-run.mk integration-test.mk

MK_COMMON_BOOTSTRAP_SCRIPT := $(REPO_ROOT)/scripts/bootstrap-mk-common.sh

# Bootstrap: the script will self-update and fetch the selected .mk snippets
MK_COMMON_BOOTSTRAP := $(shell "$(MK_COMMON_BOOTSTRAP_SCRIPT)" \
  "$(MK_COMMON_REPO)" \
  "$(MK_COMMON_VERSION)" \
  "$(MK_COMMON_DIR)" \
  "$(MK_COMMON_FILES)")

# -----------------------------------------------------------------------------
# Project-specific config
# -----------------------------------------------------------------------------
BINARIES     ?= controller agent
SQLC_VERSION ?= v1.29.0
GO_PKG       ?= ./...
DIST_DIR     ?= dist

# Docker build settings — one Dockerfile per binary
CONTROLLER_DOCKERFILE ?= deployments/docker/controller.Dockerfile
AGENT_DOCKERFILE      ?= deployments/docker/agent.Dockerfile
DOCKER_CONTEXT        ?= .

IMAGE_REPO   ?= ghcr.io/leinardi/driftlock
IMAGE_TAG    ?= $(GIT_VERSION)

# Drop-in runtime defaults for `make go-run` / `make docker-run-*`
ARGS ?=

# -----------------------------------------------------------------------------
# Include shared make logic (fetched from make-common)
# -----------------------------------------------------------------------------
include $(addprefix $(MK_COMMON_DIR)/,$(MK_COMMON_FILES))

# -----------------------------------------------------------------------------
# Include repo-local logic (no bootstrap; lives only in this repo)
# -----------------------------------------------------------------------------
-include $(addprefix $(REPO_ROOT)/.mk/,$(MK_LOCAL_FILES))

.PHONY: mk-common-update
mk-common-update: ## Check for remote updates of shared .mk files
	@echo "[mk] Checking for updates from $(MK_COMMON_REPO)@$(MK_COMMON_VERSION)"
	MK_COMMON_UPDATE=1 "$(MK_COMMON_BOOTSTRAP_SCRIPT)" \
	  "$(MK_COMMON_REPO)" \
	  "$(MK_COMMON_VERSION)" \
	  "$(MK_COMMON_DIR)" \
	  "$(MK_COMMON_FILES)"

# -----------------------------------------------------------------------------
# Multi-binary overrides
# -----------------------------------------------------------------------------
.PHONY: go-build
go-build: ## Build all binaries into $(DIST_DIR)/
	@mkdir -p "$(DIST_DIR)"
	@for bin in $(BINARIES); do \
	  echo "==> building $$bin"; \
	  CGO_ENABLED=$(CGO_ENABLED) $(GO) build -ldflags "$(GO_LDFLAGS)" \
	    -o "$(DIST_DIR)/$$bin" ./cmd/$$bin; \
	done

.PHONY: sqlc-generate
sqlc-generate: ## Regenerate internal/db/sqlcgen/ from .sql query files (requires network on first run)
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION) generate

.PHONY: docs-screenshots
docs-screenshots: ## Render design-system UI kit HTML to PNGs (requires chromium or npx)
	@bash "$(REPO_ROOT)/scripts/screenshot-ui-kit.sh"

.PHONY: docker-build
docker-build: ## Build container images for all binaries
	docker buildx build \
	  --file "$(CONTROLLER_DOCKERFILE)" \
	  --tag "$(IMAGE_REPO)-controller:$(IMAGE_TAG)" \
	  "$(DOCKER_CONTEXT)"
	docker buildx build \
	  --file "$(AGENT_DOCKERFILE)" \
	  --tag "$(IMAGE_REPO)-agent:$(IMAGE_TAG)" \
	  "$(DOCKER_CONTEXT)"
