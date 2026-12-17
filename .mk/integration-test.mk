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
# Local snippet (NOT part of make-common): the black-box integration suite
# (testenv/tests/integration) against a live Docker daemon. The controller and agent binaries run as
# processes inside a DinD cluster; each is built first, in RUST_INTEGRATION_PROFILE, and the suite
# proves each is the Rust build (testenv/src/identity.rs) before any test runs.
#
# Prerequisites: a running Docker daemon.
#
#   make rust-test-integration                      the whole suite
#   make rust-test-integration RUN=TestSwapBytes    Go's -run semantics (testenv's runner)
#   make rust-test-integration RUST_INTEGRATION_PROFILE=release    on the release profile's binaries
#
# RUNHOLD_TEST_IDENTITY_ONLY=true ends the run after the identity check, and
# RUNHOLD_TEST_EXPECT_MANIFEST=<file> fails it unless exactly the file's tests ran and passed
# (testenv/src/manifest.rs). RUNHOLD_TEST_SHARD=<k>/<n> runs the kth of n parts of the selected tests
# (testenv/src/shard.rs), as CI does side by side. Each reaches the suite only when set: the suite
# refuses a manifest or a shard that is set but empty, so an unset one must not arrive as an empty
# one.

# The cargo profile of the binaries under test. dist-local (Cargo.toml) is the release profile without
# its fat LTO and single codegen unit, which take most of a release build's time; CI's image job
# builds and runs the real release profile. No RUNHOLD_ prefix: make passes a variable set on its
# command line to every recipe, and the binaries refuse an unknown RUNHOLD_* variable.
RUST_INTEGRATION_PROFILE ?= dist-local
# cargo's directory for the profile: its name, but for dev.
_RUST_INTEGRATION_DIR := $(REPO_ROOT)/target/$(if $(filter dev,$(RUST_INTEGRATION_PROFILE)),debug,$(RUST_INTEGRATION_PROFILE))

RUNHOLD_TEST_MANAGERS          ?= 1
RUNHOLD_TEST_WORKERS           ?= 2
RUNHOLD_TEST_KEEP_ON_FAILURE   ?= false
RUNHOLD_TEST_CONTROLLER_BINARY ?= $(_RUST_INTEGRATION_DIR)/controller
RUNHOLD_TEST_AGENT_BINARY      ?= $(_RUST_INTEGRATION_DIR)/agent

# The suite's settings reach only the suite's command, as a prefix of it. Exported globally, they
# reached every recipe, and the agent `make run` and `make lab-run` start refuses an unknown
# RUNHOLD_* variable (difference 13). A variable set on make's command line or in the caller's
# environment still reaches every recipe, as make passes those on.
RUST_INTEGRATION_ENV := RUNHOLD_TEST_MANAGERS='$(RUNHOLD_TEST_MANAGERS)' \
  RUNHOLD_TEST_WORKERS='$(RUNHOLD_TEST_WORKERS)' \
  RUNHOLD_TEST_KEEP_ON_FAILURE='$(RUNHOLD_TEST_KEEP_ON_FAILURE)' \
  RUNHOLD_TEST_CONTROLLER_BINARY='$(RUNHOLD_TEST_CONTROLLER_BINARY)' \
  RUNHOLD_TEST_AGENT_BINARY='$(RUNHOLD_TEST_AGENT_BINARY)' \
  $(if $(RUNHOLD_TEST_IDENTITY_ONLY),RUNHOLD_TEST_IDENTITY_ONLY='$(RUNHOLD_TEST_IDENTITY_ONLY)') \
  $(if $(RUNHOLD_TEST_EXPECT_MANIFEST),RUNHOLD_TEST_EXPECT_MANIFEST='$(RUNHOLD_TEST_EXPECT_MANIFEST)') \
  $(if $(RUNHOLD_TEST_SHARD),RUNHOLD_TEST_SHARD='$(RUNHOLD_TEST_SHARD)')

# The controller the suite runs. It embeds web/dist when it compiles (include_dir!), and on a clean
# checkout that holds only .gitkeep, which the suite does not need: no test reads the SPA.
.PHONY: rust-test-controller-build
rust-test-controller-build:
	$(CARGO) build --locked --profile "$(RUST_INTEGRATION_PROFILE)" -p runhold-controller

# The agent the suite runs.
.PHONY: rust-test-agent-build
rust-test-agent-build:
	$(CARGO) build --locked --profile "$(RUST_INTEGRATION_PROFILE)" -p runhold-agent

.PHONY: rust-test-integration
rust-test-integration: rust-test-controller-build rust-test-agent-build rust-test-testenv ## Run the black-box integration suite (DinD, requires Docker; RUN=Test filters)
	@echo "controller: $(RUNHOLD_TEST_CONTROLLER_BINARY)"
	@echo "agent: $(RUNHOLD_TEST_AGENT_BINARY)"
	$(RUST_INTEGRATION_ENV) $(CARGO) test --locked -p testenv --features integration --test integration \
	  -- --run '$(RUN)'

# The harness library's own tests (the launcher, identity, cluster and fake-agent controls) need
# its integration feature but no Docker; rust-test takes the default features, so they run here.
.PHONY: rust-test-testenv
rust-test-testenv: ## Run the Rust harness library's unit tests (no Docker)
	$(CARGO) test --locked -p testenv --features integration --lib

# Up already sweeps on its own, but only what is provably abandoned: older than
# RUNHOLD_TEST_STALE_AFTER (default 1h), not kept by RUNHOLD_TEST_KEEP_ON_FAILURE, and owned by a
# process on this host that is gone. This target is the unconditional version: every labelled
# container and network goes, kept ones and a running suite's included.
.PHONY: sweep-test-leaks
sweep-test-leaks: ## Remove every DinD container and network the integration tests created (kept and running ones too)
	docker ps -a --filter "label=runhold.it.envid" --format "{{.ID}}" | xargs -r docker rm -f; \
	docker network ls --filter "label=runhold.it.envid" --format "{{.ID}}" | xargs -r docker network rm; true
