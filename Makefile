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
MK_COMMON_FILES := docker.mk help.mk password.mk pre-commit.mk web.mk parity.mk rust.mk \
                   rust-release.mk image.mk zensical.mk

# zensical.mk in uv mode: the docs site's Zensical from tools/docs/uv.lock, run through uv
# (make docs-build, make docs-serve); set before the include below
DOCS_UV_PROJECT := tools/docs

# Repo-local snippets that are NOT in make-common
MK_LOCAL_FILES := docker-run.mk idle-measure.mk integration-test.mk image-test.mk release.mk audit-deps.mk sqlx.mk run.mk verify.mk clean.mk lab.mk screenshots.mk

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
RUST_PIN_DOCS := docs/features/technical-stack/rust.md

# Docker image coordinates: one entry per image, each naming its Dockerfile.
IMAGE_REPO ?= ghcr.io/leinardi/runhold
IMAGE_TAG  ?= $(GIT_VERSION)
DOCKER_CONTEXT ?= .

# One entry per image: agent-compose has no binary of its own — it is the agent binary plus the
# Docker CLI and Compose plugin.
DOCKER_TARGETS            := controller agent agent-compose
IMAGE_NAME_controller     := $(IMAGE_REPO)-controller
IMAGE_NAME_agent          := $(IMAGE_REPO)-agent
IMAGE_NAME_agent-compose  := $(IMAGE_REPO)-agent-compose
DOCKERFILE_controller     := deployments/docker/controller.Dockerfile
DOCKERFILE_agent          := deployments/docker/agent.Dockerfile
DOCKERFILE_agent-compose  := deployments/docker/agent-compose.Dockerfile

# --load puts the host-platform images into the local daemon, where docker-run and a plain docker run
# find what docker-build produced.
DOCKER_BUILD_CMD ?= docker buildx build --load

# The prototype board make demo-parity-servers points at. The web app ships no triage helper, so
# parity.mk leaves demo-parity-triage undefined.
PARITY_PROTOTYPE_PAGE := Main.dc.html
PARITY_TRIAGE         := 0

# The "must not link" rules of each product crate (docs/features/technical-stack/rust.md, Workspace
# layout), held by rust-deny-shipped (the hook and CI) against that crate's graph alone: cargo-deny
# roots the graph at the member a --manifest-path names. One <manifest>:<config> pair per crate, one
# per line (a continued line holding a colon reads as a rule to checkmake).
RUST_DENY_SHIPPED := crates/runhold-protocol/Cargo.toml:deny-shipped-protocol.toml
RUST_DENY_SHIPPED += crates/runhold-docker/Cargo.toml:deny-shipped-docker.toml
RUST_DENY_SHIPPED += crates/runhold-agent/Cargo.toml:deny-shipped-agent.toml
RUST_DENY_SHIPPED += crates/runhold-controller/Cargo.toml:deny-shipped-controller.toml

# The release build (rust-release.mk): both binaries from one static musl build per platform, each
# written to dist/<bin>-<os>-<arch>, with the SPA the controller embeds built first. The binaries
# read their version from RUNHOLD_VERSION (runhold_protocol::buildinfo), so the release build and
# the prebuilt images stamp that.
RUST_RELEASE_BINS    := controller agent
RUST_RELEASE_PREREQS := web-build
RUST_STAMP_PREFIX    := RUNHOLD
# Both binaries refuse an unknown RUNHOLD_* variable (difference 13), and the stamps are such
# variables: rust-run compiles them in and starts its binary without them in its environment.
RUST_RUN_UNSTAMPED   := 1

# What make build makes once the SPA is built (web.mk): both binaries, each by rust-dist, into
# dist/controller and dist/agent. rust-dist builds BIN_NAME alone, so rust-dist-bins (run.mk) runs
# it once per binary.
RUST_DIST_BINS := controller agent
WEB_BUILD_NEXT := rust-dist-bins

# web-build syncs only the changed files into web/dist, which the controller's build.rs watches
# (rerun-if-changed): a rebuild of an unchanged SPA does not rebuild the controller that embeds it.
# Under WEB_DIR (web.mk, hence recursive), so another WEB_DIR never syncs over this one's dist.
WEB_DIST_SYNC_DIR = $(WEB_DIR)/dist

# rust-build unstamped, as rust-test and the hooks build: both binaries reach the stamp through
# runhold-protocol, so a stamped rust-build and the tests would recompile every product crate after
# each other. rust-dist, rust-run and the release builds stay stamped.
RUST_BUILD_ENV :=

# The binary each prebuilt image carries (image.mk); the two agent images carry the same one.
IMAGE_BIN_controller    := controller
IMAGE_BIN_agent         := agent
IMAGE_BIN_agent-compose := agent

# Drop-in runtime defaults for `make rust-run` / `make docker-run-*`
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
# Adding new targets
# -----------------------------------------------------------------------------
# Do NOT add recipes directly to this file. Instead:
#   - Project-specific targets → new .mk/<fragment>.mk added to MK_LOCAL_FILES
#   - Generic targets (useful beyond this repo) → new or updated .mk/<fragment>.mk
#     added to MK_COMMON_FILES, then open a PR to port the change upstream at
#     https://github.com/leinardi/make-common so mk-common-update keeps working.
