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

ifndef MK_LOCAL_RUN_INCLUDED
MK_LOCAL_RUN_INCLUDED := 1

# Bootstrap token used only for local dev. Override via DEV_BOOTSTRAP_TOKEN env var.
DEV_BOOTSTRAP_TOKEN ?= dev-bootstrap-token

# Extra agent arguments. Empty by default; make lab-run passes the lab's agent.yaml with the
# config flag.
AGENT_ARGS ?=

# Which agent make run starts: go (dist/agent, from build) or rust (target/release/agent, built by
# rust-test-agent-build). Checked when the Makefile is read, because the value picks a binary, a
# build and the config flag's spelling: -config for Go, --config for Rust, which refuses -config.
AGENT_IMPL ?= go
ifeq ($(and $(filter 1,$(words $(AGENT_IMPL))),$(filter go rust,$(AGENT_IMPL))),)
$(error AGENT_IMPL must be exactly one of go or rust)
endif

# Which controller make run starts: go (dist/controller, from build) or rust
# (target/release/controller, built by rust-test-controller-build). Checked when the Makefile is
# read, as AGENT_IMPL is. Both read the same environment and take no flag here.
CONTROLLER_IMPL ?= go
ifeq ($(and $(filter 1,$(words $(CONTROLLER_IMPL))),$(filter go rust,$(CONTROLLER_IMPL))),)
$(error CONTROLLER_IMPL must be exactly one of go or rust)
endif

ifeq ($(CONTROLLER_IMPL),rust)
RUN_CONTROLLER_BINARY := $(REPO_ROOT)/target/release/controller
RUN_CONTROLLER_BUILD  := rust-test-controller-build
# The Rust controller embeds web/dist when it compiles (include_dir!), so the SPA is built first;
# only for this goal, so the integration suites' builds do not rebuild the web UI.
.PHONY: rust-test-controller-build
rust-test-controller-build: web-build
else
RUN_CONTROLLER_BINARY := $(REPO_ROOT)/$(DIST_DIR)/controller
RUN_CONTROLLER_BUILD  :=
endif

ifeq ($(AGENT_IMPL),rust)
RUN_AGENT_BINARY  := $(REPO_ROOT)/target/release/agent
RUN_AGENT_BUILD   := rust-test-agent-build
AGENT_CONFIG_FLAG := --config
else
RUN_AGENT_BINARY  := $(REPO_ROOT)/$(DIST_DIR)/agent
RUN_AGENT_BUILD   :=
AGENT_CONFIG_FLAG := -config
endif

# A Rust build make run starts is stamped as the Go binaries are (GO_LDFLAGS), so the dev stack
# reports the git version rather than devel. Exported for the whole invocation, since a
# target-specific or pattern-specific variable would name the build targets a second time in this
# file, which checkmake refuses; only when a Rust binary is run, so the integration suites'
# unstamped builds are not rebuilt otherwise.
ifneq ($(filter rust,$(CONTROLLER_IMPL) $(AGENT_IMPL)),)
export RUNHOLD_VERSION := $(GIT_VERSION)
endif

# The binaries run's recipe starts get none of the stamps, whoever exported them (the export
# above, rust.mk's RUST_STAMP_PREFIX, the caller's environment): both refuse an unknown RUNHOLD_*
# variable (difference 13), and the stamps are read when a binary is built, never when it runs.
RUN_UNSTAMPED := env -u RUNHOLD_VERSION -u RUNHOLD_COMMIT -u RUNHOLD_DATE

.PHONY: run
run: build $(RUN_CONTROLLER_BUILD) $(RUN_AGENT_BUILD) ## Build the SPA, the controller and the agent, then start the dev stack (CONTROLLER_IMPL=rust and AGENT_IMPL=rust for the Rust builds; Ctrl+C stops both)
	@TOKEN=$(DEV_BOOTSTRAP_TOKEN); \
	DATA_DIR="$${TMPDIR:-/tmp}/runhold-agent-dev"; \
	CTRL_DATA_DIR="$${TMPDIR:-/tmp}/runhold-controller-dev"; \
	rm -rf "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	mkdir -p "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	echo "Runhold dev stack — http://localhost:8080  (Ctrl+C to stop)"; \
	$(RUN_UNSTAMPED) \
	RUNHOLD_LOG__LEVEL=debug \
	RUNHOLD_AUTH__MODE=none \
	RUNHOLD_AUTH__BOOTSTRAP_TOKEN=$$TOKEN \
	RUNHOLD_DB__PATH="$$CTRL_DATA_DIR/runhold.db" \
	  "$(RUN_CONTROLLER_BINARY)" & CTRL_PID=$$!; \
	sleep 1; \
	$(RUN_UNSTAMPED) \
	RUNHOLD_LOG__LEVEL=debug \
	RUNHOLD_CONTROLLER__URL=ws://localhost:8080 \
	RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN=$$TOKEN \
	RUNHOLD_DATA_DIR="$$DATA_DIR" \
	  "$(RUN_AGENT_BINARY)" $(AGENT_ARGS) & AGENT_PID=$$!; \
	trap "kill $$CTRL_PID $$AGENT_PID 2>/dev/null" INT TERM EXIT; \
	wait

endif  # MK_LOCAL_RUN_INCLUDED
