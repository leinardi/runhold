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
# unless RUNHOLD_TEST_IMPL_AGENT=rust, which builds the Rust agent in release and runs that, and
# says which it runs. RUN is the suite's --run, with Go's -run semantics.
RUNHOLD_TEST_IMPL_CONTROLLER   ?= go
RUNHOLD_TEST_IMPL_AGENT        ?= go
RUNHOLD_TEST_CONTROLLER_BINARY ?= $(REPO_ROOT)/$(DIST_DIR)/controller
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
  RUNHOLD_TEST_AGENT_BINARY='$(RUNHOLD_TEST_AGENT_BINARY)'

# The Rust agent the suite runs when RUNHOLD_TEST_IMPL_AGENT=rust.
.PHONY: rust-test-agent-build
rust-test-agent-build:
	$(CARGO) build --locked --release -p runhold-agent

.PHONY: rust-test-integration
rust-test-integration: go-build $(RUST_TEST_AGENT_BUILD) rust-test-testenv ## Run the Rust black-box integration suite (DinD, requires Docker; RUN=Test filters)
	@echo "controller: $(RUNHOLD_TEST_IMPL_CONTROLLER) $(RUNHOLD_TEST_CONTROLLER_BINARY)"
	@echo "agent: $(RUNHOLD_TEST_IMPL_AGENT) $(RUNHOLD_TEST_AGENT_BINARY)"
	$(RUST_INTEGRATION_ENV) $(CARGO) test --locked -p testenv --features integration --test integration \
	  -- --run '$(RUN)'

# The suite on each cell of the M3 matrix, one after the other: the Go controller with the Go agent,
# then with the Rust agent. Each cell is a run of rust-test-integration with its binaries named, so
# a binary a caller exported cannot leak from one cell into the other; both cells run even when the
# first fails, each one's result and skip count are printed (a skip on the Rust cell leaves the M3
# gate incomplete), and the target fails if either did. RUN filters both. Each cell's output is
# also kept under RUST_TEST_MATRIX_LOGS, overwritten by the next run, for its skip count.
RUST_TEST_MATRIX_LOGS := $(REPO_ROOT)/target/it-matrix
# Fields are comma-separated: a continuation line starting `name:` reads as a rule to checkmake.
RUST_TEST_MATRIX_CELLS := go/go,go,$(REPO_ROOT)/$(DIST_DIR)/agent \
                          go-controller/rust-agent,rust,$(REPO_ROOT)/target/release/agent

.PHONY: rust-test-integration-matrix
rust-test-integration-matrix: ## Run the Rust black-box suite on go/go, then go-controller/rust-agent, and print each cell (RUN=Test filters)
	@results=""; status=0; mkdir -p $(RUST_TEST_MATRIX_LOGS); \
	for cell in $(RUST_TEST_MATRIX_CELLS); do \
	  name=$${cell%%,*}; rest=$${cell#*,}; impl=$${rest%%,*}; binary=$${rest#*,}; \
	  echo "=== cell $$name"; \
	  log=$(RUST_TEST_MATRIX_LOGS)/$$(printf %s "$$name" | tr / -).log; \
	  { $(MAKE) rust-test-integration RUN='$(RUN)' \
	      RUNHOLD_TEST_IMPL_CONTROLLER=go \
	      RUNHOLD_TEST_CONTROLLER_BINARY=$(REPO_ROOT)/$(DIST_DIR)/controller \
	      RUNHOLD_TEST_IMPL_AGENT=$$impl RUNHOLD_TEST_AGENT_BINARY=$$binary; \
	    echo $$? > "$$log.status"; } 2>&1 | tee "$$log"; \
	  skipped=$$(sed -n 's/^\[it\] .* \([0-9][0-9]*\) skipped, .*/\1/p' "$$log" | tail -n 1); \
	  if [ "$$(cat "$$log.status")" = 0 ]; then \
	    results="$$results  $$name: pass ($${skipped:-?} skipped)\n"; \
	  else \
	    results="$$results  $$name: FAIL ($${skipped:-?} skipped)\n"; status=1; \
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
