#
# This file is part of Runhold.
#
# Copyright (c) 2026 Roberto Leinardi
#
# Runhold is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Runhold is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
#
# Resolve repository root (Makefile can live anywhere)
REPO_ROOT := $(shell git rev-parse --show-toplevel 2>/dev/null || pwd)

MK_COMMON_REPO    ?= leinardi/make-common
MK_COMMON_VERSION ?= v1

MK_COMMON_DIR := $(REPO_ROOT)/.mk

# Shared snippets coming from make-common
MK_COMMON_FILES := docker.mk help.mk go.mk password.mk pre-commit.mk web.mk parity.mk rust.mk \
                   rust-release.mk image.mk

# Repo-local snippets that are NOT in make-common
MK_LOCAL_FILES := docker-run.mk idle-measure.mk integration-test.mk image-test.mk release.mk audit-deps.mk sqlc.mk sqlx.mk docs.mk run.mk verify.mk clean.mk lab.mk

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
BIN_NAME ?= controller
DIST_DIR ?= dist

# rust-pin-bump (rust.mk): the rust-common pins it moves, and the doc whose current-pin line it
# moves with them.
RUST_PIN_URL  := https://github.com/leinardi/rust-common
RUST_PIN_DOCS := docs/rust-port.md
GO_PKG   ?= ./...

# Multi-binary build: one entry per binary, each naming its cmd package.
GO_BINARIES       := controller agent
GO_CMD_controller := ./cmd/controller
GO_CMD_agent      := ./cmd/agent

# Both binaries read their build from internal/buildinfo, not from package main, so the version is
# stamped there. Recursive (=) because GIT_VERSION and friends are defined by go.mk, included below.
GO_LDFLAGS = -s -w \
  -X github.com/leinardi/runhold/internal/buildinfo.version=$(GIT_VERSION) \
  -X github.com/leinardi/runhold/internal/buildinfo.commit=$(GIT_COMMIT) \
  -X github.com/leinardi/runhold/internal/buildinfo.date=$(BUILD_DATE)

# Docker image coordinates: one entry per image, each naming its Dockerfile.
IMAGE_REPO ?= ghcr.io/leinardi/runhold
IMAGE_TAG  ?= $(GIT_VERSION)
DOCKER_CONTEXT ?= .

# One entry per image, which is not the same list as GO_BINARIES: agent-compose has no cmd package
# of its own — it is the agent binary plus the Docker CLI and Compose plugin. The rust-* images are
# the Rust port's controller and agents (docs/rust-port.md), built locally only until the release
# takes them (M6).
DOCKER_TARGETS                  := controller agent agent-compose rust-controller rust-agent \
                                   rust-agent-compose
IMAGE_NAME_controller           := $(IMAGE_REPO)-controller
IMAGE_NAME_agent                := $(IMAGE_REPO)-agent
IMAGE_NAME_agent-compose        := $(IMAGE_REPO)-agent-compose
IMAGE_NAME_rust-controller      := $(IMAGE_REPO)-rust-controller
IMAGE_NAME_rust-agent           := $(IMAGE_REPO)-rust-agent
IMAGE_NAME_rust-agent-compose   := $(IMAGE_REPO)-rust-agent-compose
DOCKERFILE_controller           := deployments/docker/controller.Dockerfile
DOCKERFILE_agent                := deployments/docker/agent.Dockerfile
DOCKERFILE_agent-compose        := deployments/docker/agent-compose.Dockerfile
DOCKERFILE_rust-controller      := deployments/docker/rust/controller.Dockerfile
DOCKERFILE_rust-agent           := deployments/docker/rust/agent.Dockerfile
DOCKERFILE_rust-agent-compose   := deployments/docker/rust/agent-compose.Dockerfile

# --load puts the host-platform images into the local daemon, where docker-run and a plain docker run
# find what docker-build produced.
DOCKER_BUILD_CMD ?= docker buildx build --load

# The design-system page make demo-parity-servers points at.
PARITY_PROTOTYPE_PAGE := ui_kits/console/index.html

# The "must not link" rules of each product crate (docs/rust-port.md, Workspace layout), held by
# rust-deny-shipped (the hook and CI) against that crate's graph alone: cargo-deny roots the graph
# at the member a --manifest-path names. One <manifest>:<config> pair per crate, one per line (a
# continued line holding a colon reads as a rule to checkmake).
RUST_DENY_SHIPPED := crates/runhold-protocol/Cargo.toml:deny-shipped-protocol.toml
RUST_DENY_SHIPPED += crates/runhold-docker/Cargo.toml:deny-shipped-docker.toml
RUST_DENY_SHIPPED += crates/runhold-agent/Cargo.toml:deny-shipped-agent.toml
RUST_DENY_SHIPPED += crates/runhold-controller/Cargo.toml:deny-shipped-controller.toml

# The Rust release build (rust-release.mk): both binaries from one static musl build per platform,
# each written to dist/<bin>-<os>-<arch> beside the Go builds' dist/controller and dist/agent, with
# the SPA the controller embeds built first. The binaries read their version from RUNHOLD_VERSION
# (runhold_protocol::buildinfo), so the release build and the prebuilt images stamp that.
RUST_RELEASE_BINS    := controller agent
RUST_RELEASE_PREREQS := web-build
RUST_STAMP_PREFIX    := RUNHOLD

# The binary each prebuilt image carries (image.mk); the two agent images carry the same one.
IMAGE_BIN_rust-controller    := controller
IMAGE_BIN_rust-agent         := agent
IMAGE_BIN_rust-agent-compose := agent

# Drop-in runtime defaults for `make go-run` / `make docker-run-*`
ARGS ?=

# -----------------------------------------------------------------------------
# Include shared make logic (fetched from make-common)
# -----------------------------------------------------------------------------
include $(addprefix $(MK_COMMON_DIR)/,$(filter-out image.mk,$(MK_COMMON_FILES)))

# image.mk builds and tests a prebuilt image for every DOCKER_TARGETS entry, and only the Rust
# images have a prebuilt stage, so it sees the three rust-* targets alone until the Go images go
# (M7). It expands the list while it is included, so the reassignment around this include scopes
# it, and docker.mk, included above, still builds all six (docs/rust-port.md, M6 decision 4).
DOCKER_TARGETS_ALL := $(DOCKER_TARGETS)
DOCKER_TARGETS     := rust-controller rust-agent rust-agent-compose
include $(MK_COMMON_DIR)/image.mk
DOCKER_TARGETS     := $(DOCKER_TARGETS_ALL)

# One build date per make run. rust.mk's BUILD_DATE reads the clock each time it is expanded, and
# image.mk takes it once per image: under make -j image-build-test, the controller's own build and
# the one the agents' tests depend on (image-test.mk) could stamp the same tag with two dates, and
# the controller's test then read the other one. A date given on the command line still wins.
BUILD_DATE := $(BUILD_DATE)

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
# Adding new targets
# -----------------------------------------------------------------------------
# Do NOT add recipes directly to this file. Instead:
#   - Project-specific targets → new .mk/<fragment>.mk added to MK_LOCAL_FILES
#   - Generic targets (useful beyond this repo) → new or updated .mk/<fragment>.mk
#     added to MK_COMMON_FILES, then open a PR to port the change upstream at
#     https://github.com/leinardi/make-common so mk-common-update keeps working.
