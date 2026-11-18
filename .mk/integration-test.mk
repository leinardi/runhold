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
# Local snippet (NOT part of make-common): run integration tests against a
# live Docker daemon. Tests carry //go:build integration and exercise the
# controller or agent binary.
#
# Prerequisites: a running Docker daemon and the binaries from go-build.
#
# Override RUNHOLD_TEST_BINARY to use a custom binary:
#   make go-test-integration RUNHOLD_TEST_BINARY=/path/to/controller
#
# Override INTEGRATION_TIMEOUT to change the per-test timeout:
#   make go-test-integration INTEGRATION_TIMEOUT=240s
#
# Override RUN to select specific tests:
#   make go-test-integration RUN=TestController_SomeTest

INTEGRATION_TIMEOUT ?= 10m
INTEGRATION_PKG     ?= ./test/integration/...

# go test changes CWD to the package dir, so the binary path must be absolute.
RUNHOLD_TEST_BINARY      ?= $(REPO_ROOT)/$(DIST_DIR)/controller
RUNHOLD_TEST_PROVIDER    ?= dind
RUNHOLD_TEST_MANAGERS    ?= 1
RUNHOLD_TEST_WORKERS     ?= 2
RUNHOLD_TEST_KEEP_ON_FAILURE ?= false

.PHONY: go-test-integration
go-test-integration: go-build ## Run integration tests (DinD provider — fast, requires Docker)
	$(GO_INTEGRATION_ENV) $(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  $(if $(RUN),-run $(RUN),) \
	  $(INTEGRATION_PKG)

# TestStats_NoCgroupAccounting skips in the ordinary run when the host cannot start its rootless
# engine (dockerd-rootless.sh, rootlesskit, newuidmap); this target makes that fixture mandatory,
# so a host that cannot run it fails instead of skipping.
.PHONY: go-test-integration-nocgroup
go-test-integration-nocgroup: go-build ## Run the cgroup-driver-none stats test, failing when its rootless engine cannot start
	$(GO_INTEGRATION_ENV) RUNHOLD_TEST_REQUIRE_NOCGROUP=1 \
	$(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  -run TestStats_NoCgroupAccounting \
	  $(INTEGRATION_PKG)

.PHONY: go-vet-integration
go-vet-integration: ## Static checks for the integration-tagged packages
	$(GO) vet -tags=integration $(GO_PKG)

.PHONY: go-test-integration-vm
go-test-integration-vm: go-build ## Run integration tests with real VMs (Multipass provider — requires multipass)
	$(GO_INTEGRATION_ENV) RUNHOLD_TEST_PROVIDER=multipass \
	$(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  $(if $(RUN),-run $(RUN),) \
	  $(INTEGRATION_PKG)

# The Rust black-box suite (testenv/tests/integration): the controller and agent binaries run as
# processes, each go or rust. The implementations have no default in the suite itself, so a run
# never tests a build it was not asked to; this target asks for the Go binaries go-build makes
# unless RUNHOLD_TEST_IMPL_CONTROLLER=rust or RUNHOLD_TEST_IMPL_AGENT=rust, which builds that
# Rust binary in release and runs it, and says which it runs. RUN is the suite's --run, with Go's
# -run semantics. RUNHOLD_TEST_IDENTITY_ONLY=true ends the run after the identity check, and
# RUNHOLD_TEST_EXPECT_MANIFEST=<file> fails it unless exactly the file's tests ran and passed
# (testenv/src/manifest.rs). Each reaches the suite only when set: the suite refuses a manifest
# variable that is set but empty, so an unset one must not arrive as an empty one.
RUNHOLD_TEST_IMPL_CONTROLLER   ?= go
RUNHOLD_TEST_IMPL_AGENT        ?= go
ifeq ($(RUNHOLD_TEST_IMPL_CONTROLLER),rust)
RUNHOLD_TEST_CONTROLLER_BINARY ?= $(REPO_ROOT)/target/release/controller
RUST_TEST_CONTROLLER_BUILD     := rust-test-controller-build
else
RUNHOLD_TEST_CONTROLLER_BINARY ?= $(REPO_ROOT)/$(DIST_DIR)/controller
RUST_TEST_CONTROLLER_BUILD     :=
endif
ifeq ($(RUNHOLD_TEST_IMPL_AGENT),rust)
RUNHOLD_TEST_AGENT_BINARY      ?= $(REPO_ROOT)/target/release/agent
RUST_TEST_AGENT_BUILD          := rust-test-agent-build
else
RUNHOLD_TEST_AGENT_BINARY      ?= $(REPO_ROOT)/$(DIST_DIR)/agent
RUST_TEST_AGENT_BUILD          :=
endif

# The suites' settings reach only the suites' commands, as a prefix of each. Exported globally,
# they reached every recipe, and the Rust agent `make run` and `make lab-run` start refuses an
# unknown RUNHOLD_* variable (difference 13), where Go's ignored them. A variable set on make's
# command line or in the caller's environment still reaches every recipe, as make passes those on.
GO_INTEGRATION_ENV := RUNHOLD_TEST_BINARY='$(RUNHOLD_TEST_BINARY)' \
  RUNHOLD_TEST_PROVIDER='$(RUNHOLD_TEST_PROVIDER)' RUNHOLD_TEST_MANAGERS='$(RUNHOLD_TEST_MANAGERS)' \
  RUNHOLD_TEST_WORKERS='$(RUNHOLD_TEST_WORKERS)' \
  RUNHOLD_TEST_KEEP_ON_FAILURE='$(RUNHOLD_TEST_KEEP_ON_FAILURE)'
RUST_INTEGRATION_ENV := RUNHOLD_TEST_MANAGERS='$(RUNHOLD_TEST_MANAGERS)' \
  RUNHOLD_TEST_WORKERS='$(RUNHOLD_TEST_WORKERS)' \
  RUNHOLD_TEST_KEEP_ON_FAILURE='$(RUNHOLD_TEST_KEEP_ON_FAILURE)' \
  RUNHOLD_TEST_IMPL_CONTROLLER='$(RUNHOLD_TEST_IMPL_CONTROLLER)' \
  RUNHOLD_TEST_IMPL_AGENT='$(RUNHOLD_TEST_IMPL_AGENT)' \
  RUNHOLD_TEST_CONTROLLER_BINARY='$(RUNHOLD_TEST_CONTROLLER_BINARY)' \
  RUNHOLD_TEST_AGENT_BINARY='$(RUNHOLD_TEST_AGENT_BINARY)' \
  $(if $(RUNHOLD_TEST_IDENTITY_ONLY),RUNHOLD_TEST_IDENTITY_ONLY='$(RUNHOLD_TEST_IDENTITY_ONLY)') \
  $(if $(RUNHOLD_TEST_EXPECT_MANIFEST),RUNHOLD_TEST_EXPECT_MANIFEST='$(RUNHOLD_TEST_EXPECT_MANIFEST)')

# The Rust controller the suite runs when RUNHOLD_TEST_IMPL_CONTROLLER=rust.
.PHONY: rust-test-controller-build
rust-test-controller-build:
	$(CARGO) build --locked --release -p runhold-controller

# The Rust agent the suite runs when RUNHOLD_TEST_IMPL_AGENT=rust.
.PHONY: rust-test-agent-build
rust-test-agent-build:
	$(CARGO) build --locked --release -p runhold-agent

.PHONY: rust-test-integration
rust-test-integration: go-build $(RUST_TEST_CONTROLLER_BUILD) $(RUST_TEST_AGENT_BUILD) rust-test-testenv ## Run the Rust black-box integration suite (DinD, requires Docker; RUN=Test filters)
	@echo "controller: $(RUNHOLD_TEST_IMPL_CONTROLLER) $(RUNHOLD_TEST_CONTROLLER_BINARY)"
	@echo "agent: $(RUNHOLD_TEST_IMPL_AGENT) $(RUNHOLD_TEST_AGENT_BINARY)"
	$(RUST_INTEGRATION_ENV) $(CARGO) test --locked -p testenv --features integration --test integration \
	  -- --run '$(RUN)'

# The suite on each cell of the port matrix, one after the other: the Go controller with the Go
# agent and with the Rust agent, then the Rust controller with the Go agent and with the Rust
# agent. Each cell is a run of rust-test-integration with its binaries and its mode named, so a
# binary a caller exported cannot leak from one cell into another; every cell runs even when an
# earlier one fails, each one's mode and result are printed (a skip on a Rust cell leaves the gate
# incomplete), and the target fails if any did. Each cell's output is also kept under
# RUST_TEST_MATRIX_LOGS, overwritten by the next run, for its skip count and its mode's line.
#
# A cell's mode is one of:
#   suite          the suite, RUN filtering it; prints its skip count.
#   identity-only  RUNHOLD_TEST_IDENTITY_ONLY=true and no RUN: each binary proves its identity and
#                  no test runs; passes only when the suite printed its "identity only" line.
#   manifest       RUNHOLD_TEST_EXPECT_MANIFEST=$(RUST_CONTROLLER_MANIFEST) and a RUN selecting
#                  exactly its tests, ^(TestA|TestB)$: inside the group, Go's -run splitting
#                  leaves it one top-level element; passes only when the suite printed that the
#                  manifest was met.
# The two Rust controller cells take RUST_CONTROLLER_CELL_MODE: manifest since the Rust controller
# serves HTTP (M4 phase 4); identity-only remains for proving the binaries alone. The modes are the
# matrix's own, so it refuses a RUNHOLD_TEST_IDENTITY_ONLY or RUNHOLD_TEST_EXPECT_MANIFEST from its
# caller, which make would pass on to every cell.
RUST_TEST_MATRIX_LOGS     := $(REPO_ROOT)/target/it-matrix
RUST_CONTROLLER_CELL_MODE ?= manifest
RUST_CONTROLLER_MANIFEST  ?= $(REPO_ROOT)/testenv/manifests/rust-controller.txt
RUST_TEST_GO_CONTROLLER   := $(REPO_ROOT)/$(DIST_DIR)/controller
RUST_TEST_RUST_CONTROLLER := $(REPO_ROOT)/target/release/controller
RUST_TEST_GO_AGENT        := $(REPO_ROOT)/$(DIST_DIR)/agent
RUST_TEST_RUST_AGENT      := $(REPO_ROOT)/target/release/agent
# Fields are comma-separated (name, controller, its binary, agent, its binary, mode): a
# continuation line starting `name:` reads as a rule to checkmake.
RUST_TEST_MATRIX_CELLS := \
  go/go,go,$(RUST_TEST_GO_CONTROLLER),go,$(RUST_TEST_GO_AGENT),suite \
  go-controller/rust-agent,go,$(RUST_TEST_GO_CONTROLLER),rust,$(RUST_TEST_RUST_AGENT),suite \
  rust-controller/go-agent,rust,$(RUST_TEST_RUST_CONTROLLER),go,$(RUST_TEST_GO_AGENT),$(RUST_CONTROLLER_CELL_MODE) \
  rust/rust,rust,$(RUST_TEST_RUST_CONTROLLER),rust,$(RUST_TEST_RUST_AGENT),$(RUST_CONTROLLER_CELL_MODE)

.PHONY: rust-test-integration-matrix
rust-test-integration-matrix: ## Run the Rust black-box suite on each port-matrix cell, printing its mode and result (RUN=Test filters suite cells)
	@case '$(RUST_CONTROLLER_CELL_MODE)' in \
	  identity-only | manifest) ;; \
	  *) echo "RUST_CONTROLLER_CELL_MODE='$(RUST_CONTROLLER_CELL_MODE)': want identity-only or manifest" >&2; \
	    exit 2;; \
	esac; \
	if [ '$(origin RUNHOLD_TEST_IDENTITY_ONLY)' != undefined ] || \
	  [ '$(origin RUNHOLD_TEST_EXPECT_MANIFEST)' != undefined ]; then \
	  echo "the matrix sets RUNHOLD_TEST_IDENTITY_ONLY and RUNHOLD_TEST_EXPECT_MANIFEST per cell; unset them" >&2; \
	  exit 2; \
	fi; \
	results=""; status=0; mkdir -p $(RUST_TEST_MATRIX_LOGS); \
	for cell in $(RUST_TEST_MATRIX_CELLS); do \
	  name=$${cell%%,*}; rest=$${cell#*,}; \
	  controller=$${rest%%,*}; rest=$${rest#*,}; controller_binary=$${rest%%,*}; rest=$${rest#*,}; \
	  agent=$${rest%%,*}; rest=$${rest#*,}; agent_binary=$${rest%%,*}; mode=$${rest#*,}; \
	  log=$(RUST_TEST_MATRIX_LOGS)/$$(printf %s "$$name" | tr / -).log; \
	  case $$mode in \
	    suite) echo "=== cell $$name"; \
	      run='$(RUN)'; mode_vars=""; mode_line=""; label=""; ;; \
	    identity-only) echo "=== cell $$name (identity only)"; \
	      run=""; mode_vars="RUNHOLD_TEST_IDENTITY_ONLY=true"; mode_line='^identity only$$'; \
	      label="identity only"; ;; \
	    manifest) echo "=== cell $$name (manifest $(RUST_CONTROLLER_MANIFEST))"; \
	      run="^($$(paste -sd '|' '$(RUST_CONTROLLER_MANIFEST)'))\$$\$$"; \
	      mode_vars="RUNHOLD_TEST_EXPECT_MANIFEST=$(RUST_CONTROLLER_MANIFEST)"; \
	      mode_line='^\[it\] manifest .*: every listed test ran and passed$$'; label="manifest, "; ;; \
	  esac; \
	  { $(MAKE) rust-test-integration RUN="$$run" \
	      RUNHOLD_TEST_IMPL_CONTROLLER=$$controller \
	      RUNHOLD_TEST_CONTROLLER_BINARY=$$controller_binary \
	      RUNHOLD_TEST_IMPL_AGENT=$$agent RUNHOLD_TEST_AGENT_BINARY=$$agent_binary $$mode_vars; \
	    echo $$? > "$$log.status"; } 2>&1 | tee "$$log"; \
	  if [ "$$mode" != identity-only ]; then \
	    skipped=$$(sed -n 's/^\[it\] .* \([0-9][0-9]*\) skipped, .*/\1/p' "$$log" | tail -n 1); \
	    label="$$label$${skipped:-?} skipped"; \
	  fi; \
	  if [ "$$(cat "$$log.status")" = 0 ] && { [ -z "$$mode_line" ] || grep -q "$$mode_line" "$$log"; }; then \
	    results="$$results  $$name: pass ($$label)\n"; \
	  else \
	    results="$$results  $$name: FAIL ($$label)\n"; status=1; \
	  fi; \
	done; \
	printf "=== matrix\n$$results"; \
	exit $$status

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
